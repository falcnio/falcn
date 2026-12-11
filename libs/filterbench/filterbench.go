// Package filterbench is the Spike D bitmap-prototype contender (plan
// section 9.6): dictionary-encoded categorical bitmaps over dense ids,
// price-ordered listing walks for top-K and facet floors. It is a benchmark
// prototype with plain []uint64 bitsets (no Roaring library); absolute
// memory numbers therefore overstate a compressed implementation while
// intersection/popcount latency is representative of the operation.
package filterbench

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"math/bits"
	"sort"
	"strconv"
	"strings"
)

var ErrInvalid = errors.New("invalid benchmark item")

// Item is one synthetic benchmark document.
type Item struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	Collection    int    `json:"collection"`
	Num           int    `json:"num"`
	Model         string `json:"model"`
	Pattern       string `json:"pattern"`
	Backdrop      string `json:"backdrop"`
	PriceUSDMicro int64  `json:"price_usd_micro"`
	Listed        bool   `json:"listed"`
	Market        string `json:"market"`
	Owner         string `json:"owner"`
}

// Bitset is a plain bitmap over dense document ids.
type Bitset []uint64

func NewBitset(n int) Bitset {
	return make(Bitset, (n+63)/64)
}

func (b Bitset) Set(i int) { b[i/64] |= 1 << (uint(i) % 64) }

func (b Bitset) Has(i int) bool { return b[i/64]&(1<<(uint(i)%64)) != 0 }

func (b Bitset) Count() int {
	total := 0
	for _, w := range b {
		total += bits.OnesCount64(w)
	}
	return total
}

// Engine holds dictionary bitmaps plus price-ordered listed ids.
type Engine struct {
	Items       []Item
	collections map[int]Bitset
	models      map[string]Bitset
	patterns    map[string]Bitset
	backdrops   map[string]Bitset
	markets     map[string]Bitset
	owners      map[string][]uint32 // posting lists; a bitmap per owner would not compress here
	listed      Bitset
	priceOrder  []uint32 // listed dense ids by (price, id)
	sortedSlugs []slugEntry
	words       int
}

type slugEntry struct {
	slug string
	id   uint32
}

func bitmapFor(m map[string]Bitset, key string, words int) Bitset {
	b, ok := m[key]
	if !ok {
		b = NewBitset(words * 64)
		m[key] = b
	}
	return b
}

// Load builds an Engine from NDJSON benchmark items.
func Load(r io.Reader) (*Engine, error) {
	e := &Engine{
		collections: make(map[int]Bitset),
		models:      make(map[string]Bitset),
		patterns:    make(map[string]Bitset),
		backdrops:   make(map[string]Bitset),
		markets:     make(map[string]Bitset),
		owners:      make(map[string][]uint32),
	}
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var raw []Item
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item Item
		if err := json.Unmarshal([]byte(line), &item); err != nil || item.Slug == "" || item.Model == "" || item.Pattern == "" || item.Backdrop == "" || item.Owner == "" {
			return nil, ErrInvalid
		}
		raw = append(raw, item)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, ErrInvalid
	}
	e.Items = raw
	e.words = (len(raw) + 63) / 64
	e.listed = NewBitset(len(raw))
	collectionBits := make(map[int]Bitset)
	for id, item := range raw {
		cb, ok := collectionBits[item.Collection]
		if !ok {
			cb = NewBitset(len(raw))
			collectionBits[item.Collection] = cb
		}
		cb.Set(id)
		bitmapFor(e.models, item.Model, e.words).Set(id)
		bitmapFor(e.patterns, item.Pattern, e.words).Set(id)
		bitmapFor(e.backdrops, item.Backdrop, e.words).Set(id)
		bitmapFor(e.markets, item.Market, e.words).Set(id)
		e.owners[item.Owner] = append(e.owners[item.Owner], uint32(id))
		if item.Listed {
			e.listed.Set(id)
			e.priceOrder = append(e.priceOrder, uint32(id))
		}
		e.sortedSlugs = append(e.sortedSlugs, slugEntry{item.Slug, uint32(id)})
	}
	e.collections = collectionBits
	sort.Slice(e.priceOrder, func(a, b int) bool {
		ia, ib := e.priceOrder[a], e.priceOrder[b]
		if e.Items[ia].PriceUSDMicro != e.Items[ib].PriceUSDMicro {
			return e.Items[ia].PriceUSDMicro < e.Items[ib].PriceUSDMicro
		}
		return ia < ib
	})
	sort.Slice(e.sortedSlugs, func(a, b int) bool { return e.sortedSlugs[a].slug < e.sortedSlugs[b].slug })
	return e, nil
}

func (e *Engine) Len() int { return len(e.Items) }

