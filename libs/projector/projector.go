// Package projector applies canonical events from the durable log to the
// current-state tables (plan section 8.2 M2). One transaction per batch:
// event application, quarantine/abstention recording and the checkpoint
// advance commit together, so replay after a crash re-applies safely and
// checkpoints never claim unapplied work.
//
// Poison-pill handling (HIGH-2): the durable log's ingress check
// (events.ValidatePayload) accepts any JSON object, so a sequenced event
// such as item.minted={} can exist. Each projected family's typed payload
// is therefore re-validated here (per-family Validate) before application;
// a failure quarantines that one event (projection_quarantine, event_id +
// seq + reason class only, never payload contents), the checkpoint still
// advances past it, and the rest of the batch applies. Application runs
// under a per-event SAVEPOINT so a permanent apply error (for example the
// items slug-prefix trigger rejecting a mint) rolls back only that event,
// which is then quarantined the same way, instead of aborting the batch
// and wedging the checkpoint forever. Transient database errors (deadlock,
// serialization failure, connection loss, context cancellation) still
// abort the batch so the caller retries the whole batch unchanged.
//
// Pending vs final ownership (HIGH-5, plan sections 6.3.6, 6.8, 7.7,
// 12.2): item.owner_changed carries envelope finality. A pending event
// writes only items.pending_owner_* (never owner_wallet/owner_kind/
// checked_at); a final event writes owner_* and clears pending_*. Both
// are guarded by items.last_seq, and pending advances last_seq as guard
// bookkeeping so an older-seq pending replay cannot overwrite a newer
// pending. A final superseding its pending is sequenced after it
// (append_event requires the superseded event to exist first), so its
// seq always passes that guard and final always wins over pending.
//
// Event families this version does not project are skipped but still
// advance the checkpoint (processed and deliberately not projected).
// That skip is now explicit and counted in Result (Unprojected for the
// 16 known-but-unprojected families, UnknownType for types absent from
// events.KnownType) instead of silent; see
// docs/verification/2026-12-12-phase1-projector.md for why checkpoint
// semantics for those types are intentionally unchanged.
package projector

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/lib/pq"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/ids"
)

var ErrInvalid = errors.New("invalid event for projection")

// Quarantine reason classes. These are fixed strings only: they never
// embed payload contents, slugs, wallets or driver error text, so a
// quarantine row cannot leak event payload data (plan section 8.8).
const (
	reasonInvalidPayload     = "invalid_payload"
	reasonPayloadUnmarshal   = "payload_unmarshal"
	reasonSlugPrefixMismatch = "slug_prefix_mismatch"
	reasonInvalidFinality    = "invalid_finality"
	reasonApplyError         = "apply_error"
	reasonUnknownItem        = "unknown_item"
)

func sanitizeReason(reason string) string {
	switch reason {
	case reasonInvalidPayload, reasonPayloadUnmarshal, reasonSlugPrefixMismatch,
		reasonInvalidFinality, reasonApplyError, reasonUnknownItem:
		return reason
	}
	return reasonApplyError
}

// quarantineError marks a permanent per-event failure: the event is
// quarantined and the batch continues. It unwraps to ErrInvalid for
// callers that distinguished invalid events before this handling existed.
type quarantineError struct{ reason string }

func (e *quarantineError) Error() string { return "projector: " + sanitizeReason(e.reason) }
func (e *quarantineError) Unwrap() error { return ErrInvalid }

func reasonForError(err error) string {
	var qe *quarantineError
	if errors.As(err, &qe) {
		return sanitizeReason(qe.reason)
	}
	if errors.Is(err, ErrInvalid) {
		return reasonInvalidPayload
	}
	return reasonApplyError
}

// isTransientApplyError reports failures that may succeed on retry of the
// whole batch (serialization failure, deadlock, lock timeout, connection
// classes, context cancellation). Everything else from application is
// treated as permanent for that event and quarantined under a savepoint.
func isTransientApplyError(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, sql.ErrConnDone) || errors.Is(err, driver.ErrBadConn) {
		return true
	}
	var perr *pq.Error
	if errors.As(err, &perr) {
		switch string(perr.Code) {
		case "40001", "40P01", "55P03", "57P03", "53300":
			return true
		}
		if strings.HasPrefix(string(perr.Code), "08") {
			return true
		}
	}
	return false
}

const (
	projectionName    = "catalog-items"
	projectionVersion = 1
	partitionKey      = "all"
)

// Result breaks down one ApplyDetailed batch. Invariant for a successful
// call: Applied + Skipped + Quarantined == number of events in the batch.
// Skipped is the non-quarantined, non-applied total (Unprojected +
// UnknownType + UnknownItem + no-op projected events, the last of which
// has no dedicated field). The legacy Apply signature reports
// Skipped+Quarantined as its skipped count, preserving its historical
// applied+skipped == batch invariant.
type Result struct {
	Applied     int
	Skipped     int
	Quarantined int
	Unprojected int // subset of Skipped: known families this version does not project
	UnknownType int // subset of Skipped: types not in events.KnownType
	UnknownItem int // subset of Skipped: projected event whose item/collection is not known yet
}

// LegacySkipped is the skipped count the pre-Result Apply signature returns.
func (r Result) LegacySkipped() int { return r.Skipped + r.Quarantined }

// Projector applies events to collections/attributes/items.
type Projector struct {
	db *sql.DB
	fx FxLookup // nil means DBFxLookup (see fx.go)
}

