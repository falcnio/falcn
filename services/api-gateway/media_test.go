package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func postMedia(s http.Handler, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
	return w
}

func TestItemMediaHotlinkWithFakeSource(t *testing.T) {
	s := New(Options{Items: &fakeItemSource{}, AllowInsecureNoAuth: true})

	w := getItems(s, "/v1/items/FixtureBloom-1/media")
	if w.Code != 200 {
		t.Fatalf("item media: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Lochin-Index-Seq") != "42" {
		t.Fatalf("item media index-seq header: %q", w.Header().Get("Lochin-Index-Seq"))
	}
	var media MediaHotlink
	if err := json.Unmarshal(w.Body.Bytes(), &media); err != nil {
		t.Fatalf("decode media: %v", err)
	}
	if media.Status != "hotlink" ||
		media.PosterURL != "https://nft.fragment.com/gift/fixturebloom-1.webp" ||
		media.LottieURL != "https://nft.fragment.com/gift/fixturebloom-1.lottie.json" ||
		media.Credit != "Gift artwork © Telegram and issuers" {
		t.Fatalf("media shape: %+v", media)
	}
	// The single-item response is the bare MediaHotlink shape (no slug or
	// wrapper), exactly as embedded in ItemDetail.media.
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil || len(raw) != 4 {
		t.Fatalf("media raw shape: %v %s", err, w.Body.String())
	}

	if w := getItems(s, "/v1/items/Nope-9/media"); w.Code != 404 || !strings.Contains(w.Body.String(), "ITEM_NOT_FOUND") {
		t.Fatalf("unknown item media: %d %s", w.Code, w.Body.String())
	}
	if w := getItems(s, "/v1/items/fixturebloom-1/media"); w.Code != 404 {
		t.Fatalf("case-insensitive slug accepted for media: %d", w.Code)
	}

	plain := New(Options{AllowInsecureNoAuth: true})
	if w := getItems(plain, "/v1/items/FixtureBloom-1/media"); w.Code != 503 || !strings.Contains(w.Body.String(), "SOURCE_UNAVAILABLE") {
		t.Fatalf("item media without source: %d %s", w.Code, w.Body.String())
	}

	w = httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/items/FixtureBloom-1/media", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST on GET media route: %d %s", w.Code, w.Body.String())
	}
}

func TestMediaResolveWithFakeSource(t *testing.T) {
	s := New(Options{Items: &fakeItemSource{}, AllowInsecureNoAuth: true})

	w := postMedia(s, "/v1/media:resolve", `{"slugs":["FixtureBloom-1","Nope-9","not a slug","FixtureBloom-1"]}`)
	if w.Code != 200 {
		t.Fatalf("media resolve: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Lochin-Index-Seq") != "42" {
		t.Fatalf("media resolve index-seq header: %q", w.Header().Get("Lochin-Index-Seq"))
	}
	var result MediaResolveResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode resolve result: %v", err)
	}
	if result.Requested != 4 || result.Found != 2 || len(result.Entries) != 4 {
		t.Fatalf("resolve counts: %+v", result)
	}
	if result.Entries[0].Slug != "FixtureBloom-1" || result.Entries[0].Media == nil ||
		result.Entries[0].Media.PosterURL != "https://nft.fragment.com/gift/fixturebloom-1.webp" ||
		result.Entries[0].Media.LottieURL != "https://nft.fragment.com/gift/fixturebloom-1.lottie.json" {
		t.Fatalf("resolve entry 0: %+v", result.Entries[0])
	}
	// Unknown (well-formed) and invalid-format slugs are aligned nulls,
	// following batchGet semantics, preserving request order and duplicates.
	if result.Entries[1].Slug != "Nope-9" || result.Entries[1].Media != nil {
		t.Fatalf("resolve unknown entry: %+v", result.Entries[1])
	}
	if result.Entries[2].Slug != "not a slug" || result.Entries[2].Media != nil {
		t.Fatalf("resolve invalid-format entry: %+v", result.Entries[2])
	}
	if result.Entries[3].Slug != "FixtureBloom-1" || result.Entries[3].Media == nil {
		t.Fatalf("resolve duplicate entry: %+v", result.Entries[3])
	}
}

