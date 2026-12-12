package toncenter

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestGiftTokenNameMappingLiveSample pins the ONE observed live sample
// (ADR 0028): chain "chillflame-337" for observed slug "ChillFlame-337".
// This is the only multi-case evidence; every other positive below is a
// synthetic shape case, not a live sample, and must not be cited as one.
func TestGiftTokenNameMappingLiveSample(t *testing.T) {
	match, err := MatchGiftTokenName("chillflame-337", "ChillFlame-337")
	if err != nil || match.Num != 337 || !match.PrefixMatched || match.ExactCase {
		t.Fatalf("live-sample mapping: %+v err=%v", match, err)
	}
	encoded, err := json.Marshal(match)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"exact_case_from_chain":false`) ||
		!strings.Contains(string(encoded), `"prefix_case_insensitive_match":true`) ||
		!strings.Contains(string(encoded), `"num":337`) {
		t.Fatalf("live-sample JSON drops the never-exact-case guarantee: %s", encoded)
	}
}

// TestGiftTokenNameMappingSyntheticShapes covers the rule with synthetic
// (constructed, not observed) name/slug pairs: number exact, prefix
// case-insensitive, exact case never claimed from the chain name.
func TestGiftTokenNameMappingSyntheticShapes(t *testing.T) {
	for _, tc := range []struct {
		name, slug string
		num        uint32
	}{
		{"peppermint-1", "Peppermint-1", 1},
		{"deskcalendar-45754", "DeskCalendar-45754", 45754},
		{"a-1", "A-1", 1},
		{"gift888-42", "Gift888-42", 42},
		{"chillflame-2147483647", "CHILLFLAME-2147483647", 2147483647},
		{"x9y-1000000", "X9Y-1000000", 1000000},
		// An observed slug's own recorded case (even lowercase) matches
		// case-insensitively; exact case still comes from that observation.
		{"chillflame-337", "chillflame-337", 337},
	} {
		match, err := MatchGiftTokenName(tc.name, tc.slug)
		if err != nil || match.Num != tc.num || !match.PrefixMatched || match.ExactCase {
			t.Fatalf("synthetic %q vs %q: %+v err=%v", tc.name, tc.slug, match, err)
		}
	}
}

// TestGiftTokenNameMappingNegatives: every pair must fail closed. None of
// these may silently normalize, guess case, or accept a near miss.
func TestGiftTokenNameMappingNegatives(t *testing.T) {
	for _, tc := range [][2]string{
		{"chillflame-338", "ChillFlame-337"},                  // wrong number (+1)
		{"chillflame-336", "ChillFlame-337"},                  // wrong number (-1)
		{"chillflame-3370", "ChillFlame-337"},                 // wrong number (extra digit)
		{"otherflame-337", "ChillFlame-337"},                  // wrong prefix
		{"chillflam-337", "ChillFlame-337"},                   // truncated prefix
		{"chillflame-337", "Nope-337"},                        // prefix mismatch
		{"ChillFlame-337", "ChillFlame-337"},                  // uppercase chain name: fail closed
		{"cHILLFLAME-9", "ChillFlame-9"},                      // uppercase chain name: fail closed
		{"chillflame-0337", "ChillFlame-337"},                 // leading-zero number
		{"chillflame-0", "ChillFlame-0"},                      // zero number (slug parser also rejects)
		{"chillflame337", "ChillFlame-337"},                   // missing separator
		{"chillflame--337", "ChillFlame-337"},                 // double separator
		{"chillflame-337-", "ChillFlame-337"},                 // trailing separator
		{"chillflame-337 ", "ChillFlame-337"},                 // trailing space
		{" chillflame-337", "ChillFlame-337"},                 // leading space
		{"chillflame-337", "bad slug"},                        // invalid observed slug
		{"chillflame-337", "ChillFlame-0337"},                 // leading-zero observed slug
		{"chillflame-337", "ChillFlame-2147483648"},           // observed num overflows int32 cap
		{"chillflame-2147483648", "ChillFlame-337"},           // chain num overflows int32 cap
		{"chillflame-99999999999999999999", "ChillFlame-337"}, // chain num overflows uint32
		{"-1", "ChillFlame-1"},                                // collection next_item_index sentinel is not a token name
		{"chillflame--1", "ChillFlame-1"},                     // negative number shape
		{"9chillflame-337", "ChillFlame-337"},                 // digit-leading prefix
		{"", "ChillFlame-337"},                                // empty chain name
		{"chillflame-337", ""},                                // empty observed slug
		{"chill_flame-337", "ChillFlame-337"},                 // underscore in prefix
	} {
		if _, err := MatchGiftTokenName(tc[0], tc[1]); err == nil {
			t.Fatalf("%q vs %q accepted", tc[0], tc[1])
		}
	}
}

func TestParseGiftTokenName(t *testing.T) {
	prefix, num, err := ParseGiftTokenName("chillflame-337")
	if err != nil || prefix != "chillflame" || num != 337 {
		t.Fatalf("parse live shape: %q %d err=%v", prefix, num, err)
	}
	for _, name := range []string{
		"ChillFlame-337", "chillflame-0337", "chillflame-0", "-1", "-337",
		"chillflame", "chillflame-", "-337", "9lives-1", "chill flame-337",
		"chillflame-2147483648", "chillflame-99999999999999999999", "",
	} {
		if _, _, err := ParseGiftTokenName(name); err == nil {
			t.Fatalf("ParseGiftTokenName(%q) accepted", name)
		}
	}
}
