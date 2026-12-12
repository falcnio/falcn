// Bounded paged TonAPI collection enumeration: membership facts only.
//
// Endpoint evidence is in-repo (see
// docs/verification/2026-12-12-phase1-tonapi-paged.md): the Python share
// probe live-used GET /v2/nfts/collections/{collection}/items with
// offset/limit pagination and the nft_items envelope key, and the single
// NFT decoder (ops/compare_ton_nft.py) selects address, nested
// collection.address and a signed int64 index from the same NFT object
// shape. This package therefore decodes ONLY address/index/collection
// per item, selected before decode (owner, preview, metadata and every
// other field are ignored by omission, mirroring slots 3-4 of
// get_nft_data). No resale price is evidenced by any in-repo TonAPI
// source, so this type carries no price: missing stays missing.
package tonapi

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
)

const CollectionItemsEndpoint = "/v2/nfts/collections/{account_id}/items"

// MaxCollectionItemsLimit keeps one provider page inside the shared
// 1 MiB observation cap: the recorded share probe needed a 16 MiB bound
// for 1000-item pages, so larger requests fail closed on oversize
// instead of truncating.
const MaxCollectionItemsLimit = 100

const maxCollectionItemsOffset = 100000000

var (
	collectionIndexPattern = regexp.MustCompile(`^-?(?:0|[1-9][0-9]*)$`)
	collectionTotalPattern = regexp.MustCompile(`^(?:0|[1-9][0-9]*)$`)
)

// CollectionItem is one indexed membership fact from a collection page.
// Index is the provider's signed int64 domain as a decimal string (the
// TonAPI indexed domain, distinct from the uint256 getter domain; it is
// never converted). Nil Index/CollectionAddress mean the provider did
// not report them, never zero or a guessed value.
type CollectionItem struct {
	Address           string  `json:"address"`
	Index             *string `json:"index"`
	CollectionAddress *string `json:"collection_address"`
}

func validInt64Decimal(value string) bool {
	if !collectionIndexPattern.MatchString(value) || value == "-0" {
		return false
	}
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && strconv.FormatInt(n, 10) == value
}

func (i CollectionItem) Validate() error {
	if !canonicalAddress(i.Address) {
		return ErrInvalid
	}
	if i.Index != nil && !validInt64Decimal(*i.Index) {
		return ErrInvalid
	}
	if i.CollectionAddress != nil && !canonicalAddress(*i.CollectionAddress) {
		return ErrInvalid
	}
	return nil
}

// CollectionPage is one bounded offset page. Termination is local and
// conservative: a short page proves exhaustion, a full page never does
// (the provider total is recorded when present but never trusted for
// termination). HasMore is therefore exactly len(Items) == Limit.
type CollectionPage struct {
	CollectionAddress string           `json:"collection_address"`
	Offset            int              `json:"offset"`
	Limit             int              `json:"limit"`
	Items             []CollectionItem `json:"items"`
	Total             *int64           `json:"total"`
	HasMore           bool             `json:"has_more"`
	NextOffset        *int             `json:"next_offset"`
}

func validPageParams(collectionAddress string, offset, limit int) bool {
	return canonicalAddress(collectionAddress) && offset >= 0 && offset <= maxCollectionItemsOffset &&
		limit >= 1 && limit <= MaxCollectionItemsLimit
}

func (p CollectionPage) Validate() error {
	if !validPageParams(p.CollectionAddress, p.Offset, p.Limit) || p.Items == nil || len(p.Items) > p.Limit {
		return ErrInvalid
	}
	if p.Total != nil && *p.Total < 0 {
		return ErrInvalid
	}
	full := len(p.Items) == p.Limit
	if p.HasMore != full {
		return ErrInvalid
	}
	if full {
		want := p.Offset + len(p.Items)
		if p.NextOffset == nil || *p.NextOffset != want {
			return ErrInvalid
		}
	} else if p.NextOffset != nil {
		return ErrInvalid
	}
	seenAddresses := make(map[string]bool, len(p.Items))
	seenIndexes := make(map[string]bool, len(p.Items))
	for _, item := range p.Items {
		if item.Validate() != nil {
			return ErrInvalid
		}
		if item.CollectionAddress != nil && *item.CollectionAddress != p.CollectionAddress {
			return ErrInvalid
		}
		if seenAddresses[item.Address] {
			return ErrInvalid
		}
		seenAddresses[item.Address] = true
		if item.Index != nil {
			if seenIndexes[*item.Index] {
				return ErrInvalid
			}
			seenIndexes[*item.Index] = true
		}
	}
	return nil
}

func crc16XMODEM(data []byte) uint16 {
	var crc uint16
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = ((crc << 1) ^ 0x1021) & 0xFFFF
			} else {
				crc = (crc << 1) & 0xFFFF
			}
		}
	}
	return crc
}

// normalizeWireAddress accepts the raw canonical form and the friendly
// base64url form (mirroring raw_address in the tg-ingest adapter, the
// in-repo TonAPI consumer): 36 bytes, bounceable/non-bounceable mainnet
// tag, CRC16-XMODEM verified. Anything else fails closed.
func normalizeWireAddress(value string) (string, error) {
	if canonicalAddress(value) {
		return value, nil
	}
	if len(value) != 48 {
		return "", ErrInvalid
	}
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(decoded) != 36 || decoded[0] != 0x11 && decoded[0] != 0x51 {
		return "", ErrInvalid
	}
	want := uint16(decoded[34])<<8 | uint16(decoded[35])
	if crc16XMODEM(decoded[:34]) != want {
		return "", ErrInvalid
	}
	return fmt.Sprintf("%d:%s", int8(decoded[1]), hex.EncodeToString(decoded[2:34])), nil
}