func TestMediaResolveValidation(t *testing.T) {
	s := New(Options{Items: &fakeItemSource{}, AllowInsecureNoAuth: true})

	oversized := make([]string, 501)
	for i := range oversized {
		oversized[i] = "FixtureBloom-1"
	}
	oversizedBody, err := json.Marshal(map[string][]string{"slugs": oversized})
	if err != nil {
		t.Fatal(err)
	}

	for name, body := range map[string]string{
		"malformed JSON":   `{"slugs":[`,
		"empty slugs":      `{"slugs":[]}`,
		"missing slugs":    `{}`,
		"non-string slug":  `{"slugs":[1]}`,
		"unknown field":    `{"slugs":["FixtureBloom-1"],"bogus":1}`,
		"empty slug entry": `{"slugs":[""]}`,
		"overlong slug":    `{"slugs":["` + strings.Repeat("A", 257) + `"]}`,
		"too many slugs":   string(oversizedBody),
	} {
		t.Run(name, func(t *testing.T) {
			w := postMedia(s, "/v1/media:resolve", body)
			if w.Code != 400 || !strings.Contains(w.Body.String(), "VALIDATION_FAILED") {
				t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
			}
			if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Fatalf("%s content type: %q", name, ct)
			}
		})
	}

	plain := New(Options{AllowInsecureNoAuth: true})
	if w := postMedia(plain, "/v1/media:resolve", `{"slugs":["FixtureBloom-1"]}`); w.Code != 503 || !strings.Contains(w.Body.String(), "SOURCE_UNAVAILABLE") {
		t.Fatalf("media resolve without source: %d %s", w.Code, w.Body.String())
	}

	for _, method := range []string{http.MethodDelete, http.MethodPut} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(method, "/v1/media:resolve", nil))
		if w.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s on POST media:resolve route: %d %s", method, w.Code, w.Body.String())
		}
	}
	// GET on a POST-only route falls through the catch-all handler exactly
	// as for the existing POST-only batchGet route (both 404); non-GET/HEAD
	// wrong methods are the ones isKnownPath turns into 405 above.
	getStatus := func(path string) int {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		return w.Code
	}
	if got, want := getStatus("/v1/media:resolve"), getStatus("/v1/items:batchGet"); got != want || got != http.StatusNotFound {
		t.Fatalf("GET on POST-only routes: media:resolve=%d batchGet=%d", got, want)
	}
}

