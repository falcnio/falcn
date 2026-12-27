package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/lochin-app/lochin/services/scheduler"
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

func TestBundleModePass(t *testing.T) {
	observed := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	attrs := `"model":{"name":"Alpha","rarity":{"permille":15},"document_id":"6000000000000000001"},` +
		`"pattern":{"name":"Orbit","rarity":{"tier":"rare"},"document_id":"6000000000000000002"},` +
		`"backdrop":{"name":"Charcoal","rarity":{"tier":"uncommon"},"backdrop_id":77,"colors":{"center":"#2c2c2c","edge":"#0b0b0b","pattern":"#4a4a4a","text":"#ffffff"}}`
	gift := func(num int, custody, nft string) string {
		return fmt.Sprintf(`{"schema_version":1,"source":"telegram","provider":"telegram","observed_at":%q,`+
			`"gift_id":"5000000000000000001","slug":"FixtureBloom-%d","num":%d,"nft_address":%s,`+
			`"attributes":{%s},"crafted":false,"burned":false,"custody":%q,"issued":2,"total":10}`,
			observed, num, num, nft, attrs, custody)
	}
	nft := `"0:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"`
	bundle := fmt.Sprintf(`{"schema_version":1,"observed_at":%q,"complete":true,`+
		`"collections":[{"gift_id":"5000000000000000001","title":"Fixture Bloom","issued":2,"total":10,"slug_prefix":"FixtureBloom"}],`+
		`"gifts":[%s,%s],`+
		`"listings":[{"schema_version":1,"source":"telegram","provider":"telegram","observed_at":%q,"gift_id":"5000000000000000001","slug":"FixtureBloom-1","num":1,"market":"telegram","currency":"STARS","price_native":"100","listed_at":%q,"price_changed_at":%q}],`+
		`"invalid_nums":[]}`,
		observed, gift(1, "in_telegram", "null"), gift(2, "on_chain", nft), observed, observed, observed)
	path := writeTemp(t, "bundle.json", bundle)
	out, code, err := run([]string{"-mode", "bundle", "-bundle", path})
	if err != nil || code != 0 {
		t.Fatalf("code=%d err=%v out=%+v", code, err, out)
	}
	// collection_added + supply_changed + minted x2 + listing.created = 5.
	if out["events_emitted"] != 5 {
		t.Fatalf("events_emitted=%v, want 5; out=%+v", out["events_emitted"], out)
	}
	if _, refusal, _ := run([]string{"-mode", "bundle", "-bundle", path, "-loop"}); refusal != exitUsage {
		t.Fatalf("bundle+loop code=%d, want usage", refusal)
	}
	if _, refusal, _ := run([]string{"-mode", "bundle"}); refusal != exitUsage {
		t.Fatalf("bundle without path code=%d, want usage", refusal)
	}
}

func TestBundleBenignConflicts(t *testing.T) {
	conflictMinted := scheduler.SinkBatchResult{Emitted: 100, Rejected: 5, Errors: []scheduler.SinkErrorCount{
		{EventType: "item.minted", Kind: "conflict", Count: 5},
	}}
	if !bundleBenignConflicts(conflictMinted) {
		t.Fatal("minted conflicts with emitted listings must be benign")
	}
	listingConflict := scheduler.SinkBatchResult{Emitted: 100, Rejected: 1, Errors: []scheduler.SinkErrorCount{
		{EventType: "listing.created", Kind: "conflict", Count: 1},
	}}
	if !bundleBenignConflicts(listingConflict) {
		t.Fatal("re-applied listing.created conflict with emitted events must be benign")
	}
	badKind := scheduler.SinkBatchResult{Emitted: 100, Rejected: 1, Errors: []scheduler.SinkErrorCount{
		{EventType: "listing.removed", Kind: "conflict", Count: 1},
	}}
	if bundleBenignConflicts(badKind) {
		t.Fatal("listing.removed conflict must not be benign")
	}
	otherKind := scheduler.SinkBatchResult{Emitted: 100, Rejected: 1, Errors: []scheduler.SinkErrorCount{
		{EventType: "item.minted", Kind: "invalid", Count: 1},
	}}
	if bundleBenignConflicts(otherKind) {
		t.Fatal("non-conflict rejection must not be benign")
	}
	if bundleBenignConflicts(scheduler.SinkBatchResult{}) {
		t.Fatal("empty outcome must not be benign")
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
