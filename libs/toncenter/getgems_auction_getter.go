package toncenter

import (
	"math/big"

	"github.com/lochin-app/lochin/libs/sources"
)

// Getgems auction contracts whose getter layouts are pinned (ADR 0040).
const (
	GetgemsAuctionV3R3Contract = "GetgemsNftAuctionV3R3"
	GetgemsAuctionV4R1Contract = "GetgemsNftAuctionV4R1"
)

// GetgemsAuctionGetterState is the numeric projection of the pinned
// GetgemsNftAuctionV3R3AuctionDataReply (get_auction_data, 22 stack
// slots) and GetgemsNftAuctionV4R1AuctionDataReply
// (get_auction_data_v4, 26 slots), which share their first 22 fields.
// Address slots (marketplace, NFT, seller/owner, fee recipients,
// last bidder, Jetton wallets) are never decoded or retained.
// IsBrokenState and PublicKeyNative are V4R1-only: present exactly
// for that contract on success, always null for V3R3.
type GetgemsAuctionGetterState struct {
	ExitCode         int32   `json:"exit_code"`
	Activated        *bool   `json:"activated"`
	End              *bool   `json:"end"`
	EndTimeUnix      *uint32 `json:"end_time_unix"`
	LastBid          *string `json:"last_bid_native"`
	MinStep          *uint32 `json:"min_step"`
	MpFeeFactor      *uint32 `json:"mp_fee_factor"`
	MpFeeBase        *uint32 `json:"mp_fee_base"`
	RoyaltyFeeFactor *uint32 `json:"royalty_fee_factor"`
	RoyaltyFeeBase   *uint32 `json:"royalty_fee_base"`
	MaxBid           *string `json:"max_bid_native"`
	MinBid           *string `json:"min_bid_native"`
	CreatedAt        *uint32 `json:"created_at"`
	LastBidAt        *uint32 `json:"last_bid_at"`
	IsCanceled       *bool   `json:"is_canceled"`
	StepTime         *uint32 `json:"step_time"`
	LastQueryID      *uint64 `json:"last_query_id"`
	IsBrokenState    *bool   `json:"is_broken_state"`
	PublicKeyNative  *string `json:"public_key_native"`
}

func (s GetgemsAuctionGetterState) outcome() string {
	if !getterSucceeded(s.ExitCode) {
		return "unavailable"
	}
	switch {
	case !*s.Activated:
		return "not_activated"
	case !*s.End:
		return "active"
	case *s.IsCanceled:
		return "cancelled"
	case *s.LastBid != "0":
		return "ended_with_bid"
	default:
		return "ended_no_bid"
	}
}

// Validate checks the contract-independent shape; ValidateFor adds the
// per-contract V4R1-only field rules.
func (s GetgemsAuctionGetterState) Validate() error { return s.validateFor("") }

func (s GetgemsAuctionGetterState) ValidateFor(contract string) error {
	return s.validateFor(contract)
}

func (s GetgemsAuctionGetterState) validateFor(contract string) error {
	v4Pair := (s.IsBrokenState == nil) == (s.PublicKeyNative == nil)
	if contract == GetgemsAuctionV4R1Contract && getterSucceeded(s.ExitCode) {
		v4Pair = s.IsBrokenState != nil && s.PublicKeyNative != nil
	}
	if contract == GetgemsAuctionV3R3Contract {
		v4Pair = s.IsBrokenState == nil && s.PublicKeyNative == nil
	}
	if !v4Pair {
		return ErrInvalid
	}
	if !getterSucceeded(s.ExitCode) {
		if s.Activated != nil || s.End != nil || s.EndTimeUnix != nil || s.LastBid != nil ||
			s.MinStep != nil || s.MpFeeFactor != nil || s.MpFeeBase != nil ||
			s.RoyaltyFeeFactor != nil || s.RoyaltyFeeBase != nil || s.MaxBid != nil ||
			s.MinBid != nil || s.CreatedAt != nil || s.LastBidAt != nil ||
			s.IsCanceled != nil || s.StepTime != nil || s.LastQueryID != nil ||
			s.IsBrokenState != nil || s.PublicKeyNative != nil {
			return ErrInvalid
		}
		return nil
	}
	if s.Activated == nil || s.End == nil || s.EndTimeUnix == nil || s.LastBid == nil ||
		s.MinStep == nil || s.MpFeeFactor == nil || s.MpFeeBase == nil ||
		s.RoyaltyFeeFactor == nil || s.RoyaltyFeeBase == nil || s.MaxBid == nil ||
		s.MinBid == nil || s.CreatedAt == nil || s.LastBidAt == nil ||
		s.IsCanceled == nil || s.StepTime == nil || s.LastQueryID == nil {
		return ErrInvalid
	}
	if !uintDecimal(*s.LastBid, 256) || !uintDecimal(*s.MaxBid, 256) || !uintDecimal(*s.MinBid, 256) {
		return ErrInvalid
	}
	if s.PublicKeyNative != nil && !uintDecimal(*s.PublicKeyNative, 256) {
		return ErrInvalid
	}
	return nil
}

