package main

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/lochin-app/lochin/services/typesense-indexer"
)

func envOf(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestTypesenseConfigFromEnv(t *testing.T) {
	readKey := func(content string) func(string) ([]byte, error) {
		return func(string) ([]byte, error) { return []byte(content), nil }
	}
	cases := []struct {
		name    string
		env     map[string]string
		read    func(string) ([]byte, error)
		wantErr string
		check   func(t *testing.T, cfg typesenseindexer.ClientConfig)
	}{
		{
			name: "defaults: collection items, key trimmed",
			env: map[string]string{
				"LOCHIN_TYPESENSE_URL":          "http://127.0.0.1:18108",
				"LOCHIN_TYPESENSE_API_KEY_FILE": "/run/secrets/ts-key",
			},
			read: readKey("  secret-key\n"),
			check: func(t *testing.T, cfg typesenseindexer.ClientConfig) {
				if cfg.BaseURL != "http://127.0.0.1:18108" || cfg.APIKey != "secret-key" || cfg.Collection != "items" {
					t.Fatalf("cfg = %+v", cfg)
				}
				if cfg.Timeout != 120*time.Second {
					t.Fatalf("timeout = %v, want 120s default from flag", cfg.Timeout)
				}
			},
		},
		{
			name: "explicit collection",
			env: map[string]string{
				"LOCHIN_TYPESENSE_URL":          "http://h",
				"LOCHIN_TYPESENSE_API_KEY_FILE": "/k",
				"LOCHIN_TYPESENSE_COLLECTION":   "items_v2",
			},
			read: readKey("k"),
			check: func(t *testing.T, cfg typesenseindexer.ClientConfig) {
				if cfg.Collection != "items_v2" {
					t.Fatalf("collection = %q", cfg.Collection)
				}
			},
		},
		{
			name:    "missing url",
			env:     map[string]string{"LOCHIN_TYPESENSE_API_KEY_FILE": "/k"},
			read:    readKey("k"),
			wantErr: "LOCHIN_TYPESENSE_URL",
		},
		{
			name:    "missing key file env",
			env:     map[string]string{"LOCHIN_TYPESENSE_URL": "http://h"},
			read:    readKey("k"),
			wantErr: "LOCHIN_TYPESENSE_API_KEY_FILE is required",
		},
		{
			name: "unreadable key file",
			env: map[string]string{
				"LOCHIN_TYPESENSE_URL":          "http://h",
				"LOCHIN_TYPESENSE_API_KEY_FILE": "/missing",
			},
			read:    func(string) ([]byte, error) { return nil, errors.New("no such file") },
			wantErr: "LOCHIN_TYPESENSE_API_KEY_FILE",
		},
		{
			name: "empty key file",
			env: map[string]string{
				"LOCHIN_TYPESENSE_URL":          "http://h",
				"LOCHIN_TYPESENSE_API_KEY_FILE": "/k",
			},
			read:    readKey("  \n"),
			wantErr: "empty API key",
		},
		{
			name: "invalid collection",
			env: map[string]string{
				"LOCHIN_TYPESENSE_URL":          "http://h",
				"LOCHIN_TYPESENSE_API_KEY_FILE": "/k",
				"LOCHIN_TYPESENSE_COLLECTION":   "bad name",
			},
			read:    readKey("k"),
			wantErr: "LOCHIN_TYPESENSE_COLLECTION",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := typesenseConfigFromEnv(envOf(tc.env), tc.read, 120*time.Second)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tc.check != nil {
				tc.check(t, cfg)
			}
		})
	}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
}

func TestRunDryRunSchemaOnlyWithoutDatabaseOrTypesense(t *testing.T) {
	var out bytes.Buffer
	code := run(discardLogger(), &out, envOf(nil), func(string) ([]byte, error) {
		return nil, errors.New("must not be read in dry-run")
	}, []string{"-dry-run"})
	if code != 0 {
		t.Fatalf("exit = %d, want 0", code)
	}
	if !strings.Contains(out.String(), `"name": "items"`) || !strings.Contains(out.String(), `"price_usd_micro"`) {
		t.Fatalf("dry-run output missing schema:\n%s", out.String())
	}
}

func TestRunUsageErrors(t *testing.T) {
	cases := [][]string{
		{"-batch", "0"},
		{"-limit", "-1"},
		{"-create", "-dry-run"},
		{"-unknown-flag"},
		{"positional"},
	}
	for _, args := range cases {
		var out bytes.Buffer
		code := run(discardLogger(), &out, envOf(nil), nil, args)
		if code != 2 {
			t.Fatalf("args %v exit = %d, want usage 2", args, code)
		}
	}
	// Non-dry-run without LOCHIN_DATABASE_URL is a usage error.
	var out bytes.Buffer
	if code := run(discardLogger(), &out, envOf(nil), nil, nil); code != 2 {
		t.Fatalf("no env exit = %d, want usage 2", code)
	}
}
