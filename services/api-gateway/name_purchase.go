package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/falcnio/falcn/libs/money"
)

// NamePurchase is when and for how much a collectible was last bought, as
// Telegram reports it (fragment.getCollectibleInfo, plan section 6.6). It is
// read on demand, held only in memory and carries no identities.
type NamePurchase struct {
	Kind        string        `json:"kind"`
	Value       string        `json:"value"`
	PurchasedAt time.Time     `json:"purchased_at"`
	Price       money.Amount  `json:"price"`
	Fiat        *money.Amount `json:"fiat,omitempty"`
	ObservedAt  time.Time     `json:"observed_at"`
}

// workerPurchase is the host worker's reply; amounts are minor units.
type workerPurchase struct {
	Found          bool      `json:"found"`
	PurchasedAt    time.Time `json:"purchased_at"`
	Currency       string    `json:"currency"`
	Amount         string    `json:"amount"`
	CryptoCurrency string    `json:"crypto_currency"`
	CryptoAmount   string    `json:"crypto_amount"`
}

func (w workerPurchase) purchase(kind, value string, now time.Time) (NamePurchase, error) {
	if w.PurchasedAt.IsZero() || w.PurchasedAt.After(now.Add(time.Minute)) {
		return NamePurchase{}, errors.New("invalid purchase date")
	}
	price, err := money.FromMinor(w.CryptoCurrency, w.CryptoAmount)
	if err != nil || price.Currency() != money.Gram {
		return NamePurchase{}, errors.New("unsupported purchase amount")
	}
	result := NamePurchase{Kind: kind, Value: value, PurchasedAt: w.PurchasedAt.UTC(), Price: price, ObservedAt: now.UTC()}
	// Telegram counts dollars in cents and this API in millionths. Other
	// fiat currencies have their own scales, so they are left out.
	if w.Currency == "USD" && w.Amount != "" && w.Amount != "0" {
		if fiat, err := money.FromMinor("USD", w.Amount+"0000"); err == nil {
			result.Fiat = &fiat
		}
	}
	return result, nil
}

const purchaseCacheLimit = 5000

type purchaseEntry struct {
	value   *NamePurchase // nil records that Telegram had nothing to show
	expires time.Time
}

type purchaseCache struct {
	mu      sync.Mutex
	entries map[string]purchaseEntry
}

func (c *purchaseCache) get(key string, now time.Time) (purchaseEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	return entry, ok && now.Before(entry.expires)
}

func (c *purchaseCache) put(key string, value *NamePurchase, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= purchaseCacheLimit {
		c.entries = map[string]purchaseEntry{}
	}
	ttl := 6 * time.Hour
	if value == nil {
		ttl = time.Hour
	}
	c.entries[key] = purchaseEntry{value: value, expires: now.Add(ttl)}
}

func (t *TelegramRefresh) lookup(ctx context.Context, kind, value string) (workerPurchase, error) {
	var reply workerPurchase
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", t.socket)
	if err != nil {
		return reply, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if err := json.NewEncoder(conn).Encode(map[string]string{"collectible": kind, "value": value}); err != nil {
		return reply, err
	}
	decoder := json.NewDecoder(io.LimitReader(conn, 4096))
	decoder.DisallowUnknownFields()
	err = decoder.Decode(&reply)
	return reply, err
}

func (s *Server) namePurchase(w http.ResponseWriter, r *http.Request) {
	kind, raw := "username", r.PathValue("username")
	if strings.HasPrefix(r.URL.Path, "/v1/numbers/") {
		kind, raw = "number", r.PathValue("number")
	}
	value, err := normalizeNameValue(kind, raw)
	if err != nil {
		s.problem(w, 400, "VALIDATION_FAILED", "Invalid name value.")
		return
	}
	source, ok := s.nameSource()
	refresh := s.options.TelegramRefresh
	if !ok || refresh == nil || len(s.keyDigests) == 0 {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Purchase details are unavailable.")
		return
	}
	// Only names this index already holds may spend the account's budget.
	if _, err := source.Name(r.Context(), kind, value); errors.Is(err, ErrNotFound) {
		s.problem(w, 404, "NAME_NOT_FOUND", "Name not found.")
		return
	} else if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Name projection is unavailable.")
		return
	}
	key, now := kind+":"+value, time.Now()
	entry, cached := refresh.purchases.get(key, now)
	if !cached {
		select {
		case refresh.slots <- struct{}{}:
			defer func() { <-refresh.slots }()
		default:
			w.Header().Set("Retry-After", "2")
			s.problem(w, 429, "RATE_LIMITED", "Purchase lookups are busy.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		reply, err := refresh.lookup(ctx, kind, value)
		if err != nil {
			s.problem(w, 503, "SOURCE_UNAVAILABLE", "Could not read purchase details.")
			return
		}
		if reply.Found {
			purchase, err := reply.purchase(kind, value, now)
			if err != nil {
				s.problem(w, 503, "SOURCE_UNAVAILABLE", "Could not read purchase details.")
				return
			}
			entry.value = &purchase
		}
		refresh.purchases.put(key, entry.value, now)
	}
	if entry.value == nil {
		s.problem(w, 404, "PURCHASE_NOT_AVAILABLE", "Telegram shows no purchase details for this name.")
		return
	}
	s.json(w, 200, entry.value)
}
