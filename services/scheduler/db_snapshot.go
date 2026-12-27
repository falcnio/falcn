package scheduler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/lochin-app/lochin/libs/completeness"
	"github.com/lochin-app/lochin/libs/ids"
	"github.com/lochin-app/lochin/libs/sources"
)

// ErrSnapshotNotReady marks a projected database with no catalog-items
// checkpoint row yet (mirrors the gateway coverage source): the loader
// fails loud instead of serving an empty universe as if projected.
var ErrSnapshotNotReady = errors.New("projection checkpoint unavailable")

// ErrSnapshotTooLarge marks a snapshot whose known-num expansion or
// previous-listing set exceeds the configured memory bounds. The loader
// fails closed with this error; it never truncates, because truncation
// would fabricate gaps (missing known nums) or removals (missing previous
// listings) in the planner and the diffs.
var ErrSnapshotTooLarge = errors.New("snapshot exceeds configured memory bound")

// Memory bounds for one snapshot. The completeness planner consumes
// KnownNums as a []uint32, so known intervals must eventually expand into
// that slice: the expansion (not the SQL interval derivation) is what
// these caps bound. Defaults are sized with headroom over the recorded
// 151-collection catalog while keeping one snapshot's known-nums slice
// under ~20 MiB of uint32 data. Raise them only with a measured snapshot
// size; an interval-aware planner API in libs/completeness is the proper
// fix for full-universe snapshots and is outside this lane's ownership.
const (
	DefaultMaxKnownNumsPerCollection = 1_000_000
	DefaultMaxKnownNumsTotal         = 5_000_000
	DefaultMaxPreviousListings       = 500_000
	// 120s (raised 2026-12-13): snapshot queries stream every active
	// listing + known-num intervals; at hundreds of thousands of rows
	// under load the 30s bound timed out and forced first-observation
	// applies. The bound still fails loud instead of serving partials.
	defaultSnapshotQueryTimeout = 120 * time.Second
)

// NumInterval is one inclusive [Lo, Hi] range of known item numbers.
type NumInterval struct {
	Lo uint32 `json:"lo"`
	Hi uint32 `json:"hi"`
}

// NumIntervalsFromNums derives coverage-style known intervals from a num
// list: only in-supply nums count (1 <= num <= issued, exactly the
// predicate gateway coverage_db.go applies in SQL), duplicates collapse,
// and contiguous runs merge. A nil issued (unavailable denominator)
// yields no intervals — the collection is skipped by the planner, never
// planned against a fabricated denominator.
func NumIntervalsFromNums(nums []uint32, issued *uint32) []NumInterval {
	if issued == nil {
		return nil
	}
	inSupply := make([]uint32, 0, len(nums))
	for _, n := range nums {
		if n >= 1 && n <= *issued {
			inSupply = append(inSupply, n)
		}
	}
	sort.Slice(inSupply, func(i, j int) bool { return inSupply[i] < inSupply[j] })
	var out []NumInterval
	for _, n := range inSupply {
		if len(out) > 0 {
			last := &out[len(out)-1]
			if n <= last.Hi { // duplicate
				continue
			}
			if n == last.Hi+1 {
				last.Hi = n
				continue
			}
		}
		out = append(out, NumInterval{Lo: n, Hi: n})
	}
	return out
}

// DBSnapshotConfig bounds one Postgres snapshot load.
type DBSnapshotConfig struct {
	MaxKnownNumsPerCollection int           // 0 = default; must be > 0 after defaulting
	MaxKnownNumsTotal         int           // 0 = default; must be > 0 after defaulting
	MaxPreviousListings       int           // 0 = default; must be > 0 after defaulting
	QueryTimeout              time.Duration // 0 = default 120s; must be > 0 after defaulting
}

// Validate checks explicit (pre-default) values: zero means default, a
// negative value is invalid.
func (c DBSnapshotConfig) Validate() error {
	if c.MaxKnownNumsPerCollection < 0 || c.MaxKnownNumsTotal < 0 ||
		c.MaxPreviousListings < 0 || c.QueryTimeout < 0 {
		return ErrInvalid
	}
	return nil
}

