package privacy

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// memoryStore exists ONLY in tests. It cannot be selected by an executable or
// mistaken for durable KMS custody. Every key is random, synthetic and ephemeral.
type memoryStore struct {
	mu          sync.Mutex
	active      map[Binding]string
	keys        map[Binding]map[string]KeyMaterial
	uses        map[string]uint64
	tombstones  map[Binding]bool
	quota       uint64
	sealCalls   atomic.Int64
	openCalls   atomic.Int64
	destroying  chan struct{}
	after       func()
	failAfter   bool
	failDestroy bool
}

func newMemoryStore() *memoryStore {
	return &memoryStore{active: map[Binding]string{}, keys: map[Binding]map[string]KeyMaterial{}, uses: map[string]uint64{}, tombstones: map[Binding]bool{}, quota: MaxSealsPerKey}
}

func randomRef() string {
	var id [16]byte
	_, _ = rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}

func (s *memoryStore) provision(binding Binding) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tombstones[binding] {
		return false
	}
	var key [32]byte
	_, _ = rand.Read(key[:])
	material, _ := NewKeyMaterial(randomRef(), key)
	if s.keys[binding] == nil {
		s.keys[binding] = map[string]KeyMaterial{}
	}
	s.keys[binding][material.ref] = material
	s.active[binding] = material.ref
	return true
}

func (s *memoryStore) WithSealKey(ctx context.Context, binding Binding, use func(KeyMaterial) error) error {
	s.sealCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	ref := s.active[binding]
	if ctx.Err() != nil || s.tombstones[binding] || ref == "" || s.uses[ref] >= s.quota || s.uses[ref] >= MaxSealsPerKey {
		return errors.New("PRIVATE_SYNTHETIC_PROVIDER_ERROR")
	}
	s.uses[ref]++ // A failed attempt consumes a nonce-usage permit too.
	err := use(s.keys[binding][ref])
	if s.after != nil {
		s.after()
	}
	if s.failAfter {
		return errors.New("PRIVATE_SYNTHETIC_PROVIDER_ERROR")
	}
	return err
}

func (s *memoryStore) WithOpenKey(ctx context.Context, binding Binding, ref string, use func(KeyMaterial) error) error {
	s.openCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	material, ok := s.keys[binding][ref]
	if ctx.Err() != nil || s.tombstones[binding] || !ok {
		return errors.New("PRIVATE_SYNTHETIC_PROVIDER_ERROR")
	}
	err := use(material)
	if s.after != nil {
		s.after()
	}
	if s.failAfter {
		return errors.New("PRIVATE_SYNTHETIC_PROVIDER_ERROR")
	}
	return err
}

