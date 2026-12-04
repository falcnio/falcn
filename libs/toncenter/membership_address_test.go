package toncenter

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"strings"
	"testing"
)

// Build the address one bit at a time, independently of the decoder's shifts.
func membershipAddressCellForTest(workchain int8, account [32]byte) []byte {
	cell := make([]byte, 36)
	cell[1] = 67
	position := 0
	write := func(value uint64, width int) {
		for bit := width - 1; bit >= 0; bit-- {
			if value&(uint64(1)<<bit) != 0 {
				cell[2+position/8] |= 1 << (7 - position%8)
			}
			position++
		}
	}
	write(2, 2) // addr_std$10
	write(0, 1) // no anycast
	write(uint64(uint8(workchain)), 8)
	for _, value := range account {
		write(uint64(value), 8)
	}
	write(1, 1) // partial-byte top-up bit
	return cell
}

func membershipBOCForTest(cell []byte, indexed, checksum bool, sizeWidth, offsetWidth int) []byte {
	flags := byte(sizeWidth)
	if indexed {
		flags |= 0x80
	}
	if checksum {
		flags |= 0x40
	}
	data := []byte{0xb5, 0xee, 0x9c, 0x72, flags, byte(offsetWidth)}
	appendNumber := func(value uint64, width int) {
		for index := width - 1; index >= 0; index-- {
			data = append(data, byte(value>>uint(index*8)))
		}
	}
	appendNumber(1, sizeWidth)
	appendNumber(1, sizeWidth)
	appendNumber(0, sizeWidth)
	appendNumber(uint64(len(cell)), offsetWidth)
	appendNumber(0, sizeWidth)
	if indexed {
		appendNumber(uint64(len(cell)), offsetWidth)
	}
	data = append(data, cell...)
	if checksum {
		value := crc32.Checksum(data, crc32.MakeTable(crc32.Castagnoli))
		data = binary.LittleEndian.AppendUint32(data, value)
	}
	return data
}

func TestDecodeGetterAddressPreservesEverySignedWorkchainAndAccountBit(t *testing.T) {
	for workchain := -128; workchain <= 127; workchain++ {
		var account [32]byte
		for index := range account {
			account[index] = byte(index*7 + workchain)
		}
		boc := membershipBOCForTest(membershipAddressCellForTest(int8(workchain), account), false, false, 1, 1)
		got, err := decodeGetterAddress(base64.StdEncoding.EncodeToString(boc))
		want := fmt.Sprintf("%d:%s", workchain, hex.EncodeToString(account[:]))
		if err != nil || got == nil || *got != want || !canonicalAddress(*got) {
			t.Fatalf("workchain/account changed for %d: %v", workchain, err)
		}
	}
}

func TestDecodeGetterAddressSupportsExactNoneIndexChecksumAndBoundedHeaderWidths(t *testing.T) {
	var account [32]byte
	for index := range account {
		account[index] = 0xff
	}
	for _, sizeWidth := range []int{1, 2, 4} {
		for _, offsetWidth := range []int{1, 2, 8} {
			for _, indexed := range []bool{false, true} {
				for _, checksum := range []bool{false, true} {
					for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
						for _, none := range []bool{false, true} {
							cell := membershipAddressCellForTest(-1, account)
							if none {
								cell = []byte{0, 1, 0x20}
							}
							boc := membershipBOCForTest(cell, indexed, checksum, sizeWidth, offsetWidth)
							got, err := decodeGetterAddress(encoding.EncodeToString(boc))
							if err != nil || none && got != nil || !none && (got == nil || *got != "-1:"+strings.Repeat("f", 64)) {
								t.Fatalf("address changed for size=%d offset=%d index=%v crc=%v none=%v: %v", sizeWidth, offsetWidth, indexed, checksum, none, err)
							}
						}
					}
				}
			}
		}
	}
	// This checksum vector was calculated separately with the reflected
	// Castagnoli polynomial 0x82f63b78, including the BOC's CRC flag byte.
	if got, err := decodeGetterAddress("te6cckEBAQEAAwAAASCUQYZV"); err != nil || got != nil {
		t.Fatal("little-endian CRC32C golden vector rejected")
	}
}

