package projectorrunner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/events"
)

const syntheticGiftObservation = `{
  "schema_version": 1, "source": "telegram", "provider": "telegram",
  "observed_at": "2026-12-01T00:00:10Z",
  "gift_id": "5000000000000000001", "slug": "FixtureBloom-1", "num": 1,
  "nft_address": null,
  "attributes": {
    "model": {"name": "Alpha", "rarity": {"permille": 15}, "document_id": "6000000000000000001"},
    "pattern": {"name": "Orbit", "rarity": {"tier": "rare"}, "document_id": "6000000000000000002"},
    "backdrop": {"name": "Charcoal", "rarity": {"tier": "uncommon"}, "backdrop_id": 77,
      "colors": {"center": "#2c2c2c", "edge": "#0b0b0b", "pattern": "#4a4a4a", "text": "#ffffff"}}
  },
  "crafted": false, "burned": false
}`

func syntheticTelegramBundle() string {
	detail := strings.Replace(syntheticGiftObservation, "00:00:10Z", "00:00:11Z", 1)
	burned := strings.Replace(syntheticGiftObservation, "00:00:10Z", "00:00:12Z", 1)
	burned = strings.ReplaceAll(burned, "FixtureBloom-1", "FixtureBloom-2")
	burned = strings.Replace(burned, `"num": 1`, `"num": 2`, 1)
	burned = strings.Replace(burned, `"burned": false`, `"burned": true`, 1)
	return `{
  "schema_version": 1, "dataset": "recorded-sanitized-telegram-v1",
  "records": [
    {"method": "payments.getStarGifts", "observation": {
      "schema_version": 1, "source": "telegram", "provider": "telegram",
      "observed_at": "2026-12-01T00:00:10Z", "hash": "1", "not_modified": false,
      "collections": [
        {"gift_id": "5000000000000000001", "title": "Fixture Bloom", "issued": 10, "total": 100},
        {"gift_id": "5000000000000000002", "title": null, "issued": null, "total": null}
      ]}},
    {"method": "payments.getResaleStarGifts", "observation": ` + syntheticGiftObservation + `},
    {"method": "payments.getUniqueStarGift", "observation": ` + detail + `},
    {"method": "payments.getUniqueStarGift", "observation": ` + burned + `},
    {"method": "payments.getUniqueStarGiftValueInfo", "observation": {
      "schema_version": 1, "source": "telegram", "provider": "telegram",
      "observed_at": "2026-12-01T00:00:13Z", "gift_id": "5000000000000000001", "slug": "FixtureBloom-1"}}
  ]}`
}

func syntheticTonBundle(checked bool) string {
	emulated := "null"
	facts := `"msg_index": null, "finality": null, "observation_id": null, "reason": "execution_or_message_unavailable"`
	if checked {
		emulated = "false"
		facts = `"msg_index": 0, "finality": "final", "observation_id": "abc123", "reason": "provider_masterchain_inclusion"`
	}
	return `{
  "schema_version": 1, "dataset": "recorded-toncenter-v1", "privacy": "asset-facts-only-v1",
  "calls": [{"endpoint": "/api/v3/nft/transfers", "observed_at": "2026-12-01T00:01:00Z", "elapsed_ms": 1.5}],
  "snapshot": {
    "transfer": {"tx_hash": "` + strings.Repeat("a", 64) + `", "lt": "99",
      "nft_address": "0:` + strings.Repeat("1", 64) + `", "collection_address": "0:` + strings.Repeat("c", 64) + `",
      "event_time_unix": 1796000000, "aborted": false},
    "transaction": {"tx_hash": "` + strings.Repeat("a", 64) + `", "lt": "99",
      "nft_address": "0:` + strings.Repeat("1", 64) + `", "event_time_unix": 1796000000,
      "aborted": false, "emulated": ` + emulated + `, "mc_seqno": 5,
      "incoming": {"hash": "` + strings.Repeat("d", 64) + `", "destination_matches_account": true,
        "opcode": 1607220500, "bounced": false}},
    "head": {"workchain": -1, "seqno": 6, "root_hash": "` + strings.Repeat("e", 64) + `"}
  },
  "snapshot_sha256": "abc",
  "facts": {` + facts + `}
}`
}

