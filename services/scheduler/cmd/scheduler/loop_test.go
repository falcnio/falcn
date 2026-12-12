package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/completeness"
	"github.com/lochin-app/lochin/services/scheduler"
)

func sampleReport() scheduler.Report {
	return scheduler.Report{
		StartedAt:  time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC),
		FinishedAt: time.Date(2026, 12, 12, 1, 0, 1, 0, time.UTC),
		Gaps:       4,
		Deferred:   1,
		Work:       2,
		Skipped: []completeness.SkippedCollection{
			{GiftID: "5000000000000000009", Reason: "denominator_unavailable"},
		},
		Incidents: []completeness.Incident{{GiftID: "5000000000000000009", Num: 7, Reason: "COVERAGE_GAP"}},
		Tasks: []scheduler.TaskReport{
			{GiftID: "5000000000000000001", Kind: "telegram", Status: "ok", Events: 3},
			{GiftID: "5000000000000000002", Kind: "ton", Status: "failed", Error: "synthetic"},
			{GiftID: "5000000000000000007", Kind: "ton", Status: "skipped", Enumeration: true},
		},
		EventsEmitted:       3,
		SinkRejected:        1,
		EnumerationObserved: 12,
		EnumerationSkipped:  1,
	}
}

func TestPassSummaryCountsOnlyNoIdentifiersOrRawErrors(t *testing.T) {
	secretErr := errors.New("dial postgres://user:sekrit-password@db.internal failed")
	summary := passSummary(sampleReport(), secretErr, 2)
	if summary["pass"] != 2 || summary["gaps"] != uint64(4) || summary["tasks"] != 3 ||
		summary["tasks_ok"] != 1 || summary["tasks_failed"] != 1 || summary["tasks_skipped"] != 1 ||
		summary["events_emitted"] != 3 || summary["enumeration_observed"] != 12 ||
		summary["enumeration_skipped"] != 1 || summary["error_kind"] != "operation_failed" {
		t.Fatalf("summary counts wrong: %+v", summary)
	}
	data, _ := json.Marshal(summary)
	for _, leak := range []string{"5000000000000000001", "5000000000000000009", "sekrit-password", "COVERAGE_GAP"} {
		if strings.Contains(string(data), leak) {
			t.Fatalf("summary leaked %q: %s", leak, data)
		}
	}

	var buf bytes.Buffer
	writePassSummary(&buf, sampleReport(), nil, 3)
	line := buf.String()
	if strings.Count(line, "\n") != 1 || !strings.HasSuffix(line, "\n") {
		t.Fatalf("pass summary must be exactly one line, got %q", line)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &decoded); err != nil {
		t.Fatal("pass summary is not one JSON line:", err)
	}
	if decoded["error_kind"] != "" || decoded["pass"] != float64(3) {
		t.Fatalf("decoded summary wrong: %+v", decoded)
	}
}

func TestLoopFlagValidationRefusesBeforeLooping(t *testing.T) {
	t.Setenv("LOCHIN_TONAPI_CREDENTIALS_FILE", "")
	t.Setenv("LOCHIN_TON_COLLECTION_MAP_JSON", "")
	cases := map[string][]string{
		"telegram-live still refused in loop mode": {"-loop", "-mode", "telegram-live"},
		"negative interval":                        {"-loop", "-interval", "-1s", "-mode", "replay", "-fixture", "../../testdata/telegram-listings.json"},
		"backoff max below base":                   {"-loop", "-loop-backoff-base", "2s", "-loop-backoff-max", "1s", "-mode", "replay", "-fixture", "../../testdata/telegram-listings.json"},
		"prices-required outside live-ton":         {"-ton-prices-required", "-mode", "replay", "-fixture", "../../testdata/telegram-listings.json"},
	}
	for name, args := range cases {
		_, code, _ := runWithWriter(args, &bytes.Buffer{})
		if code != exitUsage {
			t.Fatalf("%s: code=%d, want usage %d (must refuse before looping)", name, code, exitUsage)
		}
	}
}

