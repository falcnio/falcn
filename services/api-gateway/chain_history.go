package gateway

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/falcnio/falcn/libs/money"
	"github.com/falcnio/falcn/libs/tonapi"
	"github.com/falcnio/falcn/libs/toncenter"
)

// A gift's full ownership history from the TON blockchain (ADR 0046): the mint
// and every transfer, read when someone opens that gift, kept as events and
// answered newest first. Transfers that happened together are one change.

const (
	chainHistoryTTL = 10 * time.Minute
	chainPages      = 5
	chainMaxWait    = 6 * time.Second
	chainTimeout    = 20 * time.Second
	chainBackOff    = 3 * time.Second
	// One request at this interval stays under Toncenter's limit, which is about
	// one a second without a key and ten with a free one.
	chainGapAnonymous = 1500 * time.Millisecond
	chainGapKeyed     = 200 * time.Millisecond
)

var errNoChainHistory = errors.New("the chain index has no history for this gift")

// ChainReader is the part of the Toncenter client the history needs.
type ChainReader interface {
	NFTTransfers(ctx context.Context, nft string, fromLT uint64) (toncenter.Transfers, error)
	NFTDeployment(ctx context.Context, nft string) (*toncenter.Deployment, error)
}

// ChainRecord is what has been read of one gift so far.
type ChainRecord struct {
	Slug       string
	NFTAddress string
	Collection string
	Changes    []toncenter.Change // oldest first; the mint has no From
	Accounts   map[string]toncenter.Account
	LastLT     uint64
	More       bool // the index had further transfers when last read
	ReadAt     time.Time
}

// ChainStore keeps what has been read.
type ChainStore interface {
	// Chain returns what was read of a gift's NFT, or ErrNotFound.
	Chain(ctx context.Context, slug, nft string) (ChainRecord, error)
	// SaveChain records the new changes as events, then how far the gift was read.
	SaveChain(ctx context.Context, record ChainRecord, fresh []toncenter.Change, now time.Time) error
}

// ChainHistory reads gift histories within one limit shared by every gift.
type ChainHistory struct {
	Reader ChainReader
	Store  ChainStore
	Logger *slog.Logger

	gap     time.Duration // between two requests
	backOff time.Duration // after Toncenter refuses one
	mu      sync.Mutex
	next    time.Time // when the next request may be sent
	reading map[string]chan struct{}
	empty   map[string]time.Time // gifts the index knew nothing about, and when
}

// NewChainHistory reads from Toncenter, with a key when there is one.
func NewChainHistory(apiKey string, store ChainStore) (*ChainHistory, error) {
	client, err := toncenter.NewHistoryClient(apiKey)
	if err != nil {
		return nil, err
	}
	gap := chainGapKeyed
	if apiKey == "" {
		gap = chainGapAnonymous
	}
	return &ChainHistory{Reader: client, Store: store, Logger: slog.Default(), gap: gap, backOff: chainBackOff}, nil
}

// history answers for one NFT: from the store while the last read is recent,
// else after asking the chain for what is new. When the chain cannot be read,
// the stored record is returned, marked as stored, together with the error.
func (h *ChainHistory) history(ctx context.Context, slug, nft string) (ChainRecord, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, chainTimeout)
	defer cancel()
	for {
		held, err := h.Store.Chain(ctx, slug, nft)
		known := err == nil
		if err != nil && !errors.Is(err, ErrNotFound) {
			return ChainRecord{}, false, err
		}
		if known && time.Since(held.ReadAt) < chainHistoryTTL {
			return held, false, nil
		}
		h.mu.Lock()
		if at, ok := h.empty[nft]; ok && time.Since(at) < chainHistoryTTL {
			h.mu.Unlock()
			return ChainRecord{}, false, errNoChainHistory
		}
		// One read of a gift at a time: the others wait and take its result.
		if wait, busy := h.reading[nft]; busy {
			h.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return held, known, errLookupBusy
			}
		}
		done := make(chan struct{})
		if h.reading == nil {
			h.reading = map[string]chan struct{}{}
		}
		h.reading[nft] = done
		h.mu.Unlock()
		record, err := h.read(ctx, slug, nft, held, known)
		h.mu.Lock()
		delete(h.reading, nft)
		close(done)
		h.mu.Unlock()
		if err != nil {
			return held, known && !errors.Is(err, errNoChainHistory), err
		}
		return record, false, nil
	}
}

