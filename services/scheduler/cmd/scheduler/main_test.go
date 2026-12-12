package main

import (
	"os"
	"path/filepath"
	"testing"
)

const replaySnapshotJSON = `{
  "collections": [
    {"gift_id": "5000000000000000001", "slug_prefix": "FixtureBloom", "issued": 4, "previous_issued": 3, "known_nums": [1, 2, 3]}
  ],
  "attempts": [],
  "previous_telegram": {
    "5000000000000000001": [
      {"schema_version": 1, "source": "telegram", "provider": "telegram", "observed_at": "2026-12-12T00:00:00Z", "gift_id": "5000000000000000001", "slug": "FixtureBloom-1", "num": 1, "market": "telegram", "currency": "STARS", "price_native": "100", "listed_at": "2026-12-01T00:00:00Z", "price_changed_at": "2026-12-01T00:00:00Z"},
      {"schema_version": 1, "source": "telegram", "provider": "telegram", "observed_at": "2026-12-12T00:00:00Z", "gift_id": "5000000000000000001", "slug": "FixtureBloom-2", "num": 2, "market": "telegram", "currency": "STARS", "price_native": "200", "listed_at": "2026-12-01T00:00:00Z", "price_changed_at": "2026-12-01T00:00:00Z"},
      {"schema_version": 1, "source": "telegram", "provider": "telegram", "observed_at": "2026-12-12T00:00:00Z", "gift_id": "5000000000000000001", "slug": "FixtureBloom-3", "num": 3, "market": "telegram", "currency": "STARS", "price_native": "300", "listed_at": "2026-12-01T00:00:00Z", "price_changed_at": "2026-12-01T00:00:00Z"}
    ]
  },
  "previous_ton": {}
}`

func writeTemp(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReplayModePass(t *testing.T) {
	snapshot := writeTemp(t, "snapshot.json", replaySnapshotJSON)
	out, code, err := run([]string{
		"-mode", "replay",
		"-fixture", "../../testdata/telegram-listings.json",
		"-snapshot", snapshot,
		"-max-rps", "1000",
		"-page-size", "2",
	})
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v out=%+v", code, err, out)
	}
	if out["events_emitted"] != 3 {
		t.Fatalf("events = %v, want 3 (created/changed/removed for FixtureBloom)", out["event_types"])
	}
}

func TestLiveTelegramModeRefused(t *testing.T) {
	_, code, _ := run([]string{"-mode", "telegram-live"})
	if code != exitUsage {
		t.Fatalf("live telegram mode must be refused with usage exit, got %d", code)
	}
}

func TestLiveTONModeFailsClosedExit3(t *testing.T) {
	snapshot := writeTemp(t, "snapshot.json", replaySnapshotJSON)
	out, code, err := run([]string{
		"-mode", "live-ton",
		"-snapshot", snapshot,
		"-max-rps", "1000",
	})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if code != exitLiveMissing {
		t.Fatalf("code = %d, want %d (missing endpoint); out=%+v", code, exitLiveMissing, out)
	}
	if _, ok := out["live_endpoint_missing"]; !ok {
		t.Fatalf("missing-endpoint detail absent: %+v", out)
	}
	if out["events_emitted"] != 0 {
		t.Fatalf("live-ton fabricated events: %+v", out["event_types"])
	}
}
