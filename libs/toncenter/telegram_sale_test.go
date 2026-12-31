package toncenter

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

// bitsBOC serialises a chain of cells, each referring to the next.
func bitsBOC(cells ...string) string {
	var body []byte
	for i, bits := range cells {
		refs := byte(0)
		if i < len(cells)-1 {
			refs = 1
		}
		d2 := byte(len(bits)/8 + (len(bits)+7)/8)
		if len(bits)%8 != 0 {
			bits += "1" + strings.Repeat("0", 7-len(bits)%8)
		}
		body = append(body, refs, d2)
		for at := 0; at < len(bits); at += 8 {
			var b byte
			for _, c := range bits[at : at+8] {
				b = b<<1 | byte(c-'0')
			}
			body = append(body, b)
		}
		if refs == 1 {
			body = append(body, byte(i+1))
		}
	}
	header := []byte{0xb5, 0xee, 0x9c, 0x72, 0x01, 0x02, byte(len(cells)), 1, 0, byte(len(body) >> 8), byte(len(body)), 0}
	return base64.StdEncoding.EncodeToString(append(header, body...))
}

func addressBits(account string) string {
	raw, _ := hex.DecodeString(account)
	out := "100" + "00000000"
	for _, b := range raw {
		for i := 7; i >= 0; i-- {
			out += string(rune('0' + b>>i&1))
		}
	}
	return out
}

func TestDecodeTelegramSale(t *testing.T) {
	seller, gift := strings.Repeat("5a", 32), strings.Repeat("c3", 32)
	data := bitsBOC(strings.Repeat("0", 52), addressBits(seller)+addressBits(gift)+strings.Repeat("1", 108), strings.Repeat("0", 283))
	gotSeller, gotGift, err := DecodeTelegramSale(data)
	if err != nil || gotSeller != "0:"+seller || gotGift != "0:"+gift {
		t.Fatalf("seller=%s gift=%s err=%v", gotSeller, gotGift, err)
	}
	for name, bad := range map[string]string{
		"garbage":       "bad",
		"one cell":      bitsBOC(addressBits(seller) + addressBits(gift)),
		"short":         bitsBOC("0", addressBits(seller), "0"),
		"not addresses": bitsBOC("0", strings.Repeat("0", 600), "0"),
	} {
		if _, _, err := DecodeTelegramSale(bad); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}