func getgemsAuctionFacts(state GetgemsAuctionGetterState) AuctionGetterFacts {
	facts := AuctionGetterFacts{"unavailable", "getter_failed", "unavailable"}
	if getterSucceeded(state.ExitCode) {
		facts.Status, facts.Reason = "observed", "numeric_getter_fields_only"
		facts.Outcome = state.outcome()
	}
	return facts
}

// GetgemsAuctionGetterSample mirrors FixPriceGetterSample for the
// Getgems auction getters. Unattributed input cannot claim deployment
// verification, live capture, event identity or freshness.
type GetgemsAuctionGetterSample struct {
	SchemaVersion      uint16                    `json:"schema_version"`
	Dataset            string                    `json:"dataset"`
	Privacy            string                    `json:"privacy"`
	DeploymentVerified bool                      `json:"deployment_verified"`
	Reference          GetgemsReference          `json:"reference"`
	State              GetgemsAuctionGetterState `json:"state"`
	Facts              AuctionGetterFacts        `json:"facts"`
}

func (s GetgemsAuctionGetterSample) Validate() error {
	if s.SchemaVersion != 1 ||
		(s.Dataset != "synthetic-ton-getgems-auction-getter-v1" && s.Dataset != "unattributed-ton-getgems-auction-getter-v1") ||
		s.Privacy != "getgems-auction-getter-numeric-facts-only-v1" || s.DeploymentVerified ||
		s.Reference.Validate() != nil ||
		(s.Reference.Contract != GetgemsAuctionV3R3Contract && s.Reference.Contract != GetgemsAuctionV4R1Contract) ||
		s.State.ValidateFor(s.Reference.Contract) != nil ||
		s.Facts != getgemsAuctionFacts(s.State) {
		return ErrInvalid
	}
	return nil
}

func auctionBoolSlot(value *big.Int) (bool, error) {
	if value == nil || (value.Sign() != 0 && value.Sign() != -1) {
		return false, ErrInvalid
	}
	return value.Sign() != 0, nil
}

func auctionUintSlot(value *big.Int, maxBits int) (uint64, error) {
	if value == nil || value.Sign() < 0 || value.BitLen() > maxBits {
		return 0, ErrInvalid
	}
	return value.Uint64(), nil
}

