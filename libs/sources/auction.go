package sources

import (
	"time"

	"github.com/lochin-app/lochin/libs/money"
)

// AuctionStars bounds a source TL long to exact, canonical whole Stars. It does
// not apply FX, estimate a bid, or use the session's personal minimum bid.
type AuctionStars struct{ money.Amount }

func (s AuctionStars) valid() bool {
	return s.Currency() == money.Stars && valueMinor(s.MinorUnits())
}

func (s *AuctionStars) UnmarshalJSON(data []byte) error {
	var wire struct {
		Currency string `json:"currency"`
		Amount   string `json:"amount"`
	}
	if DecodeObject(data, &wire, []string{"currency", "amount"}, nil) != nil || wire.Currency != "STARS" || !valueMinor(wire.Amount) {
		return ErrInvalidObservation
	}
	amount, err := money.Parse(wire.Currency, wire.Amount)
	if err != nil {
		return ErrInvalidObservation
	}
	s.Amount = amount
	return nil
}

// AuctionBidLevel contains a sparse ranking checkpoint, never a bidder or bid date.
type AuctionBidLevel struct {
	Position uint32       `json:"position"`
	Amount   AuctionStars `json:"amount"`
}

// AuctionRound describes a run of rounds starting at FirstRound, not one row
// per round. Both extension fields are null for a fixed-duration segment.
type AuctionRound struct {
	FirstRound    uint32  `json:"first_round"`
	DurationS     uint32  `json:"duration_s"`
	ExtendTop     *uint32 `json:"extend_top"`
	ExtendWindowS *uint32 `json:"extend_window_s"`
}

type AuctionActive struct {
	Version      uint32            `json:"version"`
	StartAt      time.Time         `json:"start_at"`
	EndAt        time.Time         `json:"end_at"`
	MinBid       AuctionStars      `json:"min_bid"`
	NextRoundAt  time.Time         `json:"next_round_at"`
	LastGiftNum  uint32            `json:"last_gift_num"`
	GiftsLeft    uint32            `json:"gifts_left"`
	CurrentRound uint32            `json:"current_round"`
	TotalRounds  uint32            `json:"total_rounds"`
	BidLevels    []AuctionBidLevel `json:"bid_levels"`
	Rounds       []AuctionRound    `json:"rounds"`
}

type AuctionFinished struct {
	StartAt             time.Time    `json:"start_at"`
	EndAt               time.Time    `json:"end_at"`
	AveragePrice        AuctionStars `json:"average_price"`
	ListedCount         *uint32      `json:"listed_count"`
	FragmentListedCount *uint32      `json:"fragment_listed_count"`
}

// GiftAuction is an observation, not a committed auction.updated event. Active
// constructors also describe pending auctions. A not_modified control response
// contains no state and cannot advance a stored state's freshness on its own.
type GiftAuction struct {
	Meta
	GiftID           string           `json:"gift_id"`
	RequestedVersion uint32           `json:"requested_version"`
	State            string           `json:"state"`
	Active           *AuctionActive   `json:"active"`
	Finished         *AuctionFinished `json:"finished"`
}

func auctionDate(value time.Time) bool {
	_, offset := value.Zone()
	return !value.IsZero() && value.Unix() > 0 && value.Unix() <= 2147483647 && value.Nanosecond() == 0 && offset == 0
}