func TestDecodeGetterAddressRejectsMalformedBOCHeadersAndBounds(t *testing.T) {
	valid := membershipBOCForTest(membershipAddressCellForTest(0, [32]byte{}), false, false, 1, 1)
	for name, mutate := range map[string]func([]byte) []byte{
		"wrong magic":            func(data []byte) []byte { data[0] = 0; return data },
		"legacy indexed magic":   func(data []byte) []byte { copy(data, []byte{0x68, 0xff, 0x65, 0xf3}); return data },
		"legacy CRC magic":       func(data []byte) []byte { copy(data, []byte{0xac, 0xc3, 0xa7, 0x28}); return data },
		"cache bits":             func(data []byte) []byte { data[4] |= 0x20; return data },
		"reserved flag 1":        func(data []byte) []byte { data[4] |= 0x08; return data },
		"reserved flag 2":        func(data []byte) []byte { data[4] |= 0x10; return data },
		"zero count width":       func(data []byte) []byte { data[4] = 0; return data },
		"oversized count width":  func(data []byte) []byte { data[4] = 5; return data },
		"maximum count width":    func(data []byte) []byte { data[4] = 7; return data },
		"zero offset width":      func(data []byte) []byte { data[5] = 0; return data },
		"oversized offset width": func(data []byte) []byte { data[5] = 9; return data },
		"maximum offset width":   func(data []byte) []byte { data[5] = 255; return data },
		"zero cells":             func(data []byte) []byte { data[6] = 0; return data },
		"two cells":              func(data []byte) []byte { data[6] = 2; return data },
		"many cells":             func(data []byte) []byte { data[6] = 255; return data },
		"zero roots":             func(data []byte) []byte { data[7] = 0; return data },
		"two roots":              func(data []byte) []byte { data[7] = 2; return data },
		"absent cell":            func(data []byte) []byte { data[8] = 1; return data },
		"zero cell size":         func(data []byte) []byte { data[9] = 0; return data },
		"wrong cell size":        func(data []byte) []byte { data[9] = 35; return data },
		"large cell size":        func(data []byte) []byte { data[9] = 255; return data },
		"wrong root":             func(data []byte) []byte { data[10] = 1; return data },
		"trailing byte":          func(data []byte) []byte { return append(data, 0) },
		"unflagged checksum":     func(data []byte) []byte { return append(data, 0, 0, 0, 0) },
		"missing index":          func(data []byte) []byte { data[4] |= 0x80; return data },
		"missing checksum":       func(data []byte) []byte { data[4] |= 0x40; return data },
	} {
		t.Run(name, func(t *testing.T) {
			bad := mutate(append([]byte(nil), valid...))
			if _, err := decodeGetterAddress(base64.StdEncoding.EncodeToString(bad)); err == nil {
				t.Fatal("malformed or unsupported BOC accepted")
			}
		})
	}
	for length := 0; length < len(valid); length++ {
		if _, err := decodeGetterAddress(base64.StdEncoding.EncodeToString(valid[:length])); err == nil {
			t.Fatalf("truncated BOC of length %d accepted", length)
		}
	}
	wide := membershipBOCForTest([]byte{0, 1, 0x20}, false, false, 4, 8)
	for index := 6; index < 10; index++ {
		wide[index] = 0xff
	}
	if _, err := decodeGetterAddress(base64.StdEncoding.EncodeToString(wide)); err == nil {
		t.Fatal("huge provider count accepted")
	}
	wide = membershipBOCForTest([]byte{0, 1, 0x20}, false, false, 4, 8)
	for index := 18; index < 26; index++ {
		wide[index] = 0xff
	}
	if _, err := decodeGetterAddress(base64.StdEncoding.EncodeToString(wide)); err == nil {
		t.Fatal("huge provider size accepted")
	}
}

func TestDecodeGetterAddressRejectsInvalidIndexAndChecksum(t *testing.T) {
	for _, offset := range []byte{0, 2, 4, 255} {
		boc := membershipBOCForTest([]byte{0, 1, 0x20}, true, false, 1, 1)
		boc[11] = offset
		if _, err := decodeGetterAddress(base64.StdEncoding.EncodeToString(boc)); err == nil {
			t.Fatalf("wrong cell end offset %d accepted", offset)
		}
	}
	for name, mutate := range map[string]func([]byte) []byte{
		"wrong checksum": func(data []byte) []byte { data[len(data)-1] ^= 1; return data },
		"wrong checksum endian": func(data []byte) []byte {
			end := len(data)
			data[end-4], data[end-1] = data[end-1], data[end-4]
			data[end-3], data[end-2] = data[end-2], data[end-3]
			return data
		},
		"truncated checksum":     func(data []byte) []byte { return data[:len(data)-1] },
		"trailing checksum byte": func(data []byte) []byte { return append(data, 0) },
		"changed covered byte":   func(data []byte) []byte { data[7] = 0; return data },
	} {
		t.Run(name, func(t *testing.T) {
			boc := membershipBOCForTest([]byte{0, 1, 0x20}, true, true, 1, 1)
			if _, err := decodeGetterAddress(base64.StdEncoding.EncodeToString(mutate(boc))); err == nil {
				t.Fatal("invalid CRC32C BOC accepted")
			}
		})
	}
}