// DecodeGetgemsAuctionGetter matches the code hash to a pinned
// Getgems auction reference (V3R3 or V4R1), then selects only the
// numeric/bool stack slots of the pinned reply layouts verified by
// ops/verify_getgems_catalog.py. It performs no provider request.
func DecodeGetgemsAuctionGetter(data []byte, codeHash string) (GetgemsAuctionGetterSample, error) {
	ref, err := GetgemsReferenceForCodeHash(codeHash)
	if err != nil || ref == nil ||
		(ref.Contract != GetgemsAuctionV3R3Contract && ref.Contract != GetgemsAuctionV4R1Contract) {
		return GetgemsAuctionGetterSample{}, ErrInvalid
	}
	code, stack, err := getterResult(data)
	if err != nil {
		return GetgemsAuctionGetterSample{}, ErrInvalid
	}
	state := GetgemsAuctionGetterState{ExitCode: code}
	if getterSucceeded(code) {
		wantSlots := 22
		if ref.Contract == GetgemsAuctionV4R1Contract {
			wantSlots = 26
		}
		if len(stack) != wantSlots {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		num := func(i int) (*big.Int, error) { return getterNumber(stack[i]) }
		bits := func(i int) (*bool, error) {
			v, err := num(i)
			if err != nil {
				return nil, err
			}
			b, err := auctionBoolSlot(v)
			if err != nil {
				return nil, err
			}
			return &b, nil
		}
		u32 := func(i, maxBits int) (*uint32, error) {
			v, err := num(i)
			if err != nil {
				return nil, err
			}
			n, err := auctionUintSlot(v, maxBits)
			if err != nil {
				return nil, err
			}
			out := uint32(n)
			return &out, nil
		}
		coins := func(i int) (*string, error) {
			v, err := num(i)
			if err != nil {
				return nil, err
			}
			if _, err := auctionUintSlot(v, 256); err != nil {
				return nil, err
			}
			out := v.String()
			return &out, nil
		}
		var err error
		if state.Activated, err = bits(0); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		if state.End, err = bits(1); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		if state.EndTimeUnix, err = u32(2, 32); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		// Slots 3,4,5 (marketplace, NFT, seller) are never decoded.
		if state.LastBid, err = coins(6); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		// Slot 7 (last bidder) is never decoded.
		minStepBits := 32
		stepTimeBits := 32
		if ref.Contract == GetgemsAuctionV3R3Contract {
			minStepBits = 7
			stepTimeBits = 17
		}
		if state.MinStep, err = u32(8, minStepBits); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		// Slot 9 (marketplace fee address) is never decoded.
		if state.MpFeeFactor, err = u32(10, 32); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		if state.MpFeeBase, err = u32(11, 32); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		// Slot 12 (royalty address) is never decoded.
		if state.RoyaltyFeeFactor, err = u32(13, 32); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		if state.RoyaltyFeeBase, err = u32(14, 32); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		if state.MaxBid, err = coins(15); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		if state.MinBid, err = coins(16); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		if state.CreatedAt, err = u32(17, 32); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		if state.LastBidAt, err = u32(18, 32); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		if state.IsCanceled, err = bits(19); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		if state.StepTime, err = u32(20, stepTimeBits); err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		qid, err := num(21)
		if err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		qidN, err := auctionUintSlot(qid, 64)
		if err != nil {
			return GetgemsAuctionGetterSample{}, ErrInvalid
		}
		state.LastQueryID = &qidN
		if ref.Contract == GetgemsAuctionV4R1Contract {
			// Slots 22,23 (Jetton wallets) are never decoded.
			if state.IsBrokenState, err = bits(24); err != nil {
				return GetgemsAuctionGetterSample{}, ErrInvalid
			}
			if state.PublicKeyNative, err = coins(25); err != nil {
				return GetgemsAuctionGetterSample{}, ErrInvalid
			}
		}
	}
	sample := GetgemsAuctionGetterSample{1, "unattributed-ton-getgems-auction-getter-v1",
		"getgems-auction-getter-numeric-facts-only-v1", false, *ref, state, getgemsAuctionFacts(state)}
	return sample, sample.Validate()
}

func (s *GetgemsAuctionGetterState) UnmarshalJSON(data []byte) error {
	type plain GetgemsAuctionGetterState
	var value plain
	if sources.DecodeObject(data, &value,
		[]string{"exit_code", "activated", "end", "end_time_unix", "last_bid_native", "min_step", "mp_fee_factor", "mp_fee_base", "royalty_fee_factor", "royalty_fee_base", "max_bid_native", "min_bid_native", "created_at", "last_bid_at", "is_canceled", "step_time", "last_query_id", "is_broken_state", "public_key_native"},
		[]string{"activated", "end", "end_time_unix", "last_bid_native", "min_step", "mp_fee_factor", "mp_fee_base", "royalty_fee_factor", "royalty_fee_base", "max_bid_native", "min_bid_native", "created_at", "last_bid_at", "is_canceled", "step_time", "last_query_id", "is_broken_state", "public_key_native"}) != nil {
		return ErrInvalid
	}
	*s = GetgemsAuctionGetterState(value)
	return s.Validate()
}

func (s *GetgemsAuctionGetterSample) UnmarshalJSON(data []byte) error {
	type plain GetgemsAuctionGetterSample
	var value plain
	if sources.DecodeObject(data, &value, []string{"schema_version", "dataset", "privacy", "deployment_verified", "reference", "state", "facts"}, nil) != nil {
		return ErrInvalid
	}
	*s = GetgemsAuctionGetterSample(value)
	return s.Validate()
}
