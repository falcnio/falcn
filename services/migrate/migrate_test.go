package migrate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeMigrations(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func sha256Hex(content string) string {
	digest := sha256.Sum256([]byte(content))
	return hex.EncodeToString(digest[:])
}

func TestDiscoverOrdersAndChecksums(t *testing.T) {
	dir := writeMigrations(t, map[string]string{
		"003_third.sql":  "SELECT 3;\n",
		"001_first.sql":  "SELECT 1;\r\n", // CRLF must checksum as LF
		"002_second.sql": "SELECT 2;\n",
		"notes.txt":      "not a migration, ignored\n",
	})
	migrations, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(migrations) != 3 {
		t.Fatalf("migrations=%+v", migrations)
	}
	wantVersions := []string{"001_first", "002_second", "003_third"}
	wantChecksums := []string{sha256Hex("SELECT 1;\n"), sha256Hex("SELECT 2;\n"), sha256Hex("SELECT 3;\n")}
	for i, migration := range migrations {
		if migration.Version != wantVersions[i] || migration.Number != i+1 || migration.Checksum != wantChecksums[i] {
			t.Errorf("migrations[%d]=%+v, want version=%s checksum=%s", i, migration, wantVersions[i], wantChecksums[i])
		}
	}
}

func TestDiscoverRejectsBadSets(t *testing.T) {
	cases := map[string]map[string]string{
		"duplicate number":  {"001_a.sql": "SELECT 1;\n", "001_b.sql": "SELECT 2;\n"},
		"bad name":          {"foo.sql": "SELECT 1;\n"},
		"two digit number":  {"01_a.sql": "SELECT 1;\n"},
		"four digit number": {"0001_a.sql": "SELECT 1;\n"},
		"empty file":        {"001_a.sql": "  \n"},
		"no migrations":     {"notes.txt": "hello\n"},
	}
	for name, files := range cases {
		if _, err := Discover(writeMigrations(t, files)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err=%v, want ErrInvalid", name, err)
		}
	}
	if _, err := Discover(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, ErrInvalid) {
		t.Errorf("missing dir: err=%v, want ErrInvalid", err)
	}
}

func strptr(value string) *string { return &value }

func testMigrations(t *testing.T) []Migration {
	t.Helper()
	migrations, err := Discover(writeMigrations(t, map[string]string{
		"001_one.sql": "SELECT 1;\n",
		"002_two.sql": "SELECT 2;\n",
	}))
	if err != nil {
		t.Fatal(err)
	}
	return migrations
}

func TestPlanActions(t *testing.T) {
	migrations := testMigrations(t)

	// Nothing applied: apply everything in order (input order scrambled).
	plan, err := Plan([]Migration{migrations[1], migrations[0]}, map[string]*string{})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != 2 || plan[0].Action != ActionApply || plan[1].Action != ActionApply ||
		plan[0].Migration.Version != "001_one" || plan[1].Migration.Version != "002_two" {
		t.Fatalf("apply plan=%+v", plan)
	}

	// Matching checksum skips; legacy NULL checksum adopts.
	plan, err = Plan(migrations, map[string]*string{
		"001_one": &migrations[0].Checksum,
		"002_two": nil,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan[0].Action != ActionSkip || plan[1].Action != ActionAdopt {
		t.Fatalf("skip/adopt plan=%+v", plan)
	}

	// Empty recorded checksum is also adoption, not drift.
	plan, err = Plan(migrations, map[string]*string{
		"001_one": strptr(""),
		"002_two": &migrations[1].Checksum,
	})
	if err != nil {
		t.Fatal(err)
	}
	if plan[0].Action != ActionAdopt || plan[1].Action != ActionSkip {
		t.Fatalf("empty-checksum plan=%+v", plan)
	}
}

func TestPlanRefusesDriftAndUnknownApplied(t *testing.T) {
	migrations := testMigrations(t)
	plan, err := Plan(migrations, map[string]*string{
		"001_one": strptr("deadbeef"),
	})
	if !errors.Is(err, ErrChecksumDrift) || plan != nil {
		t.Fatalf("drift: plan=%v err=%v, want refusal with no plan", plan, err)
	}
	if _, err := Plan(migrations, map[string]*string{
		"009_future": strptr("abc"),
	}); !errors.Is(err, ErrUnknownApplied) {
		t.Fatalf("unknown applied: err=%v, want ErrUnknownApplied", err)
	}
}

func TestChecksumNormalizesLineEndings(t *testing.T) {
	lf := ChecksumBytes([]byte("a\nb\nc"))
	crlf := ChecksumBytes([]byte("a\r\nb\r\nc"))
	cr := ChecksumBytes([]byte("a\rb\rc"))
	if lf != crlf || lf != cr {
		t.Fatalf("checksums differ by line ending: lf=%s crlf=%s cr=%s", lf, crlf, cr)
	}
	if lf != sha256Hex("a\nb\nc") {
		t.Fatalf("checksum=%s, want sha256 of LF bytes", lf)
	}
}
