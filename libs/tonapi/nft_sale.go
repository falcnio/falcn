// Bounded per-item TonAPI sale capture: sale facts only.
//
// Endpoint/shape evidence is the official TonAPI v2 OpenAPI document
// (https://tonapi.io/v2/openapi.json, fetched 2026-12-12; see
// docs/verification/2026-12-12-phase1-ton-resale-prices.md):
//
//   - GET /v2/nfts/{account_id} (getNftItemByAddress) returns one
//     NftItem. NftItem.sale is optional (absent or null when the item
//     is not listed).
//   - Sale requires address, market and price. market is an
//     AccountAddress; only its optional display-name field `name` is
//     selected here. owner is never selected.
//   - Price requires currency_type (native | extra_currency | jetton
//     | fiat), value (string, integer in the token's smallest units,
//     x-js-format bigint), decimals (integer), token_name (string),
//     verification and image. Only currency_type, value, decimals and
//     token_name are selected here.
//
// The decoder selects only address and sale at the root, market.name
// and price.{currency_type,value,decimals,token_name} inside sale,
// before decoding any values, so owner, content/metadata, previews,
// market/sale addresses and every other provider field are ignored
// by omission and can never enter typed output. The response address
// (raw or friendly form, normalized like the collection reader) must
// agree with the requested canonical address. Price value stays an
// exact integer string: a JSON-number (float) value, a missing token
// name, or a non-integer decimals value fails closed. No sale type
// (fixed-price vs auction) exists in the documented Sale shape, so
// none is claimed. No slug/num exists in this shape either.
package tonapi

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strconv"
	"unicode/utf8"
)

const NFTItemEndpoint = "/v2/nfts/{account_id}"

// MaxSaleValueDigits bounds the provider price integer string. It is
// deliberately wider than libs/money's 38 minor-unit digits so a huge
// provider value decodes here and is rejected as overflow by the
// scheduler's exact conversion instead of being silently truncated.
const MaxSaleValueDigits = 78

const maxSaleDecimals = 36

var (
	saleValuePattern    = regexp.MustCompile(`^(?:0|[1-9][0-9]*)$`)
	saleDecimalsPattern = regexp.MustCompile(`^(?:0|[1-9][0-9]*)$`)
)

// NFTSaleInfo is the selected sale fact for one item: the market
// display name (nil when the provider omitted it; never a wallet
// address), the price currency type and token name, and the exact
// provider integer value with its decimals.
type NFTSaleInfo struct {
	MarketName   *string `json:"market_name"`
	CurrencyType string  `json:"currency_type"`
	TokenName    string  `json:"token_name"`
	Value        string  `json:"value"`
	Decimals     int     `json:"decimals"`
}

func validSaleCurrencyType(value string) bool {
	switch value {
	case "native", "extra_currency", "jetton", "fiat":
		return true
	}
	return false
}

func (s NFTSaleInfo) Validate() error {
	if !validSaleCurrencyType(s.CurrencyType) {
		return ErrInvalid
	}
	if len(s.TokenName) == 0 || len(s.TokenName) > 64 || !utf8.ValidString(s.TokenName) {
		return ErrInvalid
	}
	if len(s.Value) == 0 || len(s.Value) > MaxSaleValueDigits || !saleValuePattern.MatchString(s.Value) {
		return ErrInvalid
	}
	if s.Decimals < 0 || s.Decimals > maxSaleDecimals {
		return ErrInvalid
	}
	if s.MarketName != nil && (len(*s.MarketName) == 0 || len(*s.MarketName) > 128 || !utf8.ValidString(*s.MarketName)) {
		return ErrInvalid
	}
	return nil
}

// NFTSale binds one item address to its sale fact. Sale is nil when
// the provider reports no active sale for the item (absent or null).
type NFTSale struct {
	Address string       `json:"address"`
	Sale    *NFTSaleInfo `json:"sale"`
}

func (s NFTSale) Validate() error {
	if !canonicalAddress(s.Address) {
		return ErrInvalid
	}
	if s.Sale != nil && s.Sale.Validate() != nil {
		return ErrInvalid
	}
	return nil
}

func saleWireDecimals(raw json.RawMessage) (int, error) {
	text := string(bytes.TrimSpace(raw))
	if !saleDecimalsPattern.MatchString(text) {
		return 0, ErrInvalid
	}
	n, err := strconv.Atoi(text)
	if err != nil || n < 0 || n > maxSaleDecimals {
		return 0, ErrInvalid
	}
	return n, nil
}