func writeFixture(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadPlanSyntheticFixtures(t *testing.T) {
	dir := t.TempDir()
	telegram := writeFixture(t, dir, "a-telegram.json", syntheticTelegramBundle())
	checked := writeFixture(t, dir, "b-ton-checked.json", syntheticTonBundle(true))
	unchecked := writeFixture(t, dir, "c-ton-unchecked.json", syntheticTonBundle(false))

	plan, err := LoadPlan([]string{telegram, checked, unchecked}, ReplayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantNow := time.Date(2026, 12, 1, 0, 1, 0, 0, time.UTC)
	if !plan.Now.Equal(wantNow) {
		t.Fatalf("plan now=%v, want fixture clock %v", plan.Now, wantNow)
	}
	if plan.Files != 3 || plan.CatalogRecords != 1 || plan.CollectionObservations != 2 ||
		plan.GiftRecords != 3 || plan.BurnedGifts != 1 || plan.UnsupportedRecords != 1 ||
		plan.TonBundles != 2 || len(plan.TonSkips) != 2 || plan.DuplicateObservations != 1 ||
		plan.MintOriginAssumed != 3 {
		t.Fatalf("unexpected plan counts: %+v skips=%v", plan, plan.TonSkips)
	}
	if len(plan.Events) != 4 || plan.EventsByType["catalog.collection_added"] != 2 || plan.EventsByType["item.minted"] != 2 {
		t.Fatalf("events=%d byType=%v, want 2 collection_added + 2 minted (incl. burned)", len(plan.Events), plan.EventsByType)
	}
	for _, event := range plan.Events {
		if event.Seq != 0 {
			t.Fatalf("planned event must be pre-sequence, seq=%d", event.Seq)
		}
		if err := events.ValidatePayload(event.Payload); err != nil {
			t.Fatalf("planned %s payload invalid: %v", event.EventType, err)
		}
		if strings.Contains(string(event.Payload), "owner") && event.EventType == "item.minted" {
			t.Fatalf("owner facts leaked into minted payload: %s", event.Payload)
		}
	}
	if plan.TonSkips[0].File != "b-ton-checked.json" || len(plan.TonSkips[0].Reasons) != 1 || plan.TonSkips[0].Reasons[0] != SkipWalletsUnavailable {
		t.Fatalf("checked ton skip=%+v, want wallet-only reason", plan.TonSkips[0])
	}
	wantUnchecked := []string{SkipFactsUnavailable, SkipEmulationUnknown, SkipWalletsUnavailable}
	if strings.Join(plan.TonSkips[1].Reasons, ",") != strings.Join(wantUnchecked, ",") {
		t.Fatalf("unchecked ton skip reasons=%v, want %v", plan.TonSkips[1].Reasons, wantUnchecked)
	}
	summary := plan.Summary()
	if summary.PlannedEvents != 4 || summary.EventsAppended != 0 || summary.ProjectorApplied != 0 {
		t.Fatalf("dry-run summary must have zero execution counters: %+v", summary)
	}
}

func TestLoadPlanRealRecordedTelegram(t *testing.T) {
	plan, err := LoadPlan([]string{"../../tests/recorded/telegram"}, ReplayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	wantNow := time.Date(2026, 12, 3, 12, 27, 9, 0, time.UTC)
	checks := []struct {
		name string
		got  int
		want int
	}{
		{"files", plan.Files, 2},
		{"catalog records", plan.CatalogRecords, 2},
		{"collection observations", plan.CollectionObservations, 302},
		{"gift records", plan.GiftRecords, 4},
		{"unsupported records", plan.UnsupportedRecords, 1},
		{"burned gifts", plan.BurnedGifts, 0},
		{"unique events", len(plan.Events), 153},
		{"collection_added events", plan.EventsByType["catalog.collection_added"], 151},
		{"minted events", plan.EventsByType["item.minted"], 2},
		{"duplicate observations", plan.DuplicateObservations, 153},
		{"mint origin assumed", plan.MintOriginAssumed, 4},
	}
	for _, check := range checks {
		if check.got != check.want {
			t.Errorf("%s=%d, want %d", check.name, check.got, check.want)
		}
	}
	if !plan.Now.Equal(wantNow) {
		t.Fatalf("plan now=%v, want %v", plan.Now, wantNow)
	}
}

func TestLoadPlanRealRecordedToncenterSkipsHonestly(t *testing.T) {
	plan, err := LoadPlan([]string{"../../tests/recorded/toncenter"}, ReplayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Files != 3 || plan.TonBundles != 3 || len(plan.TonSkips) != 3 || len(plan.Events) != 0 {
		t.Fatalf("unexpected ton plan: files=%d bundles=%d skips=%v events=%d",
			plan.Files, plan.TonBundles, plan.TonSkips, len(plan.Events))
	}
	byFile := map[string][]string{}
	for _, skip := range plan.TonSkips {
		byFile[skip.File] = skip.Reasons
	}
	unchecked := byFile["2026-12-03-nft-transfer.json"]
	if len(unchecked) != 3 || unchecked[0] != SkipFactsUnavailable || unchecked[1] != SkipEmulationUnknown || unchecked[2] != SkipWalletsUnavailable {
		t.Fatalf("unchecked bundle reasons=%v", unchecked)
	}
	for _, name := range []string{"2026-12-03-nft-transfer-checked.json", "2026-12-03-ChillFlame-337-transfer.json"} {
		reasons := byFile[name]
		if len(reasons) != 1 || reasons[0] != SkipWalletsUnavailable {
			t.Fatalf("%s reasons=%v, want wallet-only", name, reasons)
		}
	}
}

func TestLoadPlanRealRecordedCombinedDirs(t *testing.T) {
	plan, err := LoadPlan([]string{"../../tests/recorded/telegram", "../../tests/recorded/toncenter"}, ReplayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Files != 5 || len(plan.Events) != 153 || plan.TonBundles != 3 {
		t.Fatalf("combined plan files=%d events=%d ton=%d, want 5/153/3", plan.Files, len(plan.Events), plan.TonBundles)
	}
}

func TestLoadPlanFailsClosed(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"unknown dataset.json": `{"dataset": "something-else-v9", "records": []}`,
		"unknown method.json": `{"dataset": "recorded-sanitized-telegram-v1", "records": [
			{"method": "payments.getSomethingNew", "observation": {}}]}`,
		"unknown gift field.json": `{"dataset": "recorded-sanitized-telegram-v1", "records": [
			{"method": "payments.getUniqueStarGift", "observation": ` +
			strings.Replace(syntheticGiftObservation, `"crafted": false`, `"crafted": false, "owner": "0:abc"`, 1) +
			`}]}`,
		"duplicate collection.json": `{"dataset": "recorded-sanitized-telegram-v1", "records": [
			{"method": "payments.getStarGifts", "observation": {
				"schema_version": 1, "source": "telegram", "provider": "telegram",
				"observed_at": "2026-12-01T00:00:10Z", "hash": "1", "not_modified": false,
				"collections": [
					{"gift_id": "5000000000000000001", "title": null, "issued": null, "total": null},
					{"gift_id": "5000000000000000001", "title": null, "issued": null, "total": null}
				]}}]}`,
		"not json.json": `{"dataset":`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeFixture(t, dir, name, content)
			if _, err := LoadPlan([]string{path}, ReplayOptions{}); err == nil {
				t.Fatalf("LoadPlan(%s) succeeded, want fail-closed error", name)
			}
		})
	}
	if _, err := LoadPlan(nil, ReplayOptions{}); err == nil {
		t.Fatal("empty paths succeeded, want error")
	}
	if _, err := LoadPlan([]string{filepath.Join(dir, "missing.json")}, ReplayOptions{}); err == nil {
		t.Fatal("missing path succeeded, want error")
	}
	empty := t.TempDir()
	if _, err := LoadPlan([]string{empty}, ReplayOptions{}); err == nil {
		t.Fatal("empty dir succeeded, want error")
	}
	if _, err := LoadPlan([]string{dir}, ReplayOptions{MintOrigin: "theft"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad mint origin err=%v, want ErrInvalid", err)
	}
}

type fakeAppender struct {
	eventIDs []string
	nows     []time.Time
	dedupeID string
	failID   string
	err      error
}

func (f *fakeAppender) Append(_ context.Context, event events.Event, now time.Time) (events.Event, bool, error) {
	f.eventIDs = append(f.eventIDs, event.EventID)
	f.nows = append(f.nows, now)
	if event.EventID == f.failID {
		return events.Event{}, false, f.err
	}
	return event, event.EventID == f.dedupeID, nil
}

func TestReplayAppendsInPlanOrderThenDrains(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir, "a-telegram.json", syntheticTelegramBundle())
	plan, err := LoadPlan([]string{path}, ReplayOptions{BatchSize: 3})
	if err != nil {
		t.Fatal(err)
	}
	appender := &fakeAppender{dedupeID: plan.Events[1].EventID}
	applier := &fakeApplier{results: []applyResult{{applied: 2}, {applied: 1}, {applied: 0}}}
	summary, err := Replay(context.Background(), plan, appender, applier)
	if err != nil {
		t.Fatal(err)
	}
	if summary.PlannedEvents != 4 || summary.EventsAppended != 3 || summary.EventsDeduped != 1 ||
		summary.ProjectorApplied != 3 || summary.ProjectorSkipped != 0 {
		t.Fatalf("summary=%+v", summary)
	}
	for i, event := range plan.Events {
		if appender.eventIDs[i] != event.EventID {
			t.Fatalf("append order[%d] mismatch", i)
		}
		if !appender.nows[i].Equal(plan.Now) {
			t.Fatalf("append now[%d]=%v, want fixture clock %v", i, appender.nows[i], plan.Now)
		}
	}
	for _, limit := range applier.limits {
		if limit != 3 {
			t.Fatalf("projector batch limit=%d, want plan batch 3", limit)
		}
	}
	// Payload sanity on the planned stream (no live DB involved).
	for _, event := range plan.Events {
		var payload map[string]any
		if err := json.Unmarshal(event.Payload, &payload); err != nil {
			t.Fatalf("event %s payload not an object: %v", event.EventType, err)
		}
	}
}

func TestReplayErrorsPropagateWithPartialSummary(t *testing.T) {
	dir := t.TempDir()
	path := writeFixture(t, dir, "a-telegram.json", syntheticTelegramBundle())
	plan, err := LoadPlan([]string{path}, ReplayOptions{})
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("store boom")
	appender := &fakeAppender{failID: plan.Events[2].EventID, err: boom}
	summary, err := Replay(context.Background(), plan, appender, &fakeApplier{})
	if !errors.Is(err, boom) {
		t.Fatalf("err=%v, want wrapped boom", err)
	}
	if summary.EventsAppended != 2 || summary.ProjectorApplied != 0 {
		t.Fatalf("partial summary=%+v, want 2 appended and no projection", summary)
	}
	if _, err := Replay(context.Background(), plan, nil, &fakeApplier{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil appender err=%v", err)
	}
	if _, err := Replay(context.Background(), plan, &fakeAppender{}, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil applier err=%v", err)
	}
}