func (s *memoryStore) DestroySubject(ctx context.Context, binding Binding) error {
	if s.destroying != nil {
		close(s.destroying)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || s.failDestroy {
		return errors.New("PRIVATE_SYNTHETIC_PROVIDER_ERROR")
	}
	s.tombstones[binding] = true
	for ref, material := range s.keys[binding] {
		clear(material.key[:])
		delete(s.keys[binding], ref)
	}
	delete(s.active, binding)
	return nil
}

func fixture(t testing.TB) (*Broker, *memoryStore, Binding, OwnerIdentity) {
	t.Helper()
	store := newMemoryStore()
	binding := Binding{"synthetic-test", randomRef()}
	store.provision(binding)
	broker, err := NewBroker(store)
	name := "PRIVATE_SYNTHETIC_OWNER"
	identity, identityErr := NewOwnerIdentity("user", "9007199254740993", &name)
	if err != nil || identityErr != nil {
		t.Fatal("invalid synthetic fixture")
	}
	return broker, store, binding, identity
}

func protect(t testing.TB, broker *Broker, binding Binding, identity OwnerIdentity) Envelope {
	t.Helper()
	envelope, err := broker.Protect(context.Background(), binding, identity)
	if err != nil {
		t.Fatal(err)
	}
	return envelope
}

func TestProtectAndExplicitProjectionPreserveTypedIdentity(t *testing.T) {
	broker, _, binding, identity := fixture(t)
	envelope := protect(t, broker, binding, identity)
	data, err := json.Marshal(envelope)
	if err != nil || bytes.Contains(data, []byte("PRIVATE_SYNTHETIC_OWNER")) || bytes.Contains(data, []byte("9007199254740993")) {
		t.Fatal("plaintext entered storage envelope")
	}
	var restored Envelope
	if json.Unmarshal(data, &restored) != nil {
		t.Fatal("encrypted envelope cannot replay")
	}
	view, err := broker.ProjectOwner(context.Background(), binding, restored, RevealApprovedPublic)
	if err != nil || view.State != "available" || view.PeerID == nil || *view.PeerID != "9007199254740993" || view.DisplayName == nil || *view.DisplayName != "PRIVATE_SYNTHETIC_OWNER" {
		t.Fatal("explicit approved view lost exact identity")
	}
	encoded, err := json.Marshal(view)
	var parsed OwnerView
	if err != nil || json.Unmarshal(encoded, &parsed) != nil {
		t.Fatal("approved view cannot round trip")
	}
	for i := 0; i < 100; i++ {
		other := protect(t, broker, binding, identity)
		if bytes.Equal(other.ciphertext, envelope.ciphertext) {
			t.Fatal("repeated encryption reused ciphertext/nonce")
		}
	}
}

func TestPrivateObjectsRefuseJSONAndRedactAllLogFormats(t *testing.T) {
	broker, store, binding, identity := fixture(t)
	envelope := protect(t, broker, binding, identity)
	material := store.keys[binding][store.active[binding]]
	for _, value := range []any{identity, &identity, material, &material} {
		if _, err := json.Marshal(value); !errors.Is(err, ErrPlaintext) {
			t.Fatal("private plaintext/key object allowed JSON serialization")
		}
	}
	for _, value := range []any{identity, &identity, material, &material, envelope, &envelope} {
		for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x"} {
			text := fmt.Sprintf(format, value)
			if strings.Contains(text, "PRIVATE_SYNTHETIC_OWNER") || strings.Contains(text, "9007199254740993") || strings.Contains(text, material.ref) {
				t.Fatal("private object escaped formatting guard")
			}
		}
		var log bytes.Buffer
		slog.New(slog.NewJSONHandler(&log, nil)).Info("synthetic", "value", value)
		if strings.Contains(log.String(), "PRIVATE_SYNTHETIC_OWNER") || strings.Contains(log.String(), material.ref) {
			t.Fatal("private object escaped structured log guard")
		}
	}
}

func TestDefaultHistoryAndExportProjectionNeverReadsKeys(t *testing.T) {
	broker, store, binding, identity := fixture(t)
	envelope := protect(t, broker, binding, identity)
	for _, value := range []Envelope{envelope, {}} {
		view, err := broker.ProjectOwner(nil, binding, value, RedactPersonal)
		if err != nil || view.State != "redacted" || view.PeerID != nil || view.DisplayName != nil || store.openCalls.Load() != 0 {
			t.Fatal("default projection must redact without resolving identity")
		}
	}
	if _, err := broker.ProjectOwner(context.Background(), binding, envelope, Disclosure(99)); err != ErrInvalid || store.openCalls.Load() != 0 {
		t.Fatal("unknown disclosure policy touched keys")
	}
}

func TestRotationDeletionAndSubjectIsolation(t *testing.T) {
	broker, store, binding, identity := fixture(t)
	old := protect(t, broker, binding, identity)
	store.provision(binding) // Explicit synthetic rotation, never automatic.
	current := protect(t, broker, binding, identity)
	otherSubject := Binding{binding.Scope, randomRef()}
	store.provision(otherSubject)
	other := protect(t, broker, otherSubject, identity)
	for _, value := range []Envelope{old, current} {
		if view, err := broker.ProjectOwner(context.Background(), binding, value, RevealApprovedPublic); err != nil || view.State != "available" {
			t.Fatal("rotation lost retained read generation")
		}
	}
	if broker.Forget(context.Background(), binding) != nil || broker.Forget(context.Background(), binding) != nil || len(store.keys[binding]) != 0 || !store.tombstones[binding] {
		t.Fatal("synthetic destruction did not erase all generations idempotently")
	}
	for _, value := range []Envelope{old, current} {
		view, err := broker.ProjectOwner(context.Background(), binding, value, RevealApprovedPublic)
		if err != nil || view.State != "unavailable" || view.PeerID != nil || view.DisplayName != nil {
			t.Fatal("history/export revealed a deleted generation")
		}
	}
	if _, err := broker.Protect(context.Background(), binding, identity); err != ErrUnavailable || store.provision(binding) {
		t.Fatal("deleted subject was silently recreated")
	}
	if view, err := broker.ProjectOwner(context.Background(), otherSubject, other, RevealApprovedPublic); err != nil || view.State != "available" {
		t.Fatal("deletion affected an unrelated subject")
	}
}

// remappingStore simulates a routing mistake by returning the original key for
// altered metadata. AEAD must still reject the forged authenticated context.
type remappingStore struct {
	KeyStore
	original Binding
	ref      string
}

