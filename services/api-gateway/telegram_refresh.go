package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/eventstore"
	"github.com/falcnio/falcn/libs/ids"
	"github.com/falcnio/falcn/libs/listingdiff"
	"github.com/falcnio/falcn/libs/money"
	"github.com/falcnio/falcn/libs/normalize"
	"github.com/falcnio/falcn/libs/sources"
	"github.com/lib/pq"
)

// The gateway only sees public, typed observations. The host worker owns
// the broker session, request pacing, flood waits and Telegram decoding.
type TelegramRefresh struct {
	source *DBItemSource
	store  *eventstore.Store
	socket string
	slots  chan struct{}

	purchases purchaseCache
}

func NewTelegramRefresh(source *DBItemSource, socket string) (*TelegramRefresh, error) {
	if !filepath.IsAbs(socket) {
		return nil, errors.New("absolute worker socket required")
	}
	store, err := eventstore.New(source.db)
	if err != nil {
		return nil, err
	}
	return &TelegramRefresh{source: source, store: store, socket: socket, slots: make(chan struct{}, 12)}, nil
}

type refreshRequest struct {
	Collection string   `json:"collection"`
	Model      []string `json:"model"`
	Pattern    []string `json:"pattern"`
	Backdrop   []string `json:"backdrop"`
	Limit      int      `json:"limit"`
}

type workerRequest struct {
	GiftID  string              `json:"gift_id"`
	Filters map[string][]string `json:"filters"`
	Limit   int                 `json:"limit"`
}

type workerPage struct {
	ObservedAt time.Time         `json:"observed_at"`
	Gifts      []sources.Gift    `json:"gifts"`
	Listings   []sources.Listing `json:"listings"`
	HasMore    bool              `json:"has_more"`
}

type verifiedPage struct {
	Items      []ItemSummary `json:"items"`
	ObservedAt time.Time     `json:"observed_at"`
	HasMore    bool          `json:"has_more"`
}

func (r refreshRequest) names() map[string][]string {
	return map[string][]string{"model": r.Model, "pattern": r.Pattern, "backdrop": r.Backdrop}
}

func (r refreshRequest) valid() bool {
	if strings.TrimSpace(r.Collection) == "" || len(r.Collection) > 256 || r.Limit < 1 || r.Limit > 50 {
		return false
	}
	for _, names := range r.names() {
		if len(names) > 32 {
			return false
		}
		for _, name := range names {
			if strings.TrimSpace(name) == "" || len(name) > 256 || strings.ContainsRune(name, 0) {
				return false
			}
		}
	}
	return true
}

