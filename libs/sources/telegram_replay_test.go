package sources

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Python owns MTProto parsing; the Go consumer must also accept the resulting
// closed observations, including unavailable catalog facts and exact native IDs.
func TestTelegramSanitizedReplayObservations(t *testing.T) {
	paths, err := filepath.Glob("../../tests/fixtures/telegram/*.json")
	if err != nil || len(paths) == 0 {
		t.Fatal("synthetic wire replay fixture is required")
	}
	recorded, err := filepath.Glob("../../tests/recorded/telegram/*.json")
	if err != nil {
		t.Fatal(err)
	}
	paths = append(paths, recorded...)
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil || len(data) > MaxObservationBytes {
				t.Fatal("invalid replay fixture size")
			}
			var bundle struct {
				Dataset string `json:"dataset"`
				Records []struct {
					Method      string          `json:"method"`
					Observation json.RawMessage `json:"observation"`
				} `json:"records"`
			}
			if json.Unmarshal(data, &bundle) != nil || (len(bundle.Records) != 3 && len(bundle.Records) != 4) || (bundle.Dataset != "synthetic-telegram-wire-v1" && bundle.Dataset != "recorded-sanitized-telegram-v1" && bundle.Dataset != "synthetic-telegram-wire-v2" && bundle.Dataset != "recorded-sanitized-telegram-v2") {
				t.Fatal("unexpected replay fixture")
			}
			for index, record := range bundle.Records {
				if index == 0 {
					var catalog Catalog
					if json.Unmarshal(record.Observation, &catalog) != nil || catalog.Validate(time.Now().UTC()) != nil || len(catalog.Collections) == 0 {
						t.Fatal("catalog replay violates the Go consumer contract")
					}
					for _, collection := range catalog.Collections {
						if collection.Issued != nil {
							t.Fatal("catalog stock fabricated collectible issued supply")
						}
					}
				} else if index < 3 {
					var gift Gift
					if json.Unmarshal(record.Observation, &gift) != nil || gift.Validate(time.Now().UTC()) != nil {
						t.Fatal("gift replay violates the Go consumer contract")
					}
				} else {
					var value GiftValue
					if json.Unmarshal(record.Observation, &value) != nil || value.Validate(time.Now().UTC()) != nil {
						t.Fatal("value replay violates the Go consumer contract")
					}
				}
			}
		})
	}
}
