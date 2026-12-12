// Package filterbench is the Spike D bitmap-prototype contender (plan
// section 9.6): dictionary-encoded categorical bitmaps over dense ids,
// price-ordered listing walks for top-K and facet floors. It is a benchmark
// prototype with plain []uint64 bitsets (no Roaring library); absolute
// memory numbers therefore overstate a compressed implementation while
// intersection/popcount latency is representative of the operation.
//
// Storage modes (benchmark-prototype only, not the production Hot Index):
//
//   - RetainItems (the Load default, kept for API compatibility): Engine.Items
//     holds one Item per document, but Model/Pattern/Backdrop/Market/Owner
//     strings are interned, so repeated values share one backing string.
//   - Compact (Builder without RetainItems, and the synthetic generator):
//     Engine.Items is nil and categorical columns are dictionary codes
//     ([]uint16 for model/pattern/backdrop/market, []uint32 for collection
//     dictionary index and owner). Slug strings are retained only in the
//     sorted slug index, and only when that index is built; with
//     SkipSlugIndex set they are discarded during generation entirely and
//     SlugPrefixBitmap returns an empty bitset (Q4 is then not measurable).
//     ItemAt in compact mode populates categorical/price/listed fields but
//     leaves ID/Slug empty and Num zero.
//
// Concurrency: after Build/Load returns, the read methods (TopByPrice,
// Floors, FacetCounts, SlugPrefixBitmap, OwnerPosting and the bitmap
// accessors) are safe for concurrent use, including the first price
// walks after a not-yet-rebuilt mutation batch: the lazy price-order
// rebuild is synchronized (see ensurePriceOrder) and publishes a fresh
// slice, so concurrent readers share one rebuild and never observe a
// half-rebuilt order. Bitmap/posting accessors return copies, so caller
// mutation of a returned value cannot corrupt engine state or race
// other readers. Mutations (ApplyMutations, UpdatePrice, SetListed)
// remain single-writer and must run between query phases, never
// concurrently with reads (they write price/listed columns that reads
// also read); see the mutation documentation for the prototype cost
// model versus the section 9.6 delta-layer/epoch design.
package filterbench

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/bits"
	"math/rand"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

var ErrInvalid = errors.New("invalid benchmark item")

// ErrVocabTooLarge is returned when a uint16 dictionary column would exceed
// its vocabulary bound (65,536 distinct values). The synthetic vocabs are
// far below this; the bound exists so codes can never silently truncate.
var ErrVocabTooLarge = errors.New("benchmark vocabulary too large for uint16 dictionary")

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

// Clear unsets bit i.
func (b Bitset) Clear(i int) { b[i/64] &^= 1 << (uint(i) % 64) }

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
	// Items is populated only in retain mode (see package docs). Compact
	// engines leave it nil; use ItemAt for a materialized view.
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
	n           int

	// Compact columns; non-nil only in compact mode.
	compact         bool
	prices          []int64
	modelCodes      []uint16
	patternCodes    []uint16
	backdropCodes   []uint16
	marketCodes     []uint16
	collectionCodes []uint32 // dictionary indexes into collectionVals
	ownerCodes      []uint32 // dictionary indexes into ownerNames
	collectionVals  []int
	modelNames      []string
	patternNames    []string
	backdropNames   []string
	marketNames     []string
	ownerNames      []string

	// priceMu guards priceOrder and priceDirty. Rebuilds publish a newly
	// allocated slice and never mutate a previously published backing
	// array, so a snapshot obtained by ensurePriceOrder stays valid for
	// readers even if a later rebuild runs.
	priceMu    sync.RWMutex
	priceDirty bool // priceOrder must be rebuilt before the next price walk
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

// ---- Builder ---------------------------------------------------------------

// BuilderOptions controls Engine storage built by Builder/NewBuilder.
type BuilderOptions struct {
	// RetainItems keeps a []Item (interned strings) on the Engine.
	// When false the Engine uses compact dictionary-coded columns and
	// Items is nil.
	RetainItems bool
	// BuildSlugIndex builds the sorted slug index used by
	// SlugPrefixBitmap. When false, slug strings are not retained
	// beyond a retained Items slice (if any) and prefix queries
	// return empty results.
	BuildSlugIndex bool
}

// Builder accumulates items into dictionary-coded columns and finalizes
// them into an Engine. Not safe for concurrent use. Build may be called
// once; Add after Build is an error.
type Builder struct {
	opts BuilderOptions

	items  []Item // retain mode only
	prices []int64
	listed []bool

	modelIndex    map[string]uint32
	modelNames    []string
	modelCodes    []uint16
	patternIndex  map[string]uint32
	patternNames  []string
	patternCodes  []uint16
	backdropIndex map[string]uint32
	backdropNames []string
	backdropCodes []uint16
	marketIndex   map[string]uint32
	marketNames   []string
	marketCodes   []uint16
	ownerIndex    map[string]uint32
	ownerNames    []string
	ownerCodes    []uint32

	collectionIndex map[int]uint32
	collectionVals  []int
	collectionCodes []uint32

	slugEntries []slugEntry
	built       bool
}

