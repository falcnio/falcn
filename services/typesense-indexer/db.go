package typesenseindexer

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// defaultDBQueryTimeout bounds one Fetch page. It is larger than the
// gateway's 5 s interactive bound because a backfill page joins three
// best-listing lateral subqueries over up to BatchSize items; it is still
// finite so a wedged query fails the run instead of hanging it.
const defaultDBQueryTimeout = 30 * time.Second

// DBRowSource reads projected rows from Postgres. The SQL follows the
// gateway's items_db.go / items_search_db.go patterns:
//
//   - items joined to collections and the three attribute tables
//     (itemDetailFrom / itemsListQuery shape, items_db.go);
//   - listed = EXISTS(active listing) (itemsListQuery, items_db.go);
//   - best USD = min(price_usd_micro) over active listings of any native
//     currency, NULL when none (items_search_db.go USD price sort);
//   - best native per currency = min(price_native) over active listings
//     with currency 1 (STARS) / 2 (GRAM), the ids in currencyName
//     (items_db.go), read back as ::text so NUMERIC(38,0) is preserved
//     exactly until MapDocument decides int64 fitness;
//   - collection public id = COALESCE(c.id, 'gift-' || c.gift_id::text)
//     (collectionDetail / search facet COALESCE).
type DBRowSource struct {
	db           *sql.DB
	queryTimeout time.Duration
}

// NewDBRowSource binds a DBRowSource to an open pool (the caller owns the
// pool and its driver registration).
func NewDBRowSource(db *sql.DB) (*DBRowSource, error) {
	if db == nil {
		return nil, errors.New("typesense-indexer: row source requires a database")
	}
	return &DBRowSource{db: db, queryTimeout: defaultDBQueryTimeout}, nil
}

// WithQueryTimeout overrides the per-Fetch bound (<=0 restores the default).
func (s *DBRowSource) WithQueryTimeout(d time.Duration) *DBRowSource {
	if d > 0 {
		s.queryTimeout = d
	}
	return s
}

const rowFetchQuery = `
	SELECT i.gift_id, i.num, i.slug,
		COALESCE(c.id, 'gift-' || c.gift_id::text),
		ma.name, pa.name, ba.name,
		EXISTS (SELECT 1 FROM listings l WHERE l.item_id = i.item_id AND l.status = 1),
		best_usd.p,
		stars.p_text,
		gram.p_text
	FROM items i
	JOIN collections c ON c.gift_id = i.gift_id
	JOIN attributes ma ON ma.attr_id = i.model_id
	JOIN attributes pa ON pa.attr_id = i.pattern_id
	JOIN attributes ba ON ba.attr_id = i.backdrop_id
	LEFT JOIN LATERAL (
		SELECT min(l.price_usd_micro) AS p FROM listings l
		WHERE l.item_id = i.item_id AND l.status = 1 AND l.price_usd_micro IS NOT NULL
	) best_usd ON true
	LEFT JOIN LATERAL (
		SELECT min(l.price_native)::text AS p_text FROM listings l
		WHERE l.item_id = i.item_id AND l.status = 1 AND l.currency = 1
	) stars ON true
	LEFT JOIN LATERAL (
		SELECT min(l.price_native)::text AS p_text FROM listings l
		WHERE l.item_id = i.item_id AND l.status = 1 AND l.currency = 2
	) gram ON true
	WHERE ($1::bigint IS NULL OR (i.gift_id, i.num) > ($1, $2))
	ORDER BY i.gift_id ASC, i.num ASC
	LIMIT $3`

// Fetch implements RowSource with keyset pagination on (gift_id, num).
func (s *DBRowSource) Fetch(ctx context.Context, cursor Cursor, limit int) ([]Row, Cursor, error) {
	if s == nil || s.db == nil {
		return nil, cursor, errors.New("typesense-indexer: row source unavailable")
	}
	if limit < 1 {
		return nil, cursor, errors.New("typesense-indexer: fetch limit must be >= 1")
	}
	timeout := s.queryTimeout
	if timeout <= 0 {
		timeout = defaultDBQueryTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var giftArg, numArg any
	if cursor.Valid {
		giftArg, numArg = cursor.GiftID, cursor.Num
	}
	rows, err := s.db.QueryContext(ctx, rowFetchQuery, giftArg, numArg, limit)
	if err != nil {
		return nil, cursor, err
	}
	defer rows.Close()

	out := []Row{}
	next := cursor
	for rows.Next() {
		var row Row
		var giftID, num int64
		var usd sql.NullInt64
		var starsText, gramText sql.NullString
		if err := rows.Scan(
			&giftID, &num, &row.Slug, &row.CollectionPublicID,
			&row.Model, &row.Pattern, &row.Backdrop, &row.Listed,
			&usd, &starsText, &gramText,
		); err != nil {
			return nil, cursor, err
		}
		row.GiftID, row.Num = giftID, num
		if usd.Valid {
			v := usd.Int64
			row.PriceUSDMicro = &v
		}
		if starsText.Valid {
			v := starsText.String
			row.PriceStarsMinor = &v
		}
		if gramText.Valid {
			v := gramText.String
			row.PriceGramMinor = &v
		}
		out = append(out, row)
		next = Cursor{GiftID: giftID, Num: num, Valid: true}
	}
	if err := rows.Err(); err != nil {
		return nil, cursor, err
	}
	return out, next, nil
}