// read asks for the transfers after the last one held, and for the mint when it
// is not held yet.
func (h *ChainHistory) read(ctx context.Context, slug, nft string, held ChainRecord, known bool) (ChainRecord, error) {
	record := ChainRecord{Slug: slug, NFTAddress: nft, Accounts: map[string]toncenter.Account{}}
	if known {
		record = held
		record.Changes = slices.Clone(held.Changes)
		record.Accounts = map[string]toncenter.Account{}
		for address, account := range held.Accounts {
			record.Accounts[address] = account
		}
	}
	var fresh []toncenter.Change
	var from uint64
	if record.LastLT > 0 {
		from = record.LastLT + 1
	}
	for page := 0; page < chainPages; page++ {
		var got toncenter.Transfers
		if err := h.call(ctx, func() (err error) {
			got, err = h.Reader.NFTTransfers(ctx, nft, from)
			return err
		}); err != nil {
			return ChainRecord{}, err
		}
		if got.Collection != "" {
			record.Collection = got.Collection
		}
		for address, account := range got.Accounts {
			record.Accounts[address] = account
		}
		fresh = append(fresh, got.Changes...)
		record.More = got.Full
		if !got.Full || len(got.Changes) == 0 {
			break
		}
		from = got.Changes[len(got.Changes)-1].LT + 1
	}
	if len(record.Changes) == 0 || record.Changes[0].From != "" {
		var minted *toncenter.Deployment
		if err := h.call(ctx, func() (err error) {
			minted, err = h.Reader.NFTDeployment(ctx, nft)
			return err
		}); err != nil {
			return ChainRecord{}, err
		}
		if minted != nil {
			if record.Collection != "" && record.Collection != minted.Collection {
				return ChainRecord{}, errors.New("transfers and mint name different collections")
			}
			record.Collection = minted.Collection
			for address, account := range minted.Accounts {
				record.Accounts[address] = account
			}
			fresh = append([]toncenter.Change{minted.Change}, fresh...)
		}
	}
	record.Changes = mergeChanges(record.Changes, fresh)
	if len(record.Changes) == 0 {
		h.mu.Lock()
		if h.empty == nil || len(h.empty) >= fragmentCacheSize {
			h.empty = map[string]time.Time{}
		}
		h.empty[nft] = time.Now()
		h.mu.Unlock()
		return ChainRecord{}, errNoChainHistory
	}
	now := time.Now().UTC()
	record.LastLT, record.ReadAt = record.Changes[len(record.Changes)-1].LT, now
	// What was read is answered even when it could not be kept.
	if err := h.Store.SaveChain(ctx, record, fresh, now); err != nil {
		h.Logger.Warn("gift chain history was not stored", "error", err)
	}
	return record, nil
}

// mergeChanges joins two lists, oldest first. A logical time names one
// transaction of the NFT.
func mergeChanges(held, fresh []toncenter.Change) []toncenter.Change {
	all := append(slices.Clone(held), fresh...)
	slices.SortStableFunc(all, func(a, b toncenter.Change) int {
		switch {
		case a.LT < b.LT:
			return -1
		case a.LT > b.LT:
			return 1
		}
		return 0
	})
	return slices.CompactFunc(all, func(a, b toncenter.Change) bool { return a.LT == b.LT })
}

// call sends one request in its turn, and once more if Toncenter refuses it.
func (h *ChainHistory) call(ctx context.Context, send func() error) error {
	for attempt := 0; ; attempt++ {
		h.mu.Lock()
		now := time.Now()
		at := h.next
		if at.Before(now) {
			at = now
		}
		if at.Sub(now) > chainMaxWait {
			h.mu.Unlock()
			return errLookupBusy
		}
		h.next = at.Add(h.gap)
		h.mu.Unlock()
		select {
		case <-time.After(at.Sub(now)):
		case <-ctx.Done():
			return ctx.Err()
		}
		err := send()
		var refused *toncenter.APIError
		if !errors.As(err, &refused) || refused.HTTPStatus != http.StatusTooManyRequests {
			return err
		}
		if attempt > 0 {
			return errLookupBusy
		}
		h.mu.Lock()
		if later := time.Now().Add(h.backOff); later.After(h.next) {
			h.next = later
		}
		h.mu.Unlock()
	}
}

// ChainAccount is an address in a gift's history.
type ChainAccount struct {
	Address string `json:"address"`
	Kind    string `json:"kind,omitempty"`
	Name    string `json:"name,omitempty"` // a .ton domain
}

// ChainChange is one change of holder.
type ChainChange struct {
	Kind    string        `json:"kind"` // mint, transfer, listed, unlisted or sold
	At      time.Time     `json:"at"`
	From    *ChainAccount `json:"from,omitempty"`
	To      ChainAccount  `json:"to"`
	Via     []string      `json:"via,omitempty"`
	TxHash  string        `json:"tx_hash"`
	TraceID string        `json:"trace_id"`
	Price   *money.Amount `json:"price,omitempty"`
}

// ChainOwnership is one gift's history as answered.
type ChainOwnership struct {
	Slug       string        `json:"slug"`
	NFTAddress string        `json:"nft_address"`
	Holder     *ChainAccount `json:"holder,omitempty"`
	// Seller listed the gift, while a marketplace's contract holds it.
	Seller     *ChainAccount `json:"seller,omitempty"`
	MintedAt   *time.Time    `json:"minted_at,omitempty"`
	Changes    []ChainChange `json:"changes"` // newest first
	Complete   bool          `json:"complete"`
	Source     string        `json:"source"`
	ObservedAt time.Time     `json:"observed_at"`
	Stored     bool          `json:"stored,omitempty"`
}

