package fakes

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/coverage"
	"github.com/lochin-app/lochin/libs/ids"
	"github.com/lochin-app/lochin/libs/sources"
)

func fixtureClient(t *testing.T, kind, provider, fault string) (*Client, *httptest.Server) {
	t.Helper()
	handler, err := NewHandler(kind, provider)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL, fault)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return client, server
}

func TestTelegramFixtureCatalogAndObservedSlugs(t *testing.T) {
	client, server := fixtureClient(t, "telegram", "", "")
	catalog, err := client.Catalog(t.Context(), "")
	if err != nil || catalog.NotModified || catalog.Collections[0].GiftID != "5000000000000000001" {
		t.Fatalf("catalog: %+v, %v", catalog, err)
	}
	unchanged, err := client.Catalog(t.Context(), catalog.Hash)
	if err != nil || !unchanged.NotModified || len(unchanged.Collections) != 0 {
		t.Fatal("conditional catalog does not preserve hash semantics")
	}
	first, err := client.Gift(t.Context(), "FixtureBloom-1")
	if err != nil {
		t.Fatal(err)
	}
	observedSlug, _ := ids.ParseGiftSlug(first.Slug)
	if observedSlug.Prefix != "FixtureBloom" || catalog.Collections[0].Title == nil || *catalog.Collections[0].Title == observedSlug.Prefix {
		t.Fatal("fixture does not exercise observed-prefix learning")
	}
	var known []uint32
	if catalog.Collections[0].Issued == nil {
		t.Fatal("synthetic fixture must have measured supply")
	}
	for num := uint32(1); num <= *catalog.Collections[0].Issued; num++ {
		slug, _ := ids.GiftSlugFor(observedSlug.Prefix, num)
		gift, err := client.Gift(t.Context(), slug)
		if err != nil {
			t.Fatal(err)
		}
		known = append(known, gift.Num)
		if num == 3 && !gift.Burned {
			t.Fatal("fixture tombstone was lost")
		}
	}
	issued := uint32(3)
	report, err := coverage.Calculate(time.Now(), []coverage.Collection{{ID: "fixture-bloom", Issued: &issued, KnownNums: known}})
	if err != nil || report.Totals.Known == nil || *report.Totals.Known != 3 || report.Totals.GapCount == nil || *report.Totals.GapCount != 0 {
		t.Fatal("burned item stopped counting as known")
	}
	_, err = client.Gift(t.Context(), "fixtureBloom-1")
	var sourceError *sources.Error
	if !errors.As(err, &sourceError) || sourceError.Code != sources.NotFound {
		t.Fatal("slug lookup was not case sensitive")
	}
	for range 2 {
		response, err := server.Client().Get(server.URL + "/__fixtures/v1/catalog")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if strings.Contains(string(body), "owner_id") || strings.Contains(string(body), "original_details") {
			t.Fatal("fixture leaked excluded identities")
		}
	}
}

func TestChainPaginationFailoverAndFinality(t *testing.T) {
	var previous []sources.Transfer
	for _, provider := range []string{"tonapi", "toncenter"} {
		client, _ := fixtureClient(t, "ton", provider, "")
		var all []sources.Transfer
		cursor := ""
		for range 4 {
			page, err := client.Transfers(t.Context(), cursor, 1)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, page.Transfers...)
			if page.NextCursor == nil {
				break
			}
			cursor = *page.NextCursor
		}
		if len(all) != 3 || all[2].LT != "18446744073709551615" {
			t.Fatal("pagination lost records or integer precision")
		}
		pending, _ := all[0].ObservationID()
		final, _ := all[1].ObservationID()
		supersedes, _ := all[1].SupersedesID()
		if pending == final || pending != supersedes {
			t.Fatal("pending/final transition was lost")
		}
		if previous != nil {
			for i, value := range all {
				id, _ := value.ObservationID()
				original, _ := previous[i].ObservationID()
				if id != original {
					t.Fatal("provider failover changed event identity")
				}
			}
		}
		previous = all
		_, err := client.Transfers(t.Context(), "unknown-cursor", 1)
		var sourceError *sources.Error
		if !errors.As(err, &sourceError) || sourceError.Code != sources.InvalidCursor {
			t.Fatal("invalid cursor was accepted")
		}
	}
}

func TestFaultsAreClassifiedWithoutAutomaticRetries(t *testing.T) {
	for fault, code := range map[string]sources.ErrorCode{"flood_wait": sources.FloodWait, "session_revoked": sources.SessionRevoked, "provider_outage": sources.Unavailable, "malformed_payload": sources.InvalidObservation} {
		t.Run(fault, func(t *testing.T) {
			handler, err := NewHandler("telegram", "")
			if err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); handler.ServeHTTP(w, r) }))
			defer server.Close()
			client, err := NewClient(server.URL, fault)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			_, err = client.Catalog(t.Context(), "")
			var sourceError *sources.Error
			if !errors.As(err, &sourceError) || sourceError.Code != code || calls.Load() != 1 {
				t.Fatalf("unexpected source failure or unsafe retry: %v, calls=%d", err, calls.Load())
			}
		})
	}
}

func TestFixtureTransportRejectsUnmarkedLiveEndpointsAndRedirects(t *testing.T) {
	for _, base := range []string{"https://tonapi.io", "http://example.com", "http://user:secret@localhost:8090", "http://localhost:8090/path"} {
		if client, err := NewClient(base, ""); err == nil {
			client.Close()
			t.Fatalf("live/noncanonical endpoint accepted: %s", base)
		}
	}
	var followed atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { followed.Add(1); w.Write([]byte(`{}`)) }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, 302) }))
	defer redirect.Close()
	client, err := NewClient(redirect.URL, "")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Catalog(t.Context(), ""); err == nil || followed.Load() != 0 {
		t.Fatal("fixture client followed an arbitrary redirect")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.Catalog(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
}

func TestPayloadsAreDeterministicAndSourceFamiliesStaySeparate(t *testing.T) {
	client, server := fixtureClient(t, "telegram", "", "")
	first, err := client.Catalog(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := client.Catalog(t.Context(), "")
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatal("fixture observed timestamps or data varied")
	}
	response, err := server.Client().Get(server.URL + "/__fixtures/v1/transfers")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != 404 {
		t.Fatal("Telegram fake served TON data")
	}
}
