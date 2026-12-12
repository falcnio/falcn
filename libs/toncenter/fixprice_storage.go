package toncenter

import (
	"math/big"
	"math/bits"

	"github.com/lochin-app/lochin/libs/sources"
)

// FixPriceStorageState is the numeric projection of the on-chain
// GetgemsNftFixpriceSaleV4R1Storage account-data cell together with its
// referenced static-data cell. Address slots (marketplace, NFT owner, fee,
// royalty and NFT item) are parsed only for bit alignment and are never
// retained, logged or returned. The Jetton price dictionary (HashmapE:
// presence bit plus optional root reference) is parsed for shape only and
// its contents are ignored. FullPriceNative is TL-B Coins
// (nano-GRAM) as an exact decimal string; zero disables GRAM purchases.
type FixPriceStorageState struct {
	IsComplete      bool   `json:"is_complete"`
	FullPriceNative string `json:"full_price_native"`
	SoldAt          uint32 `json:"sold_at"`
	SoldQueryID     uint64 `json:"sold_query_id"`
	FeePercent      uint32 `json:"fee_percent"`
	RoyaltyPercent  uint32 `json:"royalty_percent"`
	CreatedAt       uint32 `json:"created_at"`
}

func (s FixPriceStorageState) Validate() error {
	if !uintDecimal(s.FullPriceNative, 256) || s.FeePercent > 131071 || s.RoyaltyPercent > 131071 {
		return ErrInvalid
	}
	// ABI invariant mirrored from FixPriceGetterState: soldAt is zero unless
	// the sale completed by selling.
	if !s.IsComplete && s.SoldAt != 0 {
		return ErrInvalid
	}
	return nil
}

// outcome mirrors FixPriceGetterState.outcome for a successfully decoded
// storage cell: there is no exit-code failure mode, so "unavailable" never
// occurs here.
func (s FixPriceStorageState) outcome() string {
	if !s.IsComplete {
		return "active"
	}
	if s.SoldAt > 0 {
		return "sold"
	}
	return "cancelled"
}

func (s *FixPriceStorageState) UnmarshalJSON(data []byte) error {
	type plain FixPriceStorageState
	var value plain
	if sources.DecodeObject(data, &value, []string{"is_complete", "full_price_native", "sold_at", "sold_query_id", "fee_percent", "royalty_percent", "created_at"}, nil) != nil {
		return ErrInvalid
	}
	*s = FixPriceStorageState(value)
	return s.Validate()
}

// storageBitReader reads big-endian TL-B fields from one ordinary cell. The
// valid bit length excludes any augmentation padding; the padding pattern
// itself was already validated by parseBOC.
type storageBitReader struct {
	data   []byte
	bitLen int
	pos    int
}

func newStorageBitReader(cell codeCell) (*storageBitReader, bool) {
	if cell.library {
		return nil, false
	}
	d2 := int(cell.descriptor[1])
	n := len(cell.data)
	if n != (d2+1)/2 {
		return nil, false
	}
	var bitLen int
	if d2%2 == 0 {
		bitLen = d2 / 2 * 8
	} else {
		if n == 0 {
			return nil, false
		}
		trailing := bits.TrailingZeros8(cell.data[n-1])
		if trailing > 6 {
			return nil, false
		}
		// The lowest set bit of the last byte is the augmentation terminator;
		// valid data bits in that byte are the bits above it.
		bitLen = (n-1)*8 + 7 - trailing
	}
	return &storageBitReader{data: cell.data, bitLen: bitLen}, true
}

func (r *storageBitReader) readBits(count int) (uint64, error) {
	if count < 0 || count > 64 || r.pos < 0 || count > r.bitLen-r.pos {
		return 0, ErrInvalid
	}
	var value uint64
	for i := 0; i < count; i++ {
		byteIndex := (r.pos + i) / 8
		shift := uint(7 - (r.pos+i)%8)
		value = value<<1 | uint64((r.data[byteIndex]>>shift)&1)
	}
	r.pos += count
	return value, nil
}

// skipBits advances past count bits without materialising them, so skipped
// address hashes are never copied into a value.
func (r *storageBitReader) skipBits(count int) error {
	if count < 0 || r.pos < 0 || count > r.bitLen-r.pos {
		return ErrInvalid
	}
	r.pos += count
	return nil
}

func (r *storageBitReader) readBool() (bool, error) {
	value, err := r.readBits(1)
	return value != 0, err
}

func (r *storageBitReader) readUint(count int) (uint64, error) {
	return r.readBits(count)
}

// readAddress parses one MsgAddress for alignment only. The workchain and
// account hash are skipped bit by bit and never materialised.
func (r *storageBitReader) readAddress() error {
	tag, err := r.readBits(2)
	if err != nil {
		return err
	}
	switch tag {
	case 0: // addr_none: nothing follows.
		return nil
	case 2: // addr_std: anycast bit, signed workchain byte, 256-bit hash.
		return r.skipBits(1 + 8 + 256)
	default:
		return ErrInvalid
	}
}

