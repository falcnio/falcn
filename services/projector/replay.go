package projectorrunner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/normalize"
	"github.com/falcnio/falcn/libs/sources"
)

// Offline replay: recorded fixtures -> normalize -> eventstore.Append ->
// projector.Apply, proving the assembled chain without any live source.
//
// Supported inputs are the exact bundles this repository already records:
//   - Telegram sanitized bundles (tests/recorded/telegram/*.json, the
//     tg-ingest adapter's closed `observation` DTOs): a catalog record
//     becomes one catalog.collection_added event per collection, and a
//     gift record becomes one item.minted event. Duplicate observations
//     of the same fact (resale + detail records, catalogs re-recorded in
//     a second bundle) carry the same event_id, so the planner builds
//     each unique event once and the store deduplicates re-runs.
//     Value-info records have no normalize event family yet and are
//     counted as unsupported, never converted by guessing.
//   - Toncenter transfer bundles (tests/recorded/toncenter/*.json):
//     these are asset-facts-only projections that deliberately retain no
//     owner wallets (tests/recorded/toncenter/README.md), so they cannot
//     become item.owner_changed events without fabricating wallet facts.
//     The planner counts them as skipped with explicit reason codes.
//
// Everything is deterministic: files are processed in sorted path order,
// event times are the recorded observation times (never the wall clock),
// and LoadPlan touches no database. Re-running Replay against the same
// database deduplicates every append and applies nothing new.

const maxFixtureBytes = 16 << 20

// EventAppender is the libs/eventstore Append surface.
type EventAppender interface {
	Append(ctx context.Context, e events.Event, now time.Time) (events.Event, bool, error)
}

// Skip reasons recorded in TonSkips (codes only, safe to log).
const (
	SkipFactsUnavailable   = "facts_unavailable"
	SkipEmulationUnknown   = "execution_emulation_unavailable"
	SkipWalletsUnavailable = "wallet_facts_unavailable_in_recorded_bundle"
)

// ReplayOptions tunes plan construction.
type ReplayOptions struct {
	// MintOrigin is the item.minted origin for recorded gifts whose
	// observation carries no origin fact. The observations do carry a
	// crafted flag: crafted gifts always replay with the craft origin
	// (preserving that fact), and MintOriginAssumed counts the
	// observations where the operator-chosen origin was applied to a
	// non-crafted gift. Default: upgrade.
	MintOrigin string
	// BatchSize bounds each projector Apply call during Replay.
	// Default: DefaultBatchSize.
	BatchSize int
}

func (o ReplayOptions) normalized() (ReplayOptions, error) {
	if o.MintOrigin == "" {
		o.MintOrigin = events.OriginUpgrade
	}
	switch o.MintOrigin {
	case events.OriginAuction, events.OriginUpgrade, events.OriginCraft:
	default:
		return ReplayOptions{}, ErrInvalid
	}
	if o.BatchSize == 0 {
		o.BatchSize = DefaultBatchSize
	}
	if o.BatchSize < 0 || o.BatchSize > MaxBatchSize {
		return ReplayOptions{}, ErrInvalid
	}
	return o, nil
}

// TonSkip records why one Toncenter bundle produced no event.
type TonSkip struct {
	File    string
	Reasons []string
}

// Plan is the pure, database-free result of loading fixtures: the unique
// events to append (in deterministic order) plus honest counts of what
// was observed, deduplicated, unsupported or skipped.
type Plan struct {
	Now                    time.Time
	BatchSize              int
	Files                  int
	CatalogRecords         int
	CollectionObservations int
	GiftRecords            int
	UnsupportedRecords     int
	BurnedGifts            int
	TonBundles             int
	TonSkips               []TonSkip
	DuplicateObservations  int
	MintOriginAssumed      int
	Events                 []events.Event
	EventsByType           map[string]int
}

// Summary folds a Plan and one Replay execution into log-safe counts.
type Summary struct {
	Now                   time.Time
	Files                 int
	PlannedEvents         int
	EventsAppended        int
	EventsDeduped         int
	ProjectorApplied      int
	ProjectorSkipped      int
	DuplicateObservations int
	UnsupportedRecords    int
	BurnedGifts           int
	TonBundles            int
	TonSkipped            int
	MintOriginAssumed     int
	EventsByType          map[string]int
}