// NewBuilder returns a Builder with the historical Load defaults:
// retain items and build the slug index.
func NewBuilder() *Builder {
	return NewBuilderWithOptions(BuilderOptions{RetainItems: true, BuildSlugIndex: true})
}

// NewBuilderWithOptions returns a Builder with explicit storage options.
func NewBuilderWithOptions(opts BuilderOptions) *Builder {
	return &Builder{
		opts:            opts,
		modelIndex:      make(map[string]uint32),
		patternIndex:    make(map[string]uint32),
		backdropIndex:   make(map[string]uint32),
		marketIndex:     make(map[string]uint32),
		ownerIndex:      make(map[string]uint32),
		collectionIndex: make(map[int]uint32),
	}
}

// Len is the number of items added so far.
func (b *Builder) Len() int { return len(b.prices) }

// preallocate reserves column capacity for a known item count so large
// synthetic builds grow each column exactly once.
func (b *Builder) preallocate(n int) {
	b.prices = make([]int64, 0, n)
	b.listed = make([]bool, 0, n)
	b.modelCodes = make([]uint16, 0, n)
	b.patternCodes = make([]uint16, 0, n)
	b.backdropCodes = make([]uint16, 0, n)
	b.marketCodes = make([]uint16, 0, n)
	b.collectionCodes = make([]uint32, 0, n)
	b.ownerCodes = make([]uint32, 0, n)
	if b.opts.RetainItems {
		b.items = make([]Item, 0, n)
	}
	if b.opts.BuildSlugIndex {
		b.slugEntries = make([]slugEntry, 0, n)
	}
}

func dictCode(index map[string]uint32, names *[]string, s string) (uint32, error) {
	if code, ok := index[s]; ok {
		return code, nil
	}
	if len(*names) >= math.MaxUint16 {
		return 0, ErrVocabTooLarge
	}
	code := uint32(len(*names))
	index[s] = code
	*names = append(*names, s)
	return code, nil
}

// dictCode32 is dictCode without the uint16 vocabulary bound (owners).
func dictCode32(index map[string]uint32, names *[]string, s string) uint32 {
	if code, ok := index[s]; ok {
		return code
	}
	code := uint32(len(*names))
	index[s] = code
	*names = append(*names, s)
	return code
}

func (b *Builder) collectionCode(c int) uint32 {
	if code, ok := b.collectionIndex[c]; ok {
		return code
	}
	code := uint32(len(b.collectionVals))
	b.collectionIndex[c] = code
	b.collectionVals = append(b.collectionVals, c)
	return code
}

// Add validates and appends one item, interning its categorical strings.
// Slug is required only when items are retained or the slug index is
// built; Model, Pattern, Backdrop and Owner are always required (matching
// the Load validation). On error the item is not appended.
func (b *Builder) Add(it Item) error {
	if b.built {
		return ErrInvalid
	}
	if it.Model == "" || it.Pattern == "" || it.Backdrop == "" || it.Owner == "" {
		return ErrInvalid
	}
	if (b.opts.RetainItems || b.opts.BuildSlugIndex) && it.Slug == "" {
		return ErrInvalid
	}
	modelCode, err := dictCode(b.modelIndex, &b.modelNames, it.Model)
	if err != nil {
		return err
	}
	patternCode, err := dictCode(b.patternIndex, &b.patternNames, it.Pattern)
	if err != nil {
		return err
	}
	backdropCode, err := dictCode(b.backdropIndex, &b.backdropNames, it.Backdrop)
	if err != nil {
		return err
	}
	marketCode, err := dictCode(b.marketIndex, &b.marketNames, it.Market)
	if err != nil {
		return err
	}
	ownerCode := dictCode32(b.ownerIndex, &b.ownerNames, it.Owner)
	b.addCoded(codedItem{
		collectionCode: b.collectionCode(it.Collection),
		modelCode:      modelCode,
		patternCode:    patternCode,
		backdropCode:   backdropCode,
		marketCode:     marketCode,
		ownerCode:      ownerCode,
		price:          it.PriceUSDMicro,
		listed:         it.Listed,
		slug:           it.Slug,
		idStr:          it.ID,
		num:            it.Num,
	})
	return nil
}

type codedItem struct {
	collectionCode uint32
	modelCode      uint32
	patternCode    uint32
	backdropCode   uint32
	marketCode     uint32
	ownerCode      uint32
	price          int64
	listed         bool
	slug           string
	idStr          string
	num            int
}

