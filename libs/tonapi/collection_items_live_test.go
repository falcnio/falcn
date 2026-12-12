package tonapi

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

// Opt-in live smoke for CaptureCollectionItemsPage. Skipped unless all
// of LOCHIN_TONAPI_LIVE=1, LOCHIN_TONAPI_LIVE_COLLECTION (canonical raw
// collection address) and LOCHIN_TONAPI_CREDENTIALS_FILE (external
// provider-bound file, same pattern as tonapi-sample) are set. Makes
// exactly one bounded page request (limit 5) against the public
// endpoint and logs only counts/termination/timing, never addresses.
// It was not run to produce the recorded evidence in
// docs/verification/2026-12-12-phase1-tonapi-paged.md.
func TestCollectionItemsLiveSmokeOptIn(t *testing.T) {
	if os.Getenv("LOCHIN_TONAPI_LIVE") != "1" {
		t.Skip("live smoke disabled: set LOCHIN_TONAPI_LIVE=1 with LOCHIN_TONAPI_LIVE_COLLECTION and LOCHIN_TONAPI_CREDENTIALS_FILE")
	}
	collection := os.Getenv("LOCHIN_TONAPI_LIVE_COLLECTION")
	credentials := os.Getenv("LOCHIN_TONAPI_CREDENTIALS_FILE")
	if collection == "" || credentials == "" {
		t.Skip("live smoke requires LOCHIN_TONAPI_LIVE_COLLECTION and LOCHIN_TONAPI_CREDENTIALS_FILE")
	}
	key, err := sources.ReadExternalProviderKey(credentials, "tonapi")
	if err != nil {
		t.Fatal("external credentials unavailable")
	}
	client, err := NewClient(key)
	if err != nil {
		t.Fatal("client unavailable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	page, call, err := client.CaptureCollectionItemsPage(ctx, collection, 0, 5)
	if err != nil {
		t.Fatal("live page unavailable", err)
	}
	indexed := 0
	for _, item := range page.Items {
		if item.Index != nil {
			indexed++
		}
	}
	t.Logf("live collection page: items=%d indexed=%d has_more=%v total_present=%v elapsed_ms=%.2f observed_at=%s",
		len(page.Items), indexed, page.HasMore, page.Total != nil, call.ElapsedMS, call.ObservedAt.Format(time.RFC3339Nano))
}