func New(db *sql.DB) (*Projector, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	return &Projector{db: db}, nil
}

// NewWithFxLookup is New with an explicit FX tick lookup for listing USD
// population (fx.go). A nil lookup keeps the default Postgres lookup.
func NewWithFxLookup(db *sql.DB, lookup FxLookup) (*Projector, error) {
	p, err := New(db)
	if err != nil {
		return nil, err
	}
	p.fx = lookup
	return p, nil
}

type pendingEvent struct {
	seq        uint64
	eventID    string
	typ        string
	finality   string
	eventTime  interface{} // time.Time from pq
	ingestedAt interface{}
	payload    []byte
}

type ownerMode int

const (
	ownerModeFinal ownerMode = iota
	ownerModePending
)

func ownerModeForFinality(finality string) (ownerMode, bool) {
	switch finality {
	case string(events.Final):
		return ownerModeFinal, true
	case string(events.Pending):
		return ownerModePending, true
	}
	return ownerModeFinal, false
}

type outcomeKind int

const (
	outcomeApplied outcomeKind = iota
	outcomeNoop
	outcomeUnknownItem
	outcomeUnprojected
	outcomeUnknownType
)

type applyResult struct{ kind outcomeKind }

func (r *Result) record(res applyResult) {
	switch res.kind {
	case outcomeApplied:
		r.Applied++
	case outcomeUnknownItem:
		r.Skipped++
		r.UnknownItem++
	case outcomeUnprojected:
		r.Skipped++
		r.Unprojected++
	case outcomeUnknownType:
		r.Skipped++
		r.UnknownType++
	default: // outcomeNoop
		r.Skipped++
	}
}

func isProjectedType(typ string) bool {
	switch typ {
	case "catalog.original_observed", "catalog.collection_added", "catalog.supply_changed", "item.minted",
		"item.owner_changed", "item.custody_changed", "listing.created", "listing.price_changed",
		"listing.removed", "name.state_changed":
		return true
	}
	return false
}

// validateProjectedPayload runs the per-family typed Validate for one
// projected type and returns a quarantine reason class, or "" when valid.
func validateProjectedPayload(typ string, payload []byte) string {
	unmarshal := func(v any) string {
		if err := json.Unmarshal(payload, v); err != nil {
			return reasonPayloadUnmarshal
		}
		return ""
	}
	var reason string
	var validErr error
	switch typ {
	case "catalog.original_observed":
		var p events.OriginalObservedPayload
		reason = unmarshal(&p)
		validErr = p.Validate()
	case "catalog.collection_added":
		var p events.CollectionAddedPayload
		reason = unmarshal(&p)
		validErr = p.Validate()
	case "catalog.supply_changed":
		var p events.SupplyChangedPayload
		reason = unmarshal(&p)
		validErr = p.Validate()
	case "item.minted":
		var p events.ItemMintedPayload
		reason = unmarshal(&p)
		validErr = p.Validate()
	case "item.owner_changed":
		var p events.OwnerChangedPayload
		reason = unmarshal(&p)
		validErr = p.Validate()
	case "item.custody_changed":
		var p events.CustodyChangedPayload
		reason = unmarshal(&p)
		validErr = p.Validate()
	case "listing.created":
		var p events.ListingCreatedPayload
		reason = unmarshal(&p)
		validErr = p.Validate()
	case "listing.price_changed":
		var p events.ListingPriceChangedPayload
		reason = unmarshal(&p)
		validErr = p.Validate()
	case "listing.removed":
		var p events.ListingRemovedPayload
		reason = unmarshal(&p)
		validErr = p.Validate()
	case "name.state_changed":
		var p events.NameStateChangedPayload
		reason = unmarshal(&p)
		validErr = p.Validate()
	default:
		return reasonInvalidPayload
	}
	if reason != "" {
		return reason
	}
	if validErr != nil {
		return reasonInvalidPayload
	}
	return ""
}

type decisionKind int

const (
	decisionApply decisionKind = iota
	decisionQuarantine
	decisionSkipUnprojected
	decisionSkipUnknownType
)

type eventDecision struct {
	kind   decisionKind
	reason string // quarantine class when kind == decisionQuarantine
	mode   ownerMode
}

// decideEvent is the pure (DB-free) pre-validation split for one sequenced
// event: projected payloads are validated before any statement runs, the
// 16 known-but-unprojected families and unknown types are explicit skips,
// and owner_changed carries its pending/final mode (invalid finality on
// an owner event is quarantined, never guessed final).
func decideEvent(typ string, payload []byte, finality string) eventDecision {
	if !isProjectedType(typ) {
		if events.KnownType(typ) {
			return eventDecision{kind: decisionSkipUnprojected}
		}
		return eventDecision{kind: decisionSkipUnknownType}
	}
	if reason := validateProjectedPayload(typ, payload); reason != "" {
		return eventDecision{kind: decisionQuarantine, reason: reason}
	}
	dec := eventDecision{kind: decisionApply}
	if typ == "item.owner_changed" {
		mode, ok := ownerModeForFinality(finality)
		if !ok {
			return eventDecision{kind: decisionQuarantine, reason: reasonInvalidFinality}
		}
		dec.mode = mode
	}
	return dec
}

