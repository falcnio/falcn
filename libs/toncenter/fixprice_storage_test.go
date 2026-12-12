package toncenter

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// storageTestCell is a test-only TL-B cell builder: logical bits plus ordered
// reference cells. serializeStorageTestBOC flattens the tree in pre-order so
// the root is index 0 and every reference points to a later cell, matching
// the bounds enforced by parseBOC.
type storageTestCell struct {
	bits []bool
	refs []*storageTestCell
}

func (c *storageTestCell) writeBit(value bool) {
	c.bits = append(c.bits, value)
}

func (c *storageTestCell) writeBits(value uint64, count int) {
	for i := count - 1; i >= 0; i-- {
		c.writeBit((value>>uint(i))&1 == 1)
	}
}

func (c *storageTestCell) writeAddressStd(workchain int8, hash [32]byte, anycast bool) {
	c.writeBits(0b10, 2)
	c.writeBit(anycast)
	c.writeBits(uint64(byte(workchain)), 8)
	for _, next := range hash {
		c.writeBits(uint64(next), 8)
	}
}

func (c *storageTestCell) writeCoins(value *big.Int) {
	encoded := value.Bytes()
	c.writeBits(uint64(len(encoded)), 4)
	for _, next := range encoded {
		c.writeBits(uint64(next), 8)
	}
}

func storageTestHash(seed byte) [32]byte {
	var hash [32]byte
	for i := range hash {
		hash[i] = seed
	}
	return hash
}

func storageTestAddressCell(seed byte, anycast bool) *storageTestCell {
	cell := &storageTestCell{}
	cell.writeAddressStd(-1, storageTestHash(seed), anycast)
	return cell
}

func storageTestAppendUint(out []byte, value uint64, width int) []byte {
	for shift := 8 * (width - 1); shift >= 0; shift -= 8 {
		out = append(out, byte(value>>uint(shift)))
	}
	return out
}

func serializeStorageTestBOC(root *storageTestCell) string {
	var ordered []*storageTestCell
	index := make(map[*storageTestCell]int)
	var visit func(*storageTestCell)
	visit = func(cell *storageTestCell) {
		index[cell] = len(ordered)
		ordered = append(ordered, cell)
		for _, next := range cell.refs {
			visit(next)
		}
	}
	visit(root)

	width := 1
	for 1<<(8*width) <= len(ordered) {
		width++
	}
	var cellBytes []byte
	for _, cell := range ordered {
		bitLen := len(cell.bits)
		byteLen := (bitLen + 7) / 8
		data := make([]byte, byteLen)
		for i, bit := range cell.bits {
			if bit {
				data[i/8] |= 1 << uint(7-i%8)
			}
		}
		var d2 byte
		if bitLen%8 == 0 {
			d2 = byte(byteLen * 2)
		} else {
			d2 = byte((byteLen-1)*2 + 1)
			data[bitLen/8] |= 1 << uint(7-bitLen%8)
		}
		cellBytes = append(cellBytes, byte(len(cell.refs)), d2)
		cellBytes = append(cellBytes, data...)
		for _, next := range cell.refs {
			cellBytes = storageTestAppendUint(cellBytes, uint64(index[next]), width)
		}
	}
	offsets := 1
	for 1<<(8*offsets) <= len(cellBytes) {
		offsets++
	}
	out := []byte{0xb5, 0xee, 0x9c, 0x72, byte(width), byte(offsets)}
	out = storageTestAppendUint(out, uint64(len(ordered)), width)
	out = storageTestAppendUint(out, 1, width) // roots
	out = storageTestAppendUint(out, 0, width) // absent
	out = storageTestAppendUint(out, uint64(len(cellBytes)), offsets)
	out = storageTestAppendUint(out, 0, width) // root index
	out = append(out, cellBytes...)
	return base64.StdEncoding.EncodeToString(out)
}

type storageFixtureOptions struct {
	complete       bool
	price          string
	soldAt         uint32
	soldQueryID    uint64
	feePercent     uint32
	royaltyPercent uint32
	createdAt      uint32
	ownerPresent   bool
	feePresent     bool
	royaltyPresent bool
	badMarketplace bool
	coinsLen15     bool
	truncateRoot   int
	extraRootBit   bool
	omitStaticRef  bool
	extraRootRef   bool
	dictAbsent     bool
}

