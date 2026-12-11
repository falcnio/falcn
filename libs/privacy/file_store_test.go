package privacy

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func testMaster() [32]byte {
	var master [32]byte
	for i := range master {
		master[i] = byte(i + 1)
	}
	return master
}

func TestFileKeyStoreRoundTripPersistenceAndTombstone(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	binding := Binding{Scope: "test-scope", SubjectID: "123e4567-e89b-42d3-a456-426614174000"}
	identity, err := NewOwnerIdentity("user", "8800001", nil)
	if err != nil {
		t.Fatal(err)
	}
	store, err := NewFileKeyStore(dir, testMaster())
	if err != nil {
		t.Fatal(err)
	}
	broker, err := NewBroker(store)
	if err != nil {
		t.Fatal(err)
	}
	envelope, err := broker.Protect(ctx, binding, identity)
	if err != nil {
		t.Fatal(err)
	}
	view, err := broker.ProjectOwner(ctx, binding, envelope, RevealApprovedPublic)
	if err != nil || view.PeerID == nil || *view.PeerID != "8800001" {
		t.Fatalf("view=%+v err=%v", view, err)
	}
	// Persisted permit was reserved and no plaintext identity is on disk.
	data, err := os.ReadFile(filepath.Join(dir, binding.SubjectID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if dataContains(data, "8800001") != nil {
		t.Fatal("plaintext peer id persisted")
	}
	var subject fileSubject
	if err := json.Unmarshal(data, &subject); err != nil || len(subject.Generations) != 1 || subject.Generations[0].SealsUsed != 1 {
		t.Fatalf("subject file=%+v err=%v", subject, err)
	}
	// Reopen: same master opens, wrong master does not.
	reopened, err := NewFileKeyStore(dir, testMaster())
	if err != nil {
		t.Fatal(err)
	}
	broker2, _ := NewBroker(reopened)
	if _, err := broker2.ProjectOwner(ctx, binding, envelope, RevealApprovedPublic); err != nil {
		t.Fatalf("reopen reveal: %v", err)
	}
	var wrong [32]byte
	wrong[0] = 99
	brokerBad, _ := NewBroker(mustStore(t, dir, wrong))
	view, err = brokerBad.ProjectOwner(ctx, binding, envelope, RevealApprovedPublic)
	if err != nil || view.State != "unavailable" {
		t.Fatalf("wrong master view=%+v err=%v", view, err)
	}
	// Scope mismatch is unavailable, never a fallback key.
	wrongScope := Binding{Scope: "other-scope", SubjectID: binding.SubjectID}
	if _, err := broker.Protect(ctx, wrongScope, identity); err == nil {
		t.Fatal("scope mismatch sealed")
	}
	// Tombstone: reads and new seals become unavailable forever.
	if err := broker.Forget(ctx, binding); err != nil {
		t.Fatal(err)
	}
	view, err = broker.ProjectOwner(ctx, binding, envelope, RevealApprovedPublic)
	if err != nil || view.State != "unavailable" {
		t.Fatalf("post-forget view=%+v err=%v", view, err)
	}
	if _, err := broker.Protect(ctx, binding, identity); err == nil {
		t.Fatal("seal after tombstone accepted")
	}
}

func dataContains(data []byte, needle string) []byte {
	for i := 0; i+len(needle) <= len(data); i++ {
		if string(data[i:i+len(needle)]) == needle {
			return data[i : i+len(needle)]
		}
	}
	return nil
}

func mustStore(t *testing.T, dir string, master [32]byte) KeyStore {
	t.Helper()
	store, err := NewFileKeyStore(dir, master)
	if err != nil {
		t.Fatal(err)
	}
	return store
}
