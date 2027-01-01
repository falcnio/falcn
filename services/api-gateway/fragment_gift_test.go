package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// The fixtures are synthetic pages in the layout seen on 2027-01-01.
func giftFixture(t *testing.T, name string) string {
	t.Helper()
	page, err := os.ReadFile("testdata/fragment_gift_" + name + ".html")
	if err != nil {
		t.Fatal(err)
	}
	return string(page)
}

func giftAddress(tag string) string {
	address := "EQFixtureGift" + tag
	return address + strings.Repeat("_", 48-len(address))
}

func TestParseFragmentGift(t *testing.T) {
	page, err := parseFragmentGift(giftFixture(t, "minted"), "fixturebloom-337")
	if err != nil {
		t.Fatal(err)
	}
	if page.Owner == nil || page.Owner.Address != giftAddress("Buyer") || page.SalePrice != nil || page.PurchasedAt != nil {
		t.Fatalf("summary: %+v", page)
	}
	// The summary says 1970; the history row has the time.
	if page.MintedAt == nil || page.MintedAt.Format(time.RFC3339) != "2026-06-29T10:36:40Z" {
		t.Fatalf("minted: %v", page.MintedAt)
	}
	history := page.Ownership
	if len(history) != 3 || page.MoreOwnership || !history[0].Transferred || history[0].Wallet.Address != giftAddress("Buyer") ||
		history[1].Wallet.Address != giftAddress("Market") || !history[2].Minted || history[2].Transferred || history[2].Wallet.Name != "fixture.ton" {
		t.Fatalf("history: %+v", history)
	}
	// A .t.me domain is a Telegram username, and the gifted line names a person.
	encoded, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"t.me", "fixtureuser", "Synthetic Recipient", "Gifted"} {
		if strings.Contains(string(encoded), private) {
			t.Fatalf("%q was read: %s", private, encoded)
		}
	}

	sold, err := parseFragmentGift(giftFixture(t, "sold"), "fixturebloom-100")
	if err != nil {
		t.Fatal(err)
	}
	if sold.SalePrice == nil || sold.SalePrice.Decimal() != "6791.000000000" || sold.PurchasedAt == nil || !sold.MoreOwnership {
		t.Fatalf("sold: %+v", sold)
	}
	// The history is cut off before the mint, and this page shows none.
	if sold.MintedAt != nil || len(sold.Ownership) != 5 || sold.Ownership[4].Price.Decimal() != "6791.000000000" || sold.Ownership[4].Transferred {
		t.Fatalf("cut history: %v %+v", sold.MintedAt, sold.Ownership)
	}
	// A cut off history may still have the mint in the summary.
	cut := strings.Replace(giftFixture(t, "sold"), `Purchased on <time datetime="2025-06-09`, `Minted on <time datetime="2025-01-24`, 1)
	if page, err := parseFragmentGift(cut, "fixturebloom-100"); err != nil || page.MintedAt == nil || page.MintedAt.Year() != 2025 {
		t.Fatalf("mint from the summary: %v %+v", err, page.MintedAt)
	}
}

func TestParseFragmentGiftRejectsAWrongOrChangedPage(t *testing.T) {
	page := giftFixture(t, "minted")
	for name, changed := range map[string][2]string{
		"another gift":           {page, "fixturebloom-33"},
		"not a gift page":        {"<html>maintenance</html>", "fixturebloom-337"},
		"no history section":     {strings.Replace(page, "Ownership History", "Owners", 1), "fixturebloom-337"},
		"history without times":  {strings.ReplaceAll(page, "<time datetime", "<span data-at"), "fixturebloom-337"},
		"history without wallet": {strings.ReplaceAll(page, `class="tm-wallet"`, `class="wallet"`), "fixturebloom-337"},
	} {
		if _, err := parseFragmentGift(changed[0], changed[1]); err == nil {
			t.Errorf("%s was read", name)
		}
	}
}

// onChainItems is the fake item source with one gift that has an NFT address.
type onChainItems struct{ fakeItemSource }

func (f *onChainItems) Item(ctx context.Context, slug string) (ItemDetail, error) {
	if slug == "FixtureBloom-337" {
		address := "0:" + strings.Repeat("1", 64)
		return ItemDetail{AssetType: "gift", Slug: slug, Num: 337, State: "on_chain", NFTAddress: &address}, nil
	}
	return f.fakeItemSource.Item(ctx, slug)
}