// Summary returns the planned counts with zero execution counters; this
// is what a dry run reports.
func (p Plan) Summary() Summary {
	byType := make(map[string]int, len(p.EventsByType))
	for k, v := range p.EventsByType {
		byType[k] = v
	}
	return Summary{
		Now:                   p.Now,
		Files:                 p.Files,
		PlannedEvents:         len(p.Events),
		DuplicateObservations: p.DuplicateObservations,
		UnsupportedRecords:    p.UnsupportedRecords,
		BurnedGifts:           p.BurnedGifts,
		TonBundles:            p.TonBundles,
		TonSkipped:            len(p.TonSkips),
		MintOriginAssumed:     p.MintOriginAssumed,
		EventsByType:          byType,
	}
}

// appendSummaryAttrs renders a Summary as slog attributes; counts and
// event-type names only, never payload contents.
func SummaryAttrs(s Summary, dryRun bool) []any {
	return []any{
		"dry_run", dryRun,
		"now", s.Now.Format(time.RFC3339),
		"files", s.Files,
		"planned_events", s.PlannedEvents,
		"events_appended", s.EventsAppended,
		"events_deduped", s.EventsDeduped,
		"projector_applied", s.ProjectorApplied,
		"projector_skipped", s.ProjectorSkipped,
		"duplicate_observations", s.DuplicateObservations,
		"unsupported_records", s.UnsupportedRecords,
		"burned_gifts", s.BurnedGifts,
		"ton_bundles", s.TonBundles,
		"ton_skipped", s.TonSkipped,
		"mint_origin_assumed", s.MintOriginAssumed,
		"events_by_type", s.EventsByType,
	}
}

// planItem is one decoded record awaiting the global fixture clock.
type planItem struct {
	kind     string // catalog, gift, value, ton
	catalog  sources.Catalog
	gift     sources.Gift
	observed time.Time
	tonSkip  TonSkip
	file     string
}

// LoadPlan reads every fixture under paths (files, or *.json under
// directories, recursively, in sorted order) and builds the replay plan.
// It fails closed on unknown datasets, unknown methods, unknown
// observation fields (strict decoding: an unexpected field is drift, not
// a fact to ignore) and observations that fail sources validation.
func LoadPlan(paths []string, opts ReplayOptions) (Plan, error) {
	normalized, err := opts.normalized()
	if err != nil {
		return Plan{}, err
	}
	files, err := collectFixtureFiles(paths)
	if err != nil {
		return Plan{}, err
	}
	if len(files) == 0 {
		return Plan{}, fmt.Errorf("replay: no fixture files under given paths")
	}
	var items []planItem
	plan := Plan{BatchSize: normalized.BatchSize, Files: len(files), EventsByType: map[string]int{}}
	for _, file := range files {
		fileItems, err := loadFixtureFile(file)
		if err != nil {
			return Plan{}, err
		}
		for _, item := range fileItems {
			if item.observed.After(plan.Now) {
				plan.Now = item.observed
			}
			items = append(items, item)
		}
	}
	if plan.Now.IsZero() {
		return Plan{}, errors.New("replay: fixtures carry no observation time")
	}
	seen := make(map[string]bool)
	add := func(event events.Event) {
		if seen[event.EventID] {
			plan.DuplicateObservations++
			return
		}
		seen[event.EventID] = true
		plan.Events = append(plan.Events, event)
		plan.EventsByType[event.EventType]++
	}
	for _, item := range items {
		switch item.kind {
		case "catalog":
			if err := item.catalog.Validate(plan.Now); err != nil {
				return Plan{}, fmt.Errorf("replay: %s: %w", item.file, err)
			}
			plan.CatalogRecords++
			plan.CollectionObservations += len(item.catalog.Collections)
			for _, collection := range item.catalog.Collections {
				event, err := normalize.CollectionAdded(collection, item.catalog.ObservedAt, plan.Now)
				if err != nil {
					return Plan{}, fmt.Errorf("replay: %s: collection_added: %w", item.file, err)
				}
				add(event)
				if collection.Original != nil {
					original, err := normalize.OriginalObserved(collection, item.catalog.ObservedAt, plan.Now)
					if err != nil {
						return Plan{}, fmt.Errorf("replay: %s: original_observed: %w", item.file, err)
					}
					add(original)
				}
			}
		case "gift":
			if err := item.gift.Validate(plan.Now); err != nil {
				return Plan{}, fmt.Errorf("replay: %s: %w", item.file, err)
			}
			plan.GiftRecords++
			origin := normalized.MintOrigin
			if item.gift.Crafted {
				origin = events.OriginCraft
			}
			event, err := normalize.ItemMinted(item.gift, origin, plan.Now)
			if err != nil {
				return Plan{}, fmt.Errorf("replay: %s: item.minted: %w", item.file, err)
			}
			if item.gift.Burned {
				// Burned gifts project as known items in state=burned
				// (ADR 0042), so their minted event is planned, counted.
				plan.BurnedGifts++
			}
			if !item.gift.Crafted {
				plan.MintOriginAssumed++
			}
			add(event)
		case "value":
			plan.UnsupportedRecords++
		case "ton":
			plan.TonBundles++
			plan.TonSkips = append(plan.TonSkips, item.tonSkip)
		}
	}
	return plan, nil
}