func (c DBSnapshotConfig) withDefaults() DBSnapshotConfig {
	out := c
	if out.MaxKnownNumsPerCollection == 0 {
		out.MaxKnownNumsPerCollection = DefaultMaxKnownNumsPerCollection
	}
	if out.MaxKnownNumsTotal == 0 {
		out.MaxKnownNumsTotal = DefaultMaxKnownNumsTotal
	}
	if out.MaxPreviousListings == 0 {
		out.MaxPreviousListings = DefaultMaxPreviousListings
	}
	if out.QueryTimeout == 0 {
		out.QueryTimeout = defaultSnapshotQueryTimeout
	}
	return out
}

// DBSnapshotInfo describes the most recent successful snapshot load. It is
// observability only: Snapshot() itself returns the planner input.
type DBSnapshotInfo struct {
	CheckpointSeq         uint64    `json:"checkpoint_seq"`
	CheckpointAt          time.Time `json:"checkpoint_at"`
	Collections           int       `json:"collections"`
	CollectionsWithIssued int       `json:"collections_with_issued"`
	KnownNums             uint64    `json:"known_nums"`
	KnownIntervals        int       `json:"known_intervals"`
	PreviousTelegram      int       `json:"previous_telegram"`
	PreviousTON           int       `json:"previous_ton"`
	// PreviousSkippedUnsupported counts active projected listings in
	// known markets the scheduler has no sweep for yet (mrkt/portals/
	// tonnel). They are excluded from previous sets deliberately and
	// counted here — never silently dropped, never misrouted into the
	// telegram/TON diffs.
	PreviousSkippedUnsupported int `json:"previous_skipped_unsupported"`
}

// PostgresSnapshotSource loads a Snapshot from projected PostgreSQL state
// (collections/items/listings written by libs/projector) in one read-only
// repeatable-read transaction, mirroring gateway coverage_db.go:
//
//   - 4 bounded queries per snapshot (checkpoint, collections, known-num
//     intervals, active listings) — no per-collection N+1.
//   - issued/total come from collections columns with the same null
//     semantics as coverage: NULL issued stays nil and the completeness
//     planner skips the collection as denominator_unavailable. Total is
//     validated (total >= issued when both present) but never becomes a
//     denominator (plan 6.9: expected = C.issued).
//   - slug_prefix is copied case-sensitively from the observed column
//     (never derived from a title) so ids.GiftSlugFor can form slugs.
//   - Known in-supply nums use coverage's exact predicate
//     (issued IS NOT NULL AND 1 <= num <= issued) computed as gaps-and-
//     islands intervals in SQL, so the wire transfer is intervals, not
//     every num. Go side merges/validates the intervals (pure builder
//     below) and expands them into KnownNums for the planner under the
//     configured caps, failing closed past them.
//   - PreviousIssued stays nil: projected state holds no previous
//     denominator, so no mint increase is claimed (all gaps backfill).
//   - Attempts stays empty: no absent-attempt state is projected, so the
//     planner applies no deferrals/incidents in DB mode.
//   - Previous active listings (status = 1) are reconstructed per market:
//     telegram -> PreviousTelegram, fragment/getgems -> PreviousTON.
//     Other known markets are counted in DBSnapshotInfo and excluded
//     (no sweep exists for them); unknown market/currency ids or
//     fail-validation rows fail the snapshot closed.
type PostgresSnapshotSource struct {
	db    *sql.DB
	cfg   DBSnapshotConfig
	owned bool
	mu    sync.Mutex
	last  DBSnapshotInfo
}

var _ SnapshotSource = (*PostgresSnapshotSource)(nil)

// NewPostgresSnapshotSource builds a loader over a borrowed *sql.DB (the
// caller owns and closes it).
func NewPostgresSnapshotSource(db *sql.DB, cfg DBSnapshotConfig) (*PostgresSnapshotSource, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &PostgresSnapshotSource{db: db, cfg: cfg.withDefaults()}, nil
}