func wireString(raw json.RawMessage) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", ErrInvalid
	}
	var value string
	if json.Unmarshal(trimmed, &value) != nil {
		return "", ErrInvalid
	}
	return value, nil
}

func wireIndex(raw json.RawMessage) (*string, error) {
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	text := string(trimmed)
	if !validInt64Decimal(text) {
		return nil, ErrInvalid
	}
	return &text, nil
}

func wireTotal(raw json.RawMessage) (*int64, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	text := string(trimmed)
	if !collectionTotalPattern.MatchString(text) {
		return nil, ErrInvalid
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return nil, ErrInvalid
	}
	return &n, nil
}

func decodeCollectionItem(row json.RawMessage, collectionAddress string) (CollectionItem, error) {
	var wire struct {
		Address           json.RawMessage `json:"address"`
		Index             json.RawMessage `json:"index"`
		Collection        json.RawMessage `json:"collection"`
		CollectionAddress json.RawMessage `json:"collection_address"`
	}
	if selected(row, &wire, "address index collection collection_address") != nil || len(wire.Address) == 0 {
		return CollectionItem{}, ErrInvalid
	}
	rawAddress, err := wireString(wire.Address)
	if err != nil {
		return CollectionItem{}, ErrInvalid
	}
	address, err := normalizeWireAddress(rawAddress)
	if err != nil {
		return CollectionItem{}, ErrInvalid
	}
	item := CollectionItem{Address: address}
	if len(wire.Index) > 0 {
		index, err := wireIndex(wire.Index)
		if err != nil {
			return CollectionItem{}, ErrInvalid
		}
		item.Index = index
	}
	var resolved *string
	if len(wire.Collection) > 0 && !bytes.Equal(bytes.TrimSpace(wire.Collection), []byte("null")) {
		var nested struct {
			Address json.RawMessage `json:"address"`
		}
		if selected(wire.Collection, &nested, "address") != nil || len(nested.Address) == 0 {
			return CollectionItem{}, ErrInvalid
		}
		text, err := wireString(nested.Address)
		if err != nil {
			return CollectionItem{}, ErrInvalid
		}
		normalized, err := normalizeWireAddress(text)
		if err != nil {
			return CollectionItem{}, ErrInvalid
		}
		resolved = &normalized
	}
	if len(wire.CollectionAddress) > 0 && !bytes.Equal(bytes.TrimSpace(wire.CollectionAddress), []byte("null")) {
		text, err := wireString(wire.CollectionAddress)
		if err != nil {
			return CollectionItem{}, ErrInvalid
		}
		normalized, err := normalizeWireAddress(text)
		if err != nil || resolved != nil && *resolved != normalized {
			return CollectionItem{}, ErrInvalid
		}
		resolved = &normalized
	}
	if resolved != nil {
		if *resolved != collectionAddress {
			return CollectionItem{}, ErrInvalid
		}
		item.CollectionAddress = resolved
	}
	return item, item.Validate()
}

// DecodeCollectionItemsPage selects only nft_items/total at the root and
// address/index/collection per item, before any decoding of values, so
// owner/preview/metadata fields never enter typed output. A present
// item collection must agree with the requested collection; duplicate
// addresses or indexes within the page fail closed.
func DecodeCollectionItemsPage(data []byte, collectionAddress string, offset, limit int) (CollectionPage, error) {
	if !validPageParams(collectionAddress, offset, limit) {
		return CollectionPage{}, ErrInvalid
	}
	var root struct {
		Rows  []json.RawMessage `json:"nft_items"`
		Total json.RawMessage   `json:"total"`
	}
	if selected(data, &root, "nft_items total") != nil || root.Rows == nil || len(root.Rows) > limit {
		return CollectionPage{}, ErrInvalid
	}
	total, err := wireTotal(root.Total)
	if err != nil {
		return CollectionPage{}, ErrInvalid
	}
	page := CollectionPage{
		CollectionAddress: collectionAddress,
		Offset:            offset,
		Limit:             limit,
		Items:             make([]CollectionItem, 0, len(root.Rows)),
		Total:             total,
	}
	for _, row := range root.Rows {
		item, err := decodeCollectionItem(row, collectionAddress)
		if err != nil {
			return CollectionPage{}, ErrInvalid
		}
		page.Items = append(page.Items, item)
	}
	if len(page.Items) == limit {
		next := offset + len(page.Items)
		page.HasMore = true
		page.NextOffset = &next
	}
	if err := page.Validate(); err != nil {
		return CollectionPage{}, ErrInvalid
	}
	return page, nil
}

func (i *CollectionItem) UnmarshalJSON(data []byte) error {
	type plain CollectionItem
	var v plain
	if decodeClosed(data, &v, "address index collection_address", "index collection_address") != nil {
		return ErrInvalid
	}
	*i = CollectionItem(v)
	return i.Validate()
}

func (p *CollectionPage) UnmarshalJSON(data []byte) error {
	type plain CollectionPage
	var v plain
	if decodeClosed(data, &v, "collection_address offset limit items total has_more next_offset", "total next_offset") != nil {
		return ErrInvalid
	}
	*p = CollectionPage(v)
	return p.Validate()
}