// addCoded appends already-dictionary-coded values. Codes must already be
// registered in the dictionaries.
func (b *Builder) addCoded(c codedItem) {
	id := uint32(len(b.prices))
	b.prices = append(b.prices, c.price)
	b.listed = append(b.listed, c.listed)
	b.modelCodes = append(b.modelCodes, uint16(c.modelCode))
	b.patternCodes = append(b.patternCodes, uint16(c.patternCode))
	b.backdropCodes = append(b.backdropCodes, uint16(c.backdropCode))
	b.marketCodes = append(b.marketCodes, uint16(c.marketCode))
	b.collectionCodes = append(b.collectionCodes, c.collectionCode)
	b.ownerCodes = append(b.ownerCodes, c.ownerCode)
	if b.opts.RetainItems {
		b.items = append(b.items, Item{
			ID:            c.idStr,
			Slug:          c.slug,
			Collection:    b.collectionVals[c.collectionCode],
			Num:           c.num,
			Model:         b.modelNames[c.modelCode],
			Pattern:       b.patternNames[c.patternCode],
			Backdrop:      b.backdropNames[c.backdropCode],
			PriceUSDMicro: c.price,
			Listed:        c.listed,
			Market:        b.marketNames[c.marketCode],
			Owner:         b.ownerNames[c.ownerCode],
		})
	}
	if b.opts.BuildSlugIndex {
		b.slugEntries = append(b.slugEntries, slugEntry{slug: c.slug, id: id})
	}
}

// Build finalizes the Engine. Bitmaps are allocated per dictionary value
// and filled by slice-indexed code lookups (no per-item map hashing);
// owner postings are filled into one flat array by counting sort over
// owner codes, so posting slices are id-ordered views into that array.
func (b *Builder) Build() (*Engine, error) {
	if b.built {
		return nil, ErrInvalid
	}
	b.built = true
	n := len(b.prices)
	if n == 0 {
		return nil, ErrInvalid
	}
	e := &Engine{
		n:           n,
		words:       (n + 63) / 64,
		collections: make(map[int]Bitset, len(b.collectionVals)),
		models:      make(map[string]Bitset, len(b.modelNames)),
		patterns:    make(map[string]Bitset, len(b.patternNames)),
		backdrops:   make(map[string]Bitset, len(b.backdropNames)),
		markets:     make(map[string]Bitset, len(b.marketNames)),
		owners:      make(map[string][]uint32, len(b.ownerNames)),
	}
	e.listed = NewBitset(n)

	collBitmaps := make([]Bitset, len(b.collectionVals))
	for i := range collBitmaps {
		collBitmaps[i] = NewBitset(n)
	}
	modelBitmaps := make([]Bitset, len(b.modelNames))
	for i := range modelBitmaps {
		modelBitmaps[i] = NewBitset(n)
	}
	patternBitmaps := make([]Bitset, len(b.patternNames))
	for i := range patternBitmaps {
		patternBitmaps[i] = NewBitset(n)
	}
	backdropBitmaps := make([]Bitset, len(b.backdropNames))
	for i := range backdropBitmaps {
		backdropBitmaps[i] = NewBitset(n)
	}
	marketBitmaps := make([]Bitset, len(b.marketNames))
	for i := range marketBitmaps {
		marketBitmaps[i] = NewBitset(n)
	}

	// Owner postings by counting sort over owner codes.
	ownerCounts := make([]uint32, len(b.ownerNames))
	for _, code := range b.ownerCodes {
		ownerCounts[code]++
	}
	flatOwners := make([]uint32, n)
	ownerCursor := make([]uint32, len(b.ownerNames))
	ownerStart := make([]uint32, len(b.ownerNames))
	offset := uint32(0)
	for code, cnt := range ownerCounts {
		ownerStart[code] = offset
		ownerCursor[code] = offset
		offset += cnt
	}

	e.priceOrder = make([]uint32, 0, n/12+16)
	for id := range n {
		collBitmaps[b.collectionCodes[id]].Set(id)
		modelBitmaps[b.modelCodes[id]].Set(id)
		patternBitmaps[b.patternCodes[id]].Set(id)
		backdropBitmaps[b.backdropCodes[id]].Set(id)
		marketBitmaps[b.marketCodes[id]].Set(id)
		oc := b.ownerCodes[id]
		flatOwners[ownerCursor[oc]] = uint32(id)
		ownerCursor[oc]++
		if b.listed[id] {
			e.listed.Set(id)
			e.priceOrder = append(e.priceOrder, uint32(id))
		}
	}
	for idx, v := range b.collectionVals {
		e.collections[v] = collBitmaps[idx]
	}
	for idx, name := range b.modelNames {
		e.models[name] = modelBitmaps[idx]
	}
	for idx, name := range b.patternNames {
		e.patterns[name] = patternBitmaps[idx]
	}
	for idx, name := range b.backdropNames {
		e.backdrops[name] = backdropBitmaps[idx]
	}
	for idx, name := range b.marketNames {
		e.markets[name] = marketBitmaps[idx]
	}
	for idx, name := range b.ownerNames {
		start := ownerStart[idx]
		e.owners[name] = flatOwners[start : start+ownerCounts[idx] : start+ownerCounts[idx]]
	}

	prices := b.prices
	slices.SortFunc(e.priceOrder, func(a, b2 uint32) int {
		if prices[a] != prices[b2] {
			if prices[a] < prices[b2] {
				return -1
			}
			return 1
		}
		return int(a) - int(b2)
	})
	if b.opts.BuildSlugIndex {
		slices.SortFunc(b.slugEntries, func(a, b2 slugEntry) int {
			return strings.Compare(a.slug, b2.slug)
		})
		e.sortedSlugs = b.slugEntries
	}
	if b.opts.RetainItems {
		e.Items = b.items
		// Keep listed/price truth in Items: mutations update Items, and
		// priceAt/itemAt read Items when present.
	} else {
		e.compact = true
		e.prices = b.prices
		e.modelCodes = b.modelCodes
		e.patternCodes = b.patternCodes
		e.backdropCodes = b.backdropCodes
		e.marketCodes = b.marketCodes
		e.collectionCodes = b.collectionCodes
		e.ownerCodes = b.ownerCodes
		e.collectionVals = b.collectionVals
		e.modelNames = b.modelNames
		e.patternNames = b.patternNames
		e.backdropNames = b.backdropNames
		e.marketNames = b.marketNames
		e.ownerNames = b.ownerNames
	}
	return e, nil
}