func TestDecodeGetterAddressRejectsOtherCellAndAddressShapes(t *testing.T) {
	standard := membershipAddressCellForTest(0, [32]byte{})
	for name, mutate := range map[string]func([]byte) []byte{
		"reference":                       func(cell []byte) []byte { cell[0] = 1; return append(cell, 0) },
		"exotic":                          func(cell []byte) []byte { cell[0] = 8; return cell },
		"stored hashes":                   func(cell []byte) []byte { cell[0] = 16; return cell },
		"nonzero level":                   func(cell []byte) []byte { cell[0] = 32; return cell },
		"byte aligned descriptor":         func(cell []byte) []byte { cell[1] = 68; return cell },
		"wrong bit descriptor":            func(cell []byte) []byte { cell[1] = 65; return cell },
		"anycast":                         func(cell []byte) []byte { cell[2] |= 0x20; return cell },
		"variable address":                func(cell []byte) []byte { cell[2] |= 0x40; return cell },
		"external address":                func(cell []byte) []byte { cell[2] = 0x40; return cell },
		"none with trailing address bits": func(cell []byte) []byte { cell[2] = 0; return cell },
		"wrong top up position":           func(cell []byte) []byte { cell[len(cell)-1] = 0x08; return cell },
		"missing top up":                  func(cell []byte) []byte { cell[len(cell)-1] = 0; return cell },
		"nonzero after top up":            func(cell []byte) []byte { cell[len(cell)-1] |= 1; return cell },
		"trailing cell byte":              func(cell []byte) []byte { return append(cell, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			cell := mutate(append([]byte(nil), standard...))
			boc := membershipBOCForTest(cell, false, false, 1, 1)
			if _, err := decodeGetterAddress(base64.StdEncoding.EncodeToString(boc)); err == nil {
				t.Fatal("unsupported cell or address variant accepted")
			}
		})
	}
	for _, cell := range [][]byte{{0, 1, 0}, {0, 1, 0x10}, {0, 1, 0x21}, {0, 0, 0x20}, {0, 1, 0x60}, {0, 1, 0xa0}, {0, 1, 0xe0}, {0, 3, 0, 0x20}} {
		if _, err := decodeGetterAddress(base64.StdEncoding.EncodeToString(membershipBOCForTest(cell, false, false, 1, 1))); err == nil {
			t.Fatal("non-exact addr_none accepted")
		}
	}
}

func TestDecodeGetterAddressRequiresStrictBoundedBase64(t *testing.T) {
	valid := base64.StdEncoding.EncodeToString(membershipBOCForTest(membershipAddressCellForTest(0, [32]byte{}), false, false, 1, 1))
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	last := len(valid) - 2 // one '=' follows the final canonical sextet
	position := strings.IndexByte(alphabet, valid[last])
	nonzeroPadBits := valid[:last] + string(alphabet[position|1]) + valid[last+1:]
	for _, value := range []string{"", "PRIVATE_SECRET", strings.Repeat("A", 257), valid + "\n", "\r" + valid, valid + "\t", " " + valid, valid + "=", nonzeroPadBits} {
		if _, err := decodeGetterAddress(value); err == nil || strings.Contains(err.Error(), "PRIVATE_SECRET") {
			t.Fatal("invalid base64 accepted or echoed")
		}
	}
	var account [32]byte
	for index := range account {
		account[index] = 0xff
	}
	withSlash := base64.StdEncoding.EncodeToString(membershipBOCForTest(membershipAddressCellForTest(-1, account), false, false, 1, 1))
	mixed := strings.Replace(withSlash, "/", "_", 1)
	if mixed == withSlash || !strings.Contains(mixed, "/") {
		t.Fatal("mixed-alphabet fixture is not exercising both alphabets")
	}
	if _, err := decodeGetterAddress(mixed); err == nil {
		t.Fatal("mixed base64 alphabets accepted")
	}
}

func FuzzDecodeGetterAddressDoesNotPanic(f *testing.F) {
	f.Add("te6cckEBAQEAAwAAASCUQYZV")
	f.Add(base64.StdEncoding.EncodeToString(membershipBOCForTest(membershipAddressCellForTest(-128, [32]byte{}), true, true, 4, 8)))
	f.Add("")
	f.Add(strings.Repeat("A", 256))
	f.Fuzz(func(t *testing.T, value string) {
		address, err := decodeGetterAddress(value)
		if err == nil && address != nil && !canonicalAddress(*address) {
			t.Fatal("decoder returned an invalid address")
		}
	})
}
