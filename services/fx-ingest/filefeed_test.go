package fxingest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/money"
)

const tickLineA = `{"currency":"GRAM","usd_micro_per_major_unit":"1950000","observed_at":"2026-12-12T12:00:00Z","source":"feed-a"}`

func TestParseJSONLinesPerLineFailClosed(t *testing.T) {
	input := strings.Join([]string{
		tickLineA,
		``, // blank
		`{"currency":"GRAM","usd_micro_per_major_unit":1950000,"observed_at":"2026-12-12T12:00:00Z","source":"feed-a"}`, // number, not string
		`not json`,
		`{"currency":"USD","usd_micro_per_major_unit":"1000000","observed_at":"2026-12-12T12:00:00Z","source":"feed-a"}`,            // USD rejected
		`{"currency":"GRAM","usd_micro_per_major_unit":"01950000","observed_at":"2026-12-12T12:00:00Z","source":"feed-a"}`,          // padded rate
		`{"currency":"GRAM","usd_micro_per_major_unit":"1950000","observed_at":"2026-12-12T12:00:00","source":"feed-a"}`,            // no timezone
		`{"currency":"GRAM","usd_micro_per_major_unit":"1950000","observed_at":"2026-12-12T12:00:00Z","source":"feed a"}`,           // bad slug
		`{"currency":"GRAM","usd_micro_per_major_unit":"1950000","observed_at":"2026-12-12T12:00:00Z","source":"feed-a","extra":1}`, // unknown field
		`{"currency":"TON","usd_micro_per_major_unit":"1960000","observed_at":"2026-12-12T14:00:00+02:00","source":"feed-b"}`,       // alias + tz -> same instant as line 1
	}, "\n") + "\n"

	ticks, stats, err := ParseJSONLines(strings.NewReader(input), DefaultMaxLineBytes)
	if err != nil {
		t.Fatalf("ParseJSONLines: %v", err)
	}
	want := LineStats{TotalLines: 10, BlankLines: 1, Accepted: 2, Rejected: 7}
	if stats != want {
		t.Fatalf("stats = %+v, want %+v", stats, want)
	}
	if len(ticks) != 2 {
		t.Fatalf("ticks = %+v, want 2", ticks)
	}
	// TON canonicalizes to GRAM and +02:00 normalizes to the same UTC
	// instant, so the two accepted ticks bucket together downstream.
	if ticks[1].Currency != money.Gram || !ticks[1].ObservedAt.Equal(ticks[0].ObservedAt) {
		t.Fatalf("second tick = %+v, want GRAM at %v", ticks[1], ticks[0].ObservedAt)
	}
	res, err := Aggregate(ticks, DefaultAggregateConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Ticks) != 1 || res.Ticks[0].UsdMicroPerMajorUnit != "1950000" {
		t.Fatalf("aggregate = %+v, want one tick at lower median 1950000", res.Ticks)
	}
}

func TestParseJSONLinesOversizedAndFinalLine(t *testing.T) {
	long := `{"currency":"GRAM","usd_micro_per_major_unit":"` + strings.Repeat("9", 5000) + `","observed_at":"2026-12-12T12:00:00Z","source":"feed-a"}`
	// Oversized line (limit 512) rejected, following valid line (no
	// trailing newline) still accepted.
	input := long + "\n" + tickLineA
	ticks, stats, err := ParseJSONLines(strings.NewReader(input), 512)
	if err != nil {
		t.Fatal(err)
	}
	want := LineStats{TotalLines: 2, Accepted: 1, Rejected: 1}
	if stats != want {
		t.Fatalf("stats = %+v, want %+v (ticks %d)", stats, want, len(ticks))
	}
}

func TestParseJSONLinesEmptyAndBadLimit(t *testing.T) {
	ticks, stats, err := ParseJSONLines(strings.NewReader(""), DefaultMaxLineBytes)
	if err != nil || len(ticks) != 0 || stats != (LineStats{}) {
		t.Fatalf("empty: ticks=%v stats=%+v err=%v", ticks, stats, err)
	}
	if _, _, err := ParseJSONLines(strings.NewReader(""), 0); err == nil {
		t.Fatal("zero max line bytes accepted, want error")
	}
	// CRLF line endings are accepted.
	crlf := tickLineA + "\r\n" + tickLineA + "\r\n"
	ticks, stats, err = ParseJSONLines(strings.NewReader(crlf), DefaultMaxLineBytes)
	if err != nil || stats.Accepted != 2 || len(ticks) != 2 {
		t.Fatalf("crlf: ticks=%d stats=%+v err=%v", len(ticks), stats, err)
	}
}

func TestFileFeedSourceFetchAndStats(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ticks.jsonl")
	content := tickLineA + "\ngarbage\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	feed, err := NewFileFeedSource(path)
	if err != nil {
		t.Fatal(err)
	}
	ticks, err := feed.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ticks) != 1 || ticks[0].ObservedAt.Location() != time.UTC {
		t.Fatalf("ticks = %+v", ticks)
	}
	if stats := feed.LastStats(); stats.Accepted != 1 || stats.Rejected != 1 {
		t.Fatalf("last stats = %+v, want 1 accepted / 1 rejected", stats)
	}
	// Missing file is a fetch error, never an empty success.
	missing, err := NewFileFeedSource(filepath.Join(dir, "nope.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := missing.Fetch(context.Background()); err == nil {
		t.Fatal("missing file fetched successfully, want error")
	}
	if _, err := NewFileFeedSource("  "); err == nil {
		t.Fatal("blank path accepted, want error")
	}
	// Cancelled context fails before touching the file.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := feed.Fetch(ctx); err == nil {
		t.Fatal("cancelled fetch succeeded, want error")
	}
}
