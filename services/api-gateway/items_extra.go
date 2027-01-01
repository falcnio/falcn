package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Phase 1 v0 extra item endpoints (plan section 11): collection attributes
// with counts/floors, batchGet, and per-item event history from the durable
// log. All read projected state only; nothing is fabricated.

type AttributeStat struct {
	Kind        string            `json:"kind"`
	Name        string            `json:"name"`
	Rarity      RarityDetail      `json:"rarity"`
	Colors      map[string]string `json:"colors,omitempty"`
	BackdropID  *uint32           `json:"backdrop_id,omitempty"`
	DocumentID  *string           `json:"document_id,omitempty"`
	ItemCount   int               `json:"item_count"`
	ListedCount int               `json:"listed_count"`
	// TelegramListedCount is the part of ListedCount listed on Telegram.
	TelegramListedCount int            `json:"telegram_listed_count"`
	Floors              []ListingFloor `json:"floors"`
	// Media is set for a model or pattern once its art has been copied.
	Media *MediaURLs `json:"media,omitempty"`
}

type CollectionAttributes struct {
	CollectionID string          `json:"collection_id"`
	Attributes   []AttributeStat `json:"attributes"`
}

type BatchGetEntry struct {
	Slug string      `json:"slug"`
	Item *ItemDetail `json:"item"`
}

type BatchGetResult struct {
	Requested int             `json:"requested"`
	Found     int             `json:"found"`
	Entries   []BatchGetEntry `json:"entries"`
}

type HistoryEvent struct {
	Seq        uint64          `json:"seq"`
	EventID    string          `json:"event_id"`
	EventType  string          `json:"event_type"`
	EventTime  time.Time       `json:"event_time"`
	IngestedAt time.Time       `json:"ingested_at"`
	Source     string          `json:"source"`
	Finality   string          `json:"finality"`
	Payload    json.RawMessage `json:"payload"`
}

type HistoryPage struct {
	Slug       string         `json:"slug"`
	Events     []HistoryEvent `json:"events"`
	NextCursor *string        `json:"next_cursor"`
}

// ExtraSource is implemented by the same backing store as ItemSource.
type ExtraSource interface {
	CollectionAttributes(context.Context, string, string) (CollectionAttributes, error)
	BatchGet(context.Context, []string) (BatchGetResult, error)
	History(context.Context, string, uint64, int) (HistoryPage, error)
}

func (s *Server) collectionAttributes(w http.ResponseWriter, r *http.Request) {
	source, ok := s.itemsSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	kind := r.URL.Query().Get("kind")
	switch kind {
	case "", "model", "pattern", "backdrop":
	default:
		s.problem(w, 400, "VALIDATION_FAILED", "kind must be model, pattern or backdrop.")
		return
	}
	result, err := source.CollectionAttributes(r.Context(), r.PathValue("id"), kind)
	if errors.Is(err, ErrNotFound) {
		s.problem(w, 404, "COLLECTION_NOT_FOUND", "Collection not found.")
		return
	}
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Collection projection is unavailable.")
		return
	}
	if s.media.dir != "" {
		media := s.media.traitMedia(strings.TrimPrefix(result.CollectionID, "gift-"))
		for i, stat := range result.Attributes {
			if urls, ok := media[[2]string{stat.Kind, stat.Name}]; ok {
				result.Attributes[i].Media = &urls
			}
		}
	}
	s.withIndexSeq(w, r, source)
	rates := s.giftRates(r)
	for _, attr := range result.Attributes {
		rates.floors(attr.Floors)
	}
	s.json(w, 200, result)
}

func (s *Server) itemsBatchGet(w http.ResponseWriter, r *http.Request) {
	source, ok := s.itemsSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	slugs := s.readItemSlugs(w, r)
	if slugs == nil {
		return
	}
	result, err := source.BatchGet(r.Context(), slugs)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is unavailable.")
		return
	}
	s.withIndexSeq(w, r, source)
	rates := s.giftRates(r)
	for _, entry := range result.Entries {
		if entry.Item != nil {
			rates.detail(entry.Item)
		}
	}
	s.json(w, 200, result)
}

func (s *Server) itemHistory(w http.ResponseWriter, r *http.Request) {
	source, ok := s.itemsSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	slug := r.PathValue("slug")
	if _, err := source.Item(r.Context(), slug); errors.Is(err, ErrNotFound) {
		s.problem(w, 404, "ITEM_NOT_FOUND", "Item not found.")
		return
	} else if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is unavailable.")
		return
	}
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			s.problem(w, 400, "VALIDATION_FAILED", "limit must be between 1 and 200.")
			return
		}
		limit = parsed
	}
	var afterSeq uint64
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			s.problem(w, 400, "VALIDATION_FAILED", "Invalid cursor.")
			return
		}
		afterSeq = parsed
	}
	page, err := source.History(r.Context(), slug, afterSeq, limit)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "History projection is unavailable.")
		return
	}
	s.withIndexSeq(w, r, source)
	s.json(w, 200, page)
}

func (s *Server) readItemSlugs(w http.ResponseWriter, r *http.Request) []string {
	var body struct {
		Slugs []string `json:"slugs"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || len(body.Slugs) == 0 || len(body.Slugs) > 500 {
		s.problem(w, 400, "VALIDATION_FAILED", "slugs must contain 1..500 entries.")
		return nil
	}
	for _, slug := range body.Slugs {
		if slug == "" || len(slug) > 256 {
			s.problem(w, 400, "VALIDATION_FAILED", "Invalid slug in batch.")
			return nil
		}
	}
	return body.Slugs
}

type ItemPrices struct {
	Slug   string      `json:"slug"`
	Offers []ItemOffer `json:"offers"`
}

type priceSource interface {
	Prices(context.Context, []string) ([]ItemPrices, error)
}

func (s *Server) itemPrices(w http.ResponseWriter, r *http.Request) {
	source, ok := s.options.Items.(priceSource)
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	slugs := s.readItemSlugs(w, r)
	if slugs == nil {
		return
	}
	items, err := source.Prices(r.Context(), slugs)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is unavailable.")
		return
	}
	s.withIndexSeq(w, r, s.options.Items)
	rates := s.giftRates(r)
	for _, item := range items {
		rates.offers(item.Offers)
	}
	s.json(w, 200, struct {
		Items []ItemPrices `json:"items"`
	}{Items: items})
}
