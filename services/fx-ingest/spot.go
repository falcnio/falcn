package fxingest

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/falcnio/falcn/libs/money"
)

const (
	binanceURL = "https://data-api.binance.vision/api/v3/ticker/bookTicker?symbol=GRAMUSDT"
	krakenURL  = "https://api.kraken.com/0/public/Ticker?pair=TONUSD%2CUSDTUSD"
	krakenUSDT = "kraken-usdtusd"
	krakenGram = "kraken-tonusd"
	crossGram  = "binance-gramusdt-kraken-usdtusd"
)

// Runner calls Fetch sequentially. A venue's backoff only pauses its own requests.
type SpotSource struct {
	binance, kraken spotEndpoint
	connected       bool
}

type spotEndpoint struct {
	feed    *HTTPFeedSource
	retryAt time.Time
}

func NewSpotSource(cfg HTTPFeedConfig) (*SpotSource, error) {
	if cfg.AuthHeader != "" || cfg.AuthValue != "" {
		return nil, ErrFeedConfig
	}
	binance, err := NewHTTPFeedSource(binanceURL, cfg)
	if err != nil {
		return nil, err
	}
	kraken, err := NewHTTPFeedSource(krakenURL, cfg)
	if err != nil {
		return nil, err
	}
	return &SpotSource{binance: spotEndpoint{feed: binance}, kraken: spotEndpoint{feed: kraken}}, nil
}

// Use the older of the HTTP Date and the cache age estimate. Never stamp
// a cached response with the request time or count its age twice.
func observedAt(header http.Header, now time.Time) (time.Time, error) {
	date, err := http.ParseTime(header.Get("Date"))
	if err != nil || date.After(now.Add(2*time.Second)) {
		return time.Time{}, ErrFeedInvalid
	}
	at := now.UTC()
	if raw := header.Get("Age"); raw != "" {
		age, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || age > 1 {
			return time.Time{}, ErrFeedInvalid
		}
		if age > 0 {
			at = at.Truncate(time.Second).Add(-time.Duration(age) * time.Second)
		}
	}
	if date.Before(at) {
		at = date
	}
	if now.Sub(at) > 2*time.Second {
		return time.Time{}, ErrFeedInvalid
	}
	return at, nil
}

func (e *spotEndpoint) fetch(ctx context.Context) ([]byte, time.Time, error) {
	if time.Now().Before(e.retryAt) {
		return nil, time.Time{}, ErrFeedStatus
	}
	body, header, err := e.feed.read(ctx)
	now := time.Now()
	if err != nil {
		if errors.Is(err, ErrFeedStatus) {
			e.retryAt = now.Add(time.Minute)
			if seconds, err := strconv.ParseInt(header.Get("Retry-After"), 10, 32); err == nil && seconds > 0 {
				e.retryAt = now.Add(time.Duration(seconds) * time.Second)
			} else if until, err := http.ParseTime(header.Get("Retry-After")); err == nil && until.After(now) {
				e.retryAt = until
			}
		}
		return nil, time.Time{}, err
	}
	at, err := observedAt(header, now)
	return body, at, err
}

var decimalQuote = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,18})?$`)

func midpoint(bid, ask string) *big.Rat {
	if !decimalQuote.MatchString(bid) || !decimalQuote.MatchString(ask) {
		return nil
	}
	b, _ := new(big.Rat).SetString(bid)
	a, _ := new(big.Rat).SetString(ask)
	if b.Sign() <= 0 || a.Cmp(b) < 0 {
		return nil
	}
	return new(big.Rat).Quo(new(big.Rat).Add(b, a), big.NewRat(2, 1))
}

type krakenBook struct {
	Bid []string `json:"b"`
	Ask []string `json:"a"`
}

func (book krakenBook) midpoint() *big.Rat {
	if len(book.Bid) == 0 || len(book.Ask) == 0 {
		return nil
	}
	return midpoint(book.Bid[0], book.Ask[0])
}

func binanceMidpoint(data []byte) *big.Rat {
	var book struct {
		Symbol string `json:"symbol"`
		Bid    string `json:"bidPrice"`
		Ask    string `json:"askPrice"`
	}
	if json.Unmarshal(data, &book) != nil || book.Symbol != "GRAMUSDT" {
		return nil
	}
	return midpoint(book.Bid, book.Ask)
}

// Fetch records a bounded observation, not a trade time. The first call opens
// the connections before observing: otherwise one venue's DNS and TLS setup
// ages the other venue's quote past the limit, and a one-shot process loses
// GRAM although both feeds are healthy.
func (s *SpotSource) Fetch(ctx context.Context) ([]Tick, error) {
	if !s.connected {
		s.connected = true
		// Discarded: only the observation below can be published.
		_, _ = s.observe(ctx)
	}
	return s.observe(ctx)
}

// Kraken supplies both USD books together. An absent cross never promotes a
// lone GRAM quote.
func (s *SpotSource) observe(ctx context.Context) ([]Tick, error) {
	type observation struct {
		value *big.Rat
		at    time.Time
	}
	binance := make(chan observation, 1)
	go func() {
		data, at, err := s.binance.fetch(ctx)
		if err != nil {
			binance <- observation{}
			return
		}
		binance <- observation{binanceMidpoint(data), at}
	}()
	data, krakenAt, err := s.kraken.fetch(ctx)
	cross := <-binance
	if err != nil {
		return nil, err
	}
	var response struct {
		Errors []string              `json:"error"`
		Books  map[string]krakenBook `json:"result"`
	}
	if json.Unmarshal(data, &response) != nil || len(response.Errors) != 0 {
		return nil, ErrFeedInvalid
	}
	usdt := response.Books["USDTZUSD"].midpoint()
	if usdt == nil {
		return nil, ErrFeedInvalid
	}
	usd, err := money.NewFxRate("USDT", money.MicroDollars(usdt), krakenAt, krakenUSDT)
	if err != nil {
		return nil, ErrFeedInvalid
	}
	usd.USDExact = money.ExactDecimal(usdt)
	ticks := []Tick{usd}
	direct := response.Books["TONUSD"].midpoint()
	// The older leg bounds the cross. A repeated timestamp is deduplicated
	// by the existing (currency, observed_at) key in fx_ticks.
	gramAt := krakenAt
	if cross.at.Before(gramAt) {
		gramAt = cross.at
	}
	if cross.value == nil || direct == nil || time.Since(gramAt) > 2*time.Second {
		return ticks, nil
	}
	// Preserve the exact product alongside the rounded microdollar rate. Both GRAM paths use the same Kraken book.
	for _, quote := range []struct {
		value  *big.Rat
		source string
	}{{direct, krakenGram}, {new(big.Rat).Mul(cross.value, usdt), crossGram}} {
		tick, err := money.NewFxRate("GRAM", money.MicroDollars(quote.value), gramAt, quote.source)
		if err != nil {
			return ticks, nil
		}
		tick.USDExact = money.ExactDecimal(quote.value)
		ticks = append(ticks, tick)
	}
	return ticks, nil
}