func quarantineEvent(ctx context.Context, tx *sql.Tx, r pendingEvent, reason string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO projection_quarantine (event_id, seq, reason) VALUES ($1,$2,$3)
		ON CONFLICT (event_id) DO NOTHING`, r.eventID, r.seq, sanitizeReason(reason))
	return err
}

// Apply processes up to limit events after the checkpoint in one
// transaction and returns how many changed state vs were skipped
// (quarantined events count as skipped here; see Result).
func (p *Projector) Apply(ctx context.Context, limit int) (applied, skipped int, err error) {
	res, err := p.ApplyDetailed(ctx, limit)
	if err != nil {
		return 0, 0, err
	}
	return res.Applied, res.LegacySkipped(), nil
}

// ApplyDetailed is Apply with the full breakdown. On error the batch
// transaction rolls back and the returned Result is zero.
func (p *Projector) ApplyDetailed(ctx context.Context, limit int) (Result, error) {
	var result Result
	if p == nil || p.db == nil || limit <= 0 {
		return result, ErrInvalid
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO projection_checkpoints (projection, version, partition_key, last_seq)
		VALUES ($1,$2,$3,0) ON CONFLICT (projection,version,partition_key) DO NOTHING`,
		projectionName, projectionVersion, partitionKey); err != nil {
		return Result{}, err
	}
	var lastSeq uint64
	if err := tx.QueryRowContext(ctx, `
		SELECT last_seq FROM projection_checkpoints
		WHERE projection=$1 AND version=$2 AND partition_key=$3 FOR UPDATE`,
		projectionName, projectionVersion, partitionKey).Scan(&lastSeq); err != nil {
		return Result{}, err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT seq, event_id, event_type, finality, event_time, ingested_at, payload
		FROM events WHERE seq > $1 ORDER BY seq LIMIT $2`, lastSeq, limit)
	if err != nil {
		return Result{}, err
	}
	var batch []pendingEvent
	for rows.Next() {
		var r pendingEvent
		if err := rows.Scan(&r.seq, &r.eventID, &r.typ, &r.finality, &r.eventTime, &r.ingestedAt, &r.payload); err != nil {
			rows.Close()
			return Result{}, err
		}
		batch = append(batch, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Result{}, err
	}
	rows.Close()

	for _, r := range batch {
		dec := decideEvent(r.typ, r.payload, r.finality)
		switch dec.kind {
		case decisionSkipUnprojected:
			result.record(applyResult{kind: outcomeUnprojected})
		case decisionSkipUnknownType:
			result.record(applyResult{kind: outcomeUnknownType})
		case decisionQuarantine:
			if err := quarantineEvent(ctx, tx, r, dec.reason); err != nil {
				return Result{}, err
			}
			result.Quarantined++
		default: // decisionApply
			if _, err := tx.ExecContext(ctx, `SAVEPOINT projector_event`); err != nil {
				return Result{}, err
			}
			res, err := p.applyOne(ctx, tx, r, dec.mode)
			if err != nil {
				if _, rbErr := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT projector_event`); rbErr == nil {
					_, _ = tx.ExecContext(ctx, `RELEASE SAVEPOINT projector_event`)
				}
				if isTransientApplyError(err) {
					return Result{}, err
				}
				if qerr := quarantineEvent(ctx, tx, r, reasonForError(err)); qerr != nil {
					return Result{}, qerr
				}
				result.Quarantined++
				lastSeq = r.seq
				continue
			}
			if _, err := tx.ExecContext(ctx, `RELEASE SAVEPOINT projector_event`); err != nil {
				return Result{}, err
			}
			result.record(res)
		}
		lastSeq = r.seq
	}
	if len(batch) > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE projection_checkpoints SET last_seq=$4, updated_at=now()
			WHERE projection=$1 AND version=$2 AND partition_key=$3`,
			projectionName, projectionVersion, partitionKey, lastSeq); err != nil {
			return Result{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Result{}, err
	}
	return result, nil
}

func (p *Projector) applyOne(ctx context.Context, tx *sql.Tx, r pendingEvent, mode ownerMode) (applyResult, error) {
	switch r.typ {
	case "catalog.original_observed":
		var payload events.OriginalObservedPayload
		if err := json.Unmarshal(r.payload, &payload); err != nil || payload.Validate() != nil {
			return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
		}
		original := payload.Original
		_, err := tx.ExecContext(ctx, `
            INSERT INTO collections (gift_id, id, title, original_document_id, original_mime_type, original_stars, original_observed_at)
            VALUES ($1, $2, $3, $4, $5, $6, $7)
            ON CONFLICT (gift_id) DO UPDATE SET
                title=COALESCE(collections.title, EXCLUDED.title),
                original_document_id=EXCLUDED.original_document_id,
                original_mime_type=EXCLUDED.original_mime_type,
                original_stars=EXCLUDED.original_stars,
                original_observed_at=EXCLUDED.original_observed_at
            WHERE collections.original_observed_at IS NULL
                OR collections.original_observed_at < EXCLUDED.original_observed_at`,
			payload.GiftID, "gift-"+payload.GiftID, nullableString(payload.Title), original.DocumentID, original.MIMEType, original.Stars, r.eventTime)
		if err != nil {
			return applyResult{}, err
		}
		return applyResult{kind: outcomeApplied}, nil
	case "catalog.collection_added":
		var payload events.CollectionAddedPayload
		if err := json.Unmarshal(r.payload, &payload); err != nil {
			return applyResult{}, &quarantineError{reason: reasonPayloadUnmarshal}
		}
		if payload.Validate() != nil {
			return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
		}
		giftID, err := strconv.ParseInt(payload.GiftID, 10, 64)
		if err != nil {
			return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO collections (gift_id, id, title) VALUES ($1, $2, $3)
			ON CONFLICT (gift_id) DO UPDATE SET title=COALESCE(collections.title, EXCLUDED.title)`, giftID, "gift-"+payload.GiftID, nullableString(payload.Title))
		if err != nil {
			return applyResult{}, err
		}
		return applyResult{kind: outcomeApplied}, nil
	case "catalog.supply_changed":
		var payload events.SupplyChangedPayload
		if err := json.Unmarshal(r.payload, &payload); err != nil {
			return applyResult{}, &quarantineError{reason: reasonPayloadUnmarshal}
		}
		if payload.Validate() != nil {
			return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
		}
		giftID, err := strconv.ParseInt(payload.GiftID, 10, 64)
		if err != nil {
			return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO collections (gift_id, id, issued, total) VALUES ($1, $2, $3, $4)
			ON CONFLICT (gift_id) DO UPDATE SET issued=EXCLUDED.issued, total=EXCLUDED.total`,
			giftID, "gift-"+payload.GiftID, nullableUint32(payload.NewIssued), nullableUint32(payload.NewTotal))
		if err != nil {
			return applyResult{}, err
		}
		return applyResult{kind: outcomeApplied}, nil
	case "item.minted":
		return p.applyMinted(ctx, tx, r)
	case "item.owner_changed":
		return p.applyOwnerChanged(ctx, tx, r, mode)
	case "item.custody_changed":
		return p.applyCustodyChanged(ctx, tx, r)
	case "listing.created":
		return p.applyListingCreated(ctx, tx, r)
	case "listing.price_changed":
		return p.applyListingPriceChanged(ctx, tx, r)
	case "listing.removed":
		return p.applyListingRemoved(ctx, tx, r)
	case "name.state_changed":
		return p.applyNameState(ctx, tx, r)
	default:
		// Unreachable via ApplyDetailed (decideEvent filters first); kept
		// explicit so a future internal caller cannot silently skip.
		if events.KnownType(r.typ) {
			return applyResult{kind: outcomeUnprojected}, nil
		}
		return applyResult{kind: outcomeUnknownType}, nil
	}
}

// itemStateForMinted maps a minted payload to the items.state enum
// (1 in_telegram, 2 hosted, 3 on_chain, 4 market_escrow, 5 burned; plan
// 7.5). Custody is presence-derived by the adapter; no identity values are
// involved. Legacy payloads (Custody == "") fall back to the burned flag
// and NFT presence — never to a guessed hosted split. Market escrow is
// never derived from a Telegram observation.
func itemStateForMinted(payload events.ItemMintedPayload) int {
	if payload.Burned || payload.Custody == events.CustodyBurned {
		return 5
	}
	switch payload.Custody {
	case events.CustodyHosted:
		return 2
	case events.CustodyOnChain:
		return 3
	case events.CustodyInTelegram:
		return 1
	}
	if payload.NFTAddress != nil {
		return 3
	}
	return 1
}

func (p *Projector) applyMinted(ctx context.Context, tx *sql.Tx, r pendingEvent) (applyResult, error) {
	var payload events.ItemMintedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil {
		return applyResult{}, &quarantineError{reason: reasonPayloadUnmarshal}
	}
	if payload.Validate() != nil {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	giftID, err := strconv.ParseInt(payload.GiftID, 10, 64)
	if err != nil {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	slug, err := ids.ParseGiftSlug(payload.Slug)
	if err != nil {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO collections (gift_id, id, slug_prefix) VALUES ($1, $2, $3)
		ON CONFLICT (gift_id) DO UPDATE SET slug_prefix=COALESCE(collections.slug_prefix, EXCLUDED.slug_prefix)`,
		giftID, "gift-"+payload.GiftID, slug.Prefix); err != nil {
		return applyResult{}, err
	}
	modelID, err := p.upsertAttribute(ctx, tx, giftID, 1, payload.Attributes.Model)
	if err != nil {
		return applyResult{}, err
	}
	patternID, err := p.upsertAttribute(ctx, tx, giftID, 2, payload.Attributes.Pattern)
	if err != nil {
		return applyResult{}, err
	}
	backdropID, err := p.upsertAttribute(ctx, tx, giftID, 3, payload.Attributes.Backdrop)
	if err != nil {
		return applyResult{}, err
	}
	crafted := payload.Origin == events.OriginCraft
	// A gift already stored stays one row. The only thing a later mint adds is
	// the chain address of a gift stored without one, when the traits agree.
	_, err = tx.ExecContext(ctx, `
		INSERT INTO items (gift_id, num, slug, model_id, pattern_id, backdrop_id,
			state, owner_kind, nft_address, crafted, last_seq, checked_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,3,$8,$9,$10,$11,$11)
		ON CONFLICT (gift_id, num) DO UPDATE SET
			nft_address=EXCLUDED.nft_address, last_seq=EXCLUDED.last_seq, updated_at=EXCLUDED.updated_at
		WHERE items.nft_address IS NULL AND EXCLUDED.nft_address IS NOT NULL
			AND items.slug=EXCLUDED.slug AND items.last_seq < EXCLUDED.last_seq
			AND (items.model_id, items.pattern_id, items.backdrop_id)
				= (EXCLUDED.model_id, EXCLUDED.pattern_id, EXCLUDED.backdrop_id)`,
		giftID, payload.Num, payload.Slug, modelID, patternID, backdropID,
		itemStateForMinted(payload),
		nullableString(payload.NFTAddress), crafted, r.seq, r.eventTime)
	if err != nil {
		return applyResult{}, err
	}
	return applyResult{kind: outcomeApplied}, nil
}

