package scheduler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "github.com/lib/pq" // PostgreSQL driver for eventstore and snapshot reads.
)

// EnvDatabaseURL is the only DSN source for DB mode. DB-mode constructors
// fail loud when it is unset instead of fabricating a connected state.
const EnvDatabaseURL = "LOCHIN_DATABASE_URL"

var (
	// ErrDatabaseConfig marks missing/invalid DB-mode configuration. Its
	// messages name the variable, never its value.
	ErrDatabaseConfig = errors.New("database configuration required")
	// ErrDatabaseUnreachable marks a DSN that cannot be pinged. The
	// returned error intentionally does not wrap the driver error: driver
	// text may embed host/user details derived from the DSN.
	ErrDatabaseUnreachable = errors.New("database unreachable")
)

// DSNFromEnv reads LOCHIN_DATABASE_URL through getenv (injectable for tests)
// and fails loud in DB mode when it is unset or blank.
func DSNFromEnv(getenv func(string) string) (string, error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	dsn := strings.TrimSpace(getenv(EnvDatabaseURL))
	if dsn == "" {
		return "", fmt.Errorf("%w: %s is unset", ErrDatabaseConfig, EnvDatabaseURL)
	}
	return dsn, nil
}

// OpenDB opens a bounded PostgreSQL pool for dsn and pings it with a short
// timeout. A blank DSN is ErrDatabaseConfig; any ping failure is
// ErrDatabaseUnreachable with a DSN-free message. The caller owns Close.
func OpenDB(ctx context.Context, dsn string) (*sql.DB, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("%w: %s is unset", ErrDatabaseConfig, EnvDatabaseURL)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("%w: database unreachable", ErrDatabaseUnreachable)
	}
	configureDBPool(db)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, fmt.Errorf("%w: database unreachable", ErrDatabaseUnreachable)
	}
	return db, nil
}

func configureDBPool(db *sql.DB) {
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)
}