// ---- Loading -----------------------------------------------------------------

// LoadOptions controls LoadWithOptions storage.
type LoadOptions struct {
	// RetainItems keeps []Item on the Engine (Load default behavior).
	RetainItems bool
	// SkipSlugIndex skips building the sorted slug index: slug strings
	// are then retained only inside a retained Items slice, if any,
	// and SlugPrefixBitmap returns empty bitsets.
	SkipSlugIndex bool
}

// Load builds an Engine from NDJSON benchmark items. It retains items
// (with interned categorical strings) and builds the slug index, exactly
// as the original prototype did, apart from interning.
func Load(r io.Reader) (*Engine, error) {
	return LoadWithOptions(r, LoadOptions{RetainItems: true})
}

// LoadWithOptions is Load with explicit storage options.
func LoadWithOptions(r io.Reader, opts LoadOptions) (*Engine, error) {
	b := NewBuilderWithOptions(BuilderOptions{
		RetainItems:    opts.RetainItems,
		BuildSlugIndex: !opts.SkipSlugIndex,
	})
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item Item
		if err := json.Unmarshal([]byte(line), &item); err != nil || item.Slug == "" || item.Model == "" || item.Pattern == "" || item.Backdrop == "" || item.Owner == "" {
			return nil, ErrInvalid
		}
		if err := b.Add(item); err != nil {
			return nil, err
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return b.Build()
}

// ---- Synthetic generation ----------------------------------------------------

// SyntheticOptions controls GenerateSynthetic. Distributions mirror
// ops/benchdata/generate.py (125 collections by Zipf 0.8 sizes, ~8%
// listed, lognormal-ish prices, Zipf-weighted shared vocabularies and a
// cubed-uniform 200k owner pool, BenchNNN-num slugs); the RNG stream
// differs from Python's, so output is distribution-equivalent, not
// byte-identical to the NDJSON generator.
type SyntheticOptions struct {
	Count         int
	Seed          int64
	Collections   int // default 125 when zero
	RetainItems   bool
	SkipSlugIndex bool
}

// Synthetic vocabularies, identical names/weights to generate.py.
var (
	syntheticModels = func() []string {
		s := make([]string, 20)
		for i := range s {
			s[i] = "Model" + twoDigit(i)
		}
		return s
	}()
	syntheticPatterns = func() []string {
		s := make([]string, 15)
		for i := range s {
			s[i] = "Pattern" + twoDigit(i)
		}
		return s
	}()
	syntheticBackdrops = func() []string {
		s := make([]string, 24)
		for i := range s {
			s[i] = "Backdrop" + twoDigit(i)
		}
		return s
	}()
	syntheticMarkets = []string{"mrkt", "portals", "telegram", "getgems"}
	syntheticMarketW = []float64{0.44, 0.34, 0.12, 0.10}
	syntheticNoneIdx = 4 // index of "none" after the four real markets
	syntheticOwners  = 200_000
)

func twoDigit(i int) string {
	return string([]byte{byte('0' + i/10), byte('0' + i%10)})
}

func cumulative(weights []float64) []float64 {
	out := make([]float64, len(weights))
	acc := 0.0
	for i, w := range weights {
		acc += w
		out[i] = acc
	}
	return out
}

func weightedIndex(rng *rand.Rand, cum []float64) int {
	x := rng.Float64() * cum[len(cum)-1]
	i := sort.SearchFloat64s(cum, x)
	if i >= len(cum) {
		i = len(cum) - 1
	}
	return i
}

// GenerateSynthetic builds an Engine in-process from the deterministic
// distribution described on SyntheticOptions: no NDJSON is written or
// read. When RetainItems is false and SkipSlugIndex is true, slug
// strings are never even formatted. When RetainItems is false and the
// slug index is built, slug strings live only in that index.
func GenerateSynthetic(opts SyntheticOptions) (*Engine, error) {
	collections := opts.Collections
	if collections == 0 {
		collections = 125
	}
	if opts.Count <= 0 || collections <= 0 || opts.Count < collections {
		return nil, ErrInvalid
	}
	b := NewBuilderWithOptions(BuilderOptions{
		RetainItems:    opts.RetainItems,
		BuildSlugIndex: !opts.SkipSlugIndex,
	})
	b.preallocate(opts.Count)
	// Pre-register vocabularies in canonical order so codes are stable.
	modelCodes := make([]uint32, len(syntheticModels))
	for i, name := range syntheticModels {
		code, err := dictCode(b.modelIndex, &b.modelNames, name)
		if err != nil {
			return nil, err
		}
		modelCodes[i] = code
	}
	patternCodes := make([]uint32, len(syntheticPatterns))
	for i, name := range syntheticPatterns {
		code, err := dictCode(b.patternIndex, &b.patternNames, name)
		if err != nil {
			return nil, err
		}
		patternCodes[i] = code
	}
	backdropCodes := make([]uint32, len(syntheticBackdrops))
	for i, name := range syntheticBackdrops {
		code, err := dictCode(b.backdropIndex, &b.backdropNames, name)
		if err != nil {
			return nil, err
		}
		backdropCodes[i] = code
	}
	marketCodes := make([]uint32, len(syntheticMarkets)+1)
	for i, name := range syntheticMarkets {
		code, err := dictCode(b.marketIndex, &b.marketNames, name)
		if err != nil {
			return nil, err
		}
		marketCodes[i] = code
	}
	noneCode, err := dictCode(b.marketIndex, &b.marketNames, "none")
	if err != nil {
		return nil, err
	}
	marketCodes[syntheticNoneIdx] = noneCode
	collectionCodes := make([]uint32, collections)
	for rank := range collections {
		collectionCodes[rank] = b.collectionCode(rank)
	}
	// Owner pool: pre-format all 200k owner strings so per-item
	// generation reuses canonical strings instead of allocating, but
	// register dictionary codes lazily on first use so DistinctOwners
	// counts only owners that actually occur (the cubed-uniform draw
	// concentrates on low indexes).
	ownerPool := make([]string, syntheticOwners)
	for i := range ownerPool {
		ownerPool[i] = "0:" + hex64(uint64(i))
	}
	ownerCodeByIdx := make([]uint32, syntheticOwners)
	for i := range ownerCodeByIdx {
		ownerCodeByIdx[i] = math.MaxUint32
	}

	rng := rand.New(rand.NewSource(opts.Seed))
	// Zipf-like collection sizes mirroring generate.py.
	weights := make([]float64, collections)
	totalW := 0.0
	for rank := range collections {
		weights[rank] = 1.0 / math.Pow(float64(rank+1), 0.8)
		totalW += weights[rank]
	}
	sizes := make([]int, collections)
	sizeSum := 0
	for rank := range collections {
		s := int(math.Round(float64(opts.Count) * weights[rank] / totalW))
		if s < 1 {
			s = 1
		}
		sizes[rank] = s
		sizeSum += s
	}
	sizes[0] += opts.Count - sizeSum
	if sizes[0] < 0 {
		sizes[0] = 0
	}

	modelCum := cumulative(zipfWeights(len(syntheticModels), 0.9))
	patternCum := cumulative(zipfWeights(len(syntheticPatterns), 0.7))
	backdropCum := cumulative(zipfWeights(len(syntheticBackdrops), 0.5))
	marketCum := cumulative(syntheticMarketW)
	logMedian := math.Log(50_000_000)
	needSlug := b.opts.RetainItems || b.opts.BuildSlugIndex

	for rank, size := range sizes {
		for num := 1; num <= size; num++ {
			listed := rng.Float64() < 0.08
			price := int64(0)
			marketCode := noneCode
			if listed {
				price = int64(math.Min(10_000_000_000, math.Max(1_000, math.Exp(rng.NormFloat64()*1.1+logMedian))))
				marketCode = marketCodes[weightedIndex(rng, marketCum)]
			}
			u := rng.Float64()
			ownerIdx := int(float64(syntheticOwners) * u * u * u)
			if ownerIdx >= syntheticOwners {
				ownerIdx = syntheticOwners - 1
			}
			ownerCode := ownerCodeByIdx[ownerIdx]
			if ownerCode == math.MaxUint32 {
				ownerCode = dictCode32(b.ownerIndex, &b.ownerNames, ownerPool[ownerIdx])
				ownerCodeByIdx[ownerIdx] = ownerCode
			}
			slug := ""
			if needSlug {
				slug = "Bench" + pad3(rank) + "-" + strconv.Itoa(num)
			}
			idStr := ""
			if b.opts.RetainItems {
				idStr = strconv.Itoa(b.Len())
			}
			b.addCoded(codedItem{
				collectionCode: collectionCodes[rank],
				modelCode:      modelCodes[weightedIndex(rng, modelCum)],
				patternCode:    patternCodes[weightedIndex(rng, patternCum)],
				backdropCode:   backdropCodes[weightedIndex(rng, backdropCum)],
				marketCode:     marketCode,
				ownerCode:      ownerCode,
				price:          price,
				listed:         listed,
				slug:           slug,
				idStr:          idStr,
				num:            num,
			})
		}
	}
	return b.Build()
}

func zipfWeights(n int, exponent float64) []float64 {
	w := make([]float64, n)
	for i := range w {
		w[i] = 1.0 / math.Pow(float64(i+1), exponent)
	}
	return w
}

func pad3(i int) string {
	if i < 10 {
		return "00" + strconv.Itoa(i)
	}
	if i < 100 {
		return "0" + strconv.Itoa(i)
	}
	return strconv.Itoa(i)
}

const hexDigits = "0123456789abcdef"

// hex64 formats v as exactly 64 lowercase hex digits, zero-padded,
// mirroring generate.py's f"{owner_idx:064x}" owner strings.
func hex64(v uint64) string {
	var buf [64]byte
	for i := 63; i >= 48; i-- {
		buf[i] = hexDigits[v&0xf]
		v >>= 4
	}
	for i := 47; i >= 0; i-- {
		buf[i] = '0'
	}
	return string(buf[:])
}

// ---- Accessors ---------------------------------------------------------------

func (e *Engine) Len() int { return e.n }

// HasSlugIndex reports whether the sorted slug index was built.
func (e *Engine) HasSlugIndex() bool { return e.sortedSlugs != nil }

func (e *Engine) priceAt(id uint32) int64 {
	if e.compact {
		return e.prices[id]
	}
	return e.Items[id].PriceUSDMicro
}

// PriceOf returns the current price of a dense id.
func (e *Engine) PriceOf(id uint32) (int64, bool) {
	if int(id) >= e.n {
		return 0, false
	}
	return e.priceAt(id), true
}

// IsListed reports whether a dense id is currently listed.
func (e *Engine) IsListed(id uint32) bool {
	if int(id) >= e.n {
		return false
	}
	return e.listed.Has(int(id))
}

func (e *Engine) itemAt(id uint32) Item {
	if !e.compact {
		return e.Items[id]
	}
	return Item{
		Collection:    e.collectionVals[e.collectionCodes[id]],
		Model:         e.modelNames[e.modelCodes[id]],
		Pattern:       e.patternNames[e.patternCodes[id]],
		Backdrop:      e.backdropNames[e.backdropCodes[id]],
		PriceUSDMicro: e.prices[id],
		Listed:        e.listed.Has(int(id)),
		Market:        e.marketNames[e.marketCodes[id]],
		Owner:         e.ownerNames[e.ownerCodes[id]],
	}
}

// ItemAt materializes one item. In compact mode ID and Slug are empty
// and Num is zero (slugs live only in the slug index, if built); all
// categorical, price and listed fields are populated. In retain mode
// it returns the stored Item.
func (e *Engine) ItemAt(id uint32) (Item, bool) {
	if int(id) >= e.n {
		return Item{}, false
	}
	return e.itemAt(id), true
}

// Universe returns a bitset with every document set.
func (e *Engine) Universe() Bitset {
	bits := NewBitset(e.n)
	for i := range e.n {
		bits.Set(i)
	}
	return bits
}

// cloneBitset copies a bitset so callers can never mutate (or race on)
// engine-owned bitmap storage through a returned accessor value.
func cloneBitset(b Bitset) Bitset {
	if b == nil {
		return nil
	}
	out := make(Bitset, len(b))
	copy(out, b)
	return out
}

// The bitmap/posting accessors below return copies, not views into
// engine storage: mutating a returned value affects only the caller's
// copy. (The exported retain-mode Items field is the documented
// exception: it is the retained benchmark slice itself.)
func (e *Engine) CollectionBitmap(collection int) Bitset {
	return cloneBitset(e.collections[collection])
}
func (e *Engine) ModelBitmap(model string) Bitset { return cloneBitset(e.models[model]) }
func (e *Engine) PatternBitmap(pattern string) Bitset {
	return cloneBitset(e.patterns[pattern])
}
func (e *Engine) BackdropBitmap(backdrop string) Bitset {
	return cloneBitset(e.backdrops[backdrop])
}
func (e *Engine) MarketBitmap(market string) Bitset  { return cloneBitset(e.markets[market]) }
func (e *Engine) OwnerPosting(owner string) []uint32 { return slices.Clone(e.owners[owner]) }
func (e *Engine) ListedBitmap() Bitset               { return cloneBitset(e.listed) }
func (e *Engine) DistinctModels() int                { return len(e.models) }
func (e *Engine) DistinctOwners() int                { return len(e.owners) }
func (e *Engine) DistinctCollections() int           { return len(e.collections) }

// CollectionCounts returns item counts per collection value.
func (e *Engine) CollectionCounts() map[int]int {
	counts := make(map[int]int, len(e.collections))
	if e.compact {
		for _, code := range e.collectionCodes {
			counts[e.collectionVals[code]]++
		}
		return counts
	}
	for _, it := range e.Items {
		counts[it.Collection]++
	}
	return counts
}

// ExampleOwnerPosting deterministically picks an owner with 3..10 items
// (lexicographically smallest such owner), or otherwise the largest
// posting (lexicographically smallest on ties). For bench fixtures.
func (e *Engine) ExampleOwnerPosting() (string, int) {
	names := make([]string, 0, len(e.owners))
	for name := range e.owners {
		names = append(names, name)
	}
	sort.Strings(names)
	bestOwner, bestSize := "", 0
	for _, name := range names {
		sz := len(e.owners[name])
		if sz >= 3 && sz <= 10 {
			return name, sz
		}
		if sz > bestSize {
			bestOwner, bestSize = name, sz
		}
	}
	return bestOwner, bestSize
}

// MemoryBits counts full bitmaps held (owners are posting lists, excluded).
func (e *Engine) MemoryBits() int {
	return len(e.models) + len(e.patterns) + len(e.backdrops) + len(e.collections) + len(e.markets)
}

// ---- Bitmap algebra ----------------------------------------------------------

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

// ---- Price walks ---------------------------------------------------------------

// Mutation is one price and/or listed change to a dense id. HasPrice /
// HasListed select which fields apply.
type Mutation struct {
	ID            uint32
	PriceUSDMicro int64
	HasPrice      bool
	Listed        bool
	HasListed     bool
}

// ApplyMutations applies a batch of price/listed changes. Cost model
// (prototype, vs. plan section 9.6): mutations themselves are O(1) each
// (update the price column and/or the listed bitmap); with rebuild=true
// the batch ends with one full price-order rebuild, O(L log L) over
// listed ids, shared across the batch — there is no per-write delta
// layer, epoch snapshot or background compaction. With rebuild=false
// the price order is marked dirty and rebuilt lazily by the next
// TopByPrice/Floors call or an explicit RebuildPriceOrder; that lazy
// rebuild is synchronized, so concurrent first readers after a dirty
// batch share a single rebuild instead of racing each other. Mutations
// are single-writer: they must not run concurrently with queries.
// All ids are validated before any change is applied.
func (e *Engine) ApplyMutations(muts []Mutation, rebuild bool) error {
	for _, m := range muts {
		if int(m.ID) >= e.n {
			return ErrInvalid
		}
	}
	for _, m := range muts {
		if m.HasPrice {
			if e.compact {
				e.prices[m.ID] = m.PriceUSDMicro
			} else {
				e.Items[m.ID].PriceUSDMicro = m.PriceUSDMicro
			}
		}
		if m.HasListed {
			if m.Listed {
				e.listed.Set(int(m.ID))
			} else {
				e.listed.Clear(int(m.ID))
			}
			if !e.compact {
				e.Items[m.ID].Listed = m.Listed
			}
		}
	}
	if len(muts) > 0 {
		e.markPriceDirty()
	}
	if rebuild {
		e.RebuildPriceOrder()
	}
	return nil
}

// markPriceDirty records that priceOrder no longer reflects the price /
// listed columns. It takes the write lock briefly so the flag itself
// never races with readers checking it in ensurePriceOrder.
func (e *Engine) markPriceDirty() {
	e.priceMu.Lock()
	e.priceDirty = true
	e.priceMu.Unlock()
}

// UpdatePrice changes one item's price without rebuilding the price
// order (the next price walk rebuilds lazily, under synchronization).
// Single-writer only; do not run concurrently with queries.
func (e *Engine) UpdatePrice(id uint32, price int64) bool {
	if int(id) >= e.n {
		return false
	}
	if e.compact {
		e.prices[id] = price
	} else {
		e.Items[id].PriceUSDMicro = price
	}
	e.markPriceDirty()
	return true
}

// SetListed flips one item's listed flag without rebuilding the price
// order. Single-writer only; do not run concurrently with queries.
func (e *Engine) SetListed(id uint32, listed bool) bool {
	if int(id) >= e.n {
		return false
	}
	return e.ApplyMutations([]Mutation{{ID: id, Listed: listed, HasListed: true}}, false) == nil
}

// RebuildPriceOrder re-sorts the listed ids by (price, id) from the
// current price column and listed bitmap. It publishes a freshly
// allocated slice under the write lock and never mutates a previously
// published backing array, so snapshots already handed to readers stay
// intact. It reads the price/listed columns, so (like the other
// mutations) it must not run concurrently with a mutation writing
// those columns; concurrent rebuilds/readers alone are safe.
func (e *Engine) RebuildPriceOrder() {
	e.priceMu.Lock()
	defer e.priceMu.Unlock()
	e.rebuildPriceOrderLocked()
}

// rebuildPriceOrderLocked rebuilds and publishes priceOrder. Caller
// must hold priceMu for writing. The new order is built in a fresh
// backing array (not priceOrder[:0] reuse): readers may still be
// walking a previously published slice, and its array must never be
// rewritten under them.
func (e *Engine) rebuildPriceOrderLocked() {
	order := make([]uint32, 0, e.listed.Count())
	for id := range e.n {
		if e.listed.Has(id) {
			order = append(order, uint32(id))
		}
	}
	slices.SortFunc(order, func(a, b uint32) int {
		pa, pb := e.priceAt(a), e.priceAt(b)
		if pa != pb {
			if pa < pb {
				return -1
			}
			return 1
		}
		return int(a) - int(b)
	})
	e.priceOrder = order
	e.priceDirty = false
}

// ensurePriceOrder returns the current price-order snapshot, rebuilding
// it first if a mutation marked it dirty. The fast path takes only a
// read lock; the slow path takes the write lock so exactly one of any
// number of concurrent first readers rebuilds while the rest wait and
// then share the published snapshot. The returned slice is never
// mutated afterwards (rebuilds allocate a fresh backing array), so
// callers may walk it without holding the lock. This replaces the
// previous unsynchronized lazy rebuild, in which concurrent
// TopByPrice/Floors calls after a dirty mutation raced on priceDirty,
// the priceOrder header, and its reused backing array.
func (e *Engine) ensurePriceOrder() []uint32 {
	e.priceMu.RLock()
	if !e.priceDirty {
		order := e.priceOrder
		e.priceMu.RUnlock()
		return order
	}
	e.priceMu.RUnlock()

	e.priceMu.Lock()
	defer e.priceMu.Unlock()
	if e.priceDirty {
		e.rebuildPriceOrderLocked()
	}
	return e.priceOrder
}

// TopByPrice returns up to k listed ids in price order present in candidate
// and within [minPrice, maxPrice] (zero bounds disable that side).
func (e *Engine) TopByPrice(candidate Bitset, k int, minPrice, maxPrice int64) ([]uint32, int) {
	order := e.ensurePriceOrder()
	var out []uint32
	scanned := 0
	for _, id := range order {
		scanned++
		if !candidate.Has(int(id)) {
			continue
		}
		price := e.priceAt(id)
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
	order := e.ensurePriceOrder()
	found := make(map[string]int64, len(wanted))
	scanned := 0
	for _, id := range order {
		scanned++
		if !candidate.Has(int(id)) {
			continue
		}
		value := valueOf(e.itemAt(id))
		if !wanted[value] {
			continue
		}
		if _, ok := found[value]; !ok {
			found[value] = e.priceAt(id)
			if len(found) == len(wanted) {
				break
			}
		}
	}
	return found, scanned
}

// SlugPrefixBitmap returns ids whose slug has the prefix (sorted-index range).
// When no slug index was built it returns an empty bitset.
func (e *Engine) SlugPrefixBitmap(prefix string) Bitset {
	out := NewBitset(e.n)
	if e.sortedSlugs == nil {
		return out
	}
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
