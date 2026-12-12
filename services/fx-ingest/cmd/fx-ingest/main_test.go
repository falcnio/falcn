package main

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lochin-app/lochin/services/fx-ingest"
)

func testLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(buf, nil))
}

func envFrom(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func writeTicksFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ticks.jsonl")
	content := strings.Join([]string{
		`{"currency":"GRAM","usd_micro_per_major_unit":"1950000","observed_at":"2026-12-12T12:00:00Z","source":"feed-a"}`,
		`{"currency":"GRAM","usd_micro_per_major_unit":"1960000","observed_at":"2026-12-12T12:00:00Z","source":"feed-b"}`,
	}, "\n") + "\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunDryRunFilePrintsMedianWithoutDSN(t *testing.T) {
	path := writeTicksFile(t)
	var logs, out bytes.Buffer
	code := run(testLogger(&logs), &out, envFrom(nil), []string{
		"-source=file", "-file", path, "-once", "-dry-run",
	})
	if code != exitOK {
		t.Fatalf("code=%d logs=%s", code, logs.String())
	}
	want := `{"currency":"GRAM","usd_micro_per_major_unit":"1950000","observed_at":"2026-12-12T12:00:00Z","source":"median:feed-a+feed-b"}` + "\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q", out.String(), want)
	}
}

func TestRunDryRunFileFromEnvAndSingleSource(t *testing.T) {
	path := writeTicksFile(t)
	var logs, out bytes.Buffer
	// Source resolved from FX_FEED_FILE env; pairs disagree by 0.5% so
	// median mode works, but single-source mode must warn loudly and
	// still only write (dry-run) the lower median of... the two feeds
	// are both in the file, so the bucket still holds both sources.
	code := run(testLogger(&logs), &out, envFrom(map[string]string{
		fxingest.EnvFeedFile: path,
	}), []string{"-dry-run", "-allow-single-source"})
	if code != exitOK {
		t.Fatalf("code=%d logs=%s", code, logs.String())
	}
	if !strings.Contains(logs.String(), "single-source mode") {
		t.Fatalf("missing single-source warning: %s", logs.String())
	}
	if out.Len() == 0 {
		t.Fatal("dry-run printed nothing")
	}
}

func TestRunUsageAndConfigErrors(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		args []string
		want int
	}{
		{"once and loop conflict", nil, []string{"-once", "-loop"}, exitUsage},
		{"unknown flag", nil, []string{"-nope"}, exitUsage},
		{"positional arg", nil, []string{"extra"}, exitUsage},
		{"no source configured", nil, []string{"-once", "-dry-run"}, exitUsage},
		{"file source without path", nil, []string{"-source=file", "-once", "-dry-run"}, exitUsage},
		{"unknown source", nil, []string{"-source=smoke-signal", "-once", "-dry-run"}, exitUsage},
		{"http median mode needs URLs", nil, []string{"-source=http", "-once", "-dry-run"}, exitUsage},
		{"http one URL median mode", map[string]string{
			fxingest.EnvFeedURLs: "http://127.0.0.1:1/fx",
		}, []string{"-source=http", "-once", "-dry-run"}, exitUsage},
		{"allow-single conflicts with explicit min-sources", nil,
			[]string{"-dry-run", "-allow-single-source", "-min-sources=3"}, exitUsage},
		{"bad disagreement bps", nil, []string{"-dry-run", "-disagreement-bps=-1"}, exitUsage},
		{"missing DSN outside dry-run fails loud", map[string]string{
			fxingest.EnvFeedFile: writeTicksFile(t),
		}, []string{"-once"}, exitUsage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs, out bytes.Buffer
			code := run(testLogger(&logs), &out, envFrom(tc.env), tc.args)
			if code != tc.want {
				t.Fatalf("code=%d, want %d (logs=%s out=%q)", code, tc.want, logs.String(), out.String())
			}
			if strings.Contains(logs.String(), "sekrit-password") ||
				strings.Contains(out.String(), "sekrit-password") {
				t.Fatalf("DSN leaked into output: logs=%s out=%q", logs.String(), out.String())
			}
		})
	}
}

func TestRunUnreachableDatabaseFailsOperationalNoLeak(t *testing.T) {
	// Malformed DSN (bracketed host) fails OpenDB without any network.
	var logs, out bytes.Buffer
	env := envFrom(map[string]string{
		fxingest.EnvFeedFile:    writeTicksFile(t),
		fxingest.EnvDatabaseURL: "postgres://user:sekrit-password@[::1/db",
	})
	code := run(testLogger(&logs), &out, env, []string{"-once"})
	if code != exitFail {
		t.Fatalf("code=%d, want %d (logs=%s)", code, exitFail, logs.String())
	}
	if strings.Contains(logs.String(), "sekrit") || strings.Contains(logs.String(), "::1") {
		t.Fatalf("DSN leaked: %s", logs.String())
	}
}

func TestRunMissingFileIsOperationalFailure(t *testing.T) {
	var logs, out bytes.Buffer
	code := run(testLogger(&logs), &out, envFrom(nil), []string{
		"-source=file", "-file", filepath.Join(t.TempDir(), "absent.jsonl"),
		"-once", "-dry-run",
	})
	if code != exitFail {
		t.Fatalf("code=%d, want %d (logs=%s)", code, exitFail, logs.String())
	}
	if !strings.Contains(logs.String(), `"error_kind":"feed_fetch"`) {
		t.Fatalf("logs=%s, want feed_fetch kind token", logs.String())
	}
}
