package sources

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"unicode/utf8"
)

const MaxObservationBytes = 1 << 20

// DecodeObject is the closed, bounded JSON boundary used by adapters and the
// fixture transport. Error messages never echo untrusted payloads or field names.
func DecodeObject(data []byte, target any, required, nullable []string, optional ...string) error {
	if ValidateJSON(data) != nil {
		return ErrInvalidObservation
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields == nil {
		return ErrInvalidObservation
	}
	for name, value := range fields {
		allowed := slices.Contains(required, name) || slices.Contains(optional, name)
		if !allowed {
			return ErrInvalidObservation
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) && !slices.Contains(nullable, name) {
			return ErrInvalidObservation
		}
	}
	for _, name := range required {
		if _, exists := fields[name]; !exists {
			return ErrInvalidObservation
		}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(target) != nil {
		return ErrInvalidObservation
	}
	return nil
}

// ValidateJSON enforces the shared byte/depth/UTF-8/duplicate-key boundary.
// Provider adapters must additionally select and validate consumed field names.
func ValidateJSON(data []byte) error {
	if len(data) > MaxObservationBytes || !utf8.Valid(data) {
		return ErrInvalidObservation
	}
	tokens := json.NewDecoder(bytes.NewReader(data))
	tokens.UseNumber()
	if uniqueValue(tokens, 0) != nil {
		return ErrInvalidObservation
	}
	if _, err := tokens.Token(); err != io.EOF {
		return ErrInvalidObservation
	}
	return nil
}

func (a *Attribute) UnmarshalJSON(data []byte) error {
	type plain Attribute
	var value plain
	if DecodeObject(data, &value, []string{"name", "rarity"}, []string{"document_id", "backdrop_id", "colors"}, "document_id", "backdrop_id", "colors") != nil {
		return ErrInvalidObservation
	}
	*a = Attribute(value)
	return nil
}
func (a *Attributes) UnmarshalJSON(data []byte) error {
	type plain Attributes
	var value plain
	if DecodeObject(data, &value, []string{"model", "pattern", "backdrop"}, nil) != nil {
		return ErrInvalidObservation
	}
	*a = Attributes(value)
	return nil
}
func (c *Colors) UnmarshalJSON(data []byte) error {
	type plain Colors
	var value plain
	if DecodeObject(data, &value, []string{"center", "edge", "pattern", "text"}, nil) != nil {
		return ErrInvalidObservation
	}
	*c = Colors(value)
	return nil
}
func (r *Rarity) UnmarshalJSON(data []byte) error {
	type plain Rarity
	var value plain
	if DecodeObject(data, &value, nil, []string{"permille", "tier"}, "permille", "tier") != nil {
		return ErrInvalidObservation
	}
	*r = Rarity(value)
	return nil
}

func (e *Error) UnmarshalJSON(data []byte) error {
	type plain Error
	var value plain
	if DecodeObject(data, &value, []string{"code", "retry_after_ms"}, nil) != nil {
		return ErrInvalidObservation
	}
	*e = Error(value)
	return nil
}

// Reject duplicate keys at every level rather than letting JSON's last-value
// behavior silently choose an event coordinate or privacy-relevant value.
func uniqueValue(decoder *json.Decoder, depth int) error {
	if depth > 16 {
		return ErrInvalidObservation
	}
	token, err := decoder.Token()
	if err != nil {
		return ErrInvalidObservation
	}
	delimiter, container := token.(json.Delim)
	if !container {
		return nil
	}
	switch delimiter {
	case '{':
		seen := make(map[string]bool)
		for decoder.More() {
			key, err := decoder.Token()
			name, ok := key.(string)
			if err != nil || !ok || seen[name] {
				return ErrInvalidObservation
			}
			seen[name] = true
			if uniqueValue(decoder, depth+1) != nil {
				return ErrInvalidObservation
			}
		}
	case '[':
		for decoder.More() {
			if uniqueValue(decoder, depth+1) != nil {
				return ErrInvalidObservation
			}
		}
	default:
		return ErrInvalidObservation
	}
	_, err = decoder.Token()
	if err != nil {
		return ErrInvalidObservation
	}
	return nil
}

func (c *Catalog) UnmarshalJSON(data []byte) error {
	type plain Catalog
	var value plain
	if DecodeObject(data, &value, []string{"schema_version", "source", "provider", "observed_at", "hash", "not_modified", "collections"}, nil) != nil {
		return ErrInvalidObservation
	}
	*c = Catalog(value)
	return nil
}
func (c *Collection) UnmarshalJSON(data []byte) error {
	type plain Collection
	var value plain
	if DecodeObject(data, &value, []string{"gift_id", "title", "issued", "total"}, []string{"title", "issued", "total", "availability_resale", "resell_min_stars"}, "availability_resale", "resell_min_stars", "original") != nil {
		return ErrInvalidObservation
	}
	*c = Collection(value)
	return nil
}
func (g *Gift) UnmarshalJSON(data []byte) error {
	type plain Gift
	var value plain
	// custody/issued/total are optional so pre-field recorded observations
	// still decode; when present they must be non-null closed values.
	if DecodeObject(data, &value, []string{"schema_version", "source", "provider", "observed_at", "gift_id", "slug", "num", "nft_address", "attributes", "crafted", "burned"}, []string{"nft_address"}, "custody", "issued", "total") != nil {
		return ErrInvalidObservation
	}
	*g = Gift(value)
	return nil
}
func (t *Transfer) UnmarshalJSON(data []byte) error {
	type plain Transfer
	var value plain
	if DecodeObject(data, &value, []string{"schema_version", "source", "provider", "observed_at", "tx_hash", "lt", "msg_index", "finality", "event_time", "nft_address", "collection_address", "from_wallet", "to_wallet"}, []string{"from_wallet", "to_wallet"}) != nil {
		return ErrInvalidObservation
	}
	*t = Transfer(value)
	return nil
}
func (p *TransferPage) UnmarshalJSON(data []byte) error {
	type plain TransferPage
	var value plain
	if DecodeObject(data, &value, []string{"transfers", "next_cursor"}, []string{"next_cursor"}) != nil {
		return ErrInvalidObservation
	}
	*p = TransferPage(value)
	return nil
}