// Replay appends the plan's unique events through the store and then
// drains the projector. Append `now` is the fixtures' own latest
// observation time, so a re-run against the same database deduplicates
// instead of manufacturing fresh ingestion times.
func Replay(ctx context.Context, plan Plan, appender EventAppender, applier Applier) (Summary, error) {
	if appender == nil || applier == nil {
		return plan.Summary(), ErrInvalid
	}
	batchSize := plan.BatchSize
	if batchSize == 0 {
		batchSize = DefaultBatchSize
	}
	if batchSize < 0 || batchSize > MaxBatchSize {
		return plan.Summary(), ErrInvalid
	}
	summary := plan.Summary()
	for _, event := range plan.Events {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
		_, deduped, err := appender.Append(ctx, event, plan.Now)
		if err != nil {
			return summary, fmt.Errorf("replay: append event %s: %w", event.EventID, err)
		}
		if deduped {
			summary.EventsDeduped++
		} else {
			summary.EventsAppended++
		}
	}
	applied, skipped, err := ApplyUntilDrained(ctx, applier, batchSize)
	summary.ProjectorApplied = applied
	summary.ProjectorSkipped = skipped
	if err != nil {
		return summary, fmt.Errorf("replay: %w", err)
	}
	return summary, nil
}

// ReplayPaths is LoadPlan + Replay in one call.
func ReplayPaths(ctx context.Context, paths []string, opts ReplayOptions, appender EventAppender, applier Applier) (Summary, error) {
	plan, err := LoadPlan(paths, opts)
	if err != nil {
		return Summary{}, err
	}
	return Replay(ctx, plan, appender, applier)
}

func collectFixtureFiles(paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, errors.New("replay: at least one fixture path is required")
	}
	seen := make(map[string]bool)
	var files []string
	add := func(path string) error {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		if seen[absolute] {
			return nil
		}
		seen[absolute] = true
		files = append(files, path)
		return nil
	}
	for _, path := range paths {
		info, err := os.Stat(path)
		if err != nil {
			return nil, fmt.Errorf("replay: %s: %w", filepath.Base(path), err)
		}
		if !info.IsDir() {
			if err := add(path); err != nil {
				return nil, err
			}
			continue
		}
		var underDir []string
		err = filepath.WalkDir(path, func(current string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !entry.IsDir() && filepath.Ext(entry.Name()) == ".json" {
				underDir = append(underDir, current)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		sort.Strings(underDir)
		for _, file := range underDir {
			if err := add(file); err != nil {
				return nil, err
			}
		}
	}
	sort.Strings(files)
	return files, nil
}

type fileProbe struct {
	Dataset string `json:"dataset"`
	Records []struct {
		Method      string          `json:"method"`
		Observation json.RawMessage `json:"observation"`
	} `json:"records"`
}

func loadFixtureFile(path string) ([]planItem, error) {
	base := filepath.Base(path)
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("replay: %s: %w", base, err)
	}
	if info.Size() > maxFixtureBytes {
		return nil, fmt.Errorf("replay: %s: fixture exceeds size bound", base)
	}
	data, err := os.ReadFile(path) //nolint:gosec // operator-supplied local fixture path, size-bounded above
	if err != nil {
		return nil, fmt.Errorf("replay: %s: %w", base, err)
	}
	var probe fileProbe
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, fmt.Errorf("replay: %s: invalid JSON", base)
	}
	switch {
	case isTelegramDataset(probe.Dataset):
		return telegramItems(base, probe)
	case probe.Dataset == "recorded-toncenter-v1":
		item, err := tonItem(base, data)
		if err != nil {
			return nil, err
		}
		return []planItem{item}, nil
	default:
		return nil, fmt.Errorf("replay: %s: unsupported dataset %q", base, probe.Dataset)
	}
}

func isTelegramDataset(dataset string) bool {
	switch dataset {
	case "recorded-sanitized-telegram-v1", "recorded-sanitized-telegram-v2",
		"synthetic-telegram-wire-v1", "synthetic-telegram-wire-v2":
		return true
	}
	return false
}

