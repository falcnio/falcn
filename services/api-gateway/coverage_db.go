package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/lochin-app/lochin/libs/coverage"
)

// DBcoverageSource reads coverage from the projected current state in one
// repeatable-read snapshot at the catalog-items projector checkpoint.
// Distinct in-supply counts per collection are computed in SQL (one
// aggregate query over collections LEFT JOIN items) instead of transferring
// every known num to the gateway; buildCoverageReport then applies exactly
// the libs/coverage denominator rules to those counts. Collections whose
// issued supply is null keep a null denominator (never fabricated).
type DBcoverageSource struct {
	db  *sql.DB
	now func() time.Time
}

func NewDBcoverageSource(db *sql.DB) (*DBcoverageSource, error) {
	if db == nil {
		return nil, errors.New("coverage requires a database")
	}
	configurePool(db)
	return &DBcoverageSource{db: db, now: time.Now}, nil
}

var errCoverageNotReady = errors.New("coverage projection checkpoint unavailable")

func (s *DBcoverageSource) Ready(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errCoverageNotReady
	}
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		return errCoverageNotReady
	}
	var lastSeq uint64
	err := s.db.QueryRowContext(ctx, `
		SELECT last_seq FROM projection_checkpoints
		WHERE projection='catalog-items' AND version=1 AND partition_key='all'`).Scan(&lastSeq)
	if err != nil {
		return errCoverageNotReady
	}
	return nil
}

// coverageAggRow is one collection's SQL-side coverage inputs: report ID,
// issued denominator (nil when unavailable) and the distinct in-supply
// known count (nil when the denominator is unavailable, mirroring
// libs/coverage where per-collection counts stay null).
type coverageAggRow struct {
	reportID string
	issued   *uint32
	known    *uint64
}

// buildCoverageReport mirrors libs/coverage.Calculate exactly, given
// distinct in-supply known counts instead of the known-num lists:
// duplicate/empty IDs are errors, per-collection counts are null unless
// issued is known, gap = issued-known, ratio present only when the
// denominator is > 0, collections sorted by ID, and totals stay null
// unless every collection (and at least one exists) has a denominator.
func buildCoverageReport(asOf time.Time, rows []coverageAggRow) (coverage.Report, error) {
	if asOf.IsZero() {
		return coverage.Report{}, errors.New("coverage requires an observation watermark")
	}
	report := coverage.Report{
		AsOf:        asOf.UTC().Format("2006-01-02T15:04:05.000Z"),
		Collections: make([]coverage.CollectionReport, 0, len(rows)),
	}
	seen := make(map[string]bool, len(rows))
	var totalIssued, totalKnown uint64
	complete := len(rows) > 0
	for _, row := range rows {
		if row.reportID == "" || seen[row.reportID] {
			return coverage.Report{}, fmt.Errorf("missing or duplicate collection id %q", row.reportID)
		}
		seen[row.reportID] = true
		counts := coverage.Counts{}
		if row.issued != nil {
			var known uint64
			if row.known != nil {
				known = *row.known
			}
			issued64 := uint64(*row.issued)
			if known > issued64 {
				return coverage.Report{}, errors.New("known count exceeds issued supply")
			}
			gap := issued64 - known
			counts = coverage.Counts{Issued: &issued64, Known: &known, GapCount: &gap}
			if issued64 > 0 {
				ratio := float64(known) / float64(issued64)
				counts.CoverageRatio = &ratio
			}
			totalIssued += issued64
			totalKnown += known
		} else {
			complete = false
		}
		report.Collections = append(report.Collections, coverage.CollectionReport{ID: row.reportID, Counts: counts})
	}
	sort.Slice(report.Collections, func(i, j int) bool { return report.Collections[i].ID < report.Collections[j].ID })
	report.Totals.Collections = len(rows)
	if complete {
		gap := totalIssued - totalKnown
		report.Totals.Counts = coverage.Counts{Issued: &totalIssued, Known: &totalKnown, GapCount: &gap}
		if totalIssued > 0 {
			ratio := float64(totalKnown) / float64(totalIssued)
			report.Totals.Counts.CoverageRatio = &ratio
		}
	}
	return report, nil
}

func (s *DBcoverageSource) Coverage(ctx context.Context) (CoverageSnapshot, error) {
	if s == nil || s.db == nil {
		return CoverageSnapshot{}, errCoverageNotReady
	}
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return CoverageSnapshot{}, err
	}
	defer tx.Rollback() //nolint:errcheck // read-only snapshot

	var indexSeq uint64
	var checkpointAt time.Time
	err = tx.QueryRowContext(ctx, `
		SELECT last_seq, updated_at FROM projection_checkpoints
		WHERE projection='catalog-items' AND version=1 AND partition_key='all'`).Scan(&indexSeq, &checkpointAt)
	if err != nil {
		return CoverageSnapshot{}, errCoverageNotReady
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT c.gift_id, c.id, c.issued,
			count(DISTINCT CASE WHEN c.issued IS NOT NULL AND i.num >= 1 AND i.num <= c.issued THEN i.num END)
		FROM collections c
		LEFT JOIN items i ON i.gift_id = c.gift_id
		GROUP BY c.gift_id, c.id, c.issued
		ORDER BY c.gift_id`)
	if err != nil {
		return CoverageSnapshot{}, err
	}
	defer rows.Close()
	var aggRows []coverageAggRow
	for rows.Next() {
		var giftID int64
		var id sql.NullString
		var issued sql.NullInt64
		var known int64
		if err := rows.Scan(&giftID, &id, &issued, &known); err != nil {
			return CoverageSnapshot{}, err
		}
		reportID := id.String
		if !id.Valid || reportID == "" {
			reportID = fmt.Sprintf("gift-%d", giftID)
		}
		row := coverageAggRow{reportID: reportID}
		if issued.Valid {
			v := uint32(issued.Int64)
			row.issued = &v
			k := uint64(known)
			row.known = &k
		}
		aggRows = append(aggRows, row)
	}
	if err := rows.Err(); err != nil {
		return CoverageSnapshot{}, err
	}
	rows.Close()

	now := s.now().UTC()
	report, err := buildCoverageReport(now, aggRows)
	if err != nil {
		return CoverageSnapshot{}, err
	}
	lagMS := now.Sub(checkpointAt).Milliseconds()
	if lagMS < 0 {
		lagMS = 0
	}
	return CoverageSnapshot{Report: report, IndexSeq: indexSeq, LagMS: lagMS}, nil
}
