package toncenter

import (
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

type codeVector struct {
	Name     string      `json:"name"`
	BOC      string      `json:"boc"`
	Expected CodeBOCInfo `json:"expected"`
}

func codeVectors(t testing.TB) []codeVector {
	t.Helper()
	data, err := os.ReadFile("../../tests/fixtures/ton-code-boc/vectors.json")
	var fixture struct {
		Vectors []codeVector `json:"vectors"`
	}
	if err != nil || json.Unmarshal(data, &fixture) != nil || len(fixture.Vectors) != 32 {
		t.Fatal("independent code vectors unavailable")
	}
	return fixture.Vectors
}

func TestCodeHashMatchesIndependentTONCoreOracle(t *testing.T) {
	for _, vector := range codeVectors(t) {
		actual, err := HashCodeBOC(vector.BOC)
		if err != nil || !reflect.DeepEqual(actual, vector.Expected) {
			t.Fatalf("code representation hash mismatch for %s: %v", vector.Name, err)
		}
	}
}

func TestCodeBOCRejectsBadFramingCellsReferencesAndResourceClaims(t *testing.T) {
	empty, _ := base64.StdEncoding.DecodeString(codeVectors(t)[0].BOC)
	for _, mutate := range []func([]byte) []byte{
		func(b []byte) []byte { b[0] = 0; return b },
		func(b []byte) []byte { b[4] |= 0x20; return b },
		func(b []byte) []byte { b[4] = 0; return b },
		func(b []byte) []byte { b[5] = 9; return b },
		func(b []byte) []byte { b[6] = 0; return b },
		func(b []byte) []byte { b[7] = 2; return b },
		func(b []byte) []byte { b[8] = 1; return b },
		func(b []byte) []byte { b[10] = 1; return b },
		func(b []byte) []byte { b[11] = 0x10; return b },
		func(b []byte) []byte { b[11] = 0x20; return b },
		func(b []byte) []byte { b[11] = 5; return b },
		func(b []byte) []byte { b[11] = 8; return b },
		func(b []byte) []byte { return append(b, 0) },
		func(b []byte) []byte { return b[:len(b)-1] },
	} {
		wire := mutate(append([]byte(nil), empty...))
		if _, err := HashCodeBOC(base64.StdEncoding.EncodeToString(wire)); err == nil {
			t.Fatal("malformed code BOC accepted")
		}
	}
	for _, wire := range [][]byte{
		{0xb5, 0xee, 0x9c, 0x72, 1, 1, 1, 1, 0, 3, 0, 0, 1, 0x80}, // noncanonical zero-bit top-up
		{0xb5, 0xee, 0x9c, 0x72, 1, 1, 1, 1, 0, 3, 0, 0, 1, 0},
		{0xb5, 0xee, 0x9c, 0x72, 1, 1, 1, 1, 0, 3, 0, 1, 0, 0},    // self-reference
		{0xb5, 0xee, 0x9c, 0x72, 1, 1, 2, 1, 0, 4, 0, 0, 0, 0, 0}, // unreachable second cell
		{0xb5, 0xee, 0x9c, 0x72, 2, 1, 8, 1, 0, 1, 0, 0, 1, 0, 0}, // count exceeds 2048
	} {
		if _, err := HashCodeBOC(base64.StdEncoding.EncodeToString(wire)); err == nil {
			t.Fatal("unsafe graph/resource claim accepted")
		}
	}
	for _, vector := range codeVectors(t) {
		data, _ := base64.StdEncoding.DecodeString(vector.BOC)
		if strings.Contains(vector.Name, "crc1") {
			data[len(data)-1] ^= 1
			if _, err := HashCodeBOC(base64.StdEncoding.EncodeToString(data)); err == nil {
				t.Fatal("bad CRC32C accepted")
			}
		}
	}
	if _, err := HashCodeBOC(strings.Repeat("A", base64.StdEncoding.EncodedLen(maxCodeBOCBytes)+4)); err == nil {
		t.Fatal("oversized code accepted")
	}
}

func TestCodeBOCEnforcesDepthBudgetWithoutRecursiveTraversal(t *testing.T) {
	const count = 1026
	total := 4*(count-1) + 2
	data := []byte{0xb5, 0xee, 0x9c, 0x72, 2, 2}
	for _, v := range []uint16{count, 1, 0, uint16(total), 0} {
		data = binary.BigEndian.AppendUint16(data, v)
	}
	for i := 0; i < count-1; i++ {
		data = append(data, 1, 0)
		data = binary.BigEndian.AppendUint16(data, uint16(i+1))
	}
	data = append(data, 0, 0)
	if _, err := HashCodeBOC(base64.StdEncoding.EncodeToString(data)); err == nil {
		t.Fatal("excess-depth code graph accepted")
	}
}

func BenchmarkHashCodeBOC(b *testing.B) {
	vector := codeVectors(b)[16] // shared DAG, independent oracle
	b.ReportAllocs()
	for b.Loop() {
		if _, err := HashCodeBOC(vector.BOC); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzCodeBOC(f *testing.F) {
	for _, vector := range codeVectors(f) {
		f.Add(vector.BOC)
	}
	f.Add("")
	f.Fuzz(func(t *testing.T, data string) {
		if info, err := HashCodeBOC(data); err == nil && info.Validate() != nil {
			t.Fatal("accepted BOC has invalid public hash facts")
		}
	})
}