func buildFixPriceStorageBOC(t testing.TB, opts storageFixtureOptions) string {
	t.Helper()
	price, ok := new(big.Int).SetString(opts.price, 10)
	if !ok {
		t.Fatalf("invalid fixture price %q", opts.price)
	}

	// Tolk address? fields are inline MsgAddress values (verified live):
	// addr_std when present, addr_none (00) when absent. No refs.
	static := &storageTestCell{}
	if opts.feePresent {
		static.writeAddressStd(0, storageTestHash(0xcc), false)
	} else {
		static.writeBits(0b00, 2)
	}
	if opts.royaltyPresent {
		static.writeAddressStd(0, storageTestHash(0xdd), true)
	} else {
		static.writeBits(0b00, 2)
	}
	static.writeBits(uint64(opts.feePercent), 17)
	static.writeBits(uint64(opts.royaltyPercent), 17)
	static.writeAddressStd(0, storageTestHash(0xee), false)
	static.writeBits(uint64(opts.createdAt), 32)

	root := &storageTestCell{}
	root.writeBit(opts.complete)
	if opts.badMarketplace {
		root.writeBits(0b01, 2)
	} else {
		root.writeAddressStd(0, storageTestHash(0xaa), false)
	}
	if opts.ownerPresent {
		root.writeAddressStd(0, storageTestHash(0xbb), true)
	} else {
		root.writeBits(0b00, 2)
	}
	if opts.coinsLen15 {
		root.writeBits(15, 4)
		for i := 0; i < 15; i++ {
			root.writeBits(1, 8)
		}
	} else {
		root.writeCoins(price)
	}
	root.writeBits(uint64(opts.soldAt), 32)
	root.writeBits(uint64(opts.soldQueryID), 64)
	// HashmapE presence bit for jettonPrices (present unless opted out).
	root.writeBit(!opts.dictAbsent)
	if opts.extraRootBit {
		root.writeBit(true)
	}
	if opts.truncateRoot > 0 {
		root.bits = root.bits[:len(root.bits)-opts.truncateRoot]
	}
	if !opts.omitStaticRef {
		root.refs = append(root.refs, static)
	}
	if !opts.dictAbsent {
		dict := &storageTestCell{}
		dict.writeBit(false)
		root.refs = append(root.refs, dict)
	}
	if opts.extraRootRef {
		extra := &storageTestCell{}
		extra.writeBit(true)
		root.refs = append(root.refs, extra)
	}
	return serializeStorageTestBOC(root)
}

func validStorageFixture() storageFixtureOptions {
	return storageFixtureOptions{
		price:          "1250000000000000",
		feePercent:     25000,
		royaltyPercent: 5000,
		createdAt:      1690000000,
		ownerPresent:   true,
		feePresent:     true,
		royaltyPresent: true,
	}
}

var storageSeeds = []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee}

func TestDecodeFixPriceStorageRoundTrip(t *testing.T) {
	active := validStorageFixture()
	activeAbsent := active
	activeAbsent.ownerPresent = false
	activeAbsent.feePresent = false
	activeAbsent.royaltyPresent = false
	sold := active
	sold.complete = true
	sold.soldAt = 1700000000
	sold.soldQueryID = 42
	sold.feePresent = false
	cancelled := active
	cancelled.complete = true
	zeroPrice := activeAbsent
	zeroPrice.price = "0"

	cases := []struct {
		name    string
		opts    storageFixtureOptions
		want    FixPriceStorageState
		outcome string
	}{
		{
			name:    "active owner and fee present",
			opts:    active,
			want:    FixPriceStorageState{IsComplete: false, FullPriceNative: "1250000000000000", SoldAt: 0, SoldQueryID: 0, FeePercent: 25000, RoyaltyPercent: 5000, CreatedAt: 1690000000},
			outcome: "active",
		},
		{
			name:    "active owner and fee absent",
			opts:    activeAbsent,
			want:    FixPriceStorageState{IsComplete: false, FullPriceNative: "1250000000000000", SoldAt: 0, SoldQueryID: 0, FeePercent: 25000, RoyaltyPercent: 5000, CreatedAt: 1690000000},
			outcome: "active",
		},
		{
			name:    "sold",
			opts:    sold,
			want:    FixPriceStorageState{IsComplete: true, FullPriceNative: "1250000000000000", SoldAt: 1700000000, SoldQueryID: 42, FeePercent: 25000, RoyaltyPercent: 5000, CreatedAt: 1690000000},
			outcome: "sold",
		},
		{
			name:    "cancelled",
			opts:    cancelled,
			want:    FixPriceStorageState{IsComplete: true, FullPriceNative: "1250000000000000", SoldAt: 0, SoldQueryID: 0, FeePercent: 25000, RoyaltyPercent: 5000, CreatedAt: 1690000000},
			outcome: "cancelled",
		},
		{
			name:    "zero price",
			opts:    zeroPrice,
			want:    FixPriceStorageState{IsComplete: false, FullPriceNative: "0", SoldAt: 0, SoldQueryID: 0, FeePercent: 25000, RoyaltyPercent: 5000, CreatedAt: 1690000000},
			outcome: "active",
		},
		{
			name: "empty jetton dict inline",
			opts: func() storageFixtureOptions {
				o := activeAbsent
				o.dictAbsent = true
				return o
			}(),
			want:    FixPriceStorageState{IsComplete: false, FullPriceNative: "1250000000000000", SoldAt: 0, SoldQueryID: 0, FeePercent: 25000, RoyaltyPercent: 5000, CreatedAt: 1690000000},
			outcome: "active",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state, err := DecodeFixPriceStorage(buildFixPriceStorageBOC(t, tc.opts))
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if !reflect.DeepEqual(state, tc.want) {
				t.Fatalf("state = %+v, want %+v", state, tc.want)
			}
			if state.outcome() != tc.outcome {
				t.Fatalf("outcome = %q, want %q", state.outcome(), tc.outcome)
			}
			if err := state.Validate(); err != nil {
				t.Fatalf("decoded state invalid: %v", err)
			}
		})
	}
}

