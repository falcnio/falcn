package gateway

import (
	"context"
	"net/http"
	"time"

	"github.com/falcnio/falcn/libs/money"
)

// USDQuote is a read-time valuation, separate from the event-time USD
// projection used for search ordering. Only the GRAM leg is converted.
type USDQuote struct {
	PriceUSD  string  `json:"price_usd,omitempty"`
	Price2USD string  `json:"price_2_usd,omitempty"`
	USDRate   *FxTick `json:"usd_rate,omitempty"`
}

// The first GRAM price in a response triggers a single bounded FX lookup.
// A missing, future, stale or failing feed leaves the native prices usable.
type giftRates struct {
	server  *Server
	ctx     context.Context
	checked bool
	gram    money.FxRate
	tick    *FxTick
}

func (s *Server) giftRates(r *http.Request) *giftRates {
	return &giftRates{server: s, ctx: r.Context()}
}

func (g *giftRates) load() {
	g.checked = true
	source, ok := g.server.fxSource()
	if !ok {
		return
	}
	now := g.server.options.Now().UTC()
	ctx, cancel := context.WithTimeout(g.ctx, 250*time.Millisecond)
	defer cancel()
	rates, err := source.LatestTicks(ctx, []money.Currency{money.Gram}, now)
	if err != nil {
		return
	}
	for _, rate := range rates {
		if rate.Currency != money.Gram || rate.ObservedAt.After(now) || now.Sub(rate.ObservedAt) > money.FxFreshnessTTL {
			continue
		}
		valid, err := rate.Validated()
		if err != nil || !valid.ObservedAt.After(g.gram.ObservedAt) {
			continue
		}
		g.gram = valid
		g.tick = &FxTick{Currency: string(money.Gram), UsdMicroPerMajorUnit: valid.UsdMicroPerMajorUnit,
			USDPerMajorUnit: valid.Decimal(), Source: valid.Source, ObservedAt: valid.ObservedAt.UTC()}
	}
}

func (g *giftRates) quote(price money.Amount, second *money.Amount) USDQuote {
	if price.Currency() != money.Gram && (second == nil || second.Currency() != money.Gram) {
		return USDQuote{}
	}
	if !g.checked {
		g.load()
	}
	if g.tick == nil {
		return USDQuote{}
	}
	quote := USDQuote{PriceUSD: g.gram.QuoteUSD(price), USDRate: g.tick}
	if second != nil {
		quote.Price2USD = g.gram.QuoteUSD(*second)
	}
	return quote
}

func (g *giftRates) floors(floors []ListingFloor) {
	for i := range floors {
		floors[i].USDQuote = g.quote(floors[i].Price, nil)
	}
}

func (g *giftRates) collections(collections []CollectionDetail) {
	for _, collection := range collections {
		g.floors(collection.Floors)
	}
}

func (g *giftRates) items(items []ItemSummary) {
	for _, item := range items {
		g.offers(item.Offers)
	}
}

func (g *giftRates) offers(offers []ItemOffer) {
	for i := range offers {
		offer := &offers[i]
		offer.USDQuote = g.quote(offer.Price, offer.Price2)
	}
}

func (g *giftRates) detail(item *ItemDetail) {
	g.floors(item.Collection.Floors)
	for i := range item.Listings {
		listing := &item.Listings[i]
		listing.USDQuote = g.quote(listing.Price, listing.Price2)
	}
}