func (s *Server) refreshTelegram(w http.ResponseWriter, r *http.Request) {
	var req refreshRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32768))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(&struct{}{}) != io.EOF || !req.valid() {
		s.problem(w, 400, "VALIDATION_FAILED", "Invalid Telegram resale filter.")
		return
	}
	refresh := s.options.TelegramRefresh
	if refresh == nil || len(s.keyDigests) == 0 {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Telegram resale checks are unavailable.")
		return
	}
	select {
	case refresh.slots <- struct{}{}:
		defer func() { <-refresh.slots }()
	default:
		w.Header().Set("Retry-After", "2")
		s.problem(w, 429, "RATE_LIMITED", "Telegram resale checks are busy.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 14*time.Second)
	defer cancel()
	collection, err := refresh.source.collectionIdentity(ctx, req.Collection)
	if errors.Is(err, ErrNotFound) {
		s.problem(w, 404, "COLLECTION_NOT_FOUND", "Collection not found.")
		return
	}
	if err == nil {
		var result verifiedPage
		result, err = refresh.check(ctx, collection, req)
		if err == nil {
			s.giftRates(r).items(result.Items)
			s.json(w, 200, result)
			return
		}
	}
	s.problem(w, 503, "SOURCE_UNAVAILABLE", "Could not verify this Telegram resale page.")
}

func (t *TelegramRefresh) resolve(ctx context.Context, giftID string, req refreshRequest) (workerRequest, error) {
	query := workerRequest{GiftID: giftID, Limit: req.Limit, Filters: map[string][]string{}}
	names := req.names()
	if len(req.Model)+len(req.Pattern)+len(req.Backdrop) == 0 {
		return query, nil
	}
	rows, err := t.source.db.QueryContext(ctx, `
		SELECT kind,name,CASE WHEN kind=3 THEN backdrop_id::text ELSE doc_id::text END
		FROM attributes WHERE gift_id=$1 AND ((kind=1 AND name=ANY($2)) OR
		(kind=2 AND name=ANY($3)) OR (kind=3 AND name=ANY($4)))`,
		giftID, pq.Array(req.Model), pq.Array(req.Pattern), pq.Array(req.Backdrop))
	if err != nil {
		return query, err
	}
	defer rows.Close()
	kinds := []string{"", "model", "pattern", "backdrop"}
	for rows.Next() {
		var kind int
		var name, id string
		if err := rows.Scan(&kind, &name, &id); err != nil {
			return query, err
		}
		if !slices.Contains(names[kinds[kind]], name) {
			return query, errInvalidPage
		}
		query.Filters[kinds[kind]] = append(query.Filters[kinds[kind]], id)
	}
	if err := rows.Err(); err != nil {
		return query, err
	}
	for kind, values := range names {
		slices.Sort(values)
		if len(slices.Compact(values)) != len(query.Filters[kind]) {
			return query, errInvalidPage
		}
		slices.Sort(query.Filters[kind])
		if len(slices.Compact(slices.Clone(query.Filters[kind]))) != len(query.Filters[kind]) {
			return query, errInvalidPage
		}
	}
	return query, nil
}

var errInvalidPage = errors.New("invalid Telegram resale page")

func (t *TelegramRefresh) read(ctx context.Context, query workerRequest) (workerPage, error) {
	var page workerPage
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", t.socket)
	if err != nil {
		return page, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if err := json.NewEncoder(conn).Encode(query); err != nil {
		return page, err
	}
	decoder := json.NewDecoder(io.LimitReader(conn, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&page); err != nil {
		return page, err
	}
	return page, nil
}

func (t *TelegramRefresh) check(ctx context.Context, collection CollectionDetail, req refreshRequest) (verifiedPage, error) {
	query, err := t.resolve(ctx, collection.GiftID, req)
	if err != nil {
		return verifiedPage{}, err
	}
	page, err := t.read(ctx, query)
	if err != nil {
		return verifiedPage{}, err
	}
	now := t.source.clock()
	result, err := page.verify(collection, req, now)
	if err != nil || len(result.Items) == 0 {
		return result, err
	}
	if err := t.publish(ctx, page, &result, now); err != nil {
		return verifiedPage{}, err
	}
	return result, nil
}

func (page workerPage) verify(collection CollectionDetail, req refreshRequest, now time.Time) (verifiedPage, error) {
	result := verifiedPage{Items: []ItemSummary{}, ObservedAt: page.ObservedAt, HasMore: page.HasMore}
	if page.Gifts == nil || page.Listings == nil || len(page.Gifts) != len(page.Listings) || len(page.Gifts) > req.Limit ||
		page.ObservedAt.IsZero() || page.ObservedAt.After(now) || now.Sub(page.ObservedAt) > listingFreshnessTarget ||
		(page.HasMore && len(page.Gifts) == 0) {
		return result, errInvalidPage
	}
	var last uint32
	for i, g := range page.Gifts {
		l := page.Listings[i]
		slug, err := ids.ParseGiftSlug(g.Slug)
		if err != nil || g.Validate(now) != nil || l.Validate(now) != nil || g.GiftID != collection.GiftID ||
			l.IsStale || l.MissedCount != 0 || g.Num != l.Num ||
			(collection.SlugPrefix != nil && slug.Prefix != *collection.SlugPrefix) || g.Num <= last || g.Burned ||
			l.GiftID != g.GiftID || l.Slug != g.Slug || l.Market != "telegram" || l.Source != "telegram" ||
			!l.ObservedAt.Equal(g.ObservedAt) || !l.ObservedAt.Equal(page.ObservedAt) || !matches(req.Model, g.Attributes.Model.Name) ||
			!matches(req.Pattern, g.Attributes.Pattern.Name) || !matches(req.Backdrop, g.Attributes.Backdrop.Name) {
			return result, errInvalidPage
		}
		last = g.Num
		price, err := money.FromMinor(l.Currency, l.PriceNative)
		if err != nil {
			return result, err
		}
		offer := ItemOffer{Market: l.Market, Price: price, ObservedAt: l.ObservedAt}
		if l.Currency2 != nil {
			second, err := money.FromMinor(*l.Currency2, *l.PriceNative2)
			if err != nil {
				return result, err
			}
			offer.Price2 = &second
		}
		result.Items = append(result.Items, ItemSummary{Slug: g.Slug, Num: g.Num, GiftID: g.GiftID,
			Model: g.Attributes.Model.Name, Pattern: g.Attributes.Pattern.Name, Backdrop: g.Attributes.Backdrop.Name,
			Offers: []ItemOffer{offer}})
	}
	return result, nil
}

func matches(names []string, name string) bool {
	return len(names) == 0 || slices.Contains(names, name)
}

// Only compare observed slugs. Missing rows in a filtered page are never
// delistings. Wait for the projector and check the actual rows, since a
// checkpoint can also advance past a quarantined event.
func (t *TelegramRefresh) publish(ctx context.Context, page workerPage, result *verifiedPage, now time.Time) error {
	slugs := make([]string, len(page.Gifts))
	for i, g := range page.Gifts {
		slugs[i] = g.Slug
	}
	previous, err := t.projected(ctx, page, slugs)
	if err != nil {
		return err
	}
	var batch []events.Event
	var before []sources.Listing
	for _, g := range page.Gifts {
		row, ok := previous[g.Slug]
		if !ok {
			origin := events.OriginUpgrade
			if g.Crafted {
				origin = events.OriginCraft
			}
			event, err := normalize.ItemMinted(g, origin, now)
			if err != nil {
				return err
			}
			batch = append(batch, event)
		} else if row.listing != nil {
			before = append(before, *row.listing)
		}
	}
	changes, err := listingdiff.Diff(before, page.Listings, now)
	if err != nil {
		return err
	}
	var seq uint64
	for _, event := range append(batch, changes...) {
		stored, _, err := t.store.Append(ctx, event, now)
		if err != nil {
			return err
		}
		seq = max(seq, stored.Seq)
	}
	if seq > 0 {
		for {
			current, err := t.source.IndexSeq(ctx)
			if err != nil {
				return err
			}
			if current >= seq {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
		previous, err = t.projected(ctx, page, slugs)
		if err != nil {
			return err
		}
	}
	for i, l := range page.Listings {
		row := previous[l.Slug]
		if row.listing == nil || row.listing.Currency != l.Currency || row.listing.PriceNative != l.PriceNative ||
			!sameOptional(row.listing.Currency2, l.Currency2) || !sameOptional(row.listing.PriceNative2, l.PriceNative2) {
			return errInvalidPage
		}
		result.Items[i].ID = row.id
	}
	return nil
}

func sameOptional(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

type projectedOffer struct {
	id      uint32
	listing *sources.Listing
}

func (t *TelegramRefresh) projected(ctx context.Context, page workerPage, slugs []string) (map[string]projectedOffer, error) {
	rows, err := t.source.db.QueryContext(ctx, `
		SELECT i.slug,i.item_id,i.num,l.currency,l.price_native::text,l.currency_2,l.price_native_2::text,
		l.listed_at,l.price_changed_at,l.confirmed_at
		FROM items i LEFT JOIN listings l ON l.item_id=i.item_id AND l.market=1 AND l.status=1
		WHERE i.gift_id=$1 AND i.slug=ANY($2)`, page.Gifts[0].GiftID, pq.Array(slugs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bySlug := map[string]projectedOffer{}
	for rows.Next() {
		var row projectedOffer
		var currency, currency2 *int
		var price, price2 *string
		var listed, changed, confirmed *time.Time
		var slug string
		var num uint32
		if err := rows.Scan(&slug, &row.id, &num, &currency, &price, &currency2, &price2, &listed, &changed, &confirmed); err != nil {
			return nil, err
		}
		if currency != nil {
			if price == nil || listed == nil || changed == nil || confirmed == nil || confirmed.After(page.ObservedAt) {
				return nil, errInvalidPage
			}
			row.listing = &sources.Listing{Meta: sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: *confirmed},
				GiftID: page.Gifts[0].GiftID, Slug: slug, Num: num, Market: "telegram", Currency: currencyName(*currency),
				PriceNative: *price, PriceNative2: price2, ListedAt: *listed, PriceChangedAt: *changed}
			if currency2 != nil {
				name := currencyName(*currency2)
				row.listing.Currency2 = &name
			}
		}
		bySlug[slug] = row
	}
	return bySlug, rows.Err()
}