// NewPostgresSnapshotSourceFromDSN opens its own pooled connection from
// dsn (fail loud on blank/unreachable) and takes ownership; call Close.
func NewPostgresSnapshotSourceFromDSN(ctx context.Context, dsn string, cfg DBSnapshotConfig) (*PostgresSnapshotSource, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	db, err := OpenDB(ctx, dsn)
	if err != nil {
		return nil, err
	}
	source, err := NewPostgresSnapshotSource(db, cfg)
	if err != nil {
		db.Close()
		return nil, err
	}
	source.owned = true
	return source, nil
}

// Close releases the connection only when this source opened it.
func (s *PostgresSnapshotSource) Close() error {
	if s == nil || !s.owned || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// LastInfo returns the info of the most recent successful Snapshot, or
// the zero value if none has succeeded yet.
func (s *PostgresSnapshotSource) LastInfo() DBSnapshotInfo {
	if s == nil {
		return DBSnapshotInfo{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

type collectionMeta struct {
	giftID     string
	slugPrefix *string
	issued     *uint32
	total      *uint32
}

// intervalRow is one gaps-and-islands result row from SQL.
type intervalRow struct {
	GiftID string
	Lo     int64
	Hi     int64
	Count  int64
}

type knownBuild struct {
	KnownNums    map[string][]uint32
	Intervals    map[string][]NumInterval
	KnownCount   map[string]uint64
	TotalKnown   uint64
	IntervalRows int
}

// buildKnownFromIntervalRows is the pure Go side of interval derivation:
// it validates SQL island rows against per-collection issued supply
// (in-supply predicate, count == hi-lo+1, ascending non-overlapping),
// merges adjacent intervals, enforces the expansion caps, and expands the
// merged intervals into planner KnownNums. Fixture-row tests exercise it
// directly; NumIntervalsFromNums is the independent oracle for the same
// semantics over raw num lists.
func buildKnownFromIntervalRows(metas map[string]collectionMeta, rows []intervalRow, cfg DBSnapshotConfig) (knownBuild, error) {
	cfg = cfg.withDefaults()
	out := knownBuild{
		KnownNums:  map[string][]uint32{},
		Intervals:  map[string][]NumInterval{},
		KnownCount: map[string]uint64{},
	}
	prevHi := map[string]int64{}
	for _, row := range rows {
		meta, ok := metas[row.GiftID]
		if !ok {
			return knownBuild{}, fmt.Errorf("%w: interval for unknown collection %s", ErrInvalid, row.GiftID)
		}
		if meta.issued == nil {
			return knownBuild{}, fmt.Errorf("%w: interval for collection %s without issued supply", ErrInvalid, row.GiftID)
		}
		if row.Lo < 1 || row.Hi < row.Lo || row.Hi > int64(*meta.issued) {
			return knownBuild{}, fmt.Errorf("%w: interval [%d,%d] outside in-supply range for %s", ErrInvalid, row.Lo, row.Hi, row.GiftID)
		}
		if row.Count != row.Hi-row.Lo+1 {
			return knownBuild{}, fmt.Errorf("%w: interval count mismatch for %s", ErrInvalid, row.GiftID)
		}
		if prev, seen := prevHi[row.GiftID]; seen && row.Lo <= prev {
			return knownBuild{}, fmt.Errorf("%w: overlapping or out-of-order intervals for %s", ErrInvalid, row.GiftID)
		}
		prevHi[row.GiftID] = row.Hi
		intervals := out.Intervals[row.GiftID]
		if n := len(intervals); n > 0 && int64(intervals[n-1].Hi)+1 == row.Lo {
			intervals[n-1].Hi = uint32(row.Hi)
		} else {
			intervals = append(intervals, NumInterval{Lo: uint32(row.Lo), Hi: uint32(row.Hi)})
		}
		out.Intervals[row.GiftID] = intervals
		out.KnownCount[row.GiftID] += uint64(row.Count)
		out.TotalKnown += uint64(row.Count)
		out.IntervalRows++
		if out.KnownCount[row.GiftID] > uint64(cfg.MaxKnownNumsPerCollection) {
			return knownBuild{}, fmt.Errorf("%w: collection %s known nums exceed per-collection bound", ErrSnapshotTooLarge, row.GiftID)
		}
		if out.TotalKnown > uint64(cfg.MaxKnownNumsTotal) {
			return knownBuild{}, ErrSnapshotTooLarge
		}
	}
	for giftID, intervals := range out.Intervals {
		nums := make([]uint32, 0, out.KnownCount[giftID])
		for _, in := range intervals {
			for n := in.Lo; ; n++ {
				nums = append(nums, n)
				if n == in.Hi {
					break
				}
			}
		}
		out.KnownNums[giftID] = nums
	}
	return out, nil
}

// previousListingRow is one active projected listing, pre-mapping.
type previousListingRow struct {
	GiftID       int64
	Slug         string
	Num          int64
	MarketID     int
	CurrencyID   int
	PriceNative  string
	ListedAt     time.Time
	ChangedAt    time.Time
	ConfirmedAt  time.Time
	Currency2ID  sql.NullInt64
	PriceNative2 sql.NullString
	MissedCount  int
	IsStale      bool
}

// previousListingFromRow maps one projected active listing to a previous
// listing observation. kind is "telegram" or "ton" for supported markets;
// a known-but-unsupported market (mrkt/portals/tonnel) returns skip=true
// so the caller counts and excludes it. Unknown market/currency ids and
// rows that fail sources.Listing validation fail closed.
func previousListingFromRow(row previousListingRow) (listing sources.Listing, kind string, skip bool, err error) {
	if row.GiftID <= 0 || row.Num < 1 || row.Num > 2147483647 {
		return sources.Listing{}, "", false, ErrInvalid
	}
	var market, source, provider string
	switch row.MarketID {
	case 1:
		market, source, provider, kind = "telegram", "telegram", "telegram", "telegram"
	case 2:
		market, source, provider, kind = "fragment", "ton", "toncenter", "ton"
	case 3:
		market, source, provider, kind = "getgems", "ton", "toncenter", "ton"
	case 4, 5, 6: // mrkt, portals, tonnel: known projector markets, no scheduler sweep yet
		return sources.Listing{}, "", true, nil
	default:
		return sources.Listing{}, "", false, ErrInvalid
	}
	var currency string
	switch row.CurrencyID {
	case 1:
		currency = "STARS"
	case 2:
		currency = "GRAM"
	default:
		return sources.Listing{}, "", false, ErrInvalid
	}
	listing = sources.Listing{
		Meta: sources.Meta{
			SchemaVersion: 1, Source: source, Provider: provider,
			// confirmed_at is when the projector confirmed this listing
			// state; it is the honest observation watermark for the
			// reconstructed previous set (never snapshot time / now).
			ObservedAt: row.ConfirmedAt,
		},
		GiftID:         strconv.FormatInt(row.GiftID, 10),
		Slug:           row.Slug,
		Num:            uint32(row.Num),
		Market:         market,
		Currency:       currency,
		PriceNative:    row.PriceNative,
		ListedAt:       row.ListedAt,
		PriceChangedAt: row.ChangedAt,
	}
	if row.Currency2ID.Valid || row.PriceNative2.Valid {
		if !row.Currency2ID.Valid || !row.PriceNative2.Valid {
			return sources.Listing{}, "", false, ErrInvalid
		}
		var currency2 string
		switch int(row.Currency2ID.Int64) {
		case 1:
			currency2 = "STARS"
		case 2:
			currency2 = "GRAM"
		default:
			return sources.Listing{}, "", false, ErrInvalid
		}
		price2 := row.PriceNative2.String
		listing.Currency2, listing.PriceNative2 = &currency2, &price2
	}
	listing.MissedCount = row.MissedCount
	listing.IsStale = row.IsStale
	if listing.Validate(row.ConfirmedAt) != nil {
		return sources.Listing{}, "", false, ErrInvalid
	}
	return listing, kind, false, nil
}

func nullableUint32(v sql.NullInt64) (*uint32, error) {
	if !v.Valid {
		return nil, nil
	}
	if v.Int64 < 0 || v.Int64 > 2147483647 {
		return nil, ErrInvalid
	}
	out := uint32(v.Int64)
	return &out, nil
}

// Snapshot loads one planning snapshot in a read-only repeatable-read
// transaction (the coverage_db.go pattern). Any integrity violation in
// projected state — out-of-supply intervals, corrupt listings, exceeded
// memory bounds — fails the whole snapshot closed; a partial snapshot
// would fabricate planner gaps or sweep removals.
func (s *PostgresSnapshotSource) Snapshot(ctx context.Context) (Snapshot, error) {
	if s == nil || s.db == nil {
		return Snapshot{}, ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.QueryTimeout)
	defer cancel()

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Snapshot{}, err
	}
	defer tx.Rollback() //nolint:errcheck // read-only snapshot, mirroring coverage

	var checkpointSeq uint64
	var checkpointAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT last_seq, updated_at FROM projection_checkpoints
		WHERE projection='catalog-items' AND version=1 AND partition_key='all'`).Scan(&checkpointSeq, &checkpointAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, ErrSnapshotNotReady
	}
	if err != nil {
		return Snapshot{}, err
	}

	// Collections (one query).
	metaRows, err := tx.QueryContext(ctx, `
		SELECT c.gift_id, c.slug_prefix, c.issued, c.total
		FROM collections c ORDER BY c.gift_id`)
	if err != nil {
		return Snapshot{}, err
	}
	var metas []collectionMeta
	metaByGift := map[string]collectionMeta{}
	for metaRows.Next() {
		var giftID int64
		var slugPrefix sql.NullString
		var issuedRaw, totalRaw sql.NullInt64
		if err := metaRows.Scan(&giftID, &slugPrefix, &issuedRaw, &totalRaw); err != nil {
			metaRows.Close()
			return Snapshot{}, err
		}
		if giftID <= 0 {
			metaRows.Close()
			return Snapshot{}, ErrInvalid
		}
		giftIDStr := strconv.FormatInt(giftID, 10)
		if _, dup := metaByGift[giftIDStr]; dup {
			metaRows.Close()
			return Snapshot{}, ErrInvalid
		}
		issued, err := nullableUint32(issuedRaw)
		if err != nil {
			metaRows.Close()
			return Snapshot{}, err
		}
		total, err := nullableUint32(totalRaw)
		if err != nil {
			metaRows.Close()
			return Snapshot{}, err
		}
		if issued != nil && total != nil && *total < *issued {
			metaRows.Close()
			return Snapshot{}, ErrInvalid
		}
		var prefix *string
		if slugPrefix.Valid {
			if _, err := ids.GiftSlugFor(slugPrefix.String, 1); err != nil {
				metaRows.Close()
				return Snapshot{}, ErrInvalid
			}
			v := slugPrefix.String
			prefix = &v
		}
		meta := collectionMeta{giftID: giftIDStr, slugPrefix: prefix, issued: issued, total: total}
		metas = append(metas, meta)
		metaByGift[giftIDStr] = meta
	}
	if err := metaRows.Err(); err != nil {
		return Snapshot{}, err
	}
	metaRows.Close()

	// Known in-supply intervals (one gaps-and-islands query). The
	// in-supply predicate is coverage_db.go's exactly:
	// issued IS NOT NULL AND 1 <= num <= issued, distinct nums.
	intervalRowsDB, err := tx.QueryContext(ctx, `
		WITH distinct_in_supply AS (
			SELECT DISTINCT i.gift_id, i.num
			FROM collections c
			JOIN items i ON i.gift_id = c.gift_id
			WHERE c.issued IS NOT NULL AND i.num >= 1 AND i.num <= c.issued
		), marked AS (
			SELECT gift_id, num,
				num::bigint - ROW_NUMBER() OVER (PARTITION BY gift_id ORDER BY num) AS island
			FROM distinct_in_supply
		)
		SELECT gift_id, min(num)::bigint, max(num)::bigint, count(*)::bigint
		FROM marked
		GROUP BY gift_id, island
		ORDER BY gift_id, min(num)`)
	if err != nil {
		return Snapshot{}, err
	}
	var rows []intervalRow
	var scannedKnown uint64
	for intervalRowsDB.Next() {
		var giftID, lo, hi, count int64
		if err := intervalRowsDB.Scan(&giftID, &lo, &hi, &count); err != nil {
			intervalRowsDB.Close()
			return Snapshot{}, err
		}
		if count < 0 {
			intervalRowsDB.Close()
			return Snapshot{}, ErrInvalid
		}
		// Abort during the scan past the total cap: in the worst case
		// (alternating nums) interval rows approach the known count, and
		// the rows slice must stay bounded by the same cap the builder
		// enforces — not by whatever the query returns.
		scannedKnown += uint64(count)
		if scannedKnown > uint64(s.cfg.MaxKnownNumsTotal) {
			intervalRowsDB.Close()
			return Snapshot{}, ErrSnapshotTooLarge
		}
		rows = append(rows, intervalRow{GiftID: strconv.FormatInt(giftID, 10), Lo: lo, Hi: hi, Count: count})
	}
	if err := intervalRowsDB.Err(); err != nil {
		return Snapshot{}, err
	}
	intervalRowsDB.Close()

	known, err := buildKnownFromIntervalRows(metaByGift, rows, s.cfg)
	if err != nil {
		return Snapshot{}, err
	}

	// Previous active listings (one query, streamed under the bound).
	listingRows, err := tx.QueryContext(ctx, `
		SELECT i.gift_id, i.slug, i.num, l.market, l.currency, l.price_native::text,
			l.listed_at, l.price_changed_at, l.confirmed_at, l.currency_2, l.price_native_2::text, l.missed_count, l.is_stale
		FROM listings l
		JOIN items i ON i.item_id = l.item_id
		WHERE l.status = 1
		ORDER BY i.gift_id, i.num, l.market`)
	if err != nil {
		return Snapshot{}, err
	}
	snap := Snapshot{
		PreviousTelegram: map[string][]sources.Listing{},
		PreviousTON:      map[string][]sources.Listing{},
	}
	info := DBSnapshotInfo{
		CheckpointSeq: checkpointSeq,
		CheckpointAt:  checkpointAt,
		Collections:   len(metas),
	}
	storedPrevious := 0
	for listingRows.Next() {
		var row previousListingRow
		if err := listingRows.Scan(&row.GiftID, &row.Slug, &row.Num, &row.MarketID,
			&row.CurrencyID, &row.PriceNative, &row.ListedAt, &row.ChangedAt, &row.ConfirmedAt,
			&row.Currency2ID, &row.PriceNative2, &row.MissedCount, &row.IsStale); err != nil {
			listingRows.Close()
			return Snapshot{}, err
		}
		listing, kind, skip, err := previousListingFromRow(row)
		if err != nil {
			listingRows.Close()
			return Snapshot{}, err
		}
		if skip {
			info.PreviousSkippedUnsupported++
			continue
		}
		storedPrevious++
		if storedPrevious > s.cfg.MaxPreviousListings {
			listingRows.Close()
			return Snapshot{}, ErrSnapshotTooLarge
		}
		if kind == "ton" {
			snap.PreviousTON[listing.GiftID] = append(snap.PreviousTON[listing.GiftID], listing)
		} else {
			snap.PreviousTelegram[listing.GiftID] = append(snap.PreviousTelegram[listing.GiftID], listing)
		}
	}
	if err := listingRows.Err(); err != nil {
		return Snapshot{}, err
	}
	listingRows.Close()

	for _, meta := range metas {
		if meta.issued != nil {
			info.CollectionsWithIssued++
		}
		snap.Collections = append(snap.Collections, completeness.Collection{
			GiftID:         meta.giftID,
			SlugPrefix:     meta.slugPrefix,
			Issued:         meta.issued,
			Total:          meta.total,
			PreviousIssued: nil, // no previous denominator is projected
			KnownNums:      known.KnownNums[meta.giftID],
		})
	}
	info.KnownNums = known.TotalKnown
	info.KnownIntervals = known.IntervalRows
	for _, set := range snap.PreviousTelegram {
		info.PreviousTelegram += len(set)
	}
	for _, set := range snap.PreviousTON {
		info.PreviousTON += len(set)
	}

	s.mu.Lock()
	s.last = info
	s.mu.Unlock()
	return snap, nil
}