func (p *Projector) upsertAttribute(ctx context.Context, tx *sql.Tx, giftID int64, kind int, a events.MintedAttribute) (int64, error) {
	var docID any
	if a.DocumentID != "" {
		parsed, err := strconv.ParseInt(a.DocumentID, 10, 64)
		if err != nil {
			return 0, &quarantineError{reason: reasonInvalidPayload}
		}
		docID = parsed
	}
	var colors any
	if a.Colors != nil {
		data, err := json.Marshal(a.Colors)
		if err != nil {
			return 0, &quarantineError{reason: reasonInvalidPayload}
		}
		colors = data
	}
	var backdropID any
	if a.BackdropID != nil {
		backdropID = *a.BackdropID
	}
	var rarityPermille any
	if a.RarityPermille != nil {
		rarityPermille = *a.RarityPermille
	}
	var rarityTier any
	if a.RarityTier != "" {
		rarityTier = tierNumber(a.RarityTier)
	}
	var id int64
	err := tx.QueryRowContext(ctx, `
		INSERT INTO attributes (gift_id, kind, name, backdrop_id, rarity_permille, rarity_tier, doc_id, colors)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (gift_id, kind, name) DO NOTHING RETURNING attr_id`,
		giftID, kind, a.Name, backdropID, rarityPermille, rarityTier, docID, colors).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `
		SELECT attr_id FROM attributes WHERE gift_id=$1 AND kind=$2 AND name=$3`,
		giftID, kind, a.Name).Scan(&id)
	return id, err
}

