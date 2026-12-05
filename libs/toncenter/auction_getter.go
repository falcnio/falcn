package toncenter

import "github.com/lochin-app/lochin/libs/sources"

// AuctionGetterState excludes stack slot zero (bidder identity) entirely.
// uint32-max deadlines remain raw values, including gift relative-time sentinels.
type AuctionGetterState struct {
	ExitCode    int32   `json:"exit_code"`
	Bid         *string `json:"bid"`
	BidTS       *uint32 `json:"bid_ts"`
	MinBid      *string `json:"min_bid"`
	EndTimeUnix *uint32 `json:"end_time_unix"`
}

func (s AuctionGetterState) Validate() error {
	if !getterSucceeded(s.ExitCode) {
		if s.Bid != nil || s.BidTS != nil || s.MinBid != nil || s.EndTimeUnix != nil {
			return ErrInvalid
		}
		return nil
	}
	if s.Bid == nil || s.BidTS == nil || s.MinBid == nil || s.EndTimeUnix == nil || !uintDecimal(*s.Bid, 120) || !uintDecimal(*s.MinBid, 120) {
		return ErrInvalid
	}
	return nil
}

type AuctionGetterFacts struct {
	Status  string `json:"status"`
	Reason  string `json:"reason"`
	Outcome string `json:"outcome"`
}

// AuctionGetterSample has no account/height/provenance proof. Unattributed input
// cannot claim deployment verification, live capture, event identity or freshness.
type AuctionGetterSample struct {
	SchemaVersion      uint16              `json:"schema_version"`
	Dataset            string              `json:"dataset"`
	Privacy            string              `json:"privacy"`
	DeploymentVerified bool                `json:"deployment_verified"`
	Reference          AuctionABIReference `json:"reference"`
	State              AuctionGetterState  `json:"state"`
	Facts              AuctionGetterFacts  `json:"facts"`
}

func auctionGetterFacts(state AuctionGetterState) AuctionGetterFacts {
	facts := AuctionGetterFacts{"unavailable", "getter_failed", "unavailable"}
	if getterSucceeded(state.ExitCode) {
		facts.Status, facts.Reason = "observed", "numeric_getter_fields_only"
	} else if state.ExitCode == 219 {
		facts.Reason = "no_auction_reported"
	}
	return facts
}

func (s AuctionGetterSample) Validate() error {
	if s.SchemaVersion != 1 || s.Dataset != "synthetic-ton-auction-getter-v1" && s.Dataset != "unattributed-ton-auction-getter-v1" || s.Privacy != "auction-getter-numeric-facts-only-v1" || s.DeploymentVerified || s.Reference.Validate() != nil || s.State.Validate() != nil || s.Facts != auctionGetterFacts(s.State) {
		return ErrInvalid
	}
	return nil
}

// DecodeAuctionGetter matches an explicitly supplied code hash to the pinned
// reference, then selects only numeric slots. It performs no provider request.
func DecodeAuctionGetter(data []byte, codeHash string) (AuctionGetterSample, error) {
	ref, err := AuctionABIForCodeHash(codeHash)
	if err != nil || ref == nil {
		return AuctionGetterSample{}, ErrInvalid
	}
	code, stack, err := getterResult(data)
	if err != nil {
		return AuctionGetterSample{}, ErrInvalid
	}
	state := AuctionGetterState{ExitCode: code}
	if getterSucceeded(code) {
		if len(stack) != 5 {
			return AuctionGetterSample{}, ErrInvalid
		}
		// Slot 0 is deliberately never decoded, hashed or copied to a DTO.
		bid, err := getterNumber(stack[1])
		if err != nil || bid.Sign() < 0 || bid.BitLen() > 120 {
			return AuctionGetterSample{}, ErrInvalid
		}
		bidTS, err := getterNumber(stack[2])
		if err != nil || bidTS.Sign() < 0 || bidTS.BitLen() > 32 {
			return AuctionGetterSample{}, ErrInvalid
		}
		minimum, err := getterNumber(stack[3])
		if err != nil || minimum.Sign() < 0 || minimum.BitLen() > 120 {
			return AuctionGetterSample{}, ErrInvalid
		}
		end, err := getterNumber(stack[4])
		if err != nil || end.Sign() < 0 || end.BitLen() > 32 {
			return AuctionGetterSample{}, ErrInvalid
		}
		amount, minAmount := bid.String(), minimum.String()
		timestamp, deadline := uint32(bidTS.Uint64()), uint32(end.Uint64())
		state.Bid, state.BidTS, state.MinBid, state.EndTimeUnix = &amount, &timestamp, &minAmount, &deadline
	}
	sample := AuctionGetterSample{1, "unattributed-ton-auction-getter-v1", "auction-getter-numeric-facts-only-v1", false, *ref, state, auctionGetterFacts(state)}
	return sample, sample.Validate()
}

func (s *AuctionGetterState) UnmarshalJSON(data []byte) error {
	type plain AuctionGetterState
	var value plain
	if sources.DecodeObject(data, &value, []string{"exit_code", "bid", "bid_ts", "min_bid", "end_time_unix"}, []string{"bid", "bid_ts", "min_bid", "end_time_unix"}) != nil {
		return ErrInvalid
	}
	*s = AuctionGetterState(value)
	return s.Validate()
}

func (s *AuctionGetterSample) UnmarshalJSON(data []byte) error {
	type plain AuctionGetterSample
	var value plain
	if sources.DecodeObject(data, &value, []string{"schema_version", "dataset", "privacy", "deployment_verified", "reference", "state", "facts"}, nil) != nil {
		return ErrInvalid
	}
	*s = AuctionGetterSample(value)
	return s.Validate()
}

func (f *AuctionGetterFacts) UnmarshalJSON(data []byte) error {
	type plain AuctionGetterFacts
	var value plain
	if sources.DecodeObject(data, &value, []string{"status", "reason", "outcome"}, nil) != nil {
		return ErrInvalid
	}
	*f = AuctionGetterFacts(value)
	return nil
}
