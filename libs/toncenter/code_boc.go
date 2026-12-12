package toncenter

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"math/bits"
	"strings"
)

const maxCodeBOCBytes = 262144
const maxCodeBOCCells = 2048
const maxCodeBOCDepth = 1024

// CodeBOCInfo describes a computed level-zero representation hash. It is not
// SHA-256 of the BOC container and does not prove an account deployment.
// Library references are hashed as cells, never dereferenced or equated to the
// referenced library hash. No code bytes or account-data cells are retained.
type CodeBOCInfo struct {
	CodeHash          string  `json:"code_hash"`
	CellCount         uint32  `json:"cell_count"`
	ByteLength        uint32  `json:"byte_length"`
	Depth             uint32  `json:"depth"`
	LibraryReferences uint32  `json:"library_references"`
	RootLibraryHash   *string `json:"root_library_hash"`
}

func (i CodeBOCInfo) Validate() error {
	if !canonicalHash(i.CodeHash) || i.CellCount == 0 || i.CellCount > maxCodeBOCCells || i.ByteLength < 13 || i.ByteLength > maxCodeBOCBytes || i.Depth > maxCodeBOCDepth || i.Depth >= i.CellCount || i.LibraryReferences > i.CellCount || i.RootLibraryHash != nil && (!canonicalHash(*i.RootLibraryHash) || i.CellCount != 1 || i.Depth != 0 || i.LibraryReferences != 1) {
		return ErrInvalid
	}
	return nil
}

type codeCell struct {
	descriptor [2]byte
	data       []byte
	refs       []int
	hash       [32]byte
	depth      uint16
	library    bool
}

// HashCodeBOC supports one complete root, ordinary level-zero cells and exact
// level-zero library-reference cells. Indexed/CRC32C encodings are checked.
// Other exotic/level/hash-cache formats fail closed. Counts, bytes and depth
// are bounded before graph allocation or hashing. No recursive traversal.
func HashCodeBOC(encoded string) (CodeBOCInfo, error) {
	cells, length, err := parseBOCWithLength(encoded)
	if err != nil {
		return CodeBOCInfo{}, err
	}
	libraries := uint32(0)
	for i := range cells {
		if cells[i].library {
			libraries++
		}
	}
	info := CodeBOCInfo{hex.EncodeToString(cells[0].hash[:]), uint32(len(cells)), uint32(length), uint32(cells[0].depth), libraries, nil}
	if cells[0].library {
		library := hex.EncodeToString(cells[0].data[1:])
		info.RootLibraryHash = &library
	}
	return info, info.Validate()
}

// parseBOC decodes and fully validates a single-root BOC into cells in
// serialization order (root first, every reference pointing to a later cell).
// It shares the exact bounds and checks of HashCodeBOC; representation hashes
// and depths are computed during parsing and may be ignored by callers that
// only need cell descriptors, data and references.
func parseBOC(encoded string) ([]codeCell, error) {
	cells, _, err := parseBOCWithLength(encoded)
	return cells, err
}