var marketIDs = map[string]int{
	"telegram": 1, "fragment": 2, "getgems": 3, "mrkt": 4, "portals": 5, "tonnel": 6,
}

func currencyID(currency string) (int, bool) {
	switch currency {
	case "STARS":
		return 1, true
	case "GRAM":
		return 2, true
	}
	return 0, false
}

// slugPrefixMismatch reports whether the payload slug's observed,
// case-sensitive prefix differs from the stored item slug's prefix. An
// absent payload slug carries no prefix evidence and cannot mismatch;
// an unparseable slug on either side is treated as a mismatch (the
// caller quarantines rather than attaching on guessing).
func slugPrefixMismatch(itemSlug, payloadSlug string) bool {
	if payloadSlug == "" {
		return false
	}
	payload, err := ids.ParseGiftSlug(payloadSlug)
	if err != nil {
		return true
	}
	item, err := ids.ParseGiftSlug(itemSlug)
	if err != nil {
		return true
	}
	return payload.Prefix != item.Prefix
}

// listingItemID resolves (gift_id,num) and verifies the slug prefix. The
// previous code matched (gift_id,num) only, so a wrong-case prefix
// attached silently; the DB trigger backstops mints only, never listings.
func (p *Projector) listingItemID(ctx context.Context, tx *sql.Tx, giftID, slug string, num uint32) (itemID int64, found, mismatch bool, err error) {
	parsedGiftID, err := strconv.ParseInt(giftID, 10, 64)
	if err != nil {
		return 0, false, false, &quarantineError{reason: reasonInvalidPayload}
	}
	var itemSlug string
	err = tx.QueryRowContext(ctx, `SELECT item_id, slug FROM items WHERE gift_id=$1 AND num=$2`, parsedGiftID, num).Scan(&itemID, &itemSlug)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, false, nil
	}
	if err != nil {
		return 0, false, false, err
	}
	if slugPrefixMismatch(itemSlug, slug) {
		return 0, true, true, nil
	}
	return itemID, true, false, nil
}

