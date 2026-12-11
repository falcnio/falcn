package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/coverage"
)

// DBcoverageSource reads coverage from the projected current state in one
// repeatable-read snapshot at the catalog-items projector checkpoint.
// Collections whose issued supply is null keep a null denominator (never
// fabricated); items are distinct by primary key and filtered to in-supply
// numbers by the coverage math.
type DBcoverageSource struct {
	db  *sql.DB
	now func() time.Time
}

func NewDBcoverageSource(db *sql.DB) (*DBcoverageSource, error) {
	if db == nil {
		return nil, errors.New("coverage requires a database")
	}
	return &DBcoverageSource{db: db, now: time.Now}, nil
}

var errCoverageNotReady = errors.New("coverage projection checkpoint unavailable")

func (s *DBcoverageSource) Ready(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errCoverageNotReady
	}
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

func (s *DBcoverageSource) Coverage(ctx context.Context) (CoverageSnapshot, error) {
	if s == nil || s.db == nil {
		return CoverageSnapshot{}, errCoverageNotReady
	}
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

	collections := make(map[int64]coverage.Collection)
	var order []int64
	rows, err := tx.QueryContext(ctx, `SELECT gift_id, id, issued FROM collections ORDER BY gift_id`)
	if err != nil {
		return CoverageSnapshot{}, err
	}
	for rows.Next() {
		var giftID int64
		var id sql.NullString
		var issued sql.NullInt64
		if err := rows.Scan(&giftID, &id, &issued); err != nil {
			rows.Close()
			return CoverageSnapshot{}, err
		}
		reportID := id.String
		if !id.Valid || reportID == "" {
			reportID = fmt.Sprintf("gift-%d", giftID)
		}
		c := coverage.Collection{ID: reportID}
		if issued.Valid {
			v := uint32(issued.Int64)
			c.Issued = &v
		}
		collections[giftID] = c
		order = append(order, giftID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return CoverageSnapshot{}, err
	}
	rows.Close()

	numRows, err := tx.QueryContext(ctx, `SELECT gift_id, COALESCE(array_agg(num), '{}') FROM items GROUP BY gift_id`)
	if err != nil {
		return CoverageSnapshot{}, err
	}
	for numRows.Next() {
		var giftID int64
		var nums []int64
		if err := numRows.Scan(&giftID, pq.Array(&nums)); err != nil {
			numRows.Close()
			return CoverageSnapshot{}, err
		}
		c, ok := collections[giftID]
		if !ok {
			continue
		}
		for _, n := range nums {
			if n >= 1 {
				c.KnownNums = append(c.KnownNums, uint32(n))
			}
		}
		collections[giftID] = c
	}
	if err := numRows.Err(); err != nil {
		numRows.Close()
		return CoverageSnapshot{}, err
	}
	numRows.Close()

	list := make([]coverage.Collection, 0, len(order))
	for _, giftID := range order {
		list = append(list, collections[giftID])
	}
	now := s.now().UTC()
	report, err := coverage.Calculate(now, list)
	if err != nil {
		return CoverageSnapshot{}, err
	}
	lagMS := now.Sub(checkpointAt).Milliseconds()
	if lagMS < 0 {
		lagMS = 0
	}
	return CoverageSnapshot{Report: report, IndexSeq: indexSeq, LagMS: lagMS}, nil
}
