package privacy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const syntheticSession = "1synthetic-telethon-session-string-value-0123456789abcdef"

func sessionFixture(t testing.TB) (*Broker, *memoryStore, Binding) {
	t.Helper()
	store := newMemoryStore()
	binding := Binding{SessionScope, randomRef()}
	if !store.provision(binding) {
		t.Fatal("provision failed")
	}
	broker, err := NewBroker(store)
	if err != nil {
		t.Fatal(err)
	}
	return broker, store, binding
}

func TestTelegramSessionSealRoundTrip(t *testing.T) {
	broker, _, binding := sessionFixture(t)
	secret, err := NewTelegramSessionSecret(syntheticSession)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := broker.ProtectTelegramSession(context.Background(), binding, secret)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(envelope)
	if err != nil || bytes.Contains(data, []byte(syntheticSession)) {
		t.Fatal("session string entered storage envelope")
	}
	// Plaintext secret refuses JSON and redacts in fmt output.
	if _, err := json.Marshal(secret); err == nil {
		t.Fatal("secret marshaled to JSON")
	}
	if strings.Contains(secretString(secret), syntheticSession) {
		t.Fatal("secret leaked through formatting")
	}
	var restored Envelope
	if json.Unmarshal(data, &restored) != nil {
		t.Fatal("envelope did not restore")
	}
	opened, err := broker.ProjectTelegramSession(context.Background(), binding, restored)
	if err != nil || opened.Reveal() != syntheticSession {
		t.Fatalf("round trip: %v", err)
	}
	// Tampered ciphertext fails closed.
	tampered := restored
	tampered.ciphertext = append([]byte(nil), restored.ciphertext...)
	tampered.ciphertext[0] ^= 0xff
	if _, err := broker.ProjectTelegramSession(context.Background(), binding, tampered); err != ErrUnavailable {
		t.Fatalf("tampered envelope err = %v", err)
	}
	// Wrong binding and wrong scope fail closed.
	other := Binding{SessionScope, randomRef()}
	if _, err := broker.ProjectTelegramSession(context.Background(), other, restored); err == nil {
		t.Fatal("cross-binding projection accepted")
	}
	ownerScope := Binding{"synthetic-test", binding.SubjectID}
	if _, err := broker.ProtectTelegramSession(context.Background(), ownerScope, secret); err != ErrInvalid {
		t.Fatalf("owner scope accepted err = %v", err)
	}
}

func secretString(secret TelegramSessionSecret) string {
	return fmt.Sprintf("%v %s", secret, secret.LogValue().String())
}

func TestSessionSecretValidationAndForget(t *testing.T) {
	for _, bad := range []string{"", "has space", "line\nbreak", strings.Repeat("a", maxSessionStringBytes+1)} {
		if _, err := NewTelegramSessionSecret(bad); err != ErrInvalid {
			t.Fatalf("invalid session %q accepted (err=%v)", bad[:min(12, len(bad))], err)
		}
	}
	broker, _, binding := sessionFixture(t)
	secret, _ := NewTelegramSessionSecret(syntheticSession)
	envelope, err := broker.ProtectTelegramSession(context.Background(), binding, secret)
	if err != nil {
		t.Fatal(err)
	}
	if err := broker.Forget(context.Background(), binding); err != nil {
		t.Fatal(err)
	}
	if _, err := broker.ProjectTelegramSession(context.Background(), binding, envelope); err != ErrUnavailable {
		t.Fatalf("forgotten session err = %v", err)
	}
}

func TestSessionEnvelopeCannotProjectAsOwner(t *testing.T) {
	broker, _, binding := sessionFixture(t)
	secret, _ := NewTelegramSessionSecret(syntheticSession)
	envelope, err := broker.ProtectTelegramSession(context.Background(), binding, secret)
	if err != nil {
		t.Fatal(err)
	}
	// The sealed payload kind differs; owner projection must fail
	// closed (unavailable view, no identity fields) rather than
	// reinterpret a session as an identity.
	view, err := broker.ProjectOwner(context.Background(), binding, envelope, RevealApprovedPublic)
	if err != nil || view.State != "unavailable" || view.PeerID != nil {
		t.Fatalf("session envelope projected as owner: %v %+v", err, view)
	}
}

func TestTelegramSessionScopeIsolatedFromOwnerScope(t *testing.T) {
	broker, store, sessionBinding := sessionFixture(t)
	ownerBinding := Binding{"owner-identity", sessionBinding.SubjectID}
	if !store.provision(ownerBinding) {
		t.Fatal("owner provision failed")
	}
	ctx := context.Background()
	secret, _ := NewTelegramSessionSecret(syntheticSession)
	sessionEnvelope, err := broker.ProtectTelegramSession(ctx, sessionBinding, secret)
	if err != nil {
		t.Fatal(err)
	}
	name := "PRIVATE_SYNTHETIC_OWNER"
	identity, err := NewOwnerIdentity("user", "9007199254740993", &name)
	if err != nil {
		t.Fatal(err)
	}
	ownerEnvelope, err := broker.Protect(ctx, ownerBinding, identity)
	if err != nil {
		t.Fatal(err)
	}
	// Neither typed boundary accepts the other scope's binding.
	if _, err := broker.ProtectTelegramSession(ctx, ownerBinding, secret); err != ErrInvalid {
		t.Fatalf("session protected under owner scope: %v", err)
	}
	if _, err := broker.ProjectTelegramSession(ctx, ownerBinding, sessionEnvelope); err != ErrInvalid {
		t.Fatalf("session envelope projected under owner binding: %v", err)
	}
	if _, err := broker.ProjectTelegramSession(ctx, sessionBinding, ownerEnvelope); err != ErrInvalid {
		t.Fatalf("owner envelope projected as session: %v", err)
	}
	if _, err := broker.ProjectOwner(ctx, ownerBinding, sessionEnvelope, RevealApprovedPublic); err != ErrInvalid {
		t.Fatalf("session envelope projected as owner under owner binding: %v", err)
	}
	if _, err := broker.ProjectOwner(ctx, sessionBinding, ownerEnvelope, RevealApprovedPublic); err != ErrInvalid {
		t.Fatalf("owner envelope projected under session binding: %v", err)
	}
	// Re-scoping envelope metadata cannot move either payload across.
	flipped := sessionEnvelope
	flipped.binding.Scope = ownerBinding.Scope
	if _, err := broker.ProjectTelegramSession(ctx, sessionBinding, flipped); err != ErrInvalid {
		t.Fatalf("re-scoped session envelope projected as session: %v", err)
	}
	if view, err := broker.ProjectOwner(ctx, ownerBinding, flipped, RevealApprovedPublic); err != nil || view.State != "unavailable" {
		t.Fatalf("re-scoped session envelope projected as owner: %v %+v", err, view)
	}
	// Even sealed under the session binding, an owner payload cannot
	// be projected as a session secret (typed kind wall).
	crossEnvelope, err := broker.Protect(ctx, sessionBinding, identity)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := broker.ProjectTelegramSession(ctx, sessionBinding, crossEnvelope); err == nil {
		t.Fatal("owner payload projected as telegram session")
	}
	// The genuine session round trip is unaffected.
	opened, err := broker.ProjectTelegramSession(ctx, sessionBinding, sessionEnvelope)
	if err != nil || opened.Reveal() != syntheticSession {
		t.Fatalf("session round trip after isolation checks: %v", err)
	}
}