func marketContract(kind string) bool {
	return kind == toncenter.AccountSale || kind == toncenter.AccountAuction
}

// ownershipOf turns the transfers into changes of holder. The history is complete
// when it starts at the mint and every transfer leaves from where the one before
// arrived.
func ownershipOf(record ChainRecord) ChainOwnership {
	result := ChainOwnership{
		Slug: record.Slug, NFTAddress: record.NFTAddress, Changes: []ChainChange{},
		Source: "toncenter.com", ObservedAt: record.ReadAt.UTC(),
	}
	account := func(address string) ChainAccount {
		known := record.Accounts[address]
		return ChainAccount{Address: address, Kind: known.Kind, Name: known.Domain}
	}
	moves := record.Changes
	result.Complete = !record.More && len(moves) > 0 && moves[0].From == ""
	for i := 1; i < len(moves); i++ {
		if moves[i].From != moves[i-1].To {
			result.Complete = false
		}
	}
	seller := ""
	for i := 0; i < len(moves); {
		first, last := moves[i], moves[i]
		var via []string
		// A marketplace passes a gift through its own contracts in one trace.
		for i++; i < len(moves) && first.From != "" && moves[i].TraceID == last.TraceID && moves[i].From == last.To; i++ {
			via = append(via, last.To)
			last = moves[i]
		}
		if first.From == last.To {
			continue
		}
		change := ChainChange{Kind: "transfer", At: last.At.UTC(), To: account(last.To), Via: via, TxHash: last.TxHash, TraceID: last.TraceID}
		if first.From == "" {
			change.Kind = "mint"
			result.MintedAt = &change.At
		} else {
			from := account(first.From)
			change.From = &from
			switch {
			case marketContract(change.To.Kind):
				change.Kind = "listed"
				if !marketContract(from.Kind) {
					seller = from.Address
				}
			case marketContract(from.Kind) && seller != "":
				change.Kind = "sold"
				if last.To == seller {
					change.Kind = "unlisted"
				}
			}
		}
		if !marketContract(change.To.Kind) {
			seller = ""
		}
		result.Changes = append(result.Changes, change)
	}
	// A cut off history does not reach the present holder.
	if len(moves) > 0 && !record.More {
		holder := account(moves[len(moves)-1].To)
		result.Holder = &holder
		if marketContract(holder.Kind) && seller != "" {
			listed := account(seller)
			result.Seller = &listed
		}
	}
	slices.Reverse(result.Changes)
	return result
}

// fragmentPrices adds the prices stored Fragment pages showed: the same second
// and the same receiving wallet. Nothing is read from Fragment for this.
func (s *Server) fragmentPrices(ctx context.Context, slug string, ownership *ChainOwnership) {
	if s.options.Fragment == nil || s.options.Fragment.Store == nil {
		return
	}
	gift, err := s.options.Fragment.Store.Gift(ctx, slug)
	if err != nil {
		return
	}
	type paid struct {
		at     int64
		wallet string
	}
	prices := map[paid]*money.Amount{}
	for _, entry := range gift.Ownership {
		if entry.Price == nil || entry.Wallet == nil {
			continue
		}
		if wallet, err := tonapi.NormalizeAddress(entry.Wallet.Address); err == nil {
			prices[paid{entry.At.Unix(), wallet}] = entry.Price
		}
	}
	for i, change := range ownership.Changes {
		ownership.Changes[i].Price = prices[paid{change.At.Unix(), change.To.Address}]
	}
}

func (s *Server) itemOwnership(w http.ResponseWriter, r *http.Request) {
	source, ok := s.itemsSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	if s.options.Chain == nil || len(s.keyDigests) == 0 {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Gift history is unavailable.")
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
	var nft string
	if item.NFTAddress != nil {
		nft, err = tonapi.NormalizeAddress(*item.NFTAddress)
	}
	if nft == "" || err != nil || !giftSlug.MatchString(strings.ToLower(item.Slug)) {
		s.problem(w, 404, "GIFT_NOT_ON_CHAIN", "This gift has not been seen on the TON blockchain.")
		return
	}
	record, stored, err := s.options.Chain.history(r.Context(), item.Slug, nft)
	switch {
	case err == nil || stored:
		ownership := ownershipOf(record)
		ownership.Stored = stored
		s.fragmentPrices(r.Context(), strings.ToLower(item.Slug), &ownership)
		s.json(w, 200, ownership)
	case errors.Is(err, errNoChainHistory):
		s.problem(w, 404, "GIFT_HISTORY_NOT_FOUND", "The chain index has no history for this gift.")
	case errors.Is(err, errLookupBusy):
		w.Header().Set("Retry-After", "30")
		s.problem(w, 429, "RATE_LIMITED", "Reads of the blockchain are busy.")
	default:
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Could not read this gift's history.")
	}
}