// parseBOCWithLength is the shared parser behind parseBOC and HashCodeBOC.
// It also returns the decoded byte length before any CRC32C trailer is
// stripped, which CodeBOCInfo.ByteLength must preserve unchanged.
func parseBOCWithLength(encoded string) ([]codeCell, int, error) {
	if len(encoded) == 0 || len(encoded) > base64.StdEncoding.EncodedLen(maxCodeBOCBytes) || strings.ContainsAny(encoded, "\r\n \t") {
		return nil, 0, ErrInvalid
	}
	var data []byte
	for _, encoding := range []*base64.Encoding{base64.StdEncoding.Strict(), base64.RawStdEncoding.Strict(), base64.URLEncoding.Strict(), base64.RawURLEncoding.Strict()} {
		var err error
		data, err = encoding.DecodeString(encoded)
		if err == nil {
			break
		}
		data = nil
	}
	length := len(data)
	if length < 13 || length > maxCodeBOCBytes || binary.BigEndian.Uint32(data[:4]) != 0xb5ee9c72 {
		return nil, 0, ErrInvalid
	}
	flags, width, offsets := data[4], int(data[4]&7), int(data[5])
	if flags&0x38 != 0 || width < 1 || width > 4 || offsets < 1 || offsets > 8 {
		return nil, 0, ErrInvalid
	}
	if flags&0x40 != 0 {
		end := len(data) - 4
		if binary.LittleEndian.Uint32(data[end:]) != crc32.Checksum(data[:end], getterAddressCRC32C) {
			return nil, 0, ErrInvalid
		}
		data = data[:end]
	}
	position := 6
	count, ok := readGetterBOCUint(data, &position, width)
	if !ok || count == 0 || count > maxCodeBOCCells {
		return nil, 0, ErrInvalid
	}
	roots, ok := readGetterBOCUint(data, &position, width)
	if !ok || roots != 1 {
		return nil, 0, ErrInvalid
	}
	absent, ok := readGetterBOCUint(data, &position, width)
	if !ok || absent != 0 {
		return nil, 0, ErrInvalid
	}
	total, ok := readGetterBOCUint(data, &position, offsets)
	if !ok || total == 0 || total > maxCodeBOCBytes {
		return nil, 0, ErrInvalid
	}
	root, ok := readGetterBOCUint(data, &position, width)
	if !ok || root != 0 {
		return nil, 0, ErrInvalid
	}
	var index []uint64
	if flags&0x80 != 0 {
		index = make([]uint64, int(count))
		for i := range index {
			index[i], ok = readGetterBOCUint(data, &position, offsets)
			if !ok || index[i] > total || i > 0 && index[i] <= index[i-1] {
				return nil, 0, ErrInvalid
			}
		}
	}
	if uint64(len(data)-position) != total {
		return nil, 0, ErrInvalid
	}
	start := position
	cells := make([]codeCell, int(count))
	incoming := make([]uint16, int(count))
	for i := range cells {
		if len(data)-position < 2 {
			return nil, 0, ErrInvalid
		}
		d1, d2 := data[position], data[position+1]
		position += 2
		refs, n := int(d1&7), (int(d2)+1)/2
		if d1&0xf0 != 0 || refs > 4 || len(data)-position < n {
			return nil, 0, ErrInvalid
		}
		cell := &cells[i]
		cell.descriptor, cell.data = [2]byte{d1, d2}, data[position:position+n]
		position += n
		if d1&8 != 0 {
			if refs != 0 || d2 != 66 || cell.data[0] != 2 {
				return nil, 0, ErrInvalid
			}
			cell.library = true
		} else if d2&1 != 0 && (n == 0 || cell.data[n-1] == 0 || bits.TrailingZeros8(cell.data[n-1]) > 6) {
			return nil, 0, ErrInvalid
		}
		cell.refs = make([]int, refs)
		for j := range cell.refs {
			ref, valid := readGetterBOCUint(data, &position, width)
			if !valid || ref <= uint64(i) || ref >= count {
				return nil, 0, ErrInvalid
			}
			cell.refs[j] = int(ref)
			incoming[ref]++
		}
		if index != nil && index[i] != uint64(position-start) {
			return nil, 0, ErrInvalid
		}
	}
	if position != len(data) {
		return nil, 0, ErrInvalid
	}
	for i := len(cells) - 1; i >= 0; i-- {
		if i > 0 && incoming[i] == 0 {
			return nil, 0, ErrInvalid
		}
		cell := &cells[i]
		repr := make([]byte, 0, 2+len(cell.data)+34*len(cell.refs))
		repr = append(repr, cell.descriptor[:]...)
		repr = append(repr, cell.data...)
		for _, ref := range cell.refs {
			depth := cells[ref].depth
			if depth >= maxCodeBOCDepth {
				return nil, 0, ErrInvalid
			}
			if depth+1 > cell.depth {
				cell.depth = depth + 1
			}
			repr = binary.BigEndian.AppendUint16(repr, depth)
		}
		for _, ref := range cell.refs {
			repr = append(repr, cells[ref].hash[:]...)
		}
		cell.hash = sha256.Sum256(repr)
	}
	return cells, length, nil
}