const testCollectionAddress = "0:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func writeLiveTONConfig(t *testing.T, mappingJSON string) (credsPath, mapPath string) {
	t.Helper()
	dir := t.TempDir()
	credsPath = filepath.Join(dir, "tonapi-credentials.json")
	creds := `{"schema_version":1,"chain":{"provider":"tonapi","api_key":"synthetic_key_for_tests_only"}}`
	if err := os.WriteFile(credsPath, []byte(creds), 0o600); err != nil {
		t.Fatal(err)
	}
	mapPath = filepath.Join(dir, "ton-mapping.json")
	if err := os.WriteFile(mapPath, []byte(mappingJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	return credsPath, mapPath
}

// Prices-required live-ton without credentials fails closed with
// the missing-endpoint exit (the sale client is not configured),
// before any fetch, so this test makes no network call. The
// configured path (enriched enumeration) is covered at library
// level in services/scheduler ton_sale tests; cmd cannot exercise
// it offline because run() builds the production tonapi client.
func TestLiveTONPricesRequiredWithoutCredentialsExit3NoEvents(t *testing.T) {
	t.Setenv("LOCHIN_TONAPI_CREDENTIALS_FILE", "")
	t.Setenv("LOCHIN_TON_COLLECTION_MAP_JSON", "")
	mapping := `[{"gift_id":"5000000000000000001","collection_address":"` + testCollectionAddress + `"}]`
	_, mapPath := writeLiveTONConfig(t, mapping)
	snapshot := writeTemp(t, "snapshot.json", replaySnapshotJSON)
	out, code, err := runWithWriter([]string{
		"-mode", "live-ton",
		"-ton-prices-required",
		"-ton-collection-map", mapPath,
		"-snapshot", snapshot,
		"-max-rps", "1000",
	}, &bytes.Buffer{})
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
		t.Fatalf("price-required live-ton fabricated events: %+v", out["event_types"])
	}
	tonLive, ok := out["ton_live"].(map[string]any)
	if !ok || tonLive["prices_available"] != false || tonLive["prices_required"] != true || tonLive["mappings_loaded"] != 1 ||
		tonLive["enumeration_configured"] != false || tonLive["credentials_configured"] != false {
		t.Fatalf("ton_live summary wrong: %+v", out["ton_live"])
	}
}

func TestLiveTONMappingWithoutCredentialsStaysLegacyExit3(t *testing.T) {
	t.Setenv("LOCHIN_TONAPI_CREDENTIALS_FILE", "")
	t.Setenv("LOCHIN_TON_COLLECTION_MAP_JSON", "")
	mapping := `[{"gift_id":"5000000000000000001","collection_address":"` + testCollectionAddress + `"}]`
	_, mapPath := writeLiveTONConfig(t, mapping)
	snapshot := writeTemp(t, "snapshot.json", replaySnapshotJSON)
	out, code, err := runWithWriter([]string{
		"-mode", "live-ton",
		"-ton-collection-map", mapPath,
		"-snapshot", snapshot,
		"-max-rps", "1000",
	}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if code != exitLiveMissing {
		t.Fatalf("code = %d, want %d; out=%+v", code, exitLiveMissing, out)
	}
	tonLive, ok := out["ton_live"].(map[string]any)
	if !ok || tonLive["mappings_loaded"] != 1 || tonLive["enumeration_configured"] != false ||
		tonLive["credentials_configured"] != false || tonLive["prices_available"] != false {
		t.Fatalf("ton_live summary wrong: %+v", out["ton_live"])
	}
	if out["events_emitted"] != 0 {
		t.Fatalf("unconfigured live-ton fabricated events: %+v", out["event_types"])
	}
}

func TestLiveTONInvalidMappingIsUsageError(t *testing.T) {
	t.Setenv("LOCHIN_TONAPI_CREDENTIALS_FILE", "")
	t.Setenv("LOCHIN_TON_COLLECTION_MAP_JSON", "")
	bad := `[{"gift_id":"5000000000000000001","collection_address":"` + testCollectionAddress + `","guessed_slug":"Nope"}]`
	_, mapPath := writeLiveTONConfig(t, bad)
	_, code, _ := runWithWriter([]string{
		"-mode", "live-ton",
		"-ton-collection-map", mapPath,
	}, &bytes.Buffer{})
	if code != exitUsage {
		t.Fatalf("code = %d, want usage %d for invalid mapping", code, exitUsage)
	}
}
