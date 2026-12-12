package main

import (
	"errors"
	"strings"
	"testing"
)

func envFunc(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestSearchBackendFromEnv(t *testing.T) {
	cases := []struct {
		name    string
		value   string
		set     bool
		want    string
		wantErr bool
	}{
		{"unset defaults to postgres", "", false, "postgres", false},
		{"empty defaults to postgres", "", true, "postgres", false},
		{"postgres explicit", "postgres", true, "postgres", false},
		{"typesense", "typesense", true, "typesense", false},
		{"case and space tolerant", " TYPESENSE ", true, "typesense", false},
		{"unknown rejected", "clickhouse", true, "", true},
	}
	for _, tc := range cases {
		values := map[string]string{}
		if tc.set {
			values["LOCHIN_SEARCH_BACKEND"] = tc.value
		}
		got, err := searchBackendFromEnv(envFunc(values))
		if tc.wantErr && err == nil {
			t.Fatalf("%s: expected error, got %q", tc.name, got)
		}
		if !tc.wantErr && (err != nil || got != tc.want) {
			t.Fatalf("%s: got %q err=%v, want %q", tc.name, got, err, tc.want)
		}
	}
}

func TestTypesenseConfigFromEnv(t *testing.T) {
	okRead := func(string) ([]byte, error) { return []byte("s3cr3t-key\n"), nil }

	t.Run("success trims key and defaults collection", func(t *testing.T) {
		cfg, err := typesenseConfigFromEnv(envFunc(map[string]string{
			"LOCHIN_TYPESENSE_URL":          "http://127.0.0.1:8108",
			"LOCHIN_TYPESENSE_API_KEY_FILE": "/run/secrets/typesense.key",
		}), okRead)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.APIKey != "s3cr3t-key" {
			t.Fatalf("APIKey = %q, want trimmed file contents", cfg.APIKey)
		}
		if cfg.Collection != "items" {
			t.Fatalf("Collection = %q, want items", cfg.Collection)
		}
	})

	t.Run("explicit collection respected", func(t *testing.T) {
		cfg, err := typesenseConfigFromEnv(envFunc(map[string]string{
			"LOCHIN_TYPESENSE_URL":          "http://127.0.0.1:8108",
			"LOCHIN_TYPESENSE_API_KEY_FILE": "/run/secrets/typesense.key",
			"LOCHIN_TYPESENSE_COLLECTION":   "gift_items",
		}), okRead)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Collection != "gift_items" {
			t.Fatalf("Collection = %q", cfg.Collection)
		}
	})

	failCases := []struct {
		name    string
		env     map[string]string
		read    func(string) ([]byte, error)
		wantSub string
	}{
		{
			name:    "missing URL",
			env:     map[string]string{"LOCHIN_TYPESENSE_API_KEY_FILE": "/k"},
			read:    okRead,
			wantSub: "LOCHIN_TYPESENSE_URL",
		},
		{
			name:    "missing key file env",
			env:     map[string]string{"LOCHIN_TYPESENSE_URL": "http://127.0.0.1:8108"},
			read:    okRead,
			wantSub: "LOCHIN_TYPESENSE_API_KEY_FILE",
		},
		{
			name: "key file unreadable",
			env: map[string]string{
				"LOCHIN_TYPESENSE_URL":          "http://127.0.0.1:8108",
				"LOCHIN_TYPESENSE_API_KEY_FILE": "/nope/key",
			},
			read:    func(string) ([]byte, error) { return nil, errors.New("open: no such file") },
			wantSub: "LOCHIN_TYPESENSE_API_KEY_FILE",
		},
		{
			name: "key file empty",
			env: map[string]string{
				"LOCHIN_TYPESENSE_URL":          "http://127.0.0.1:8108",
				"LOCHIN_TYPESENSE_API_KEY_FILE": "/k",
			},
			read:    func(string) ([]byte, error) { return []byte("  \n"), nil },
			wantSub: "empty",
		},
	}
	for _, tc := range failCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := typesenseConfigFromEnv(envFunc(tc.env), tc.read)
			if err == nil || !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("err = %v, want substring %q", err, tc.wantSub)
			}
			if strings.Contains(err.Error(), "s3cr3t") {
				t.Fatalf("error leaks key material: %v", err)
			}
		})
	}
}
