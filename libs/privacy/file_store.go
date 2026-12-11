package privacy

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// FileKeyStore is the durable single-process KeyStore backend (ADR 0038):
// one JSON file per subject under dir (mode 0600), each DEK wrapped by the
// caller-supplied master key (AES-256-GCM, AAD subject:key-ref). Seal
// permits are durably reserved before callbacks. The store mutex serializes
// leases within this process; multi-process deployments need external
// locking and are out of scope for this backend.
type FileKeyStore struct {
	dir    string
	master [32]byte
	mu     sync.Mutex
}

type fileGeneration struct {
	Ref        string `json:"ref"`
	WrappedDEK string `json:"wrapped_dek_b64"`
	SealsUsed  uint64 `json:"seals_used"`
	Retired    bool   `json:"retired"`
}

type fileSubject struct {
	Version     int              `json:"version"`
	Scope       string           `json:"scope"`
	SubjectID   string           `json:"subject_id"`
	Tombstone   bool             `json:"tombstone"`
	Generations []fileGeneration `json:"generations"`
}

func NewFileKeyStore(dir string, master [32]byte) (*FileKeyStore, error) {
	if dir == "" || master == [32]byte{} {
		return nil, ErrInvalid
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, ErrUnavailable
	}
	return &FileKeyStore{dir: dir, master: master}, nil
}

// RotateForTesting is not part of the production contract; rotation happens
// automatically when a generation exhausts its seal permits.

func (s *FileKeyStore) subjectPath(subjectID string) string {
	return filepath.Join(s.dir, subjectID+".json")
}

func (s *FileKeyStore) load(subjectID string) (*fileSubject, bool, error) {
	data, err := os.ReadFile(s.subjectPath(subjectID))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, ErrUnavailable
	}
	var subject fileSubject
	if err := json.Unmarshal(data, &subject); err != nil || subject.Version != 1 || subject.SubjectID != subjectID {
		return nil, false, ErrUnavailable
	}
	return &subject, true, nil
}

func (s *FileKeyStore) save(subject *fileSubject) error {
	data, err := json.Marshal(subject)
	if err != nil {
		return ErrUnavailable
	}
	tmp, err := os.CreateTemp(s.dir, ".tmp-*")
	if err != nil {
		return ErrUnavailable
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after successful rename
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return ErrUnavailable
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return ErrUnavailable
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return ErrUnavailable
	}
	if err := tmp.Close(); err != nil {
		return ErrUnavailable
	}
	if err := os.Rename(tmpName, s.subjectPath(subject.SubjectID)); err != nil {
		return ErrUnavailable
	}
	return nil
}

func randomUUIDv4() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", ErrUnavailable
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]), hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]), hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16])), nil
}

func (s *FileKeyStore) wrap(subjectID, ref string, dek []byte) (string, error) {
	block, err := aes.NewCipher(s.master[:])
	if err != nil {
		return "", ErrUnavailable
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", ErrUnavailable
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", ErrUnavailable
	}
	aad := []byte("lochin-custody-v1:" + subjectID + ":" + ref)
	sealed := gcm.Seal(nil, nonce, dek, aad)
	return base64.StdEncoding.EncodeToString(append(nonce, sealed...)), nil
}

func (s *FileKeyStore) unwrap(subjectID, ref, wrapped string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(wrapped)
	if err != nil {
		return nil, ErrUnavailable
	}
	block, err := aes.NewCipher(s.master[:])
	if err != nil {
		return nil, ErrUnavailable
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrUnavailable
	}
	if len(raw) < gcm.NonceSize() {
		return nil, ErrUnavailable
	}
	aad := []byte("lochin-custody-v1:" + subjectID + ":" + ref)
	dek, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], aad)
	if err != nil || len(dek) != 32 {
		return nil, ErrUnavailable
	}
	return dek, nil
}

func (s *FileKeyStore) newGeneration(subject *fileSubject) (*fileGeneration, []byte, error) {
	ref, err := randomUUIDv4()
	if err != nil {
		return nil, nil, err
	}
	dek := make([]byte, 32)
	if _, err := rand.Read(dek); err != nil {
		return nil, nil, ErrUnavailable
	}
	wrapped, err := s.wrap(subject.SubjectID, ref, dek)
	if err != nil {
		return nil, nil, err
	}
	subject.Generations = append(subject.Generations, fileGeneration{Ref: ref, WrappedDEK: wrapped})
	return &subject.Generations[len(subject.Generations)-1], dek, nil
}

func (s *FileKeyStore) WithSealKey(_ context.Context, binding Binding, fn func(KeyMaterial) error) error {
	if binding.Validate() != nil || fn == nil {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	subject, exists, err := s.load(binding.SubjectID)
	if err != nil {
		return err
	}
	if !exists {
		subject = &fileSubject{Version: 1, Scope: binding.Scope, SubjectID: binding.SubjectID}
	}
	if subject.Tombstone || subject.Scope != binding.Scope {
		return ErrUnavailable
	}
	var generation *fileGeneration
	for i := range subject.Generations {
		if !subject.Generations[i].Retired {
			generation = &subject.Generations[i]
		}
	}
	var dek []byte
	if generation == nil || generation.SealsUsed >= MaxSealsPerKey {
		if generation != nil {
			generation.Retired = true
		}
		generation, dek, err = s.newGeneration(subject)
		if err != nil {
			return err
		}
	}
	// Durably reserve the permit before exposing key material.
	generation.SealsUsed++
	if err := s.save(subject); err != nil {
		return err
	}
	if dek == nil {
		dek, err = s.unwrap(subject.SubjectID, generation.Ref, generation.WrappedDEK)
		if err != nil {
			return err
		}
	}
	defer clear(dek)
	material, err := NewKeyMaterial(generation.Ref, *(*[32]byte)(dek))
	if err != nil {
		return ErrUnavailable
	}
	return fn(material)
}

func (s *FileKeyStore) WithOpenKey(_ context.Context, binding Binding, keyRef string, fn func(KeyMaterial) error) error {
	if binding.Validate() != nil || fn == nil || !idPattern.MatchString(keyRef) {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	subject, exists, err := s.load(binding.SubjectID)
	if err != nil {
		return err
	}
	if !exists || subject.Tombstone || subject.Scope != binding.Scope {
		return ErrUnavailable
	}
	for _, generation := range subject.Generations {
		if generation.Ref != keyRef {
			continue
		}
		dek, err := s.unwrap(subject.SubjectID, generation.Ref, generation.WrappedDEK)
		if err != nil {
			return err
		}
		defer clear(dek)
		material, err := NewKeyMaterial(generation.Ref, *(*[32]byte)(dek))
		if err != nil {
			return ErrUnavailable
		}
		return fn(material)
	}
	return ErrUnavailable
}

func (s *FileKeyStore) DestroySubject(_ context.Context, binding Binding) error {
	if binding.Validate() != nil {
		return ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	subject, exists, err := s.load(binding.SubjectID)
	if err != nil {
		return err
	}
	if !exists {
		subject = &fileSubject{Version: 1, Scope: binding.Scope, SubjectID: binding.SubjectID}
	}
	if subject.Scope != binding.Scope {
		return ErrUnavailable
	}
	subject.Tombstone = true
	for i := range subject.Generations {
		subject.Generations[i].WrappedDEK = ""
		subject.Generations[i].Retired = true
	}
	return s.save(subject)
}
