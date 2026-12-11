package toncenter

import (
	"github.com/lochin-app/lochin/libs/sources"
)

// FixPriceGetterState is the numeric projection of
// GetgemsNftFixpriceSaleV4R1FixPriceDataReply (get_fix_price_data_v4).
// Address and dictionary slots (marketplace, NFT, seller, fee, royalty,
// jetton prices) are never decoded or retained. fullPrice is TL-B Coins
// (nano-GRAM); zero means GRAM purchases are disabled in the ABI.
type FixPriceGetterState struct {
	ExitCode       int32   `json:"exit_code"`
	IsComplete     *bool   `json:"is_complete"`
	CreatedAt      *uint32 `json:"created_at"`
	FullPrice      *string `json:"full_price_native"`
	FeePercent     *uint32 `json:"fee_percent"`
	RoyaltyPercent *uint32 `json:"royalty_percent"`
	SoldAt         *uint32 `json:"sold_at"`
	SoldQueryID    *uint64 `json:"sold_query_id"`
}

func (s FixPriceGetterState) Validate() error {
	if !getterSucceeded(s.ExitCode) {
		if s.IsComplete != nil || s.CreatedAt != nil || s.FullPrice != nil || s.FeePercent != nil || s.RoyaltyPercent != nil || s.SoldAt != nil || s.SoldQueryID != nil {
			return ErrInvalid
		}
		return nil
	}
	if s.IsComplete == nil || s.CreatedAt == nil || s.FullPrice == nil || s.FeePercent == nil || s.RoyaltyPercent == nil || s.SoldAt == nil || s.SoldQueryID == nil {
		return ErrInvalid
	}
	if !uintDecimal(*s.FullPrice, 256) || *s.FeePercent > 131071 || *s.RoyaltyPercent > 131071 {
		return ErrInvalid
	}
	// ABI invariants: soldAt is zero unless the sale completed by selling.
	if !*s.IsComplete && *s.SoldAt != 0 {
		return ErrInvalid
	}
	return nil
}

func (s FixPriceGetterState) outcome() string {
	if !getterSucceeded(s.ExitCode) {
		return "unavailable"
	}
	if !*s.IsComplete {
		return "active"
	}
	if *s.SoldAt > 0 {
		return "sold"
	}
	return "cancelled"
}

func fixPriceGetterFacts(state FixPriceGetterState) AuctionGetterFacts {
	facts := AuctionGetterFacts{"unavailable", "getter_failed", "unavailable"}
	if getterSucceeded(state.ExitCode) {
		facts.Status, facts.Reason = "observed", "numeric_getter_fields_only"
		facts.Outcome = state.outcome()
	}
	return facts
}

// FixPriceGetterSample mirrors AuctionGetterSample for the sale getter.
type FixPriceGetterSample struct {
	SchemaVersion      uint16              `json:"schema_version"`
	Dataset            string              `json:"dataset"`
	Privacy            string              `json:"privacy"`
	DeploymentVerified bool                `json:"deployment_verified"`
	Reference          GetgemsReference    `json:"reference"`
	State              FixPriceGetterState `json:"state"`
	Facts              AuctionGetterFacts  `json:"facts"`
}

func (s FixPriceGetterSample) Validate() error {
	if s.SchemaVersion != 1 || s.Dataset != "synthetic-ton-fixprice-getter-v1" && s.Dataset != "unattributed-ton-fixprice-getter-v1" || s.Privacy != "fixprice-getter-numeric-facts-only-v1" || s.DeploymentVerified || s.Reference.Contract != "GetgemsNftFixpriceSaleV4R1" || s.Reference.Validate() != nil || s.State.Validate() != nil || s.Facts != fixPriceGetterFacts(s.State) {
		return ErrInvalid
	}
	return nil
}

