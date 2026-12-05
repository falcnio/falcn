package sources

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"strconv"
	"strings"
)

var addressCRC32C = crc32.MakeTable(crc32.Castagnoli)

// DecodeAddressBOC accepts only a bounded, ordinary one-cell MsgAddress BOC.
// It does not decode arbitrary cells, content, owners, libraries or proofs.
func DecodeAddressBOC(encoded string) (*string, error) {
	if len(encoded) == 0 || len(encoded) > 256 || strings.ContainsAny(encoded, "\r\n \t") {
		return nil, ErrInvalidObservation
	}
	var data []byte
	for _, encoding := range []*base64.Encoding{base64.StdEncoding.Strict(), base64.RawStdEncoding.Strict(), base64.URLEncoding.Strict(), base64.RawURLEncoding.Strict()} {
		decoded, err := encoding.DecodeString(encoded)
		if err == nil {
			data = decoded
			break
		}
	}
	if len(data) < 6 || binary.BigEndian.Uint32(data[:4]) != 0xb5ee9c72 {
		return nil, ErrInvalidObservation
	}
	flags := data[4]
	sizeWidth, offsetWidth := int(flags&7), int(data[5])
	if flags&0x38 != 0 || sizeWidth < 1 || sizeWidth > 4 || offsetWidth < 1 || offsetWidth > 8 {
		return nil, ErrInvalidObservation
	}
	if flags&0x40 != 0 {
		if len(data) < 10 {
			return nil, ErrInvalidObservation
		}
		end := len(data) - 4
		if binary.LittleEndian.Uint32(data[end:]) != crc32.Checksum(data[:end], addressCRC32C) {
			return nil, ErrInvalidObservation
		}
		data = data[:end]
	}
	position := 6
	cells, ok := readAddressBOCUint(data, &position, sizeWidth)
	if !ok || cells != 1 {
		return nil, ErrInvalidObservation
	}
	roots, ok := readAddressBOCUint(data, &position, sizeWidth)
	if !ok || roots != 1 {
		return nil, ErrInvalidObservation
	}
	absent, ok := readAddressBOCUint(data, &position, sizeWidth)
	if !ok || absent != 0 {
		return nil, ErrInvalidObservation
	}
	total, ok := readAddressBOCUint(data, &position, offsetWidth)
	// addr_none has 2 bits; addr_std without anycast has 267 bits. Including
	// the two descriptors, these are the only possible cell byte lengths.
	if !ok || total != 3 && total != 36 {
		return nil, ErrInvalidObservation
	}
	root, ok := readAddressBOCUint(data, &position, sizeWidth)
	if !ok || root != 0 {
		return nil, ErrInvalidObservation
	}
	if flags&0x80 != 0 {
		end, ok := readAddressBOCUint(data, &position, offsetWidth)
		if !ok || end != total {
			return nil, ErrInvalidObservation
		}
	}
	if uint64(len(data)-position) != total {
		return nil, ErrInvalidObservation
	}
	cell := data[position:]
	// Descriptor zero excludes references, exotic cells, stored hashes and
	// nonzero levels; the bits descriptor and top-up bit must also be exact.
	if cell[0] != 0 {
		return nil, ErrInvalidObservation
	}
	if len(cell) == 3 && cell[1] == 1 && cell[2] == 0x20 {
		return nil, nil
	}
	if len(cell) != 36 || cell[1] != 67 {
		return nil, ErrInvalidObservation
	}
	payload := cell[2:]
	if payload[0]&0xe0 != 0x80 || payload[33]&0x1f != 0x10 {
		return nil, ErrInvalidObservation
	}
	workchain := int8((payload[0]&0x1f)<<3 | payload[1]>>5)
	var account [32]byte
	for index := range account {
		account[index] = payload[index+1]<<3 | payload[index+2]>>5
	}
	value := strconv.FormatInt(int64(workchain), 10) + ":" + hex.EncodeToString(account[:])
	return &value, nil
}

// Widths are checked before reading. Provider cell counts never allocate storage.
func readAddressBOCUint(data []byte, position *int, width int) (uint64, bool) {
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
