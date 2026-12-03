package freshness

import (
	"errors"
	"time"
)

type State string

const (
	Fresh       State = "fresh"
	Delayed     State = "delayed"
	Stale       State = "stale"
	Unavailable State = "unavailable"
)

type Field struct {
	State  State  `json:"state"`
	Source string `json:"source"`
	AgeMS  *int64 `json:"age_ms"`
}

// Assess implements §13.5. A missing observation is unavailable, never fresh.
func Assess(now, observed time.Time, target time.Duration, source string, available bool) (Field, error) {
	result := Field{State: Unavailable, Source: source}
	if target <= 0 {
		return result, errors.New("freshness target must be positive")
	}
	if !available || observed.IsZero() {
		return result, nil
	}
	if observed.After(now) {
		return result, errors.New("observation timestamp is in the future")
	}
	age := now.Sub(observed)
	ageMS := age.Milliseconds()
	result.AgeMS = &ageMS
	result.State = Fresh
	if age > target {
		result.State = Delayed
	}
	if age/target >= 5 && age > 5*target {
		result.State = Stale
	}
	return result, nil
}
