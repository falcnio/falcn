package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/freshness"
	"github.com/falcnio/falcn/libs/money"
	"github.com/falcnio/falcn/libs/tonapi"
)

// Phase 1 v0 items API (plan section 11, Appendix A subset). Only fields the
// projection actually stores are exposed; listings, media, offers, value
// estimates and derived scores are deferred until their projections exist
// and are never fabricated here.

var ErrNotFound = errors.New("not found")

type CollectionDetail struct {
	ID            string         `json:"id"`
	GiftID        string         `json:"gift_id"`
	SlugPrefix    *string        `json:"slug_prefix"`
	Title         *string        `json:"title"`
	Issued        *uint32        `json:"issued"`
	Total         *uint32        `json:"total"`
	TONCollection *string        `json:"ton_collection"`
	ListedCount   int            `json:"listed_count"`
	Floors        []ListingFloor `json:"floors"`
}

// Freshness targets (plan 13.1/13.5): Telegram-market listing changes
// p95 <= 15s; hot item ownership <= 60s. Ages beyond 5x target are stale.
// These label snapshot data honestly instead of presenting it as live.
const (
	itemFreshnessTarget    = 60 * time.Second
	listingFreshnessTarget = 15 * time.Second
)

// assessFreshness classifies one observation time with libs/freshness.
// Errors (future timestamps) degrade to an unavailable field, never fresh.
func assessFreshness(now, observed time.Time, target time.Duration) *freshness.Field {
	field, _ := freshness.Assess(now, observed, target, "projection", true)
	return &field
}

// ListingDetail is one active listing. Price is exact money (minor units in
// storage, decimal string on the wire). USD is a separate reference quote.
type ListingDetail struct {
	USDQuote
	confirmedAt time.Time
	Market      string       `json:"market"`
	Price       money.Amount `json:"price"`
	// Price2 is the second observed price of the same listing
	// (dual-currency Telegram listings); nil for single-currency.
	Price2         *money.Amount    `json:"price_2"`
	ListedAt       time.Time        `json:"listed_at"`
	PriceChangedAt time.Time        `json:"price_changed_at"`
	Freshness      *freshness.Field `json:"freshness,omitempty"`
	IsStale        bool             `json:"is_stale"`
}

// ListingFloor is the cheapest active listing for one currency basis.
type ListingFloor struct {
	USDQuote
	Market string       `json:"market"`
	Price  money.Amount `json:"price"`
}

type AttributeDetail struct {
	Name              string            `json:"name"`
	Rarity            RarityDetail      `json:"rarity"`
	Colors            map[string]string `json:"colors,omitempty"`
	BackdropID        *uint32           `json:"backdrop_id,omitempty"`
	DocumentID        *string           `json:"document_id,omitempty"`
	EmpiricalPermille *float64          `json:"empirical_permille,omitempty"`
}

type RarityDetail struct {
	Permille *uint16 `json:"permille"`
	Tier     *string `json:"tier"`
}

type ItemAttributes struct {
	Model    AttributeDetail `json:"model"`
	Pattern  AttributeDetail `json:"pattern"`
	Backdrop AttributeDetail `json:"backdrop"`
}

type ItemOwner struct {
	Kind   string  `json:"kind"`
	Wallet *string `json:"wallet"`
	// Label is the public name of the wallet, IsContract says the holder is a
	// smart contract rather than a wallet, and CheckedAt is the last completed
	// comparison of this collection's holders with the chain.
	Label      *string    `json:"label,omitempty"`
	IsContract *bool      `json:"is_contract,omitempty"`
	CheckedAt  *time.Time `json:"checked_at,omitempty"`
}

type ItemFlags struct {
	OnChain  bool `json:"on_chain"`
	Hosted   bool `json:"hosted"`
	Crafted  bool `json:"crafted"`
	Burned   bool `json:"burned"`
	HasTheme bool `json:"has_theme"`
}