func missedAny(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

// secondaryPrice resolves the optional second-currency price of a dual-
// currency listing to its currency id and USD micro value (nil pair when
// the listing is single-currency).
func (p *Projector) secondaryPrice(ctx context.Context, tx *sql.Tx, currency2, price2 *string, eventTime any) (any, any, error) {
	if currency2 == nil || price2 == nil {
		return nil, nil, nil
	}
	id, ok := currencyID(*currency2)
	if !ok {
		return nil, nil, &quarantineError{reason: reasonInvalidPayload}
	}
	usd, err := p.listingPriceUSD(ctx, tx, *currency2, *price2, eventTime)
	if err != nil {
		return nil, nil, err
	}
	return id, usd, nil
}

func (p *Projector) applyListingCreated(ctx context.Context, tx *sql.Tx, r pendingEvent) (applyResult, error) {
	var payload events.ListingCreatedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil {
		return applyResult{}, &quarantineError{reason: reasonPayloadUnmarshal}
	}
	if payload.Validate() != nil {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	itemID, found, mismatch, err := p.listingItemID(ctx, tx, payload.GiftID, payload.Slug, payload.Num)
	if err != nil {
		return applyResult{}, err
	}
	if mismatch {
		return applyResult{}, &quarantineError{reason: reasonSlugPrefixMismatch}
	}
	if !found {
		// Listing for an item the projector has not seen: never drop it
		// silently (Dec-12 seed defect). Quarantine records the event
		// for repair/rebuild; bundle loaders guarantee minted-first
		// order, so this fires only on upstream ordering bugs.
		return applyResult{}, &quarantineError{reason: reasonUnknownItem}
	}
	market, ok := marketIDs[payload.Market]
	if !ok {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	currency, ok := currencyID(payload.Currency)
	if !ok {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	priceUSD, err := p.listingPriceUSD(ctx, tx, payload.Currency, payload.PriceNative, r.eventTime)
	if err != nil {
		return applyResult{}, err
	}
	currency2ID, priceUSD2, err := p.secondaryPrice(ctx, tx, payload.Currency2, payload.PriceNative2, r.eventTime)
	if err != nil {
		return applyResult{}, err
	}
	// A repeated listing.created for an already-active (item, market) is a
	// fresh observation, not a duplicate: update price/currency in place
	// when the new event is newer (audit 2026-12-12 defect: DO NOTHING here
	// froze first-seen prices forever). listed_at keeps the earliest
	// observation; price_changed_at/confirmed_at track the newest.
	res, err := tx.ExecContext(ctx, `
		INSERT INTO listings (item_id, market, currency, price_native, price_usd_micro, status,
			listed_at, price_changed_at, confirmed_at, source_event_id, last_seq,
			currency_2, price_native_2, price_usd_micro_2, missed_count)
		VALUES ($1,$2,$3,$4,$5,1,$6,$7,$8,$9,$10,$11,$12,$13,COALESCE($14,0))
		ON CONFLICT (item_id, market) WHERE status=1 DO UPDATE SET
			currency = EXCLUDED.currency,
			price_native = EXCLUDED.price_native,
			price_usd_micro = EXCLUDED.price_usd_micro,
			currency_2 = EXCLUDED.currency_2,
			price_native_2 = EXCLUDED.price_native_2,
			price_usd_micro_2 = EXCLUDED.price_usd_micro_2,
			missed_count = EXCLUDED.missed_count,
			is_stale = false,
			listed_at = LEAST(listings.listed_at, EXCLUDED.listed_at),
			price_changed_at = EXCLUDED.price_changed_at,
			confirmed_at = EXCLUDED.confirmed_at,
			source_event_id = EXCLUDED.source_event_id,
			last_seq = EXCLUDED.last_seq
		WHERE listings.last_seq < EXCLUDED.last_seq AND EXCLUDED.price_changed_at >= listings.price_changed_at`,
		itemID, market, currency, payload.PriceNative, priceUSD, payload.ListedAt, payload.PriceChangedAt, r.ingestedAt, r.eventID, r.seq,
		currency2ID, nullableString(payload.PriceNative2), priceUSD2, missedAny(payload.MissedCount))
	if err != nil {
		return applyResult{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return applyResult{}, err
	}
	if affected > 0 {
		return applyResult{kind: outcomeApplied}, nil
	}
	return applyResult{kind: outcomeNoop}, nil
}

func (p *Projector) applyListingPriceChanged(ctx context.Context, tx *sql.Tx, r pendingEvent) (applyResult, error) {
	var payload events.ListingPriceChangedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil {
		return applyResult{}, &quarantineError{reason: reasonPayloadUnmarshal}
	}
	if payload.Validate() != nil {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	itemID, found, mismatch, err := p.listingItemID(ctx, tx, payload.GiftID, payload.Slug, payload.Num)
	if err != nil {
		return applyResult{}, err
	}
	if mismatch {
		return applyResult{}, &quarantineError{reason: reasonSlugPrefixMismatch}
	}
	if !found {
		// Listing for an item the projector has not seen: never drop it
		// silently (Dec-12 seed defect). Quarantine records the event
		// for repair/rebuild; bundle loaders guarantee minted-first
		// order, so this fires only on upstream ordering bugs.
		return applyResult{}, &quarantineError{reason: reasonUnknownItem}
	}
	market, ok := marketIDs[payload.Market]
	if !ok {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	currency, ok := currencyID(payload.Currency)
	if !ok {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	priceUSD, err := p.listingPriceUSD(ctx, tx, payload.Currency, payload.NewPriceNative, r.eventTime)
	if err != nil {
		return applyResult{}, err
	}
	currency2ID, priceUSD2, err := p.secondaryPrice(ctx, tx, payload.Currency2, payload.PriceNative2, r.eventTime)
	if err != nil {
		return applyResult{}, err
	}
	// Stale mark (floor pass): only the stale flag (and seq bookkeeping)
	// may change — prices and all timestamps stay exactly as they were.
	if payload.StaleMark {
		res, err := tx.ExecContext(ctx, `
			UPDATE listings SET is_stale=true, last_seq=$3
			WHERE item_id=$1 AND market=$2 AND status=1 AND last_seq < $3`,
			itemID, market, r.seq)
		if err != nil {
			return applyResult{}, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return applyResult{}, err
		}
		if affected > 0 {
			return applyResult{kind: outcomeApplied}, nil
		}
		return applyResult{kind: outcomeNoop}, nil
	}
	// Miss refresh (missed_count >= 1): the listing was NOT seen this
	// sweep — only the miss counter (and seq bookkeeping) may change.
	// Prices, price_changed_at and confirmed_at stay exactly as they
	// were (owner direction 2026-12-13).
	if payload.MissedCount != nil && *payload.MissedCount > 0 {
		res, err := tx.ExecContext(ctx, `
			UPDATE listings SET missed_count=$3, last_seq=$4
			WHERE item_id=$1 AND market=$2 AND status=1 AND last_seq < $4`,
			itemID, market, *payload.MissedCount, r.seq)
		if err != nil {
			return applyResult{}, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return applyResult{}, err
		}
		if affected > 0 {
			return applyResult{kind: outcomeApplied}, nil
		}
		return applyResult{kind: outcomeNoop}, nil
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE listings SET price_native=$3, currency=$4, price_usd_micro=$5, price_changed_at=$6,
			confirmed_at=$7, last_seq=$8, currency_2=$9, price_native_2=$10, price_usd_micro_2=$11,
			missed_count = COALESCE($12, missed_count), is_stale=false
		WHERE item_id=$1 AND market=$2 AND status=1 AND last_seq < $8 AND $6 >= price_changed_at`,
		itemID, market, payload.NewPriceNative, currency, priceUSD, payload.PriceChangedAt, r.ingestedAt, r.seq,
		currency2ID, nullableString(payload.PriceNative2), priceUSD2, missedAny(payload.MissedCount))
	if err != nil {
		return applyResult{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return applyResult{}, err
	}
	if affected > 0 {
		return applyResult{kind: outcomeApplied}, nil
	}
	return applyResult{kind: outcomeNoop}, nil
}

func (p *Projector) applyListingRemoved(ctx context.Context, tx *sql.Tx, r pendingEvent) (applyResult, error) {
	var payload events.ListingRemovedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil {
		return applyResult{}, &quarantineError{reason: reasonPayloadUnmarshal}
	}
	if payload.Validate() != nil {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	itemID, found, mismatch, err := p.listingItemID(ctx, tx, payload.GiftID, payload.Slug, payload.Num)
	if err != nil {
		return applyResult{}, err
	}
	if mismatch {
		return applyResult{}, &quarantineError{reason: reasonSlugPrefixMismatch}
	}
	if !found {
		// Listing for an item the projector has not seen: never drop it
		// silently (Dec-12 seed defect). Quarantine records the event
		// for repair/rebuild; bundle loaders guarantee minted-first
		// order, so this fires only on upstream ordering bugs.
		return applyResult{}, &quarantineError{reason: reasonUnknownItem}
	}
	market, ok := marketIDs[payload.Market]
	if !ok {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	status := 3 // cancelled (also delisted)
	switch payload.Reason {
	case events.ListingRemovedSold:
		status = 2
	case events.ListingRemovedExpired:
		status = 4
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE listings SET status=$3, last_seq=$4
		WHERE item_id=$1 AND market=$2 AND status=1 AND last_seq < $4`,
		itemID, market, status, r.seq)
	if err != nil {
		return applyResult{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return applyResult{}, err
	}
	if affected > 0 {
		return applyResult{kind: outcomeApplied}, nil
	}
	return applyResult{kind: outcomeNoop}, nil
}

func nameStateID(state string) int {
	switch state {
	case "available":
		return 1
	case "auction":
		return 2
	case "for_sale":
		return 3
	case "assigned":
		return 5
	default: // owned
		return 4
	}
}

func (p *Projector) applyNameState(ctx context.Context, tx *sql.Tx, r pendingEvent) (applyResult, error) {
	var payload events.NameStateChangedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil {
		return applyResult{}, &quarantineError{reason: reasonPayloadUnmarshal}
	}
	if payload.Validate() != nil {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	kind := 1
	if payload.Kind == events.NameNumber {
		kind = 2
	}
	var currencyValue any
	if payload.Currency != nil {
		id, ok := currencyID(*payload.Currency)
		if !ok {
			return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
		}
		currencyValue = id
	}
	var price any
	if payload.PriceNative != nil {
		price = *payload.PriceNative
	}
	var endsAt any
	if payload.AuctionEndsAt != nil {
		endsAt = *payload.AuctionEndsAt
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO names (kind, value, nft_address, state, owner_wallet, price_native, currency, auction_ends_at, last_seq, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (kind, value) DO UPDATE SET
			nft_address=COALESCE(EXCLUDED.nft_address, names.nft_address),
			state=EXCLUDED.state, owner_wallet=EXCLUDED.owner_wallet,
			price_native=EXCLUDED.price_native, currency=EXCLUDED.currency,
			auction_ends_at=EXCLUDED.auction_ends_at, last_seq=EXCLUDED.last_seq,
			updated_at=EXCLUDED.updated_at
		WHERE EXCLUDED.last_seq > names.last_seq`,
		kind, payload.Value, nullableString(payload.NFTAddress), nameStateID(payload.ToState),
		nullableString(payload.OwnerWallet), price, currencyValue, endsAt, r.seq, r.eventTime)
	if err != nil {
		return applyResult{}, err
	}
	return applyResult{kind: outcomeApplied}, nil
}

func tierNumber(tier string) int {
	switch tier {
	case "uncommon":
		return 1
	case "rare":
		return 2
	case "epic":
		return 3
	case "legendary":
		return 4
	}
	return 1
}

func (p *Projector) applyOwnerChanged(ctx context.Context, tx *sql.Tx, r pendingEvent, mode ownerMode) (applyResult, error) {
	var payload events.OwnerChangedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil {
		return applyResult{}, &quarantineError{reason: reasonPayloadUnmarshal}
	}
	if payload.Validate() != nil {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	if payload.Basis == events.BasisHistory {
		// A past transfer recorded later: it must not replace a newer holder,
		// here or on a rebuild (ADR 0046).
		if mode == ownerModePending {
			return applyResult{}, &quarantineError{reason: reasonInvalidFinality}
		}
		return applyResult{kind: outcomeNoop}, nil
	}
	if payload.ToWallet == nil {
		// Unchanged from the previous projector: a payload with no
		// destination wallet is validly typed but records no owner for
		// either finality, so it is an explicit no-op skip.
		return applyResult{kind: outcomeNoop}, nil
	}
	var giftID int64
	var num uint32
	if payload.Slug != nil {
		slug, err := ids.ParseGiftSlug(*payload.Slug)
		if err != nil {
			return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
		}
		err = tx.QueryRowContext(ctx, `SELECT gift_id FROM collections WHERE slug_prefix=$1`, slug.Prefix).Scan(&giftID)
		if errors.Is(err, sql.ErrNoRows) {
			return applyResult{kind: outcomeUnknownItem}, nil
		}
		if err != nil {
			return applyResult{}, err
		}
		num = slug.Num
	} else {
		// Transfer-only observations resolve through the item's NFT address
		// (recorded at mint). No index-based mapping is guessed: unknown
		// addresses are an explicit counted skip, never fabricated state.
		err := tx.QueryRowContext(ctx, `SELECT gift_id, num FROM items WHERE nft_address=$1`, payload.NFTAddress).Scan(&giftID, &num)
		if errors.Is(err, sql.ErrNoRows) {
			return applyResult{kind: outcomeUnknownItem}, nil
		}
		if err != nil {
			return applyResult{}, err
		}
	}
	var res sql.Result
	var err error
	state := payload.Basis == events.BasisState
	if state && mode == ownerModePending {
		// Current state has no pending form.
		return applyResult{}, &quarantineError{reason: reasonInvalidFinality}
	}
	switch {
	case state:
		// Reading the holder is not a check of the whole item, so checked_at
		// stays. A wallet holds it, so a gift recorded as held by Telegram is
		// on chain again. Burned and escrowed gifts keep their state.
		if payload.ToIsWallet != nil {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO wallet_labels (wallet, label, is_wallet, updated_at) VALUES ($1,$2,$3,$4)
				ON CONFLICT (wallet) DO UPDATE SET label=EXCLUDED.label, is_wallet=EXCLUDED.is_wallet, updated_at=EXCLUDED.updated_at`,
				*payload.ToWallet, nullableString(payload.ToLabel), *payload.ToIsWallet, r.eventTime); err != nil {
				return applyResult{}, err
			}
		}
		res, err = tx.ExecContext(ctx, `
			UPDATE items SET owner_kind=2, owner_wallet=$3, owner_subject_ref=NULL,
				pending_owner_kind=NULL, pending_owner_wallet=NULL, pending_owner_checked_at=NULL,
				state=CASE WHEN state=1 THEN 3 ELSE state END, last_seq=$4, updated_at=$5
			WHERE gift_id=$1 AND num=$2 AND last_seq < $4 AND state IN (1,2,3) AND nft_address=$6`,
			giftID, num, *payload.ToWallet, r.seq, r.eventTime, payload.NFTAddress)
	case mode == ownerModePending:
		// Pending writes ONLY pending_owner_* (plus last_seq guard
		// bookkeeping below): current owner_wallet/owner_kind/checked_at
		// are untouched, so pending chain state is never presented as
		// current ownership (plan 6.3.6/6.8). The shared last_seq guard
		// makes a replayed older-seq pending a no-op against a newer one.
		res, err = tx.ExecContext(ctx, `
			UPDATE items SET pending_owner_kind=2, pending_owner_wallet=$3,
				pending_owner_checked_at=$5, last_seq=$4
			WHERE gift_id=$1 AND num=$2 AND last_seq < $4`,
			giftID, num, *payload.ToWallet, r.seq, r.eventTime)
	default: // final: current owner wins, pending projection clears
		res, err = tx.ExecContext(ctx, `
			UPDATE items SET owner_kind=2, owner_wallet=$3, owner_subject_ref=NULL,
				pending_owner_kind=NULL, pending_owner_wallet=NULL, pending_owner_checked_at=NULL,
				last_seq=$4, checked_at=$5, updated_at=$5
			WHERE gift_id=$1 AND num=$2 AND last_seq < $4`,
			giftID, num, *payload.ToWallet, r.seq, r.eventTime)
	}
	if err != nil {
		return applyResult{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return applyResult{}, err
	}
	if affected > 0 {
		return applyResult{kind: outcomeApplied}, nil
	}
	return applyResult{kind: outcomeNoop}, nil
}

// applyCustodyChanged records that a gift's NFT is held for a Telegram
// profile: no wallet owns it and no identity is stored.
func (p *Projector) applyCustodyChanged(ctx context.Context, tx *sql.Tx, r pendingEvent) (applyResult, error) {
	var payload events.CustodyChangedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil {
		return applyResult{}, &quarantineError{reason: reasonPayloadUnmarshal}
	}
	if payload.Validate() != nil {
		return applyResult{}, &quarantineError{reason: reasonInvalidPayload}
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE items SET state=1, owner_kind=3, owner_wallet=NULL, owner_subject_ref=NULL,
			pending_owner_kind=NULL, pending_owner_wallet=NULL, pending_owner_checked_at=NULL,
			last_seq=$3, updated_at=$4
		WHERE slug=$1 AND nft_address=$2 AND last_seq < $3 AND state IN (1,3)`,
		payload.Slug, payload.NFTAddress, r.seq, r.eventTime)
	if err != nil {
		return applyResult{}, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return applyResult{}, err
	}
	if affected > 0 {
		return applyResult{kind: outcomeApplied}, nil
	}
	return applyResult{kind: outcomeNoop}, nil
}

func nullableString(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableUint32(v *uint32) any {
	if v == nil {
		return nil
	}
	return *v
}