func TestMediaRoutesRequireAPIKeyWhenConfigured(t *testing.T) {
	s := New(Options{Items: &fakeItemSource{}, APIKeys: []string{"media-test-key"}})

	if w := getItems(s, "/v1/items/FixtureBloom-1/media"); w.Code != 401 {
		t.Fatalf("item media without key: %d %s", w.Code, w.Body.String())
	}
	if w := postMedia(s, "/v1/media:resolve", `{"slugs":["FixtureBloom-1"]}`); w.Code != 401 {
		t.Fatalf("media resolve without key: %d %s", w.Code, w.Body.String())
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/items/FixtureBloom-1/media", nil)
	req.Header.Set("X-API-Key", "media-test-key")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("item media with key: %d %s", w.Code, w.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/v1/media:resolve", strings.NewReader(`{"slugs":["FixtureBloom-1"]}`))
	req.Header.Set("X-API-Key", "media-test-key")
	w = httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("media resolve with key: %d %s", w.Code, w.Body.String())
	}
}

// Offline URL-construction checks against the recorded Spike C facts
// (ADR 0035): slug identity stays case-exact, only the Fragment URL is
// lowercased. No artwork is fetched.
func TestHotlinkMediaURLConstruction(t *testing.T) {
	for slug, lower := range map[string]string{
		"ChillFlame-337":   "chillflame-337", // recorded sampled gift
		"CHILLFLAME-337":   "chillflame-337",
		"chillflame-337":   "chillflame-337",
		"FixtureBloom-1":   "fixturebloom-1",
		"ExampleGift-1234": "examplegift-1234",
		"Abc123-987654321": "abc123-987654321",
	} {
		media := hotlinkMedia(slug)
		wantPoster := "https://nft.fragment.com/gift/" + lower + ".webp"
		wantLottie := "https://nft.fragment.com/gift/" + lower + ".lottie.json"
		if media.Status != "hotlink" || media.PosterURL != wantPoster || media.LottieURL != wantLottie ||
			media.Credit != "Gift artwork © Telegram and issuers" {
			t.Fatalf("hotlinkMedia(%q) = %+v, want poster %q lottie %q", slug, media, wantPoster, wantLottie)
		}
		if media.PosterURL != strings.ToLower(media.PosterURL) || media.LottieURL != strings.ToLower(media.LottieURL) {
			t.Fatalf("hotlinkMedia(%q) URL not lowercase: %+v", slug, media)
		}
	}
}

// mediaStubSource overrides Item on the shared fake to inject errors and
// count lookups; all other ItemSource methods are promoted from the fake.
type mediaStubSource struct {
	*fakeItemSource
	itemErr   error
	itemCalls int
}

func (f *mediaStubSource) Item(ctx context.Context, slug string) (ItemDetail, error) {
	f.itemCalls++
	if f.itemErr != nil {
		return ItemDetail{}, f.itemErr
	}
	return f.fakeItemSource.Item(ctx, slug)
}

func TestItemMediaInvalidSlugIsNotFound(t *testing.T) {
	s := New(Options{Items: &fakeItemSource{}, AllowInsecureNoAuth: true})
	for _, path := range []string{"/v1/items/not-a-slug/media", "/v1/items/not%20a%20slug/media"} {
		if w := getItems(s, path); w.Code != 404 || !strings.Contains(w.Body.String(), "ITEM_NOT_FOUND") {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
}

func TestMediaHandlersSourceErrorIs503(t *testing.T) {
	s := New(Options{Items: &mediaStubSource{fakeItemSource: &fakeItemSource{}, itemErr: errors.New("projection down")}, AllowInsecureNoAuth: true})

	if w := getItems(s, "/v1/items/FixtureBloom-1/media"); w.Code != 503 || !strings.Contains(w.Body.String(), "SOURCE_UNAVAILABLE") {
		t.Fatalf("item media source error: %d %s", w.Code, w.Body.String())
	}
	if w := postMedia(s, "/v1/media:resolve", `{"slugs":["FixtureBloom-1"]}`); w.Code != 503 || !strings.Contains(w.Body.String(), "SOURCE_UNAVAILABLE") {
		t.Fatalf("media resolve source error: %d %s", w.Code, w.Body.String())
	}
}

func TestMediaResolveDeduplicatesRepeatedSlugs(t *testing.T) {
	stub := &mediaStubSource{fakeItemSource: &fakeItemSource{}}
	s := New(Options{Items: stub, AllowInsecureNoAuth: true})

	w := postMedia(s, "/v1/media:resolve", `{"slugs":["FixtureBloom-1","FixtureBloom-1","Nope-9","Nope-9","not a slug","not a slug"]}`)
	if w.Code != 200 {
		t.Fatalf("media resolve: %d %s", w.Code, w.Body.String())
	}
	var result MediaResolveResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode resolve result: %v", err)
	}
	if result.Requested != 6 || result.Found != 2 || len(result.Entries) != 6 {
		t.Fatalf("resolve counts: %+v", result)
	}
	for i, entry := range result.Entries {
		wantFound := i < 2
		if (entry.Media != nil) != wantFound {
			t.Fatalf("entry %d media presence: %+v", i, entry)
		}
	}
	// One lookup per distinct valid-format slug; invalid-format slugs
	// never reach the source (see TestMediaResolveWithFakeSource).
	if stub.itemCalls != 2 {
		t.Fatalf("source Item calls: got %d, want 2 (FixtureBloom-1 and Nope-9)", stub.itemCalls)
	}
}

// mediaBatchStub implements the optional slugBatchSource interface, like
// DBItemSource: existence resolves in one call and Item is never loaded.
type mediaBatchStub struct {
	*fakeItemSource
	existingCalls int
	lastSlugs     []string
	itemCalls     int
}

func (m *mediaBatchStub) ExistingSlugs(_ context.Context, slugs []string) (map[string]string, error) {
	m.existingCalls++
	m.lastSlugs = append([]string(nil), slugs...)
	out := map[string]string{}
	for _, slug := range slugs {
		if slug == "FixtureBloom-1" {
			out[slug] = slug
		}
	}
	return out, nil
}

func (m *mediaBatchStub) Item(ctx context.Context, slug string) (ItemDetail, error) {
	m.itemCalls++
	return m.fakeItemSource.Item(ctx, slug)
}

func TestMediaResolveUsesBatchExistenceWhenAvailable(t *testing.T) {
	stub := &mediaBatchStub{fakeItemSource: &fakeItemSource{}}
	s := New(Options{Items: stub, AllowInsecureNoAuth: true})

	w := postMedia(s, "/v1/media:resolve", `{"slugs":["FixtureBloom-1","FixtureBloom-1","Nope-9","not a slug"]}`)
	if w.Code != 200 {
		t.Fatalf("media resolve batch: %d %s", w.Code, w.Body.String())
	}
	var result MediaResolveResult
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if result.Requested != 4 || result.Found != 2 || len(result.Entries) != 4 {
		t.Fatalf("resolve counts: %+v", result)
	}
	if stub.existingCalls != 1 || stub.itemCalls != 0 {
		t.Fatalf("batch calls=%d item calls=%d, want 1/0", stub.existingCalls, stub.itemCalls)
	}
	// One batched query over distinct valid-format slugs only.
	if len(stub.lastSlugs) != 2 || stub.lastSlugs[0] != "FixtureBloom-1" || stub.lastSlugs[1] != "Nope-9" {
		t.Fatalf("batched slugs: %v", stub.lastSlugs)
	}
}