// MediaHotlink exposes upstream composed renders (ADR 0035): hotlink mode
// only until licensing clears. Nothing is mirrored or transformed.
type MediaHotlink struct {
	Status    string `json:"status"`
	PosterURL string `json:"poster_url"`
	LottieURL string `json:"lottie_url"`
	Credit    string `json:"credit"`
}

func hotlinkMedia(slug string) MediaHotlink {
	lower := strings.ToLower(slug)
	return MediaHotlink{
		Status:    "hotlink",
		PosterURL: "https://nft.fragment.com/gift/" + lower + ".webp",
		LottieURL: "https://nft.fragment.com/gift/" + lower + ".lottie.json",
		Credit:    "Gift artwork © Telegram and issuers",
	}
}

type ItemDetail struct {
	AssetType     string           `json:"asset_type"`
	Slug          string           `json:"slug"`
	ID            uint32           `json:"id"`
	Num           uint32           `json:"num"`
	Collection    CollectionDetail `json:"collection"`
	Attributes    ItemAttributes   `json:"attributes"`
	Owner         ItemOwner        `json:"owner"`
	State         string           `json:"state"`
	NFTAddress    *string          `json:"nft_address"`
	Flags         ItemFlags        `json:"flags"`
	Media         *MediaHotlink    `json:"media"`
	Listings      []ListingDetail  `json:"listings"`
	OfferMinStars *string          `json:"offer_min_stars"`
	Seq           uint64           `json:"seq"`
	CheckedAt     time.Time        `json:"checked_at"`
	UpdatedAt     time.Time        `json:"updated_at"`
	Freshness     *freshness.Field `json:"freshness,omitempty"`
}

type ItemSummary struct {
	Offers   []ItemOffer `json:"offers,omitempty"`
	Slug     string      `json:"slug"`
	ID       uint32      `json:"id"`
	Num      uint32      `json:"num"`
	GiftID   string      `json:"gift_id"`
	Model    string      `json:"model"`
	Pattern  string      `json:"pattern"`
	Backdrop string      `json:"backdrop"`
}

type ItemOffer struct {
	USDQuote
	Market     string        `json:"market"`
	Price      money.Amount  `json:"price"`
	Price2     *money.Amount `json:"price_2,omitempty"`
	ObservedAt time.Time     `json:"observed_at"`
	IsStale    bool          `json:"is_stale"`
}

type ItemPage struct {
	indexSeq   *uint64
	Items      []ItemSummary `json:"items"`
	NextCursor *string       `json:"next_cursor"`
}

type CollectionPage struct {
	Collections []CollectionDetail `json:"collections"`
	NextCursor  *string            `json:"next_cursor"`
}

// ItemQuery is the v0 URL-shorthand subset (plan section 9.3): exact/in-list
// categorical filters plus keyset cursor pagination. Listing filters are
// rejected by the handler until a listing projection exists.
type ItemQuery struct {
	CollectionGiftID *int64
	Models           []string
	Patterns         []string
	Backdrops        []string
	Listed           *bool
	MarketIDs        []int
	CursorGiftID     *int64
	CursorNum        *uint32
	Limit            int
	IncludeOffers    bool
	// OwnerWallet is a raw TON address.
	OwnerWallet *string
}

// ItemSource reads projected catalog/item state.
type ItemSource interface {
	ExtraSource
	Ready(context.Context) error
	Collection(context.Context, string) (CollectionDetail, error)
	Collections(context.Context, *int64, int) (CollectionPage, error)
	Item(context.Context, string) (ItemDetail, error)
	Items(context.Context, ItemQuery) (ItemPage, error)
	Search(context.Context, SearchQuery) (SearchResult, error)
	IndexSeq(context.Context) (uint64, error)
}

func (s *Server) itemsSource() (ItemSource, bool) {
	if s.options.Items == nil {
		return nil, false
	}
	return s.options.Items, true
}