func (s remappingStore) WithOpenKey(ctx context.Context, _ Binding, requested string, use func(KeyMaterial) error) error {
	return s.KeyStore.WithOpenKey(ctx, s.original, s.ref, func(material KeyMaterial) error {
		material.ref = requested
		return use(material)
	})
}

func TestCiphertextAndMetadataTamperingNeverRevealsPlaintext(t *testing.T) {
	broker, store, binding, identity := fixture(t)
	envelope := protect(t, broker, binding, identity)
	if _, err := broker.ProjectOwner(context.Background(), Binding{binding.Scope, randomRef()}, envelope, RevealApprovedPublic); err != ErrInvalid || store.openCalls.Load() != 0 {
		t.Fatal("wrong trusted context was accepted")
	}
	for _, index := range []int{0, 12, len(envelope.ciphertext) - 1} {
		changed := envelope
		changed.ciphertext = append([]byte(nil), envelope.ciphertext...)
		changed.ciphertext[index] ^= 1
		if view, err := broker.ProjectOwner(context.Background(), binding, changed, RevealApprovedPublic); err != nil || view.State != "unavailable" || view.PeerID != nil {
			t.Fatal("tampered nonce/body/tag exposed identity")
		}
	}
	remapped, _ := NewBroker(remappingStore{store, binding, envelope.keyRef})
	for _, field := range []string{"scope", "subject", "key_ref"} {
		changed := envelope
		switch field {
		case "scope":
			changed.binding.Scope = "other-synthetic-environment"
		case "subject":
			changed.binding.SubjectID = randomRef()
		case "key_ref":
			changed.keyRef = randomRef()
		}
		if view, err := remapped.ProjectOwner(context.Background(), changed.binding, changed, RevealApprovedPublic); err != nil || view.State != "unavailable" {
			t.Fatalf("changed %s escaped AAD binding", field)
		}
	}
}

func TestBackendFailuresCancellationAndQuotaAreFailClosed(t *testing.T) {
	broker, store, binding, identity := fixture(t)
	envelope := protect(t, broker, binding, identity)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	before := store.sealCalls.Load()
	if _, err := broker.Protect(ctx, binding, identity); err != ErrUnavailable || store.sealCalls.Load() != before {
		t.Fatal("cancelled operation reached key custody")
	}
	store.failAfter = true
	if _, err := broker.Protect(context.Background(), binding, identity); err != ErrUnavailable {
		t.Fatal("backend failure after callback published ciphertext")
	}
	if view, err := broker.ProjectOwner(context.Background(), binding, envelope, RevealApprovedPublic); err != nil || view.State != "unavailable" {
		t.Fatal("backend failure after callback revealed identity")
	}
	store.failAfter = false
	ctx, cancel = context.WithCancel(context.Background())
	store.after = cancel
	if _, err := broker.Protect(ctx, binding, identity); err != ErrUnavailable {
		t.Fatal("post-callback cancellation published ciphertext")
	}
	ctx, cancel = context.WithCancel(context.Background())
	store.after = cancel
	if view, err := broker.ProjectOwner(ctx, binding, envelope, RevealApprovedPublic); err != nil || view.State != "unavailable" {
		t.Fatal("post-callback cancellation revealed identity")
	}
	store.after = nil
	store.failDestroy = true
	if broker.Forget(context.Background(), binding) != ErrUnavailable || store.tombstones[binding] {
		t.Fatal("failed custody deletion was reported as successful")
	}
	store.failDestroy = false
	store.uses[store.active[binding]] = MaxSealsPerKey
	if _, err := broker.Protect(context.Background(), binding, identity); err != ErrUnavailable {
		t.Fatal("random nonce key usage limit was exceeded")
	}
	if view, err := broker.ProjectOwner(context.Background(), binding, envelope, RevealApprovedPublic); err != nil || view.State != "available" {
		t.Fatal("seal quota incorrectly prevented retained reads")
	}
}

func TestSyntheticDeletionWaitsForKeyLeaseAndRejectsConcurrentLaterReads(t *testing.T) {
	broker, store, binding, identity := fixture(t)
	envelope := protect(t, broker, binding, identity)
	acquired, release, leased := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		_ = store.WithOpenKey(context.Background(), binding, envelope.keyRef, func(KeyMaterial) error {
			close(acquired)
			<-release
			return nil
		})
		close(leased)
	}()
	<-acquired
	store.destroying = make(chan struct{})
	destroyed := make(chan error, 1)
	go func() { destroyed <- broker.Forget(context.Background(), binding) }()
	<-store.destroying
	select {
	case <-destroyed:
		t.Fatal("deletion returned while a key lease was active")
	default:
	}
	close(release)
	<-leased
	if err := <-destroyed; err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	for i := 0; i < 30; i++ {
		workers.Go(func() {
			view, err := broker.ProjectOwner(context.Background(), binding, envelope, RevealApprovedPublic)
			if err != nil || view.State != "unavailable" {
				t.Error("post-destruction concurrent read exposed identity")
			}
		})
	}
	workers.Wait()
}

