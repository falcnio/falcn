package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/lochin-app/lochin/services/scheduler"
)

// DB flags without LOCHIN_DATABASE_URL fail loud at usage exit — DB mode
// is opt-in and never silently falls back to offline/fabricated state.
func TestDBFlagsRequireDSN(t *testing.T) {
	t.Setenv("LOCHIN_DATABASE_URL", "")
	for _, args := range [][]string{
		{"-db-sink", "-mode", "replay", "-fixture", "../../testdata/telegram-listings.json"},
		{"-db-snapshot", "-mode", "replay", "-fixture", "../../testdata/telegram-listings.json"},
	} {
		_, code, err := run(args)
		if code != exitUsage {
			t.Fatalf("args %v: code=%d, want usage %d (err=%v)", args, code, exitUsage, err)
		}
		if !errors.Is(err, scheduler.ErrDatabaseConfig) {
			t.Fatalf("args %v: err=%v, want ErrDatabaseConfig", args, err)
		}
	}
}

// -snapshot and -db-snapshot are mutually exclusive (checked before any
// database contact, so a bogus DSN still yields the usage conflict).
func TestDBSnapshotConflictsWithFileSnapshot(t *testing.T) {
	t.Setenv("LOCHIN_DATABASE_URL", "postgres://invalid:5432/db")
	snapshot := writeTemp(t, "snapshot.json", replaySnapshotJSON)
	_, code, _ := run([]string{
		"-db-snapshot", "-snapshot", snapshot,
		"-mode", "replay", "-fixture", "../../testdata/telegram-listings.json",
	})
	if code != exitUsage {
		t.Fatalf("code=%d, want usage", code)
	}
}

// telegram-live remains refused even when DB flags are present: mode
// validation precedes all DB wiring, so no database is contacted.
func TestTelegramLiveStillRefusedWithDBFlags(t *testing.T) {
	t.Setenv("LOCHIN_DATABASE_URL", "postgres://user:sekrit@invalid-host/db")
	_, code, err := run([]string{"-db-sink", "-db-snapshot", "-mode", "telegram-live"})
	if code != exitUsage {
		t.Fatalf("code=%d, want usage (err=%v)", code, err)
	}
	if errors.Is(err, scheduler.ErrDatabaseConfig) || errors.Is(err, scheduler.ErrDatabaseUnreachable) {
		t.Fatalf("telegram-live must be refused before DB wiring, got %v", err)
	}
}

// Out-of-range sink batch sizes are usage errors validated before any
// database contact.
func TestDBSinkBatchSizeValidated(t *testing.T) {
	t.Setenv("LOCHIN_DATABASE_URL", "postgres://user:sekrit@invalid-host/db")
	_, code, _ := run([]string{
		"-db-sink", "-db-batch-size", "99999",
		"-mode", "replay", "-fixture", "../../testdata/telegram-listings.json",
	})
	if code != exitUsage {
		t.Fatalf("code=%d, want usage", code)
	}
}

// An unreachable DSN in DB mode is a pass error with a DSN-free message.
func TestDBModeUnreachableFailsLoudWithoutDSN(t *testing.T) {
	// Malformed host bracket: ping fails at parse time, no network call.
	t.Setenv("LOCHIN_DATABASE_URL", "postgres://user:sekrit-password@[::1/db")
	_, code, err := run([]string{
		"-db-sink",
		"-mode", "replay", "-fixture", "../../testdata/telegram-listings.json",
	})
	if code != exitPassError {
		t.Fatalf("code=%d, want pass error %d (err=%v)", code, exitPassError, err)
	}
	if !errors.Is(err, scheduler.ErrDatabaseUnreachable) {
		t.Fatalf("err=%v, want ErrDatabaseUnreachable", err)
	}
	if err != nil && strings.Contains(err.Error(), "sekrit-password") {
		t.Fatalf("error leaked DSN: %v", err)
	}
}