func TestGiftFragmentRoute(t *testing.T) {
	minted := giftFixture(t, "minted")
	mode, asked := "page", []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		switch mode {
		case "page":
			w.Write([]byte(minted))
		case "none":
			w.Header().Set("Location", "/")
			w.WriteHeader(http.StatusFound)
		default:
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	search := NewFragmentSearch()
	search.base = server.URL + "/"
	const key = "test-key-0123456789abcdef0123456789"
	gateway := New(Options{Items: &onChainItems{}, Fragment: search, APIKeys: []string{key}})
	call := func(slug string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/v1/items/"+slug+"/fragment", nil)
		r.Header.Set("X-API-Key", key)
		w := httptest.NewRecorder()
		gateway.ServeHTTP(w, r)
		return w
	}

	// A gift not seen on chain, or not known at all, is never read.
	if w := call("FixtureBloom-1"); w.Code != 404 || !strings.Contains(w.Body.String(), "GIFT_NOT_ON_CHAIN") {
		t.Fatalf("off chain: %d %s", w.Code, w.Body)
	}
	if w := call("Nope-1"); w.Code != 404 || !strings.Contains(w.Body.String(), "ITEM_NOT_FOUND") {
		t.Fatalf("unknown: %d %s", w.Code, w.Body)
	}
	if len(asked) != 0 {
		t.Fatalf("read without need: %v", asked)
	}
	for range 2 {
		w := call("FixtureBloom-337")
		var gift FragmentGift
		if err := json.Unmarshal(w.Body.Bytes(), &gift); err != nil || w.Code != 200 || gift.Slug != "FixtureBloom-337" ||
			gift.Source != "fragment.com" || gift.ObservedAt.IsZero() || gift.Stored || len(gift.Ownership) != 3 {
			t.Fatalf("gift: %d %s", w.Code, w.Body)
		}
	}
	if len(asked) != 1 || asked[0] != "/gift/fixturebloom-337" {
		t.Fatalf("one page within ten minutes: %v", asked)
	}

	mode, search.gifts = "none", nil
	for range 2 {
		if w := call("FixtureBloom-337"); w.Code != 404 || !strings.Contains(w.Body.String(), "GIFT_PAGE_NOT_FOUND") {
			t.Fatalf("no page: %d %s", w.Code, w.Body)
		}
	}
	if len(asked) != 2 {
		t.Fatalf("a missing page was read again: %v", asked)
	}
	mode, search.gifts = "down", nil
	if w := call("FixtureBloom-337"); w.Code != 503 {
		t.Fatalf("down: %d %s", w.Code, w.Body)
	}
	// Gift pages and names share one limit.
	search.fetches = nil
	for range fragmentPerMinute {
		search.fetches = append(search.fetches, time.Now())
	}
	if w := call("FixtureBloom-337"); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("limit: %d %s", w.Code, w.Body)
	}
}

func TestFragmentGiftsAreStoredAndOutliveFragment(t *testing.T) {
	page, mode := giftFixture(t, "sold"), "page"
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch mode {
		case "page":
			w.Write([]byte(page))
		case "none":
			w.Header().Set("Location", "/")
			w.WriteHeader(http.StatusFound)
		default:
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	store := &memoryStore{gifts: map[string]FragmentGift{}}
	search := NewFragmentSearch()
	search.base, search.Store = server.URL+"/", store
	ctx, now := context.Background(), time.Now()

	first, err := search.gift(ctx, "fixturebloom-100", now)
	if err != nil || len(first.Ownership) != 5 || store.gifts["fixturebloom-100"].Slug == "" {
		t.Fatalf("first read: %v %+v", err, first)
	}
	// A restart forgets the memory, not the recent read.
	search.gifts = nil
	if again, err := search.gift(ctx, "fixturebloom-100", now.Add(time.Minute)); err != nil || again.Stored || calls != 1 {
		t.Fatalf("recent read: %v %+v calls=%d", err, again, calls)
	}
	later := now.Add(fragmentGiftTTL + time.Minute)
	if _, err := search.gift(ctx, "fixturebloom-100", later); err != nil || calls != 2 {
		t.Fatalf("read again: %v calls=%d", err, calls)
	}
	mode = "down"
	down, err := search.gift(ctx, "fixturebloom-100", later.Add(fragmentGiftTTL+time.Minute))
	if err == nil || !down.Stored || len(down.Ownership) != 5 {
		t.Fatalf("stored answer: %v %+v", err, down)
	}
	mode = "none"
	for range 2 {
		gone, err := search.gift(ctx, "fixturebloom-100", later.Add(3*fragmentGiftTTL))
		if !errors.Is(err, errNoFragmentPage) || !gone.Stored {
			t.Fatalf("page gone: %v %+v", err, gone)
		}
	}
	if calls != 4 {
		t.Fatalf("calls=%d", calls)
	}
}