func TestIdentityContractsRejectUnexpectedPrivateFieldsAndInvalidValues(t *testing.T) {
	for _, input := range []struct{ kind, id string }{{"bidder", "1"}, {"user", "0"}, {"user", "01"}, {"user", "9223372036854775808"}, {"user", "-1"}} {
		if _, err := NewOwnerIdentity(input.kind, input.id, nil); err != ErrInvalid {
			t.Fatal("invalid identity accepted")
		}
	}
	for _, name := range []string{"", "bad\nname", strings.Repeat("x", 257), string([]byte{0xff})} {
		if _, err := NewOwnerIdentity("user", "1", &name); err != ErrInvalid {
			t.Fatal("invalid display name accepted")
		}
	}
	for _, extra := range []string{"original_sender", "recipient", "message", "bidder_id", "owner_wallet", "phone"} {
		data := []byte(`{"schema_version":1,"kind":"telegram_public_owner","peer_kind":"user","peer_id":"1","display_name":null,"` + extra + `":"PRIVATE_SYNTHETIC"}`)
		if _, err := decodeIdentity(data); err != ErrInvalid {
			t.Fatal("forbidden personal field entered typed payload")
		}
	}
	if _, err := NewBroker(nil); err != ErrInvalid {
		t.Fatal("missing custody backend accepted")
	}
	if _, err := NewKeyMaterial(randomRef(), [32]byte{}); err != ErrInvalid {
		t.Fatal("uninitialized key material accepted")
	}
}

func TestConcurrentSealBudgetIsAtomicAndDoesNotProvisionMissingSubjects(t *testing.T) {
	broker, store, binding, identity := fixture(t)
	store.quota = 4
	var accepted atomic.Int64
	var workers sync.WaitGroup
	for i := 0; i < 40; i++ {
		workers.Go(func() {
			if _, err := broker.Protect(context.Background(), binding, identity); err == nil {
				accepted.Add(1)
			} else if err != ErrUnavailable {
				t.Error("quota error escaped safe boundary")
			}
		})
	}
	workers.Wait()
	if accepted.Load() != 4 || store.uses[store.active[binding]] != 4 {
		t.Fatal("concurrent writes exceeded reserved seal permits")
	}
	if _, err := broker.Protect(context.Background(), Binding{binding.Scope, randomRef()}, identity); err != ErrUnavailable {
		t.Fatal("missing subject was implicitly provisioned")
	}
	for _, invalid := range []Binding{{"Bad Scope", binding.SubjectID}, {binding.Scope, "1"}} {
		if _, err := broker.Protect(context.Background(), invalid, identity); err != ErrInvalid {
			t.Fatal("invalid trusted binding accepted")
		}
	}
}

func TestIdentityInputsAreCopiedAndStorageReferencesAreOpaque(t *testing.T) {
	broker, _, binding, _ := fixture(t)
	name := "SYNTHETIC_FIRST"
	identity, _ := NewOwnerIdentity("user", "1", &name)
	name = "SYNTHETIC_REPLACEMENT"
	envelope := protect(t, broker, binding, identity)
	view, err := broker.ProjectOwner(context.Background(), binding, envelope, RevealApprovedPublic)
	if err != nil || view.DisplayName == nil || *view.DisplayName != "SYNTHETIC_FIRST" {
		t.Fatal("mutable caller input changed the protected identity")
	}
	gotBinding, gotRef, err := envelope.StorageReferences()
	if err != nil || gotBinding != binding || !idPattern.MatchString(gotRef) {
		t.Fatal("invalid opaque storage references")
	}
	if _, _, err := (Envelope{}).StorageReferences(); err != ErrInvalid {
		t.Fatal("invalid envelope exposed storage routing metadata")
	}
}

func BenchmarkProtectAndApprovedProjection(b *testing.B) {
	broker, _, binding, identity := fixture(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		envelope, err := broker.Protect(context.Background(), binding, identity)
		if err != nil {
			b.Fatal(err)
		}
		if view, err := broker.ProjectOwner(context.Background(), binding, envelope, RevealApprovedPublic); err != nil || view.State != "available" {
			b.Fatal("synthetic projection failed")
		}
	}
}
