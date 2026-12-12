package toncenter

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/lochin-app/lochin/libs/ids"
)

// GiftNameMatch is the typed outcome of comparing a chain token name
// (get_telemint_token_name returns a lowercase DNS-style string such
// as "chillflame-337") with an observed Telegram slug. The chain name
// can corroborate identity; it can never supply the slug's exact
// case, which only a Telegram observation provides.
type GiftNameMatch struct {
	Num           uint32 `json:"num"`
	PrefixMatched bool   `json:"prefix_case_insensitive_match"`
	ExactCase     bool   `json:"exact_case_from_chain"` // always false
}

var giftTokenNamePattern = regexp.MustCompile(`^[a-z][a-z0-9]*-[1-9][0-9]*$`)

// ParseGiftTokenName validates the lowercase chain token-name shape
// and extracts its number. Uppercase or malformed names fail closed
// instead of being silently normalized.
func ParseGiftTokenName(name string) (prefix string, num uint32, err error) {
	if !giftTokenNamePattern.MatchString(name) {
		return "", 0, ErrInvalid
	}
	dash := strings.LastIndex(name, "-")
	n, err := strconv.ParseUint(name[dash+1:], 10, 32)
	if err != nil || n > 2147483647 {
		return "", 0, ErrInvalid
	}
	return name[:dash], uint32(n), nil
}

// MatchGiftTokenName checks a chain token name against an observed
// slug: the number must match exactly and the prefix must match
// case-insensitively. It never constructs a slug from the chain name.
func MatchGiftTokenName(tokenName, observedSlug string) (GiftNameMatch, error) {
	prefix, num, err := ParseGiftTokenName(tokenName)
	if err != nil {
		return GiftNameMatch{}, ErrInvalid
	}
	slug, err := ids.ParseGiftSlug(observedSlug)
	if err != nil {
		return GiftNameMatch{}, ErrInvalid
	}
	if slug.Num != num || !strings.EqualFold(slug.Prefix, prefix) {
		return GiftNameMatch{}, ErrInvalid
	}
	return GiftNameMatch{Num: num, PrefixMatched: true, ExactCase: false}, nil
}
