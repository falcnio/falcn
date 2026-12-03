// Package ids normalizes public identifiers without inventing gift prefixes.
package ids

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var (
	slugPattern     = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9]*)-([1-9][0-9]*)$`)
	usernamePattern = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
	numberPattern   = regexp.MustCompile(`^888[0-9]+$`)
)

type GiftSlug struct {
	Prefix string
	Num    uint32
}

func ParseGiftSlug(slug string) (GiftSlug, error) {
	if len(slug) > 256 {
		return GiftSlug{}, errors.New("gift slug is too long")
	}
	parts := slugPattern.FindStringSubmatch(slug)
	if parts == nil {
		return GiftSlug{}, errors.New("invalid gift slug")
	}
	num, err := strconv.ParseUint(parts[2], 10, 32)
	if err != nil || num > 2147483647 {
		return GiftSlug{}, errors.New("gift number exceeds the current PostgreSQL INTEGER range")
	}
	return GiftSlug{Prefix: parts[1], Num: uint32(num)}, nil
}

// GiftSlugFor accepts only a prefix learned from an upstream observed slug.
// It must never receive a title with spaces stripped or a guessed title.
func GiftSlugFor(observedPrefix string, num uint32) (string, error) {
	slug := observedPrefix + "-" + strconv.FormatUint(uint64(num), 10)
	_, err := ParseGiftSlug(slug)
	return slug, err
}

// Username normalizes shape; registration policy belongs to the source.
func Username(input string) (string, error) {
	value := strings.ToLower(strings.TrimPrefix(input, "@"))
	if !usernamePattern.MatchString(value) {
		return "", errors.New("invalid collectible username")
	}
	return value, nil
}

// Number validates identifier shape only; issuance and allowed length are
// confirmed by the source adapter rather than guessed from a display example.
func Number(input string) (string, error) {
	value := strings.TrimPrefix(input, "+")
	if len(value) > 32 || !numberPattern.MatchString(value) {
		return "", errors.New("expected an unformatted +888 collectible number")
	}
	return value, nil
}
