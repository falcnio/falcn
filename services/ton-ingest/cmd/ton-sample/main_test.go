package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExternalCredentialFileAndProviderValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	good := `{"schema_version":1,"telegram":{"api_hash":"synthetic"},"chain":{"provider":"toncenter","api_key":"synthetic_key_for_tests_only"}}`
	if os.WriteFile(path, []byte(good), 0600) != nil {
		t.Fatal("test configuration write failed")
	}
	if key, err := loadKey(path); err != nil || key != "synthetic_key_for_tests_only" {
		t.Fatal("external configuration failed, including cross-volume Windows paths")
	}
	for _, bad := range []string{
		`{"schema_version":1,"chain":{"provider":"tonapi","api_key":"synthetic_key_for_tests_only"}}`,
		`{"schema_version":1,"chain":{"provider":"tonapi","Provider":"toncenter","api_key":"synthetic_key_for_tests_only"}}`,
		`{"schema_version":1,"chain":{"provider":"toncenter","api_key":"synthetic_key_for_tests_only","api_key":"duplicate"}}`,
	} {
		if os.WriteFile(path, []byte(bad), 0600) != nil {
			t.Fatal("test configuration write failed")
		}
		if _, err := loadKey(path); err == nil {
			t.Fatal("ambiguous or wrong-provider credentials accepted")
		}
	}
}