func telegramItems(base string, probe fileProbe) ([]planItem, error) {
	if len(probe.Records) == 0 {
		return nil, fmt.Errorf("replay: %s: telegram bundle has no records", base)
	}
	items := make([]planItem, 0, len(probe.Records))
	for _, record := range probe.Records {
		switch record.Method {
		case "payments.getStarGifts":
			var catalog sources.Catalog
			if err := decodeStrict(record.Observation, &catalog); err != nil {
				return nil, fmt.Errorf("replay: %s: catalog observation: %w", base, err)
			}
			items = append(items, planItem{kind: "catalog", catalog: catalog, observed: catalog.ObservedAt, file: base})
		case "payments.getResaleStarGifts", "payments.getUniqueStarGift":
			var gift sources.Gift
			if err := decodeStrict(record.Observation, &gift); err != nil {
				return nil, fmt.Errorf("replay: %s: gift observation: %w", base, err)
			}
			items = append(items, planItem{kind: "gift", gift: gift, observed: gift.ObservedAt, file: base})
		case "payments.getUniqueStarGiftValueInfo":
			// No normalize family exists for value estimates yet. The
			// record still contributes its observation time to the
			// fixture clock; its facts produce no event.
			var peeked struct {
				sources.Meta
			}
			if err := json.Unmarshal(record.Observation, &peeked); err != nil {
				return nil, fmt.Errorf("replay: %s: value observation: invalid JSON", base)
			}
			items = append(items, planItem{kind: "value", observed: peeked.ObservedAt, file: base})
		default:
			return nil, fmt.Errorf("replay: %s: unsupported telegram method %q", base, record.Method)
		}
	}
	return items, nil
}

// toncenterBundle mirrors tests/recorded/toncenter/*.json exactly (strict
// decoding). Note the deliberate absence of wallet fields.
type toncenterBundle struct {
	SchemaVersion int    `json:"schema_version"`
	Dataset       string `json:"dataset"`
	Privacy       string `json:"privacy"`
	Calls         []struct {
		Endpoint   string    `json:"endpoint"`
		ObservedAt time.Time `json:"observed_at"`
		ElapsedMs  float64   `json:"elapsed_ms"`
	} `json:"calls"`
	Snapshot struct {
		Transfer struct {
			TxHash            string `json:"tx_hash"`
			LT                string `json:"lt"`
			NFTAddress        string `json:"nft_address"`
			CollectionAddress string `json:"collection_address"`
			EventTimeUnix     int64  `json:"event_time_unix"`
			Aborted           bool   `json:"aborted"`
		} `json:"transfer"`
		Transaction struct {
			TxHash        string `json:"tx_hash"`
			LT            string `json:"lt"`
			NFTAddress    string `json:"nft_address"`
			EventTimeUnix int64  `json:"event_time_unix"`
			Aborted       bool   `json:"aborted"`
			Emulated      *bool  `json:"emulated"`
			MCSeqno       int64  `json:"mc_seqno"`
			Incoming      struct {
				Hash               string `json:"hash"`
				DestinationMatches bool   `json:"destination_matches_account"`
				Opcode             int64  `json:"opcode"`
				Bounced            bool   `json:"bounced"`
			} `json:"incoming"`
		} `json:"transaction"`
		Head struct {
			Workchain int    `json:"workchain"`
			Seqno     int64  `json:"seqno"`
			RootHash  string `json:"root_hash"`
		} `json:"head"`
	} `json:"snapshot"`
	SnapshotSHA256 string `json:"snapshot_sha256"`
	Facts          struct {
		MsgIndex      *int    `json:"msg_index"`
		Finality      *string `json:"finality"`
		ObservationID *string `json:"observation_id"`
		Reason        string  `json:"reason"`
	} `json:"facts"`
}

func tonItem(base string, data []byte) (planItem, error) {
	var bundle toncenterBundle
	if err := decodeStrict(data, &bundle); err != nil {
		return planItem{}, fmt.Errorf("replay: %s: toncenter bundle: %w", base, err)
	}
	item := planItem{kind: "ton", file: base}
	if len(bundle.Calls) > 0 {
		item.observed = bundle.Calls[0].ObservedAt
	}
	// Recorded Toncenter bundles retain no owner/source wallets by
	// privacy design, so no item.owner_changed event can be built
	// honestly from them. Missing finality/emulation evidence is a
	// further, independent reason where present.
	var reasons []string
	if bundle.Facts.Finality == nil || bundle.Facts.MsgIndex == nil || bundle.Facts.ObservationID == nil {
		reasons = append(reasons, SkipFactsUnavailable)
	}
	if bundle.Snapshot.Transaction.Emulated == nil {
		reasons = append(reasons, SkipEmulationUnknown)
	}
	reasons = append(reasons, SkipWalletsUnavailable)
	item.tonSkip = TonSkip{File: base, Reasons: reasons}
	return item, nil
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("trailing data after JSON value")
		}
		return err
	}
	return nil
}
