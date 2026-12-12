package privacy

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"

	"github.com/lochin-app/lochin/libs/sources"
)

// MaxSealsPerKey is the standard library's random-GCM-nonce key usage limit.
// The external store must durably reserve a permit before each seal, including
// failed/cancelled operations. Rotation must use a new key and opaque reference.
const MaxSealsPerKey uint64 = 1 << 32

// KeyMaterial is confined to the isolated broker and its key-store backend.
// Ingest workers must use a future authenticated sidecar client, never this
// material or a direct store handle. Go cannot guarantee erasure of all copies.
type KeyMaterial struct {
	ref string
	key [32]byte
}

func NewKeyMaterial(ref string, key [32]byte) (KeyMaterial, error) {
	if !idPattern.MatchString(ref) || key == [32]byte{} {
		return KeyMaterial{}, ErrInvalid
	}
	return KeyMaterial{ref, key}, nil
}

func (KeyMaterial) MarshalJSON() ([]byte, error) { return nil, ErrPlaintext }
func (KeyMaterial) Format(w fmt.State, _ rune)   { _, _ = io.WriteString(w, "[private key material]") }
func (KeyMaterial) LogValue() slog.Value         { return slog.StringValue("[private key material]") }

// KeyStore is a broker-only custody contract, not a general KMS wrapping key.
// It must provide independent per-subject keys, atomic usage permits, retained
// read generations during rotation, and no automatic creation/revival.
// Callbacks execute under a subject lease. Destroy must prevent new leases,
// wait for in-flight callbacks, erase ALL generations and tombstone the subject.
// Backup/restoration must preserve tombstones, usage counts and deletion.
// No production implementation is supplied by this Phase 0 slice.
type KeyStore interface {
	WithSealKey(context.Context, Binding, func(KeyMaterial) error) error
	WithOpenKey(context.Context, Binding, string, func(KeyMaterial) error) error
	DestroySubject(context.Context, Binding) error
}

// Broker implements typed payload encryption only. It provisions no keys,
// retries no custody failures, caches no identities/DEKs, and enables no source.
type Broker struct{ store KeyStore }

func NewBroker(store KeyStore) (*Broker, error) {
	if store == nil {
		return nil, ErrInvalid
	}
	return &Broker{store}, nil
}

func cancelled(ctx context.Context) bool { return ctx == nil || ctx.Err() != nil }

