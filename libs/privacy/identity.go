// Package privacy provides the broker-side, typed owner-identity boundary.
// No durable key store or live ingestion is enabled by this package.
package privacy

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strconv"
	"unicode"
	"unicode/utf8"

	"github.com/lochin-app/lochin/libs/sources"
)

var (
	ErrInvalid     = errors.New("invalid private identity contract")
	ErrUnavailable = errors.New("private identity unavailable")
	ErrPlaintext   = errors.New("private identity serialization forbidden")
	idPattern      = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	scopePattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
)

// Binding is trusted request context, supplied independently of ciphertext.
// SubjectID is an opaque UUIDv4, never a Telegram ID, phone number or username.
type Binding struct {
	Scope     string
	SubjectID string
}

func (b Binding) Validate() error {
	if !scopePattern.MatchString(b.Scope) || !idPattern.MatchString(b.SubjectID) {
		return ErrInvalid
	}
	return nil
}

// OwnerIdentity accepts only an already verified, publicly visible Telegram
// owner/host identity. Visibility/consent must be established by the caller.
// Original gift details, bidders, phones and arbitrary payloads have no fields.
// Private fields cannot accidentally enter JSON, fmt or structured logs.
type OwnerIdentity struct {
	peerKind    string
	peerID      string
	displayName *string
}

func NewOwnerIdentity(peerKind, peerID string, displayName *string) (OwnerIdentity, error) {
	value := OwnerIdentity{peerKind: peerKind, peerID: peerID}
	if displayName != nil {
		name := *displayName
		value.displayName = &name
	}
	if value.validate() != nil {
		return OwnerIdentity{}, ErrInvalid
	}
	return value, nil
}

func (v OwnerIdentity) validate() error {
	id, err := strconv.ParseInt(v.peerID, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != v.peerID || v.peerKind != "user" && v.peerKind != "chat" && v.peerKind != "channel" {
		return ErrInvalid
	}
	if v.displayName != nil {
		if *v.displayName == "" || len(*v.displayName) > 256 || !utf8.ValidString(*v.displayName) {
			return ErrInvalid
		}
		for _, c := range *v.displayName {
			if unicode.IsControl(c) {
				return ErrInvalid
			}
		}
	}
	return nil
}

func (OwnerIdentity) MarshalJSON() ([]byte, error) { return nil, ErrPlaintext }
func (OwnerIdentity) Format(w fmt.State, _ rune)   { _, _ = io.WriteString(w, "[private identity]") }
func (OwnerIdentity) LogValue() slog.Value         { return slog.StringValue("[private identity]") }

type identityWire struct {
	SchemaVersion int     `json:"schema_version"`
	Kind          string  `json:"kind"`
	PeerKind      string  `json:"peer_kind"`
	PeerID        string  `json:"peer_id"`
	DisplayName   *string `json:"display_name"`
}

// Includes worst-case JSON escaping of a valid 256-byte display name.
const maxIdentityBytes = 2048

func (v OwnerIdentity) encode() ([]byte, error) {
	if v.validate() != nil {
		return nil, ErrInvalid
	}
	data, err := json.Marshal(identityWire{1, "telegram_public_owner", v.peerKind, v.peerID, v.displayName})
	if err != nil || len(data) > maxIdentityBytes {
		return nil, ErrInvalid
	}
	return data, nil
}

func decodeIdentity(data []byte) (OwnerIdentity, error) {
	var wire identityWire
	if len(data) > maxIdentityBytes || sources.DecodeObject(data, &wire, []string{"schema_version", "kind", "peer_kind", "peer_id", "display_name"}, []string{"display_name"}) != nil || wire.SchemaVersion != 1 || wire.Kind != "telegram_public_owner" {
		return OwnerIdentity{}, ErrInvalid
	}
	return NewOwnerIdentity(wire.PeerKind, wire.PeerID, wire.DisplayName)
}
