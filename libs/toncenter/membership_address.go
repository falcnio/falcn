package toncenter

import (
	"github.com/lochin-app/lochin/libs/sources"
	"hash/crc32"
)

var getterAddressCRC32C = crc32.MakeTable(crc32.Castagnoli)

func decodeGetterAddress(encoded string) (*string, error) {
	value, err := sources.DecodeAddressBOC(encoded)
	if err != nil {
		return nil, ErrInvalid
	}
	return value, nil
}

// Widths are checked before reading. Provider cell counts never allocate storage.
func readGetterBOCUint(data []byte, position *int, width int) (uint64, bool) {
	if width < 1 || width > 8 || *position < 0 || *position > len(data) || width > len(data)-*position {
		return 0, false
	}
	var value uint64
	for _, next := range data[*position : *position+width] {
		value = value<<8 | uint64(next)
	}
	*position += width
	return value, true
}
