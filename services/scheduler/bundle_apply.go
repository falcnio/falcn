package scheduler

// Applying a bundle against the database, one collection at a time.
//
// The whole-database Snapshot refuses more than MaxPreviousListings active
// listings, and a bundle only ever compares the collections it carries
// (BundleEvents leaves every other collection alone). So each collection's
// previous listings are read when its turn comes: memory stays flat however
// large the database grows, and removals keep working.

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/lib/pq"

	"github.com/falcnio/falcn/libs/sources"
)

// BundleState is the projected state one bundle is compared with.
type BundleState interface {
	// Supply returns the stored supply of the given collections.
	Supply(ctx context.Context, giftIDs []string) (map[string]sources.Collection, error)
	// TelegramListings returns one collection's active Telegram listings.
	TelegramListings(ctx context.Context, giftID string) ([]sources.Listing, error)
}

var _ BundleState = (*PostgresSnapshotSource)(nil)

func giftNumber(giftID string) (int64, error) {
	n, err := strconv.ParseInt(giftID, 10, 64)
	if err != nil || n <= 0 {
		return 0, ErrInvalid
	}
	return n, nil
}

// Supply reads issued/total for the given collections. Like Snapshot it
// refuses before the projector has run.
func (s *PostgresSnapshotSource) Supply(ctx context.Context, giftIDs []string) (map[string]sources.Collection, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.QueryTimeout)
	defer cancel()
	var seq int64
	err := s.db.QueryRowContext(ctx, `SELECT last_seq FROM projection_checkpoints
		WHERE projection='catalog-items' AND version=1 AND partition_key='all'`).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSnapshotNotReady
	}
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(giftIDs))
	for _, giftID := range giftIDs {
		n, err := giftNumber(giftID)
		if err != nil {
			return nil, err
		}
		ids = append(ids, n)
	}
	rows, err := s.db.QueryContext(ctx, `SELECT gift_id, issued, total FROM collections WHERE gift_id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]sources.Collection{}
	for rows.Next() {
		var id int64
		var issuedRaw, totalRaw sql.NullInt64
		if err := rows.Scan(&id, &issuedRaw, &totalRaw); err != nil {
			return nil, err
		}
		issued, err := nullableUint32(issuedRaw)
		if err != nil {
			return nil, err
		}
		total, err := nullableUint32(totalRaw)
		if err != nil {
			return nil, err
		}
		giftID := strconv.FormatInt(id, 10)
		out[giftID] = sources.Collection{GiftID: giftID, Issued: issued, Total: total}
	}
	return out, rows.Err()
}

// TelegramListings reads one collection's active Telegram listings, under the
// same per-load bound and row checks as Snapshot.
func (s *PostgresSnapshotSource) TelegramListings(ctx context.Context, giftID string) ([]sources.Listing, error) {
	if s == nil || s.db == nil {
		return nil, ErrInvalid
	}
	n, err := giftNumber(giftID)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.QueryTimeout)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `
		SELECT i.gift_id, i.slug, i.num, l.market, l.currency, l.price_native::text,
			l.listed_at, l.price_changed_at, l.confirmed_at, l.currency_2, l.price_native_2::text, l.missed_count, l.is_stale
		FROM items i
		JOIN listings l ON l.item_id = i.item_id AND l.status = 1 AND l.market = 1
		WHERE i.gift_id = $1
		ORDER BY i.num`, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []sources.Listing
	for rows.Next() {
		var row previousListingRow
		if err := rows.Scan(&row.GiftID, &row.Slug, &row.Num, &row.MarketID,
			&row.CurrencyID, &row.PriceNative, &row.ListedAt, &row.ChangedAt, &row.ConfirmedAt,
			&row.Currency2ID, &row.PriceNative2, &row.MissedCount, &row.IsStale); err != nil {
			return nil, err
		}
		listing, _, _, err := previousListingFromRow(row)
		if err != nil {
			return nil, err
		}
		if len(out) >= s.cfg.MaxPreviousListings {
			return nil, ErrSnapshotTooLarge
		}
		out = append(out, listing)
	}
	return out, rows.Err()
}

// ApplyBackfillBundle is EmitBackfillBundle against the database, collection
// by collection. Every part is validated before any is written, so a bad
// bundle writes nothing. A later failure can leave earlier collections
// written; event ids are deterministic, so applying the bundle again
// completes it. Only one collection's events are ever held at once.
func ApplyBackfillBundle(ctx context.Context, sink EventSink, bundle BackfillBundle, state BundleState, now time.Time) (BackfillReport, SinkBatchResult, error) {
	var total SinkBatchResult
	report := BackfillReport{Complete: bundle.Complete, EventsByType: map[string]int{},
		ListingsObserved: len(bundle.Listings), InvalidProbed: len(bundle.InvalidNums)}
	if bundle.Collections == nil || bundle.Gifts == nil || bundle.Listings == nil || bundle.InvalidNums == nil {
		return report, total, ErrInvalid
	}

	gifts := map[string][]sources.Gift{}
	for _, g := range bundle.Gifts {
		gifts[g.GiftID] = append(gifts[g.GiftID], g)
	}
	listings := map[string][]sources.Listing{}
	for _, l := range bundle.Listings {
		listings[l.GiftID] = append(listings[l.GiftID], l)
	}
	invalid := map[string][]BackfillInvalidNum{}
	for _, inv := range bundle.InvalidNums {
		invalid[inv.GiftID] = append(invalid[inv.GiftID], inv)
	}
	collections := append([]BackfillCollection(nil), bundle.Collections...)
	sort.Slice(collections, func(i, j int) bool { return giftIDNumLess(collections[i].GiftID, collections[j].GiftID) })
	ids := make([]string, len(collections))
	listed := make(map[string]bool, len(collections))
	for i, c := range collections {
		if listed[c.GiftID] {
			return report, total, ErrInvalid
		}
		ids[i], listed[c.GiftID] = c.GiftID, true
	}
	// A row of a collection the bundle does not list belongs to no part.
	for giftID := range gifts {
		if !listed[giftID] {
			return report, total, ErrInvalid
		}
	}
	for giftID := range listings {
		if !listed[giftID] {
			return report, total, ErrInvalid
		}
	}
	for giftID := range invalid {
		if !listed[giftID] {
			return report, total, ErrInvalid
		}
	}

	subset := func(chosen []BackfillCollection, catalog *sources.Catalog) BackfillBundle {
		sub := BackfillBundle{Catalog: catalog, SchemaVersion: bundle.SchemaVersion, ObservedAt: bundle.ObservedAt,
			Complete: bundle.Complete, GuardOff: bundle.GuardOff, Collections: chosen, Gifts: []sources.Gift{}, Listings: []sources.Listing{},
			InvalidNums: []BackfillInvalidNum{}}
		for _, c := range chosen {
			sub.Gifts = append(sub.Gifts, gifts[c.GiftID]...)
			sub.Listings = append(sub.Listings, listings[c.GiftID]...)
			sub.InvalidNums = append(sub.InvalidNums, invalid[c.GiftID]...)
		}
		return sub
	}
	// The catalog is not tied to a collection in the bundle: it is its own part.
	var parts []func() BackfillBundle
	if bundle.Catalog != nil {
		parts = append(parts, func() BackfillBundle { return subset([]BackfillCollection{}, bundle.Catalog) })
	}
	for _, c := range collections {
		parts = append(parts, func() BackfillBundle { return subset([]BackfillCollection{c}, nil) })
	}
	for _, part := range parts {
		if _, _, err := BundleEvents(part(), nil, nil, now); err != nil {
			return report, total, err
		}
	}
	supply, err := state.Supply(ctx, ids)
	if err != nil {
		return report, total, err
	}

	for _, part := range parts {
		sub := part()
		var previous []sources.Listing
		if len(sub.Collections) == 1 {
			if previous, err = state.TelegramListings(ctx, sub.Collections[0].GiftID); err != nil {
				return report, total, err
			}
		}
		done, outcome, err := EmitBackfillBundle(ctx, sink, sub, supply, previous, now)
		total.Emitted += outcome.Emitted
		total.Deduped += outcome.Deduped
		total.Rejected += outcome.Rejected
		total.Errors = mergeSinkErrorCounts(total.Errors, outcome.Errors)
		total.Rejections = append(total.Rejections, outcome.Rejections...)
		report.Collections += done.Collections
		report.Gifts += done.Gifts
		report.Burned += done.Burned
		report.Events += done.Events
		report.MassMissGuardCollections += done.MassMissGuardCollections
		report.MassMissGuardOffCollections += done.MassMissGuardOffCollections
		for kind, count := range done.EventsByType {
			report.EventsByType[kind] += count
		}
		if err != nil {
			return report, total, err
		}
	}
	return report, total, nil
}