// Universe returns a bitset with every document set.
func (e *Engine) Universe() Bitset {
	bits := NewBitset(len(e.Items))
	for i := range e.Items {
		bits.Set(i)
	}
	return bits
}

func (e *Engine) CollectionBitmap(collection int) Bitset { return e.collections[collection] }
func (e *Engine) ModelBitmap(model string) Bitset        { return e.models[model] }
func (e *Engine) PatternBitmap(pattern string) Bitset    { return e.patterns[pattern] }
func (e *Engine) BackdropBitmap(backdrop string) Bitset  { return e.backdrops[backdrop] }
func (e *Engine) MarketBitmap(market string) Bitset      { return e.markets[market] }
func (e *Engine) OwnerPosting(owner string) []uint32     { return e.owners[owner] }
func (e *Engine) ListedBitmap() Bitset                   { return e.listed }
func (e *Engine) DistinctModels() int                    { return len(e.models) }
func (e *Engine) DistinctOwners() int                    { return len(e.owners) }

// MemoryBits counts full bitmaps held (owners are posting lists, excluded).
func (e *Engine) MemoryBits() int {
	return len(e.models) + len(e.patterns) + len(e.backdrops) + len(e.collections) + len(e.markets)
}

// IntersectAND returns a new bitset with the AND of all inputs (smallest
// popcount first is the caller's planning choice; AND is commutative).
func IntersectAND(inputs []Bitset, words int) Bitset {
	out := NewBitset(words * 64)
	if len(inputs) == 0 {
		return out
	}
	// Start from the smallest bitmap by popcount.
	smallest := inputs[0]
	smallestCount := smallest.Count()
	for _, b := range inputs[1:] {
		if c := b.Count(); c < smallestCount {
			smallest, smallestCount = b, c
		}
	}
	copy(out, smallest)
	for _, b := range inputs {
		if b == nil {
			continue
		}
		for i := range out {
			if i < len(b) {
				out[i] &= b[i]
			} else {
				out[i] = 0
			}
		}
	}
	return out
}

// UnionOR returns a new bitset with the OR of all inputs.
func UnionOR(inputs []Bitset, words int) Bitset {
	out := NewBitset(words * 64)
	for _, b := range inputs {
		for i, w := range b {
			if i < len(out) {
				out[i] |= w
			}
		}
	}
	return out
}

// FacetCounts counts candidate ∩ value for each facet value bitmap.
func FacetCounts(candidate Bitset, values map[string]Bitset) map[string]int {
	counts := make(map[string]int, len(values))
	for name, vb := range values {
		total := 0
		for i, w := range candidate {
			if i < len(vb) {
				total += bits.OnesCount64(w & vb[i])
			}
		}
		counts[name] = total
	}
	return counts
}

// TopByPrice returns up to k listed ids in price order present in candidate
// and within [minPrice, maxPrice] (zero bounds disable that side).
func (e *Engine) TopByPrice(candidate Bitset, k int, minPrice, maxPrice int64) ([]uint32, int) {
	var out []uint32
	scanned := 0
	for _, id := range e.priceOrder {
		scanned++
		if !candidate.Has(int(id)) {
			continue
		}
		price := e.Items[id].PriceUSDMicro
		if minPrice > 0 && price < minPrice {
			continue
		}
		if maxPrice > 0 && price > maxPrice {
			continue
		}
		out = append(out, id)
		if len(out) >= k {
			break
		}
	}
	return out, scanned
}

// Floors walks price order once, recording the first (cheapest) price per
// facet value found in candidate according to valueOf. Values are the keys
// to resolve; the walk stops when all are found.
func (e *Engine) Floors(candidate Bitset, valueOf func(Item) string, wanted map[string]bool) (map[string]int64, int) {
	found := make(map[string]int64, len(wanted))
	scanned := 0
	for _, id := range e.priceOrder {
		scanned++
		if !candidate.Has(int(id)) {
			continue
		}
		value := valueOf(e.Items[id])
		if !wanted[value] {
			continue
		}
		if _, ok := found[value]; !ok {
			found[value] = e.Items[id].PriceUSDMicro
			if len(found) == len(wanted) {
				break
			}
		}
	}
	return found, scanned
}

// SlugPrefixBitmap returns ids whose slug has the prefix (sorted-index range).
func (e *Engine) SlugPrefixBitmap(prefix string) Bitset {
	out := NewBitset(len(e.Items))
	lo := sort.Search(len(e.sortedSlugs), func(i int) bool { return e.sortedSlugs[i].slug >= prefix })
	for i := lo; i < len(e.sortedSlugs) && strings.HasPrefix(e.sortedSlugs[i].slug, prefix); i++ {
		out.Set(int(e.sortedSlugs[i].id))
	}
	return out
}

// ParseCollection is a small helper for bench query construction.
func ParseCollection(s string) (int, error) {
	return strconv.Atoi(s)
}
