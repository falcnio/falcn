package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"time"
)

// APIKey is a user's key as it may be shown: never the secret or its hash.
type APIKey struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Prefix    string    `json:"prefix"`
	CreatedAt time.Time `json:"created_at"`
	Owner     string    `json:"-"`
}

const (
	// keysPerOwner bounds active keys for one account.
	keysPerOwner  = 3
	userKeyPrefix = "falcn_"
)

var errKeyLimit = errors.New("active key limit reached")

// KeyStore keeps users' API keys and their daily request counts.
type KeyStore interface {
	Create(ctx context.Context, owner, name, prefix string, digest [32]byte) (APIKey, error)
	List(ctx context.Context, owner string) ([]APIKey, error)
	Revoke(ctx context.Context, owner, id string) error
	Lookup(ctx context.Context, digest [32]byte) (APIKey, error)
	Usage(ctx context.Context, owner string, day time.Time) (int64, error)
	AddUsage(ctx context.Context, owner string, day time.Time, requests int64) error
}

// newSecret returns a key, the part of it that may be shown later, and the
// digest that is stored.
func newSecret() (secret, prefix string, digest [32]byte, err error) {
	raw := make([]byte, 32)
	if _, err = rand.Read(raw); err != nil {
		return
	}
	secret = userKeyPrefix + base64.RawURLEncoding.EncodeToString(raw)
	return secret, secret[:len(userKeyPrefix)+4], sha256.Sum256([]byte(secret)), nil
}

type DBKeyStore struct{ db *sql.DB }

func NewDBKeyStore(db *sql.DB) (*DBKeyStore, error) {
	if db == nil {
		return nil, errors.New("key store requires a database")
	}
	return &DBKeyStore{db: db}, nil
}

// Create counts and inserts in one serialised step per owner, so parallel
// requests cannot pass the limit together.
func (s *DBKeyStore) Create(ctx context.Context, owner, name, prefix string, digest [32]byte) (APIKey, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return APIKey{}, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, owner); err != nil {
		return APIKey{}, err
	}
	var active int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE owner=$1 AND revoked_at IS NULL`, owner).Scan(&active); err != nil {
		return APIKey{}, err
	}
	if active >= keysPerOwner {
		return APIKey{}, errKeyLimit
	}
	key := APIKey{Owner: owner, Name: name, Prefix: prefix}
	if err := tx.QueryRowContext(ctx, `INSERT INTO api_keys (owner,name,prefix,key_hash) VALUES ($1,$2,$3,$4) RETURNING key_id::text, created_at`,
		owner, name, prefix, digest[:]).Scan(&key.ID, &key.CreatedAt); err != nil {
		return APIKey{}, err
	}
	return key, tx.Commit()
}

func (s *DBKeyStore) List(ctx context.Context, owner string) ([]APIKey, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `SELECT key_id::text,name,prefix,created_at FROM api_keys WHERE owner=$1 AND revoked_at IS NULL ORDER BY created_at, key_id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []APIKey{}
	for rows.Next() {
		key := APIKey{Owner: owner}
		if err := rows.Scan(&key.ID, &key.Name, &key.Prefix, &key.CreatedAt); err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, rows.Err()
}

// Revoke reports ErrNotFound for a key that is not the owner's.
func (s *DBKeyStore) Revoke(ctx context.Context, owner, id string) error {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	result, err := s.db.ExecContext(ctx, `UPDATE api_keys SET revoked_at=now() WHERE key_id::text=$2 AND owner=$1 AND revoked_at IS NULL`, owner, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *DBKeyStore) Lookup(ctx context.Context, digest [32]byte) (APIKey, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	var key APIKey
	err := s.db.QueryRowContext(ctx, `SELECT key_id::text,owner,name,prefix,created_at FROM api_keys WHERE key_hash=$1 AND revoked_at IS NULL`, digest[:]).
		Scan(&key.ID, &key.Owner, &key.Name, &key.Prefix, &key.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return APIKey{}, ErrNotFound
	}
	return key, err
}

func (s *DBKeyStore) Usage(ctx context.Context, owner string, day time.Time) (int64, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	var requests int64
	err := s.db.QueryRowContext(ctx, `SELECT requests FROM api_usage WHERE owner=$1 AND day=$2`, owner, day.UTC().Format("2006-01-02")).Scan(&requests)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return requests, err
}

func (s *DBKeyStore) AddUsage(ctx context.Context, owner string, day time.Time, requests int64) error {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	_, err := s.db.ExecContext(ctx, `INSERT INTO api_usage (owner,day,requests) VALUES ($1,$2,$3)
		ON CONFLICT (owner,day) DO UPDATE SET requests=api_usage.requests+EXCLUDED.requests`, owner, day.UTC().Format("2006-01-02"), requests)
	return err
}
