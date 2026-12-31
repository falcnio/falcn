package gateway

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestWorkerPurchaseKeepsExactAmounts(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	reply := workerPurchase{Found: true, PurchasedAt: now.Add(-time.Hour), Currency: "USD", Amount: "704", CryptoCurrency: "TON", CryptoAmount: "10000000000"}
	purchase, err := reply.purchase("username", "fixtureuser", now)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(purchase)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"price":{"currency":"GRAM","amount":"10.000000000"}`, `"fiat":{"currency":"USD","amount":"7.040000"}`} {
		if !strings.Contains(string(body), want) {
			t.Fatalf("missing %s in %s", want, body)
		}
	}
	reply.Currency = "EUR"
	if other, err := reply.purchase("username", "fixtureuser", now); err != nil || other.Fiat != nil {
		t.Fatalf("unknown fiat scale must be omitted: %+v %v", other.Fiat, err)
	}
	for name, bad := range map[string]func(*workerPurchase){
		"future date":    func(p *workerPurchase) { p.PurchasedAt = now.Add(time.Hour) },
		"missing date":   func(p *workerPurchase) { p.PurchasedAt = time.Time{} },
		"other currency": func(p *workerPurchase) { p.CryptoCurrency = "BTC" },
		"not digits":     func(p *workerPurchase) { p.CryptoAmount = "1.5" },
	} {
		broken := reply
		bad(&broken)
		if _, err := broken.purchase("username", "fixtureuser", now); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestPurchaseCacheExpires(t *testing.T) {
	var cache purchaseCache
	now := time.Now()
	cache.put("username:a", nil, now)
	if entry, ok := cache.get("username:a", now.Add(time.Minute)); !ok || entry.value != nil {
		t.Fatal("a missing purchase should be remembered")
	}
	if _, ok := cache.get("username:a", now.Add(2*time.Hour)); ok {
		t.Fatal("a missing purchase must be asked again later")
	}
}