func (r *storageBitReader) readCoins() (string, error) {
	length, err := r.readBits(4)
	if err != nil {
		return "", err
	}
	if length == 15 {
		return "", ErrInvalid
	}
	if length == 0 {
		return "0", nil
	}
	value := new(big.Int)
	for i := uint64(0); i < length; i++ {
		next, err := r.readBits(8)
		if err != nil {
			return "", err
		}
		value.Lsh(value, 8)
		value.Or(value, new(big.Int).SetUint64(next))
	}
	return value.String(), nil
}

func (r *storageBitReader) exhausted() bool {
	return r.pos == r.bitLen
}

// storageCellReader tracks the reference cursor of one cell in field order.
// Optional-address references are consumed before later reference fields of
// the same cell, exactly in declaration order.
type storageCellReader struct {
	cells  []codeCell
	cell   codeCell
	bits   *storageBitReader
	refPos int
}

// readOptionalAddress reads a Tolk address? field. Verified against a
// live V4R1 account-data cell (2026-12-11, cross-checked field-by-field
// against its getter): optional addresses are inline MsgAddress values
// (addr_none tag = absent, addr_std = present) with no presence bit and
// no reference cell.
func (r *storageCellReader) readOptionalAddress() error {
	return r.bits.readAddress()
}

// DecodeFixPriceStorage decodes the base64 BOC of a GetgemsNftFixpriceSaleV4R1
// account-data cell (root = storage struct; references are static data then,
// when the trailing HashmapE bit is set, the Jetton dictionary root).
// Encoding verified live 2026-12-11 against a catalog-known V4R1 sale
// contract: every numeric field matched the block-bound getter facts.
// It performs no network or provider request and retains no address bytes.
// Any malformation — bad framing, truncated or leftover bits, unsupported
// address tags, reserved Coins length, or a reference count other than the
// exactly-consumed optional/static/dictionary references — fails closed with
// ErrInvalid.
func DecodeFixPriceStorage(encodedBOC string) (FixPriceStorageState, error) {
	cells, err := parseBOC(encodedBOC)
	if err != nil || len(cells) == 0 {
		return FixPriceStorageState{}, ErrInvalid
	}
	root := cells[0]
	rootBits, ok := newStorageBitReader(root)
	if !ok {
		return FixPriceStorageState{}, ErrInvalid
	}
	rootReader := &storageCellReader{cells: cells, cell: root, bits: rootBits}

	isComplete, err := rootBits.readBool()
	if err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	// marketplaceAddress is inline; parse for alignment and discard.
	if err := rootBits.readAddress(); err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	if err := rootReader.readOptionalAddress(); err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	fullPrice, err := rootBits.readCoins()
	if err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	soldAt, err := rootBits.readUint(32)
	if err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	soldQueryID, err := rootBits.readUint(64)
	if err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	// Trailing HashmapE presence bit for jettonPrices (verified live):
	// 1 = dictionary root follows as the second reference, 0 = empty
	// dictionary inline. Dictionary contents are ignored.
	hasDict, err := rootBits.readBool()
	if err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	if !rootBits.exhausted() {
		return FixPriceStorageState{}, ErrInvalid
	}
	wantRefs := 1 // staticData
	if hasDict {
		wantRefs++
	}
	if len(root.refs) != wantRefs {
		return FixPriceStorageState{}, ErrInvalid
	}
	staticIndex := root.refs[0]

	staticCell := cells[staticIndex]
	staticBits, ok := newStorageBitReader(staticCell)
	if !ok {
		return FixPriceStorageState{}, ErrInvalid
	}
	staticReader := &storageCellReader{cells: cells, cell: staticCell, bits: staticBits}
	if err := staticReader.readOptionalAddress(); err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	if err := staticReader.readOptionalAddress(); err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	feePercent, err := staticBits.readUint(17)
	if err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	royaltyPercent, err := staticBits.readUint(17)
	if err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	// nftAddress is inline; parse for alignment and discard.
	if err := staticBits.readAddress(); err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	createdAt, err := staticBits.readUint(32)
	if err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	if !staticBits.exhausted() {
		return FixPriceStorageState{}, ErrInvalid
	}
	if len(staticCell.refs) != 0 {
		return FixPriceStorageState{}, ErrInvalid
	}

	state := FixPriceStorageState{
		IsComplete:      isComplete,
		FullPriceNative: fullPrice,
		SoldAt:          uint32(soldAt),
		SoldQueryID:     soldQueryID,
		FeePercent:      uint32(feePercent),
		RoyaltyPercent:  uint32(royaltyPercent),
		CreatedAt:       uint32(createdAt),
	}
	if err := state.Validate(); err != nil {
		return FixPriceStorageState{}, ErrInvalid
	}
	return state, nil
}
