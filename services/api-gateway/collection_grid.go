package gateway

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/falcnio/falcn/libs/events"
)

// Collection cards need the base gift and observed trait counts. They do
// not need a scan of every active price or a per-collection facet request.
type CollectionCard struct {
	ID         string        `json:"id"`
	GiftID     string        `json:"gift_id"`
	Title      *string       `json:"title"`
	SlugPrefix *string       `json:"slug_prefix"`
	Issued     *uint32       `json:"issued"`
	Models     *int          `json:"models"`
	Patterns   *int          `json:"patterns"`
	Backdrops  *int          `json:"backdrops"`
	Original   *OriginalGift `json:"original"`
}

type OriginalGift struct {
	events.OriginalGift
	ObservedAt time.Time `json:"observed_at"`
}

type CollectionGrid struct {
	Collections []CollectionCard `json:"collections"`
	seq         uint64
}

type gridReader interface {
	CollectionGrid(context.Context, bool) (CollectionGrid, error)
	CollectionOriginal(context.Context, string) (OriginalResponse, error)
}

func (s *Server) collectionGrid(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	listed := values.Get("listed")
	if len(values) > 1 || (len(values) == 1 && len(values["listed"]) != 1) ||
		(listed != "" && listed != "true" && listed != "false") {
		s.problem(w, 400, "VALIDATION_FAILED", "Only the optional listed flag is supported.")
		return
	}
	reader, ok := s.options.Items.(gridReader)
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Collection grid is unavailable.")
		return
	}
	grid, err := reader.CollectionGrid(r.Context(), listed == "true")
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Collection grid is unavailable.")
		return
	}
	w.Header().Set("Falcn-Index-Seq", strconv.FormatUint(grid.seq, 10))
	s.json(w, 200, grid)
}

type OriginalResponse struct {
	GiftID     string        `json:"gift_id"`
	Title      *string       `json:"title"`
	SlugPrefix *string       `json:"slug_prefix"`
	Original   *OriginalGift `json:"original"`
	seq        uint64
}

func (s *Server) collectionOriginal(w http.ResponseWriter, r *http.Request) {
	reader, ok := s.options.Items.(gridReader)
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Collection projection is unavailable.")
		return
	}
	result, err := reader.CollectionOriginal(r.Context(), r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		s.problem(w, 404, "COLLECTION_NOT_FOUND", "Collection not found.")
		return
	}
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Collection projection is unavailable.")
		return
	}
	w.Header().Set("Falcn-Index-Seq", strconv.FormatUint(result.seq, 10))
	s.json(w, 200, result)
}

const originalFields = `c.original_document_id::text, c.original_mime_type, c.original_stars::text, c.original_observed_at`

type originalRow struct {
	doc, mime, stars sql.NullString
	observed         sql.NullTime
}

func (o originalRow) value() *OriginalGift {
	if !o.observed.Valid {
		return nil
	}
	return &OriginalGift{
		OriginalGift: events.OriginalGift{DocumentID: o.doc.String, MIMEType: o.mime.String, Stars: o.stars.String},
		ObservedAt:   o.observed.Time.UTC(),
	}
}

const gridQuery = `
	WITH traits AS (
		SELECT gift_id,
			NULLIF(count(*) FILTER (WHERE kind=1),0) AS models,
			NULLIF(count(*) FILTER (WHERE kind=2),0) AS patterns,
			NULLIF(count(*) FILTER (WHERE kind=3),0) AS backdrops
		FROM attributes GROUP BY gift_id
	)
	SELECT c.gift_id,c.id,c.slug_prefix,c.title,c.issued,t.models,t.patterns,t.backdrops, ` + originalFields + `,
		(SELECT last_seq FROM projection_checkpoints
		 WHERE projection='catalog-items' AND version=1 AND partition_key='all')
	FROM collections c LEFT JOIN traits t ON t.gift_id=c.gift_id
	WHERE NOT $1::boolean OR EXISTS (
		SELECT 1 FROM items i JOIN listings l ON l.item_id=i.item_id AND l.status=1
		WHERE i.gift_id=c.gift_id)
	ORDER BY c.gift_id`

func (s *DBItemSource) CollectionGrid(ctx context.Context, listed bool) (CollectionGrid, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, gridQuery, listed)
	if err != nil {
		return CollectionGrid{}, err
	}
	defer rows.Close()
	grid := CollectionGrid{Collections: []CollectionCard{}}
	for rows.Next() {
		var card CollectionCard
		var giftID int64
		var id, prefix, title sql.NullString
		var issued sql.NullInt64
		var original originalRow
		if err := rows.Scan(&giftID, &id, &prefix, &title, &issued, &card.Models, &card.Patterns, &card.Backdrops,
			&original.doc, &original.mime, &original.stars, &original.observed, &grid.seq); err != nil {
			return CollectionGrid{}, err
		}
		detail := collectionDetail(giftID, id, prefix, title, issued, sql.NullInt64{}, sql.NullString{})
		card.ID, card.GiftID, card.Title, card.SlugPrefix, card.Issued = detail.ID, detail.GiftID, detail.Title, detail.SlugPrefix, detail.Issued
		card.Original = original.value()
		grid.Collections = append(grid.Collections, card)
	}
	return grid, rows.Err()
}

func (s *DBItemSource) CollectionOriginal(ctx context.Context, id string) (OriginalResponse, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	var result OriginalResponse
	var original originalRow
	err := s.db.QueryRowContext(ctx, `
        SELECT c.gift_id::text,c.title,c.slug_prefix, `+originalFields+`,
            (SELECT last_seq FROM projection_checkpoints
             WHERE projection='catalog-items' AND version=1 AND partition_key='all')
        FROM collections c
        WHERE c.id=$1 OR c.slug_prefix=$1 OR c.gift_id::text=$1
        ORDER BY c.gift_id LIMIT 1`, id).Scan(&result.GiftID, &result.Title, &result.SlugPrefix,
		&original.doc, &original.mime, &original.stars, &original.observed, &result.seq)
	if errors.Is(err, sql.ErrNoRows) {
		return OriginalResponse{}, ErrNotFound
	}
	if err != nil {
		return OriginalResponse{}, err
	}
	result.Original = original.value()
	return result, nil
}

func (s *TypesenseItemSource) CollectionOriginal(ctx context.Context, id string) (OriginalResponse, error) {
	reader, ok := s.wrapped.(gridReader)
	if !ok {
		return OriginalResponse{}, errors.New("collection projection unavailable")
	}
	return reader.CollectionOriginal(ctx, id)
}

func (s *TypesenseItemSource) CollectionGrid(ctx context.Context, listed bool) (CollectionGrid, error) {
	reader, ok := s.wrapped.(gridReader)
	if !ok {
		return CollectionGrid{}, ErrNotFound
	}
	return reader.CollectionGrid(ctx, listed)
}