func TestDecodeFixPriceStoragePrivacyAndJSON(t *testing.T) {
	state, err := DecodeFixPriceStorage(buildFixPriceStorageBOC(t, validStorageFixture()))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	for _, seed := range storageSeeds {
		// The full 256-bit synthetic hash for this seed, lowercase hex.
		full := strings.Repeat(fmt.Sprintf("%02x", seed), 32)
		if strings.Contains(string(raw), full) {
			t.Fatalf("synthetic address hash for seed %#x leaked into projection: %s", seed, raw)
		}
	}
	var restored FixPriceStorageState
	if err := json.Unmarshal(raw, &restored); err != nil || !reflect.DeepEqual(restored, state) {
		t.Fatalf("JSON round trip: %+v err=%v", restored, err)
	}
	// Closed keys: an injected address field is rejected on replay.
	withAddress := strings.Replace(string(raw), `"created_at":1690000000}`, `"created_at":1690000000,"address":"aa"}`, 1)
	if withAddress == string(raw) {
		t.Fatal("test setup: created_at anchor not found")
	}
	var bad FixPriceStorageState
	if err := json.Unmarshal([]byte(withAddress), &bad); err == nil {
		t.Fatal("injected address field accepted")
	}
	// Percent and soldAt invariants are re-validated on replay.
	overFee := strings.Replace(string(raw), `"fee_percent":25000`, `"fee_percent":131072`, 1)
	if err := json.Unmarshal([]byte(overFee), &bad); err == nil {
		t.Fatal("fee percent above 17 bits accepted")
	}
	activeSold := strings.Replace(string(raw), `"sold_at":0`, `"sold_at":5`, 1)
	if err := json.Unmarshal([]byte(activeSold), &bad); err == nil {
		t.Fatal("active sale with soldAt accepted")
	}
}

func TestDecodeFixPriceStorageFailsClosed(t *testing.T) {
	valid := buildFixPriceStorageBOC(t, validStorageFixture())
	decoded, err := base64.StdEncoding.DecodeString(valid)
	if err != nil {
		t.Fatal(err)
	}
	truncatedBOC := base64.StdEncoding.EncodeToString(decoded[:len(decoded)-1])

	mutate := func(fn func(*storageFixtureOptions)) string {
		opts := validStorageFixture()
		fn(&opts)
		return buildFixPriceStorageBOC(t, opts)
	}
	cases := map[string]string{
		"truncated root bits": mutate(func(o *storageFixtureOptions) { o.truncateRoot = 10 }),
		"truncated BOC bytes": truncatedBOC,
		"bad address tag":     mutate(func(o *storageFixtureOptions) { o.badMarketplace = true }),
		"coins length 15":     mutate(func(o *storageFixtureOptions) { o.coinsLen15 = true }),
		"missing static ref":  mutate(func(o *storageFixtureOptions) { o.omitStaticRef = true }),
		"extra root ref":      mutate(func(o *storageFixtureOptions) { o.extraRootRef = true }),
		"leftover root bit":   mutate(func(o *storageFixtureOptions) { o.extraRootBit = true }),
		"active with soldAt":  mutate(func(o *storageFixtureOptions) { o.soldAt = 5 }),
		"garbage base64":      "!!!not-base64!!!",
		"empty input":         "",
	}
	// Keep map iteration deterministic enough for failure messages.
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			state, err := DecodeFixPriceStorage(cases[name])
			if err != ErrInvalid {
				t.Fatalf("err = %v, state = %+v; want ErrInvalid", err, state)
			}
		})
	}
}
