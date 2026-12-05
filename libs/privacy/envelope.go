package privacy

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"

	"github.com/lochin-app/lochin/libs/sources"
)

const (
	algorithm          = "AES-256-GCM-RANDOM-NONCE"
	MaxEnvelopeBytes   = 4096
	maxCiphertextBytes = maxIdentityBytes + 28
)

// Envelope is private storage data, never a public owner/history view. It
// contains ciphertext and opaque metadata, with no wrapped DEK or key material.
type Envelope struct {
	version    int
	algorithm  string
	binding    Binding
	keyRef     string
	ciphertext []byte
}

type envelopeWire struct {
	SchemaVersion int    `json:"schema_version"`
	Algorithm     string `json:"algorithm"`
	Scope         string `json:"scope"`
	SubjectID     string `json:"subject_id"`
	KeyRef        string `json:"key_ref"`
	Ciphertext    string `json:"ciphertext"`
}

// ParseEnvelope applies the byte limit before encoding/json trims whitespace
// or invokes UnmarshalJSON. Use it at storage/transport boundaries.
func ParseEnvelope(data []byte) (Envelope, error) {
	if len(data) > MaxEnvelopeBytes {
		return Envelope{}, ErrInvalid
	}
	var value Envelope
	if json.Unmarshal(data, &value) != nil || value.validate() != nil {
		return Envelope{}, ErrInvalid
	}
	return value, nil
}

// StorageReferences exposes only validated, opaque routing metadata for a
// future private_subjects adapter. No public projection includes these fields.
func (e Envelope) StorageReferences() (Binding, string, error) {
	if e.validate() != nil {
		return Binding{}, "", ErrInvalid
	}
	return e.binding, e.keyRef, nil
}

func (e Envelope) validate() error {
	if e.version != 1 || e.algorithm != algorithm || e.binding.Validate() != nil || !idPattern.MatchString(e.keyRef) || len(e.ciphertext) < 29 || len(e.ciphertext) > maxCiphertextBytes {
		return ErrInvalid
	}
	return nil
}

// AAD binds every routing/schema field, with a domain-separated unambiguous
// tuple. Editing an envelope cannot move it across subjects or environments.
func (e Envelope) aad() []byte {
	data, _ := json.Marshal([6]string{"lochin-telegram-public-owner-v1", e.algorithm, e.binding.Scope, e.binding.SubjectID, e.keyRef, "1"})
	return data
}

func (e Envelope) MarshalJSON() ([]byte, error) {
	if e.validate() != nil {
		return nil, ErrInvalid
	}
	return json.Marshal(envelopeWire{e.version, e.algorithm, e.binding.Scope, e.binding.SubjectID, e.keyRef, base64.StdEncoding.EncodeToString(e.ciphertext)})
}

func (e *Envelope) UnmarshalJSON(data []byte) error {
	var wire envelopeWire
	if len(data) > MaxEnvelopeBytes || sources.DecodeObject(data, &wire, []string{"schema_version", "algorithm", "scope", "subject_id", "key_ref", "ciphertext"}, nil) != nil {
		return ErrInvalid
	}
	decoded, err := base64.StdEncoding.Strict().DecodeString(wire.Ciphertext)
	if err != nil || base64.StdEncoding.EncodeToString(decoded) != wire.Ciphertext {
		return ErrInvalid
	}
	value := Envelope{wire.SchemaVersion, wire.Algorithm, Binding{wire.Scope, wire.SubjectID}, wire.KeyRef, decoded}
	if value.validate() != nil {
		return ErrInvalid
	}
	*e = value
	return nil
}

func (Envelope) Format(w fmt.State, _ rune) { _, _ = io.WriteString(w, "[encrypted identity]") }
func (Envelope) LogValue() slog.Value       { return slog.StringValue("[encrypted identity]") }
