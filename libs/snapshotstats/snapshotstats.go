// Package snapshotstats computes the v0 daily statistics snapshot (plan
// section 8 M4, Phase 1 "daily statistics snapshot v0") from projected
// state at the projector checkpoint watermark. Output is deterministic
// JSON; signing/Parquet partitioning are later phases.
package snapshotstats

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"
)

var ErrInvalid = errors.New("invalid snapshot request")

type Floor struct {
	Currency string `json:"currency"`
	Market   string `json:"market"`
	// PriceNative is the exact minor-unit amount as a decimal string.
	PriceNative string `json:"price_native"`
}

type CollectionStats struct {
	GiftID      string  `json:"gift_id"`
	ID          string  `json:"id"`
	Title       *string `json:"title"`
	Issued      *int64  `json:"issued"`
	Total       *int64  `json:"total"`
	ItemsKnown  int64   `json:"items_known"`
	ListedCount int64   `json:"listed_count"`
	Floors      []Floor `json:"floors"`
}

type Snapshot struct {
	SchemaVersion int               `json:"schema_version"`
	CreatedAt     string            `json:"created_at"`
	SeqCut        uint64            `json:"seq_cut"`
	Collections   []CollectionStats `json:"collections"`
	Totals        Totals            `json:"totals"`
}

type Totals struct {
	Collections int   `json:"collections"`
	ItemsKnown  int64 `json:"items_known"`
	ListedCount int64 `json:"listed_count"`
}

var marketNames = map[int]string{1: "telegram", 2: "fragment", 3: "getgems", 4: "mrkt", 5: "portals", 6: "tonnel"}
var currencyNames = map[int]string{1: "STARS", 2: "GRAM"}

// Compute reads one repeatable-read snapshot at the current checkpoint.
func Compute(ctx context.Context, db *sql.DB, now time.Time) (Snapshot, error) {
	if db == nil || now.IsZero() {
		return Snapshot{}, ErrInvalid
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return Snapshot{}, err
	}
	defer tx.Rollback() //nolint:errcheck // read-only snapshot

	var seqCut uint64
	err = tx.QueryRowContext(ctx, `
		SELECT last_seq FROM projection_checkpoints
		WHERE projection='catalog-items' AND version=1 AND partition_key='all'`).Scan(&seqCut)
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, ErrInvalid
	}
	if err != nil {
		return Snapshot{}, err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT c.gift_id, c.id, c.title, c.issued, c.total,
			(SELECT count(*) FROM items i WHERE i.gift_id=c.gift_id) AS items_known,
			(SELECT count(*) FROM listings l JOIN items i ON i.item_id=l.item_id WHERE i.gift_id=c.gift_id AND l.status=1) AS listed_count
		FROM collections c ORDER BY c.gift_id`)
	if err != nil {
		return Snapshot{}, err
	}
	type pending struct {
		stats CollectionStats
		gift  int64
	}
	var pendings []pending
	for rows.Next() {
		var giftID int64
		var id, title sql.NullString
		var issued, total sql.NullInt64
		var known, listed int64
		if err := rows.Scan(&giftID, &id, &title, &issued, &total, &known, &listed); err != nil {
			rows.Close()
			return Snapshot{}, err
		}
		cid := id.String
		if !id.Valid || cid == "" {
			cid = fmt.Sprintf("gift-%d", giftID)
		}
		st := CollectionStats{GiftID: fmt.Sprint(giftID), ID: cid, ItemsKnown: known, ListedCount: listed, Floors: []Floor{}}
		if title.Valid {
			v := title.String
			st.Title = &v
		}
		if issued.Valid {
			v := issued.Int64
			st.Issued = &v
		}
		if total.Valid {
			v := total.Int64
			st.Total = &v
		}
		pendings = append(pendings, pending{st, giftID})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Snapshot{}, err
	}
	rows.Close()

	snap := Snapshot{
		SchemaVersion: 1,
		CreatedAt:     now.UTC().Format("2006-01-02T15:04:05.000Z"),
		SeqCut:        seqCut,
		Collections:   []CollectionStats{},
	}
	for _, p := range pendings {
		st := p.stats
		floors, err := floorsFor(ctx, tx, p.gift)
		if err != nil {
			return Snapshot{}, err
		}
		st.Floors = floors
		snap.Collections = append(snap.Collections, st)
		snap.Totals.Collections++
		snap.Totals.ItemsKnown += st.ItemsKnown
		snap.Totals.ListedCount += st.ListedCount
	}
	sort.Slice(snap.Collections, func(i, j int) bool { return snap.Collections[i].GiftID < snap.Collections[j].GiftID })
	return snap, nil
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func floorsFor(ctx context.Context, tx *sql.Tx, giftID int64) ([]Floor, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT market, currency, price_text FROM (
			SELECT l.market AS market, l.currency AS currency, l.price_native::text AS price_text,
				ROW_NUMBER() OVER (PARTITION BY l.currency ORDER BY l.price_native ASC, l.market ASC) AS rn
			FROM listings l JOIN items i ON i.item_id=l.item_id
			WHERE i.gift_id=$1 AND l.status=1
		) ranked WHERE rn=1 ORDER BY currency`, giftID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	floors := []Floor{}
	for rows.Next() {
		var market, currency int
		var price string
		if err := rows.Scan(&market, &currency, &price); err != nil {
			return nil, err
		}
		floors = append(floors, Floor{Currency: currencyNames[currency], Market: marketNames[market], PriceNative: price})
	}
	return floors, rows.Err()
}