func (a GiftAuction) Validate(now time.Time) error {
	if a.Meta.Validate(now, "telegram") != nil || !positiveID(a.GiftID) || a.RequestedVersion > 2147483647 {
		return ErrInvalidObservation
	}
	switch a.State {
	case "not_modified":
		if a.RequestedVersion == 0 || a.Active != nil || a.Finished != nil {
			return ErrInvalidObservation
		}
	case "finished":
		f := a.Finished
		if a.Active != nil || f == nil || !auctionDate(f.StartAt) || !auctionDate(f.EndAt) || !f.StartAt.Before(f.EndAt) || f.EndAt.After(a.ObservedAt) || !f.AveragePrice.valid() {
			return ErrInvalidObservation
		}
		for _, count := range []*uint32{f.ListedCount, f.FragmentListedCount} {
			if count != nil && *count > 2147483647 {
				return ErrInvalidObservation
			}
		}
	case "active_or_pending":
		v := a.Active
		if a.Finished != nil || v == nil || v.Version == 0 || v.Version > 2147483647 || !auctionDate(v.StartAt) || !auctionDate(v.EndAt) || !v.StartAt.Before(v.EndAt) || !auctionDate(v.NextRoundAt) || !v.MinBid.valid() || v.LastGiftNum > 2147483647 || v.GiftsLeft > 2147483647 || v.TotalRounds == 0 || v.TotalRounds > 2147483647 || v.CurrentRound > v.TotalRounds || v.BidLevels == nil || len(v.BidLevels) > 2000 || v.Rounds == nil || len(v.Rounds) > 1000 {
			return ErrInvalidObservation
		}
		var previous uint32
		for _, level := range v.BidLevels {
			if level.Position <= previous || level.Position > 2147483647 || !level.Amount.valid() {
				return ErrInvalidObservation
			}
			previous = level.Position
		}
		previous = 0
		for _, round := range v.Rounds {
			if round.FirstRound <= previous || round.FirstRound > v.TotalRounds || round.DurationS == 0 || round.DurationS > 2147483647 || (round.ExtendTop == nil) != (round.ExtendWindowS == nil) {
				return ErrInvalidObservation
			}
			for _, extension := range []*uint32{round.ExtendTop, round.ExtendWindowS} {
				if extension != nil && (*extension == 0 || *extension > 2147483647) {
					return ErrInvalidObservation
				}
			}
			previous = round.FirstRound
		}
	default:
		return ErrInvalidObservation
	}
	return nil
}

func (a *GiftAuction) UnmarshalJSON(data []byte) error {
	type plain GiftAuction
	var value plain
	if DecodeObject(data, &value, []string{"schema_version", "source", "provider", "observed_at", "gift_id", "requested_version", "state", "active", "finished"}, []string{"active", "finished"}) != nil {
		return ErrInvalidObservation
	}
	result := GiftAuction(value)
	if result.Validate(result.ObservedAt) != nil {
		return ErrInvalidObservation
	}
	*a = result
	return nil
}

func (a *AuctionActive) UnmarshalJSON(data []byte) error {
	type plain AuctionActive
	var value plain
	if DecodeObject(data, &value, []string{"version", "start_at", "end_at", "min_bid", "next_round_at", "last_gift_num", "gifts_left", "current_round", "total_rounds", "bid_levels", "rounds"}, nil) != nil {
		return ErrInvalidObservation
	}
	*a = AuctionActive(value)
	return nil
}

func (a *AuctionFinished) UnmarshalJSON(data []byte) error {
	type plain AuctionFinished
	var value plain
	if DecodeObject(data, &value, []string{"start_at", "end_at", "average_price", "listed_count", "fragment_listed_count"}, []string{"listed_count", "fragment_listed_count"}) != nil {
		return ErrInvalidObservation
	}
	*a = AuctionFinished(value)
	return nil
}

func (a *AuctionBidLevel) UnmarshalJSON(data []byte) error {
	type plain AuctionBidLevel
	var value plain
	if DecodeObject(data, &value, []string{"position", "amount"}, nil) != nil {
		return ErrInvalidObservation
	}
	*a = AuctionBidLevel(value)
	return nil
}

func (a *AuctionRound) UnmarshalJSON(data []byte) error {
	type plain AuctionRound
	var value plain
	if DecodeObject(data, &value, []string{"first_round", "duration_s", "extend_top", "extend_window_s"}, []string{"extend_top", "extend_window_s"}) != nil {
		return ErrInvalidObservation
	}
	*a = AuctionRound(value)
	return nil
}
