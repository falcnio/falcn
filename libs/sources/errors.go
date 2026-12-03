package sources

import "time"

type ErrorCode string

const (
	FloodWait          ErrorCode = "FLOOD_WAIT"
	SessionRevoked     ErrorCode = "SESSION_REVOKED"
	Unavailable        ErrorCode = "SOURCE_UNAVAILABLE"
	InvalidObservation ErrorCode = "INVALID_OBSERVATION"
	NotFound           ErrorCode = "NOT_FOUND"
	InvalidCursor      ErrorCode = "INVALID_CURSOR"
)

// Error contains no upstream body, URL, token or session identifier. Callers
// classify the code; only the scheduler decides when and how to retry.
type Error struct {
	Code         ErrorCode `json:"code"`
	RetryAfterMS int64     `json:"retry_after_ms"`
}

func (e *Error) Error() string {
	if !e.Valid() {
		return "source error: INVALID_OBSERVATION"
	}
	return "source error: " + string(e.Code)
}
func (e *Error) RetryAfter() time.Duration {
	if !e.Valid() {
		return 0
	}
	return time.Duration(e.RetryAfterMS) * time.Millisecond
}
func (e *Error) Retryable() bool         { return e.Valid() && (e.Code == FloodWait || e.Code == Unavailable) }
func (e *Error) QuarantineSession() bool { return e.Valid() && e.Code == SessionRevoked }
func (e *Error) Valid() bool {
	if e == nil {
		return false
	}
	if e.RetryAfterMS < 0 || e.RetryAfterMS > 24*60*60*1000 {
		return false
	}
	switch e.Code {
	case FloodWait:
		return e.RetryAfterMS > 0
	case SessionRevoked, InvalidObservation, NotFound, InvalidCursor:
		return e.RetryAfterMS == 0
	case Unavailable:
		return true
	}
	return false
}
