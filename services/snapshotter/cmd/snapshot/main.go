// Command snapshot writes the v0 daily statistics snapshot JSON plus a
// checksum manifest. Refuses to overwrite existing outputs.
package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/snapshotstats"
)

func main() {
	out := flag.String("out", "", "output directory (must not contain snapshot.json/manifest.json)")
	dsn := flag.String("dsn", "", "PostgreSQL DSN (default LOCHIN_DATABASE_URL)")
	flag.Parse()
	if *out == "" {
		fmt.Fprintln(os.Stderr, "snapshot: -out required")
		os.Exit(2)
	}
	if *dsn == "" {
		*dsn = os.Getenv("LOCHIN_DATABASE_URL")
	}
	if *dsn == "" {
		fmt.Fprintln(os.Stderr, "snapshot: database DSN required")
		os.Exit(2)
	}
	if err := run(*dsn, *out, time.Now().UTC()); err != nil {
		fmt.Fprintln(os.Stderr, "snapshot failed")
		os.Exit(1)
	}
}

func run(dsn, outDir string, now time.Time) error {
	snapshotPath := filepath.Join(outDir, "snapshot.json")
	manifestPath := filepath.Join(outDir, "manifest.json")
	for _, path := range []string{snapshotPath, manifestPath} {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("refusing to overwrite %s", filepath.Base(path))
		}
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	snap, err := snapshotstats.Compute(ctx, db, now)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(snapshotPath, data, 0o644); err != nil {
		return err
	}
	digest := sha256.Sum256(data)
	manifest := map[string]any{
		"schema_version":  1,
		"created_at":      snap.CreatedAt,
		"seq_cut":         snap.SeqCut,
		"file":            "snapshot.json",
		"snapshot_sha256": hex.EncodeToString(digest[:]),
		"bytes":           len(data),
		"collections":     snap.Totals.Collections,
		"signature":       nil,
	}
	manifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(manifestPath, append(manifestData, '\n'), 0o644)
}
