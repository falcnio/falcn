package gateway

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/money"
	"github.com/falcnio/falcn/libs/toncenter"
)

// Synthetic addresses: two owners, a marketplace's router and sale contracts.
func chainAddress(tag string) string { return "0:" + strings.Repeat(tag, 32) }

var (
	firstOwner  = chainAddress("a1")
	secondOwner = chainAddress("a2")
	thirdOwner  = chainAddress("a3")
	router      = chainAddress("b0")
	saleOne     = chainAddress("c1")
	saleTwo     = chainAddress("c2")
)

var chainStart = time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)

// move is the n-th transaction of the NFT. Moves with one trace happened together.
func move(n int, trace, from, to string) toncenter.Change {
	return toncenter.Change{
		TxHash: strings.Repeat("d", 63) + trace, LT: uint64(100 + n), At: chainStart.Add(time.Duration(trace[0]) * time.Hour),
		TraceID: strings.Repeat("e", 63) + trace, From: from, To: to,
	}
}

func chainAccounts() map[string]toncenter.Account {
	return map[string]toncenter.Account{
		firstOwner:                       {Kind: toncenter.AccountWallet, Domain: "first.ton"},
		saleOne:                          {Kind: toncenter.AccountSale},
		saleTwo:                          {Kind: toncenter.AccountAuction},
		toncenter.TelegramCustodyAddress: {Kind: toncenter.AccountTelegram},
	}
}

func wholeHistory() []toncenter.Change {
	custody := toncenter.TelegramCustodyAddress
	return []toncenter.Change{
		move(0, "0", "", firstOwner),
		move(1, "1", firstOwner, router), move(2, "1", router, saleOne), // listed
		move(3, "2", saleOne, firstOwner),                               // taken back
		move(4, "3", firstOwner, router), move(5, "3", router, saleTwo), // listed again
		move(6, "4", saleTwo, secondOwner),                                  // bought
		move(7, "5", secondOwner, custody),                                  // into Telegram
		move(8, "6", custody, thirdOwner),                                   // out again
		move(9, "7", thirdOwner, router), move(10, "7", router, thirdOwner), // no change of owner
		move(11, "8", thirdOwner, router), move(12, "8", router, saleOne),
	}
}

func TestOwnershipOfChain(t *testing.T) {
	got := ownershipOf(ChainRecord{Slug: "FixtureBloom-337", NFTAddress: chainAddress("11"), Changes: wholeHistory(), Accounts: chainAccounts(), ReadAt: chainStart})
	kinds := []string{}
	for _, change := range got.Changes {
		kinds = append(kinds, change.Kind+" "+change.To.Address)
	}
	want := []string{ // newest first
		"listed " + saleOne, "transfer " + thirdOwner, "transfer " + toncenter.TelegramCustodyAddress, "sold " + secondOwner,
		"listed " + saleTwo, "unlisted " + firstOwner, "listed " + saleOne, "mint " + firstOwner,
	}
	if !slices.Equal(kinds, want) {
		t.Fatalf("changes:\n%s\nwant\n%s", strings.Join(kinds, "\n"), strings.Join(want, "\n"))
	}
	listing := got.Changes[6]
	if listing.From.Address != firstOwner || listing.From.Name != "first.ton" || !slices.Equal(listing.Via, []string{router}) || listing.To.Kind != "sale" {
		t.Fatalf("listing: %+v", listing)
	}
	if !got.Complete || got.MintedAt == nil || got.Holder.Address != saleOne || got.Seller == nil || got.Seller.Address != thirdOwner || got.Changes[7].From != nil {
		t.Fatalf("ownership: %+v", got)
	}

	// A transfer the index does not have leaves a gap.
	gap := slices.Delete(wholeHistory(), 6, 7)
	if broken := ownershipOf(ChainRecord{Changes: gap}); broken.Complete {
		t.Fatal("a gap was called complete")
	}
	// Without the mint the history is not complete.
	if late := ownershipOf(ChainRecord{Changes: wholeHistory()[1:]}); late.Complete || late.MintedAt != nil {
		t.Fatalf("no mint: %+v", late)
	}
	// A cut off history does not say who holds the gift now.
	if cut := ownershipOf(ChainRecord{Changes: wholeHistory()[:4], More: true}); cut.Complete || cut.Holder != nil || len(cut.Changes) == 0 {
		t.Fatalf("cut: %+v", cut)
	}
}

type fakeChain struct {
	mu      sync.Mutex
	moves   []toncenter.Change // transfers only
	mint    *toncenter.Deployment
	calls   []string
	err     error
	refusal int // how many requests to refuse with 429
	hold    chan struct{}
}