func (s *Server) withIndexSeq(w http.ResponseWriter, r *http.Request, source ItemSource) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if seq, err := source.IndexSeq(ctx); err == nil {
		w.Header().Set("Falcn-Index-Seq", strconv.FormatUint(seq, 10))
	}
}

func (s *Server) collectionDetail(w http.ResponseWriter, r *http.Request) {
	source, ok := s.itemsSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	id := r.PathValue("id")
	collection, err := source.Collection(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		s.problem(w, 404, "COLLECTION_NOT_FOUND", "Collection not found.")
		return
	}
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Collection projection is unavailable.")
		return
	}
	s.withIndexSeq(w, r, source)
	s.giftRates(r).floors(collection.Floors)
	s.json(w, 200, collection)
}

func (s *Server) collectionsList(w http.ResponseWriter, r *http.Request) {
	source, ok := s.itemsSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	values := r.URL.Query()
	term := strings.TrimSpace(values.Get("q"))
	listed := values.Get("listed")
	if len([]rune(term)) > 256 || (listed != "" && listed != "true" && listed != "false") {
		s.problem(w, 400, "VALIDATION_FAILED", "Invalid catalog filter.")
		return
	}
	if term != "" || listed == "true" {
		s.filteredCollections(w, r, source, term, listed == "true")
		return
	}
	limit, cursorGift, valid := s.parseLimitCursor(w, r)
	if !valid {
		return
	}
	page, err := source.Collections(r.Context(), cursorGift, limit)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Collection projection is unavailable.")
		return
	}
	s.withIndexSeq(w, r, source)
	s.giftRates(r).collections(page.Collections)
	s.json(w, 200, page)
}

func (s *Server) itemDetail(w http.ResponseWriter, r *http.Request) {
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
	s.withIndexSeq(w, r, source)
	s.giftRates(r).detail(&item)
	s.json(w, 200, item)
}

var allowedItemParams = map[string]bool{
	"collection": true, "model": true, "pattern": true, "backdrop": true,
	"listed": true, "market": true, "limit": true, "cursor": true, "offers": true, "owner_wallet": true,
}

var marketIDsByName = map[string]int{
	"telegram": 1, "fragment": 2, "getgems": 3, "mrkt": 4, "portals": 5, "tonnel": 6,
}