// DecodeNFTSaleForAddress decodes one documented-shape NftItem sale
// response for the requested canonical item address. Only the sale
// fields named above are selected; everything else is ignored by
// omission.
func DecodeNFTSaleForAddress(data []byte, address string) (NFTSale, error) {
	if !canonicalAddress(address) {
		return NFTSale{}, ErrInvalid
	}
	var root struct {
		Address json.RawMessage `json:"address"`
		Sale    json.RawMessage `json:"sale"`
	}
	if selected(data, &root, "address sale") != nil || len(root.Address) == 0 {
		return NFTSale{}, ErrInvalid
	}
	rawAddress, err := wireString(root.Address)
	if err != nil {
		return NFTSale{}, ErrInvalid
	}
	normalized, err := normalizeWireAddress(rawAddress)
	if err != nil || normalized != address {
		return NFTSale{}, ErrInvalid
	}
	out := NFTSale{Address: address}
	if len(root.Sale) == 0 || bytes.Equal(bytes.TrimSpace(root.Sale), []byte("null")) {
		return out, out.Validate()
	}
	var saleWire struct {
		Market json.RawMessage `json:"market"`
		Price  json.RawMessage `json:"price"`
	}
	if selected(root.Sale, &saleWire, "market price") != nil ||
		len(saleWire.Market) == 0 || len(saleWire.Price) == 0 ||
		bytes.Equal(bytes.TrimSpace(saleWire.Market), []byte("null")) ||
		bytes.Equal(bytes.TrimSpace(saleWire.Price), []byte("null")) {
		return NFTSale{}, ErrInvalid
	}
	info := NFTSaleInfo{}
	var marketWire struct {
		Name json.RawMessage `json:"name"`
	}
	if selected(saleWire.Market, &marketWire, "name") != nil {
		return NFTSale{}, ErrInvalid
	}
	if len(marketWire.Name) > 0 && !bytes.Equal(bytes.TrimSpace(marketWire.Name), []byte("null")) {
		name, err := wireString(marketWire.Name)
		if err != nil {
			return NFTSale{}, ErrInvalid
		}
		info.MarketName = &name
	}
	var priceWire struct {
		CurrencyType json.RawMessage `json:"currency_type"`
		Value        json.RawMessage `json:"value"`
		Decimals     json.RawMessage `json:"decimals"`
		TokenName    json.RawMessage `json:"token_name"`
	}
	if selected(saleWire.Price, &priceWire, "currency_type value decimals token_name") != nil ||
		len(priceWire.CurrencyType) == 0 || len(priceWire.Value) == 0 ||
		len(priceWire.Decimals) == 0 || len(priceWire.TokenName) == 0 {
		return NFTSale{}, ErrInvalid
	}
	currencyType, err := wireString(priceWire.CurrencyType)
	if err != nil {
		return NFTSale{}, ErrInvalid
	}
	value, err := wireString(priceWire.Value)
	if err != nil {
		return NFTSale{}, ErrInvalid
	}
	tokenName, err := wireString(priceWire.TokenName)
	if err != nil {
		return NFTSale{}, ErrInvalid
	}
	decimals, err := saleWireDecimals(priceWire.Decimals)
	if err != nil {
		return NFTSale{}, ErrInvalid
	}
	info.CurrencyType = currencyType
	info.TokenName = tokenName
	info.Value = value
	info.Decimals = decimals
	if info.Validate() != nil {
		return NFTSale{}, ErrInvalid
	}
	out.Sale = &info
	return out, out.Validate()
}

func (s *NFTSaleInfo) UnmarshalJSON(data []byte) error {
	type plain NFTSaleInfo
	var v plain
	if decodeClosed(data, &v, "market_name currency_type token_name value decimals", "market_name") != nil {
		return ErrInvalid
	}
	*s = NFTSaleInfo(v)
	return s.Validate()
}

func (s *NFTSale) UnmarshalJSON(data []byte) error {
	type plain NFTSale
	var v plain
	if decodeClosed(data, &v, "address sale", "sale") != nil {
		return ErrInvalid
	}
	*s = NFTSale(v)
	return s.Validate()
}
