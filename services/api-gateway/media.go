package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/lochin-app/lochin/libs/ids"
)

// slugBatchSource is an optional interface a ItemSource may implement to
// resolve slug existence for many slugs in one query. DBItemSource
// implements it (ExistingSlugs); sources that do not fall back to one Item
// lookup per distinct valid slug. Keeping it optional avoids changing the
// ItemSource contract for other implementations.
type slugBatchSource interface {
	ExistingSlugs(ctx context.Context, slugs []string) (map[string]string, error)
}

// Hotlink-mode MediaSource surface (plan section 10.11, ADR 0035): item
// existence comes from the projected ItemSource and only upstream Fragment
// URLs are constructed. No artwork is fetched, mirrored or transformed.

type MediaResolveEntry struct {
	Slug  string        `json:"slug"`
	Media *MediaHotlink `json:"media"`
}

type MediaResolveResult struct {
	Requested int                 `json:"requested"`
	Found     int                 `json:"found"`
	Entries   []MediaResolveEntry `json:"entries"`
}

func (s *Server) itemMedia(w http.ResponseWriter, r *http.Request) {
	source, ok := s.itemsSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	item, err := source.Item(r.Context(), r.PathValue("slug"))
	if errors.Is(err, ErrNotFound) {
		s.problem(w, 404, "ITEM_NOT_FOUND", "Item not found.")
		return
	}
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is unavailable.")
		return
	}
	slug := item.Slug
	if slug == "" {
		slug = r.PathValue("slug")
	}
	s.withIndexSeq(w, r, source)
	s.json(w, 200, hotlinkMedia(slug))
}

func (s *Server) mediaResolve(w http.ResponseWriter, r *http.Request) {
	source, ok := s.itemsSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	// Request validation mirrors items:batchGet exactly.
	var body struct {
		Slugs []string `json:"slugs"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || len(body.Slugs) == 0 || len(body.Slugs) > 500 {
		s.problem(w, 400, "VALIDATION_FAILED", "slugs must contain 1..500 entries.")
		return
	}
	for _, slug := range body.Slugs {
		if slug == "" || len(slug) > 256 {
			s.problem(w, 400, "VALIDATION_FAILED", "Invalid slug in batch.")
			return
		}
	}
	result := MediaResolveResult{Requested: len(body.Slugs), Entries: make([]MediaResolveEntry, 0, len(body.Slugs))}
	// Distinct valid-format slugs are resolved once per request; repeated
	// slugs reuse the result and still get their own aligned entry (and
	// Found count). When the source supports batch existence (DB source),
	// that is a single ANY query; otherwise one Item lookup per distinct
	// valid slug. A slug with no projected item yields an aligned null
	// entry rather than failing the batch; a slug that is not a valid gift
	// slug cannot name a known item, so it is aligned null without a
	// source lookup.
	var distinct []string
	seen := make(map[string]bool, len(body.Slugs))
	valid := make(map[string]bool, len(body.Slugs))
	for _, slug := range body.Slugs {
		if _, err := ids.ParseGiftSlug(slug); err != nil {
			continue
		}
		valid[slug] = true
		if !seen[slug] {
			seen[slug] = true
			distinct = append(distinct, slug)
		}
	}
	resolved := make(map[string]string, len(distinct)) // requested slug -> canonical stored slug
	if batch, ok := source.(slugBatchSource); ok && len(distinct) > 0 {
		found, err := batch.ExistingSlugs(r.Context(), distinct)
		if err != nil {
			s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is unavailable.")
			return
		}
		resolved = found
	} else {
		for _, slug := range distinct {
			item, err := source.Item(r.Context(), slug)
			switch {
			case errors.Is(err, ErrNotFound):
				// Aligned null below.
			case err != nil:
				s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is unavailable.")
				return
			default:
				canonical := item.Slug
				if canonical == "" {
					canonical = slug
				}
				resolved[slug] = canonical
			}
		}
	}
	for _, slug := range body.Slugs {
		entry := MediaResolveEntry{Slug: slug}
		if valid[slug] {
			if canonical, found := resolved[slug]; found {
				media := hotlinkMedia(canonical)
				entry.Media = &media
				result.Found++
			}
		}
		result.Entries = append(result.Entries, entry)
	}
	s.withIndexSeq(w, r, source)
	s.json(w, 200, result)
}