// DecodeFixPriceGetter matches the code hash to the pinned V4R1 reference,
// then selects only numeric/bool slots (indexes 0,1,5,7,9,10,11).
func DecodeFixPriceGetter(data []byte, codeHash string) (FixPriceGetterSample, error) {
	ref, err := GetgemsReferenceForCodeHash(codeHash)
	if err != nil || ref == nil || ref.Contract != "GetgemsNftFixpriceSaleV4R1" {
		return FixPriceGetterSample{}, ErrInvalid
	}
	code, stack, err := getterResult(data)
	if err != nil {
		return FixPriceGetterSample{}, ErrInvalid
	}
	state := FixPriceGetterState{ExitCode: code}
	if getterSucceeded(code) {
		if len(stack) != 13 {
			return FixPriceGetterSample{}, ErrInvalid
		}
		completeRaw, err := getterNumber(stack[0])
		if err != nil || (completeRaw.Sign() != 0 && completeRaw.Sign() != -1) {
			return FixPriceGetterSample{}, ErrInvalid
		}
		complete := completeRaw.Sign() != 0
		created, err := getterNumber(stack[1])
		if err != nil || created.Sign() < 0 || created.BitLen() > 32 {
			return FixPriceGetterSample{}, ErrInvalid
		}
		fullPrice, err := getterNumber(stack[5])
		if err != nil || fullPrice.Sign() < 0 || fullPrice.BitLen() > 256 {
			return FixPriceGetterSample{}, ErrInvalid
		}
		fee, err := getterNumber(stack[7])
		if err != nil || fee.Sign() < 0 || fee.BitLen() > 32 {
			return FixPriceGetterSample{}, ErrInvalid
		}
		royalty, err := getterNumber(stack[9])
		if err != nil || royalty.Sign() < 0 || royalty.BitLen() > 32 {
			return FixPriceGetterSample{}, ErrInvalid
		}
		soldAt, err := getterNumber(stack[10])
		if err != nil || soldAt.Sign() < 0 || soldAt.BitLen() > 32 {
			return FixPriceGetterSample{}, ErrInvalid
		}
		soldQuery, err := getterNumber(stack[11])
		if err != nil || soldQuery.Sign() < 0 || soldQuery.BitLen() > 64 {
			return FixPriceGetterSample{}, ErrInvalid
		}
		createdAt, feePercent, royaltyPercent, soldAtU32 := uint32(created.Uint64()), uint32(fee.Uint64()), uint32(royalty.Uint64()), uint32(soldAt.Uint64())
		priceText, soldQueryID := fullPrice.String(), soldQuery.Uint64()
		state.IsComplete, state.CreatedAt, state.FullPrice = &complete, &createdAt, &priceText
		state.FeePercent, state.RoyaltyPercent, state.SoldAt, state.SoldQueryID = &feePercent, &royaltyPercent, &soldAtU32, &soldQueryID
	}
	sample := FixPriceGetterSample{1, "unattributed-ton-fixprice-getter-v1", "fixprice-getter-numeric-facts-only-v1", false, *ref, state, fixPriceGetterFacts(state)}
	return sample, sample.Validate()
}

func (s *FixPriceGetterState) UnmarshalJSON(data []byte) error {
	type plain FixPriceGetterState
	var value plain
	if sources.DecodeObject(data, &value, []string{"exit_code", "is_complete", "created_at", "full_price_native", "fee_percent", "royalty_percent", "sold_at", "sold_query_id"}, []string{"is_complete", "created_at", "full_price_native", "fee_percent", "royalty_percent", "sold_at", "sold_query_id"}) != nil {
		return ErrInvalid
	}
	*s = FixPriceGetterState(value)
	return s.Validate()
}

func (s *FixPriceGetterSample) UnmarshalJSON(data []byte) error {
	type plain FixPriceGetterSample
	var value plain
	if sources.DecodeObject(data, &value, []string{"schema_version", "dataset", "privacy", "deployment_verified", "reference", "state", "facts"}, nil) != nil {
		return ErrInvalid
	}
	*s = FixPriceGetterSample(value)
	return s.Validate()
}
