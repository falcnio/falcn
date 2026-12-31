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

func (e *spotEndpoint) fetch(ctx context.Context) ([]byte, error) {
	if time.Now().Before(e.retryAt) {
		return nil, ErrFeedStatus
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
		return nil, err
	}
	// REST snapshots lack trade timestamps. Reject cached or delayed responses.
	date, err := http.ParseTime(header.Get("Date"))
	if err != nil || now.Sub(date) > 5*time.Second || date.Sub(now) > 2*time.Second {
		return nil, ErrFeedInvalid
	}
	if age := header.Get("Age"); age != "" && age != "0" {
		return nil, ErrFeedInvalid
	}
	return body, nil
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

// Fetch records a bounded observation, not a trade time. Kraken supplies both
// USD books together. An absent cross never promotes a lone GRAM quote.
func (s *SpotSource) Fetch(ctx context.Context) ([]Tick, error) {
	start := time.Now()
	binance := make(chan *big.Rat, 1)
	go func() {
		data, err := s.binance.fetch(ctx)
		if err != nil {
			binance <- nil
			return
		}
		binance <- binanceMidpoint(data)
	}()
	data, err := s.kraken.fetch(ctx)
	krakenAt := time.Now()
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
	ticks := []Tick{usd}
	direct := response.Books["TONUSD"].midpoint()
	if cross == nil || direct == nil || time.Since(start) > 2*time.Second {
		return ticks, nil
	}
	// Round once, after multiplying. Both GRAM paths use the same Kraken book.
	for _, quote := range []struct {
		value  *big.Rat
		source string
	}{{direct, krakenGram}, {new(big.Rat).Mul(cross, usdt), crossGram}} {
		tick, err := money.NewFxRate("GRAM", money.MicroDollars(quote.value), krakenAt, quote.source)
		if err != nil {
			return ticks, nil
		}
		ticks = append(ticks, tick)
	}
	return ticks, nil
}
