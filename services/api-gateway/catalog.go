package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// Resolving a filter must not trigger the header's listing and floor scans.
func resolveCollection(ctx context.Context, source ItemSource, id string) (CollectionDetail, error) {
	if lookup, ok := source.(interface {
		collectionIdentity(context.Context, string) (CollectionDetail, error)
	}); ok {
		return lookup.collectionIdentity(ctx, id)
	}
	return source.Collection(ctx, id)
}

func (s *DBItemSource) collectionIdentity(ctx context.Context, id string) (CollectionDetail, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	return s.collectionByID(ctx, s.db, id)
}

func readCatalog(ctx context.Context, source ItemSource, cursor *int64, limit int, term string, listed bool) (CollectionPage, error) {
	if reader, ok := source.(interface {
		catalog(context.Context, *int64, int, string, bool) (CollectionPage, error)
	}); ok {
		return reader.catalog(ctx, cursor, limit, term, listed)
	}
	return CollectionPage{}, errors.New("filtered catalog unavailable")
}

func (s *Server) filteredCollections(w http.ResponseWriter, r *http.Request, source ItemSource, term string, listed bool) {
	limit, valid := s.parseLimit(w, r)
	if !valid {
		return
	}
	// Bind the cursor to the search. Legacy unfiltered cursors remain valid.
	key := sha256.Sum256([]byte(fmt.Sprintf("%t:%s", listed, term)))
	prefix := base64.RawURLEncoding.EncodeToString(key[:]) + "."
	var cursor *int64
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		value, ok := strings.CutPrefix(raw, prefix)
		id, _, err := decodeCursor(value)
		if !ok || err != nil {
			s.problem(w, 400, "VALIDATION_FAILED", "Invalid cursor for this catalog filter.")
			return
		}
		cursor = &id
	}
	page, err := readCatalog(r.Context(), source, cursor, limit, term, listed)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Collection projection is unavailable.")
		return
	}
	if page.NextCursor != nil {
		next := prefix + *page.NextCursor
		page.NextCursor = &next
	}
	s.withIndexSeq(w, r, source)
	s.giftRates(r).collections(page.Collections)
	s.json(w, 200, page)
}
