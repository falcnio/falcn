package tonapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The loopback constructor exists so the real capture/decode path can
// run against a local httptest server with no live network. It must
// refuse every non-loopback origin, so it can never become a way to
// send credentials to a substituted production origin.
func TestLoopbackBaseURLConstructorRestrictions(t *testing.T) {
	for _, bad := range []string{
		"https://tonapi.io",
		"http://tonapi.io",
		"https://127.0.0.1:8443",
		"http://example.com:8080",
		"http://user@127.0.0.1:8080",
		"http://127.0.0.1:8080/path",
		"http://127.0.0.1:8080?query=1",
		"http://127.0.0.1:8080#frag",
		"127.0.0.1:8080",
		"",
	} {
		if _, err := NewClientWithLoopbackBaseURL("synthetic_key_for_tests_only", bad); err == nil {
			t.Fatal("non-loopback or malformed base URL accepted:", bad)
		}
	}
	if _, err := NewClientWithLoopbackBaseURL("short", "http://127.0.0.1:8080"); err == nil {
		t.Fatal("invalid key accepted by loopback constructor")
	}
	for _, good := range []string{"http://127.0.0.1:8080", "http://[::1]:8080/", "http://localhost:8080"} {
		client, err := NewClientWithLoopbackBaseURL("synthetic_key_for_tests_only", good)
		if err != nil || client.base() == DefaultBaseURL {
			t.Fatal("loopback base URL rejected:", good, err)
		}
		// The production constructor still pins the real origin.
	}
	prod, err := NewClient("synthetic_key_for_tests_only")
	if err != nil || prod.base() != DefaultBaseURL {
		t.Fatal("production origin changed", err)
	}
}

func TestLoopbackClientCapturesCollectionPageViaHTTPTestServer(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet ||
			r.URL.Path != "/v2/nfts/collections/"+collectionAddress()+"/items" ||
			r.URL.RawQuery != "limit=5&offset=10" ||
			r.Header.Get("Authorization") != "Bearer synthetic_key_for_tests_only" {
			t.Errorf("request escaped exact loopback collection-items shape: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		row := fmt.Sprintf(`{"address":%q,"index":0,"collection":{"address":%q,"owner":"PRIVATE_SECRET"},"owner":{"address":"PRIVATE_SECRET"},"sale":{"price":"PRIVATE_SECRET"}}`,
			syntheticItemAddress(0), collectionAddress())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(syntheticWirePage([]string{row}, "null"))
	}))
	defer server.Close()

	client, err := NewClientWithLoopbackBaseURL("synthetic_key_for_tests_only", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	page, call, err := client.CaptureCollectionItemsPage(context.Background(), collectionAddress(), 10, 5)
	if err != nil {
		t.Fatal("loopback capture failed", err)
	}
	if calls != 1 || len(page.Items) != 1 || page.HasMore || call.ObservedAt.IsZero() {
		t.Fatal("loopback capture shape wrong", calls, page, call)
	}
	if strings.Contains(fmt.Sprintf("%#v", page), "PRIVATE_SECRET") {
		t.Fatal("private/sale fields retained from loopback page")
	}
}