func (f *fakeChain) answer(call string) error {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	hold := f.hold
	f.mu.Unlock()
	if hold != nil {
		<-hold
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refusal > 0 {
		f.refusal--
		return &toncenter.APIError{Code: "RATE_LIMITED", HTTPStatus: 429}
	}
	return f.err
}

func (f *fakeChain) NFTTransfers(_ context.Context, _ string, fromLT uint64) (toncenter.Transfers, error) {
	if err := f.answer("transfers"); err != nil {
		return toncenter.Transfers{}, err
	}
	got := toncenter.Transfers{Accounts: chainAccounts()}
	for _, change := range f.moves {
		if change.LT >= fromLT {
			got.Changes = append(got.Changes, change)
			got.Collection = chainAddress("cc")
		}
	}
	return got, nil
}

func (f *fakeChain) NFTDeployment(context.Context, string) (*toncenter.Deployment, error) {
	if err := f.answer("mint"); err != nil {
		return nil, err
	}
	return f.mint, nil
}

type memoryChain struct {
	records map[string]ChainRecord
	fresh   [][]toncenter.Change
}

func (m *memoryChain) Chain(_ context.Context, slug, nft string) (ChainRecord, error) {
	record, ok := m.records[slug]
	if !ok || record.NFTAddress != nft {
		return ChainRecord{}, ErrNotFound
	}
	return record, nil
}

func (m *memoryChain) SaveChain(_ context.Context, record ChainRecord, fresh []toncenter.Change, _ time.Time) error {
	if m.records == nil {
		m.records = map[string]ChainRecord{}
	}
	m.records[record.Slug] = record
	m.fresh = append(m.fresh, fresh)
	return nil
}

// age makes the next request read the chain again.
func (m *memoryChain) age(slug string) {
	record := m.records[slug]
	record.ReadAt = record.ReadAt.Add(-chainHistoryTTL - time.Minute)
	m.records[slug] = record
}

func mintedChain() *fakeChain {
	moves := wholeHistory()
	return &fakeChain{
		mint:  &toncenter.Deployment{Collection: chainAddress("cc"), Change: moves[0], Accounts: chainAccounts()},
		moves: moves[1:3],
	}
}

func testHistory(reader ChainReader, store ChainStore) *ChainHistory {
	return &ChainHistory{Reader: reader, Store: store, Logger: slog.Default()}
}

// friendly writes a raw address as Fragment does.
func friendly(t *testing.T, raw string) string {
	t.Helper()
	account, err := hex.DecodeString(strings.TrimPrefix(raw, "0:"))
	if err != nil {
		t.Fatal(err)
	}
	data := append([]byte{0x51, 0}, account...)
	var crc uint16
	for _, b := range data {
		crc ^= uint16(b) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return base64.RawURLEncoding.EncodeToString(append(data, byte(crc>>8), byte(crc)))
}

type pricedGift struct {
	FragmentStore
	gift FragmentGift
}

func (p pricedGift) Gift(context.Context, string) (FragmentGift, error) { return p.gift, nil }

func TestItemOwnershipRoute(t *testing.T) {
	reader, store := mintedChain(), &memoryChain{}
	price, err := money.Parse("GRAM", "12.5")
	if err != nil {
		t.Fatal(err)
	}
	// Fragment showed a price for the move into the sale contract's second.
	fragment := NewFragmentSearch()
	fragment.Store = pricedGift{gift: FragmentGift{Ownership: []FragmentEntry{{At: reader.moves[1].At, Price: &price, Wallet: &FragmentWallet{Address: friendly(t, saleOne)}}}}}
	const key = "test-key-0123456789abcdef0123456789"
	gateway := New(Options{Items: &onChainItems{}, Fragment: fragment, Chain: testHistory(reader, store), APIKeys: []string{key}})
	call := func(slug string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/v1/items/"+slug+"/ownership", nil)
		r.Header.Set("X-API-Key", key)
		w := httptest.NewRecorder()
		gateway.ServeHTTP(w, r)
		return w
	}
	ownership := func() ChainOwnership {
		t.Helper()
		w := call("FixtureBloom-337")
		var got ChainOwnership
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return got
	}

	// A gift not seen on chain, or not known at all, is never read.
	if w := call("FixtureBloom-1"); w.Code != 404 || !strings.Contains(w.Body.String(), "GIFT_NOT_ON_CHAIN") {
		t.Fatalf("off chain: %d %s", w.Code, w.Body)
	}
	if w := call("Nope-1"); w.Code != 404 || !strings.Contains(w.Body.String(), "ITEM_NOT_FOUND") {
		t.Fatalf("unknown: %d %s", w.Code, w.Body)
	}
	if len(reader.calls) != 0 {
		t.Fatalf("read without need: %v", reader.calls)
	}

	// The first read takes two requests; the next is answered from the store.
	for range 2 {
		got := ownership()
		if got.Slug != "FixtureBloom-337" || got.Source != "toncenter.com" || got.Stored || !got.Complete || len(got.Changes) != 2 ||
			got.Holder.Address != saleOne || got.Seller.Address != firstOwner || got.Changes[0].Price == nil || got.Changes[0].Price.Decimal() != "12.500000000" || got.Changes[1].Price != nil {
			t.Fatalf("ownership: %+v", got)
		}
	}
	if !slices.Equal(reader.calls, []string{"transfers", "mint"}) || len(store.fresh[0]) != 3 || store.records["FixtureBloom-337"].LastLT != 102 {
		t.Fatalf("calls %v, saved %+v", reader.calls, store.fresh)
	}

	// Later reads ask only for what is new.
	store.age("FixtureBloom-337")
	reader.calls, reader.moves = nil, wholeHistory()[1:4]
	if got := ownership(); len(got.Changes) != 3 || got.Changes[0].Kind != "unlisted" {
		t.Fatalf("newer: %+v", got)
	}
	if !slices.Equal(reader.calls, []string{"transfers"}) || len(store.fresh[1]) != 1 || store.fresh[1][0].LT != 103 {
		t.Fatalf("calls %v, saved %+v", reader.calls, store.fresh[1])
	}

	// A refused request is sent once more.
	store.age("FixtureBloom-337")
	reader.calls, reader.refusal = nil, 1
	if got := ownership(); got.Stored || len(reader.calls) != 2 {
		t.Fatalf("retry: %v %+v", reader.calls, got)
	}

	// When the chain cannot be read, what was stored is answered and marked.
	store.age("FixtureBloom-337")
	reader.err = errors.New("down")
	if got := ownership(); !got.Stored || len(got.Changes) != 3 {
		t.Fatalf("stored: %+v", got)
	}

	// With nothing stored, the failure is the answer.
	store.records = nil
	if w := call("FixtureBloom-337"); w.Code != 503 {
		t.Fatalf("down: %d %s", w.Code, w.Body)
	}
	reader.err, reader.refusal = nil, 2
	if w := call("FixtureBloom-337"); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("refused: %d %s", w.Code, w.Body)
	}

	// An address the index knows nothing about is not asked again at once.
	reader.calls, reader.mint, reader.moves = nil, nil, nil
	for range 2 {
		if w := call("FixtureBloom-337"); w.Code != 404 || !strings.Contains(w.Body.String(), "GIFT_HISTORY_NOT_FOUND") {
			t.Fatalf("empty: %d %s", w.Code, w.Body)
		}
	}
	if len(reader.calls) != 2 || len(store.records) != 0 {
		t.Fatalf("empty reads: %v", reader.calls)
	}

	// Without gateway keys the shared limit is never spent.
	open := New(Options{Items: &onChainItems{}, Chain: testHistory(reader, store), AllowInsecureNoAuth: true, Logger: slog.Default()})
	w := httptest.NewRecorder()
	open.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/items/FixtureBloom-337/ownership", nil))
	if w.Code != 503 {
		t.Fatalf("no keys: %d %s", w.Code, w.Body)
	}
}

func TestChainHistoryReadsOneGiftOnceAtATime(t *testing.T) {
	reader, store := mintedChain(), &memoryChain{}
	reader.hold = make(chan struct{})
	history := testHistory(reader, store)
	var done sync.WaitGroup
	for range 3 {
		done.Add(1)
		go func() {
			defer done.Done()
			record, _, err := history.history(context.Background(), "FixtureBloom-337", chainAddress("11"))
			if err != nil || len(record.Changes) != 3 {
				t.Errorf("%v %+v", err, record)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(reader.hold)
	done.Wait()
	if len(reader.calls) != 2 {
		t.Fatalf("calls: %v", reader.calls)
	}
}

// Requests wait their turn, and one that would wait too long is turned away.
func TestChainHistoryPacesRequests(t *testing.T) {
	history := testHistory(mintedChain(), &memoryChain{})
	history.gap = 40 * time.Millisecond
	started := time.Now()
	for range 3 {
		if err := history.call(context.Background(), func() error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if waited := time.Since(started); waited < 60*time.Millisecond {
		t.Fatalf("not paced: %v", waited)
	}
	history.next = time.Now().Add(chainMaxWait + time.Second)
	if err := history.call(context.Background(), func() error { t.Fatal("sent"); return nil }); !errors.Is(err, errLookupBusy) {
		t.Fatal(err)
	}
}
