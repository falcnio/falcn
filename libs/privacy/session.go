package privacy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"unicode"
	"unicode/utf8"

	"github.com/lochin-app/lochin/libs/sources"
)

// SessionScope is the only binding scope accepted for Telegram session
// custody. It is deliberately distinct from owner-identity scopes:
// a session envelope can never be projected as an owner identity or
// vice versa (the AAD additionally binds scope and subject).
const SessionScope = "telegram-session"

// maxSessionStringBytes bounds a Telethon StringSession (a few hundred
// characters in practice). The sealed JSON wire form must also fit the
// envelope plaintext bound shared with owner identities.
const (
	maxSessionStringBytes = 1024
	maxSessionPlainBytes  = 2048
)

// TelegramSessionSecret is a sealed MTProto session string. It is
// never a public DTO: plaintext crosses only the loopback custody
// boundary into the ingest worker's memory (plan section 6.2.2).
type TelegramSessionSecret struct {
	session string
}

func NewTelegramSessionSecret(value string) (TelegramSessionSecret, error) {
	secret := TelegramSessionSecret{session: value}
	if secret.validate() != nil {
		return TelegramSessionSecret{}, ErrInvalid
	}
	return secret, nil
}

func (s TelegramSessionSecret) validate() error {
	if s.session == "" || len(s.session) > maxSessionStringBytes || !utf8.ValidString(s.session) {
		return ErrInvalid
	}
	for _, c := range s.session {
		if unicode.IsSpace(c) || unicode.IsControl(c) {
			return ErrInvalid
		}
	}
	return nil
}

// Reveal returns the session string for the custody-authorized caller
// in memory only. It must never be logged or written to disk.
func (s TelegramSessionSecret) Reveal() string { return s.session }

func (TelegramSessionSecret) MarshalJSON() ([]byte, error) { return nil, ErrPlaintext }
func (TelegramSessionSecret) Format(w fmt.State, _ rune) {
	_, _ = io.WriteString(w, "[private telegram session]")
}
func (TelegramSessionSecret) LogValue() slog.Value {
	return slog.StringValue("[private telegram session]")
}

type sessionWire struct {
	SchemaVersion   int    `json:"schema_version"`
	Kind            string `json:"kind"`
	SessionString   string `json:"session_string"`
	CustodyDomainID string `json:"custody_domain_id"`
}

func (s TelegramSessionSecret) encode() ([]byte, error) {
	if s.validate() != nil {
		return nil, ErrInvalid
	}
	data, err := json.Marshal(sessionWire{1, "telegram_session_secret", s.session, "lochin-session-custody-v1"})
	if err != nil || len(data) > maxSessionPlainBytes {
		return nil, ErrInvalid
	}
	return data, nil
}

func decodeSession(data []byte) (TelegramSessionSecret, error) {
	var wire sessionWire
	if len(data) > maxSessionPlainBytes ||
		sources.DecodeObject(data, &wire, []string{"schema_version", "kind", "session_string", "custody_domain_id"}, nil) != nil ||
		wire.SchemaVersion != 1 || wire.Kind != "telegram_session_secret" ||
		wire.CustodyDomainID != "lochin-session-custody-v1" {
		return TelegramSessionSecret{}, ErrInvalid
	}
	return NewTelegramSessionSecret(wire.SessionString)
}

func sessionBinding(binding Binding) error {
	if binding.Validate() != nil || binding.Scope != SessionScope {
		return ErrInvalid
	}
	return nil
}

// ProtectTelegramSession seals a session string under the
// telegram-session binding scope. Workers call this through the
// custody sidecar; key material never leaves the broker.
func (b *Broker) ProtectTelegramSession(ctx context.Context, binding Binding, secret TelegramSessionSecret) (Envelope, error) {
	if err := sessionBinding(binding); err != nil {
		return Envelope{}, err
	}
	plain, err := secret.encode()
	if err != nil {
		return Envelope{}, ErrInvalid
	}
	defer clear(plain)
	return b.seal(ctx, binding, plain)
}

// ProjectTelegramSession opens a session envelope for the worker in
// memory. A destroyed/missing subject yields ErrUnavailable, never a
// replacement secret.
func (b *Broker) ProjectTelegramSession(ctx context.Context, binding Binding, envelope Envelope) (TelegramSessionSecret, error) {
	if err := sessionBinding(binding); err != nil {
		return TelegramSessionSecret{}, err
	}
	plain, err := b.openPlain(ctx, binding, envelope)
	if err != nil {
		return TelegramSessionSecret{}, err
	}
	defer clear(plain)
	return decodeSession(plain)
}
