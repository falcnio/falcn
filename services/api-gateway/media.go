package gateway

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/lochin-app/lochin/libs/ids"
)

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
	// Per-request dedup only: a repeated slug reuses the first lookup and
	// still gets its own aligned entry (and Found count). Remaining tech
	// debt: one Item lookup per distinct valid slug (N+1). ItemSource has
	// no lightweight batch-existence method, and BatchGet loads full item
	// details (its DB implementation also loops Item), so a true batch fix
	// needs a source-level change outside this handler.
	type resolvedSlug struct {
		slug  string // canonical stored slug to build URLs from
		found bool
	}
	cache := make(map[string]resolvedSlug, len(body.Slugs))
	for _, slug := range body.Slugs {
		entry := MediaResolveEntry{Slug: slug}
		// As in batchGet, a slug with no projected item yields an aligned
		// null entry rather than failing the batch; a slug that is not a
		// valid gift slug cannot name a known item, so it is aligned null
		// without a source lookup.
		if _, err := ids.ParseGiftSlug(slug); err == nil {
			resolved, cached := cache[slug]
			if !cached {
				item, err := source.Item(r.Context(), slug)
				switch {
				case errors.Is(err, ErrNotFound):
					resolved = resolvedSlug{slug: slug}
				case err != nil:
					s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is unavailable.")
					return
				default:
					resolved = resolvedSlug{slug: item.Slug, found: true}
					if resolved.slug == "" {
						resolved.slug = slug
					}
				}
				cache[slug] = resolved
			}
			if resolved.found {
				media := hotlinkMedia(resolved.slug)
				entry.Media = &media
				result.Found++
			}
		}
		result.Entries = append(result.Entries, entry)
	}
	s.withIndexSeq(w, r, source)
	s.json(w, 200, result)
}