func (s *Server) itemsList(w http.ResponseWriter, r *http.Request) {
	source, ok := s.itemsSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	values := r.URL.Query()
	for key := range values {
		if !allowedItemParams[key] {
			s.problem(w, 400, "VALIDATION_FAILED", "Unsupported query parameter for the v0 items filter.")
			return
		}
	}
	limit, _, valid := s.parseLimitCursor(w, r)
	if !valid {
		return
	}
	query := ItemQuery{Limit: limit, IncludeOffers: values.Get("offers") == "true"}
	if raw := values.Get("offers"); raw != "" && raw != "true" && raw != "false" {
		s.problem(w, 400, "VALIDATION_FAILED", "Invalid offers flag.")
		return
	}
	if raw := values.Get("collection"); raw != "" {
		collection, err := resolveCollection(r.Context(), source, raw)
		if errors.Is(err, ErrNotFound) {
			s.problem(w, 404, "COLLECTION_NOT_FOUND", "Collection not found.")
			return
		}
		if err != nil {
			s.problem(w, 503, "SOURCE_UNAVAILABLE", "Collection projection is unavailable.")
			return
		}
		giftID, err := strconv.ParseInt(collection.GiftID, 10, 64)
		if err != nil {
			s.problem(w, 503, "SOURCE_UNAVAILABLE", "Collection projection is unavailable.")
			return
		}
		query.CollectionGiftID = &giftID
	}
	if values.Has("owner_wallet") {
		wallet, err := tonapi.NormalizeAddress(values.Get("owner_wallet"))
		if err != nil {
			s.problem(w, 400, "VALIDATION_FAILED", "owner_wallet must be a TON address.")
			return
		}
		query.OwnerWallet = &wallet
	}
	var validValues bool
	if query.Models, validValues = parseInList(w, values.Get("model")); !validValues {
		s.problem(w, 400, "VALIDATION_FAILED", "Invalid model filter.")
		return
	}
	if query.Patterns, validValues = parseInList(w, values.Get("pattern")); !validValues {
		s.problem(w, 400, "VALIDATION_FAILED", "Invalid pattern filter.")
		return
	}
	if query.Backdrops, validValues = parseInList(w, values.Get("backdrop")); !validValues {
		s.problem(w, 400, "VALIDATION_FAILED", "Invalid backdrop filter.")
		return
	}
	if raw := values.Get("listed"); raw != "" {
		switch raw {
		case "true":
			v := true
			query.Listed = &v
		case "false":
			v := false
			query.Listed = &v
		default:
			s.problem(w, 400, "VALIDATION_FAILED", "listed must be true or false.")
			return
		}
	}
	if raw := values.Get("market"); raw != "" {
		names, validValues := parseInList(w, raw)
		if !validValues {
			s.problem(w, 400, "VALIDATION_FAILED", "Invalid market filter.")
			return
		}
		for _, name := range names {
			if !events.KnownListingMarkets[name] {
				s.problem(w, 400, "VALIDATION_FAILED", "Unknown market in filter.")
				return
			}
			query.MarketIDs = append(query.MarketIDs, marketIDsByName[name])
		}
	}
	if raw := values.Get("cursor"); raw != "" {
		giftID, num, err := decodeCursor(raw)
		if err != nil {
			s.problem(w, 400, "VALIDATION_FAILED", "Invalid cursor.")
			return
		}
		query.CursorGiftID = &giftID
		query.CursorNum = &num
	}
	page, err := source.Items(r.Context(), query)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is unavailable.")
		return
	}
	if page.indexSeq != nil {
		w.Header().Set("Falcn-Index-Seq", strconv.FormatUint(*page.indexSeq, 10))
	} else {
		s.withIndexSeq(w, r, source)
	}
	s.giftRates(r).items(page.Items)
	s.json(w, 200, page)
}

func parseInList(w http.ResponseWriter, raw string) ([]string, bool) {
	if raw == "" {
		return nil, true
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, false
		}
		out = append(out, part)
	}
	if len(out) > 500 {
		return nil, false
	}
	_ = w
	return out, true
}

func (s *Server) parseLimitCursor(w http.ResponseWriter, r *http.Request) (int, *int64, bool) {
	limit, valid := s.parseLimit(w, r)
	if !valid {
		return 0, nil, false
	}
	var cursorGift *int64
	if raw := r.URL.Query().Get("cursor"); raw != "" {
		giftID, _, err := decodeCursor(raw)
		if err != nil {
			s.problem(w, 400, "VALIDATION_FAILED", "Invalid cursor.")
			return 0, nil, false
		}
		cursorGift = &giftID
	}
	return limit, cursorGift, true
}

func (s *Server) parseLimit(w http.ResponseWriter, r *http.Request) (int, bool) {
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			s.problem(w, 400, "VALIDATION_FAILED", "limit must be between 1 and 200.")
			return 0, false
		}
		limit = parsed
	}
	return limit, true
}

func encodeCursor(giftID int64, num uint32) string {
	data, _ := json.Marshal([2]any{giftID, num})
	return base64.RawURLEncoding.EncodeToString(data)
}

func decodeCursor(raw string) (int64, uint32, error) {
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return 0, 0, err
	}
	var pair [2]json.RawMessage
	if err := json.Unmarshal(data, &pair); err != nil {
		return 0, 0, err
	}
	var giftID int64
	var num uint32
	if err := json.Unmarshal(pair[0], &giftID); err != nil {
		return 0, 0, err
	}
	if err := json.Unmarshal(pair[1], &num); err != nil {
		return 0, 0, err
	}
	if giftID <= 0 || num == 0 {
		return 0, 0, errors.New("invalid cursor values")
	}
	return giftID, num, nil
}