func randomGCM(material KeyMaterial) (cipher.AEAD, error) {
	defer clear(material.key[:])
	if !idPattern.MatchString(material.ref) || material.key == [32]byte{} {
		return nil, ErrUnavailable
	}
	block, err := aes.NewCipher(material.key[:])
	if err != nil {
		return nil, ErrUnavailable
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func (b *Broker) Protect(ctx context.Context, binding Binding, identity OwnerIdentity) (Envelope, error) {
	if binding.Validate() != nil {
		return Envelope{}, ErrInvalid
	}
	plain, err := identity.encode()
	if err != nil {
		return Envelope{}, ErrInvalid
	}
	defer clear(plain)
	return b.seal(ctx, binding, plain)
}

// seal encrypts one typed plaintext under the binding's subject key.
// Callers own plaintext encoding and clearing; seal never retains it.
func (b *Broker) seal(ctx context.Context, binding Binding, plain []byte) (Envelope, error) {
	if cancelled(ctx) || b == nil || b.store == nil {
		return Envelope{}, ErrUnavailable
	}
	var result Envelope
	err := b.store.WithSealKey(ctx, binding, func(material KeyMaterial) error {
		defer clear(material.key[:])
		if cancelled(ctx) {
			return ErrUnavailable
		}
		aead, err := randomGCM(material)
		if err != nil {
			return ErrUnavailable
		}
		value := Envelope{version: 1, algorithm: algorithm, binding: binding, keyRef: material.ref}
		value.ciphertext = aead.Seal(nil, nil, plain, value.aad())
		if cancelled(ctx) || value.validate() != nil {
			return ErrUnavailable
		}
		result = value
		return nil
	})
	if err != nil || cancelled(ctx) || result.validate() != nil {
		return Envelope{}, ErrUnavailable
	}
	return result, nil
}

func (b *Broker) open(ctx context.Context, expected Binding, envelope Envelope) (OwnerIdentity, error) {
	plain, err := b.openPlain(ctx, expected, envelope)
	if err != nil {
		return OwnerIdentity{}, err
	}
	defer clear(plain)
	identity, err := decodeIdentity(plain)
	if err != nil {
		return OwnerIdentity{}, ErrUnavailable
	}
	return identity, nil
}

// openPlain decrypts and returns a copy of the typed plaintext for a
// binding-matched envelope. Callers decode and clear their copy.
func (b *Broker) openPlain(ctx context.Context, expected Binding, envelope Envelope) ([]byte, error) {
	if expected.Validate() != nil || envelope.validate() != nil || envelope.binding != expected {
		return nil, ErrInvalid
	}
	if cancelled(ctx) || b == nil || b.store == nil {
		return nil, ErrUnavailable
	}
	var result []byte
	err := b.store.WithOpenKey(ctx, expected, envelope.keyRef, func(material KeyMaterial) error {
		defer clear(material.key[:])
		if cancelled(ctx) || material.ref != envelope.keyRef {
			return ErrUnavailable
		}
		aead, err := randomGCM(material)
		if err != nil {
			return ErrUnavailable
		}
		plain, err := aead.Open(nil, nil, envelope.ciphertext, envelope.aad())
		defer clear(plain)
		if err != nil || cancelled(ctx) {
			return ErrUnavailable
		}
		// Copy: the deferred clear above still blanks the array
		// aead.Open returned when this callback returns.
		result = append([]byte(nil), plain...)
		return nil
	})
	if err != nil || cancelled(ctx) || result == nil {
		clear(result)
		return nil, ErrUnavailable
	}
	return result, nil
}

func (b *Broker) Forget(ctx context.Context, binding Binding) error {
	if binding.Validate() != nil {
		return ErrInvalid
	}
	if cancelled(ctx) || b == nil || b.store == nil {
		return ErrUnavailable
	}
	if b.store.DestroySubject(ctx, binding) != nil || cancelled(ctx) {
		return ErrUnavailable
	}
	return nil
}

type Disclosure uint8

const (
	RedactPersonal       Disclosure = iota
	RevealApprovedPublic            // Caller must already enforce visibility and entitlement.
)

// OwnerView is the only explicitly serializable plaintext owner DTO. History
// and exports must choose a disclosure policy; the zero value policy redacts
// without touching the key store. Missing/deleted keys never reveal old data.
type OwnerView struct {
	State       string  `json:"state"`
	PeerKind    *string `json:"peer_kind"`
	PeerID      *string `json:"peer_id"`
	DisplayName *string `json:"display_name"`
}

func (v OwnerView) Validate() error {
	if v.State == "redacted" || v.State == "unavailable" {
		if v.PeerKind != nil || v.PeerID != nil || v.DisplayName != nil {
			return ErrInvalid
		}
		return nil
	}
	if v.State != "available" || v.PeerKind == nil || v.PeerID == nil {
		return ErrInvalid
	}
	_, err := NewOwnerIdentity(*v.PeerKind, *v.PeerID, v.DisplayName)
	return err
}

func (v OwnerView) MarshalJSON() ([]byte, error) {
	if v.Validate() != nil {
		return nil, ErrInvalid
	}
	type plain OwnerView
	return json.Marshal(plain(v))
}

func (v *OwnerView) UnmarshalJSON(data []byte) error {
	type plain OwnerView
	var wire plain
	if len(data) > MaxEnvelopeBytes || sources.DecodeObject(data, &wire, []string{"state", "peer_kind", "peer_id", "display_name"}, []string{"peer_kind", "peer_id", "display_name"}) != nil {
		return ErrInvalid
	}
	value := OwnerView(wire)
	if value.Validate() != nil {
		return ErrInvalid
	}
	*v = value
	return nil
}

func (b *Broker) ProjectOwner(ctx context.Context, binding Binding, envelope Envelope, policy Disclosure) (OwnerView, error) {
	if policy == RedactPersonal {
		return OwnerView{State: "redacted"}, nil
	}
	if policy != RevealApprovedPublic {
		return OwnerView{}, ErrInvalid
	}
	identity, err := b.open(ctx, binding, envelope)
	if err == ErrUnavailable {
		return OwnerView{State: "unavailable"}, nil
	}
	if err != nil {
		return OwnerView{}, err
	}
	return OwnerView{State: "available", PeerKind: &identity.peerKind, PeerID: &identity.peerID, DisplayName: identity.displayName}, nil
}
