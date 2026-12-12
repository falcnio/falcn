package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunDryRunWithoutDatabase(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"002_second.sql": "SELECT 2;\n",
		"001_first.sql":  "SELECT 1;\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var out strings.Builder
	if err := run([]string{"-dir", dir, "-dry-run"}, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	first := strings.Index(text, "001_first")
	second := strings.Index(text, "002_second")
	if first < 0 || second < 0 || first > second {
		t.Fatalf("dry-run output not ordered: %q", text)
	}
	if !strings.Contains(text, "checksum") && !strings.Contains(text, "001_first\t") {
		t.Fatalf("dry-run output missing checksum column: %q", text)
	}
}

func TestRunRequiresDSNWithoutDryRun(t *testing.T) {
	t.Setenv("LOCHIN_DATABASE_URL", "")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "001_first.sql"), []byte("SELECT 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := run([]string{"-dir", dir}, &out); err == nil {
		t.Fatal("run without DSN succeeded, want usage error")
	}
}
