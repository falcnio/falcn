package toncenter

import (
	"math/bits"
	"strconv"
)

// TelegramSaleCodeHash is the code of the contract that holds one gift while it
// is on sale on Telegram's market, as Toncenter reports code_hash. TonAPI does
// not recognise it, so it reports the contract as the gift's owner. Verified
// 2026-12-31 (docs/implementation-progress.md): each contract holds one gift and
// its data names the address that sent the gift in, then the gift.
const TelegramSaleCodeHash = "8k0Y8Bj2bsonmo84WeXCgQ2xUkCsKnQpJf/2jWVCtJA="

const stdAddressBits = 267

// DecodeTelegramSale reads the seller and the gift's NFT address from the data
// of a contract whose code is TelegramSaleCodeHash: the first two addresses of
// the cell the root refers to.
func DecodeTelegramSale(data string) (seller, nft string, err error) {
	cells, err := parseBOC(data)
	if err != nil || len(cells[0].refs) != 1 {
		return "", "", ErrInvalid
	}
	cell := cells[cells[0].refs[0]]
	length := len(cell.data) * 8
	if cell.descriptor[1]&1 != 0 {
		length -= bits.TrailingZeros8(cell.data[len(cell.data)-1]) + 1
	}
	if length < 2*stdAddressBits {
		return "", "", ErrInvalid
	}
	seller, ok := stdAddressAt(cell.data, 0)
	nft, second := stdAddressAt(cell.data, stdAddressBits)
	if !ok || !second {
		return "", "", ErrInvalid
	}
	return seller, nft, nil
}

// stdAddressAt reads an addr_std without anycast; the caller checked bounds.
func stdAddressAt(data []byte, at int) (string, bool) {
	read := func(offset, width int) (value byte) {
		for i := offset; i < offset+width; i++ {
			value = value<<1 | data[i/8]>>(7-i%8)&1
		}
		return value
	}
	if read(at, 3) != 0b100 {
		return "", false
	}
	const digits = "0123456789abcdef"
	account := make([]byte, 0, 64)
	for i := 0; i < 32; i++ {
		b := read(at+11+8*i, 8)
		account = append(account, digits[b>>4], digits[b&15])
	}
	return strconv.Itoa(int(int8(read(at+3, 8)))) + ":" + string(account), true
}
