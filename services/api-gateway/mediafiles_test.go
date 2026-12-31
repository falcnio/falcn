package gateway

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mediaFixture(t *testing.T) (*Server, []byte) {
	t.Helper()
	dir := t.TempDir()
	var packed bytes.Buffer
	writer := gzip.NewWriter(&packed)
	_, _ = writer.Write([]byte(`{"w":512}`))
	_ = writer.Close()
	for name, data := range map[string][]byte{
		"files/70.tgs":     packed.Bytes(),
		"files/70.webp":    []byte("RIFFpicture"),
		"files/81.tgs":     packed.Bytes(),
		"index/gifts.json": []byte(`{"observed_at":"2026-12-31T00:00:00Z","gifts":[{"gift_id":"7","title":"","stars":"15","limited":false,"sold_out":false,"file":"70","image":"webp"}]}`),
		"index/8.json":     []byte(`{"model":[{"name":"Cozy Galaxy","file":"81"}],"pattern":[]}`),
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return New(Options{APIKeys: []string{"operator-key"}, MediaDir: dir}), packed.Bytes()
}

func mediaGet(s *Server, path, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if key != "" {
		r.Header.Set("X-API-Key", key)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}

func TestMediaFilesAreOpenAndListsNeedAKey(t *testing.T) {
	s, packed := mediaFixture(t)
	if w := mediaGet(s, "/v1/media/gifts", ""); w.Code != 401 {
		t.Fatalf("list without key: %d", w.Code)
	}
	list := mediaGet(s, "/v1/media/gifts", "operator-key")
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"json_url":"/v1/media/files/70.json"`) || !strings.Contains(list.Body.String(), `"image_url":"/v1/media/files/70.webp"`) {
		t.Fatalf("list: %d %s", list.Code, list.Body)
	}
	for path, contentType := range map[string]string{
		"/v1/media/files/70.tgs":                     "application/x-tgsticker",
		"/v1/media/files/70.webp":                    "image/webp",
		"/v1/media/gifts/7/image":                    "image/webp",
		"/v1/media/gifts/7/tgs":                      "application/x-tgsticker",
		"/v1/media/traits/8/model/Cozy%20Galaxy/tgs": "application/x-tgsticker",
	} {
		w := mediaGet(s, path, "")
		if w.Code != 200 || w.Header().Get("Content-Type") != contentType || !strings.HasPrefix(w.Header().Get("Cache-Control"), "public") {
			t.Fatalf("%s: %d %v", path, w.Code, w.Header())
		}
	}
	// JSON is the same stored file, unpacked for a client that cannot.
	if w := mediaGet(s, "/v1/media/files/70.json", ""); w.Body.String() != `{"w":512}` {
		t.Fatalf("plain json: %s", w.Body)
	}
	r := httptest.NewRequest(http.MethodGet, "/v1/media/files/70.json", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Header().Get("Content-Encoding") != "gzip" || !bytes.Equal(w.Body.Bytes(), packed) {
		t.Fatalf("packed json: %v", w.Header())
	}
}

func TestMediaRefusesUnknownNamesAndTakedowns(t *testing.T) {
	s, _ := mediaFixture(t)
	for _, path := range []string{
		"/v1/media/files/..%2Findex%2Fgifts.json", "/v1/media/files/99.tgs", "/v1/media/files/70.svg",
		"/v1/media/gifts/99/tgs", "/v1/media/gifts/7/exe", "/v1/media/traits/8/model/Missing/tgs",
		"/v1/media/traits/8/backdrop/Cozy%20Galaxy/tgs", "/v1/media/traits/8/model/Cozy%20Galaxy/image",
	} {
		if w := mediaGet(s, path, ""); w.Code != 404 {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
	if urls := s.media.traitMedia("8"); urls[[2]string{"model", "Cozy Galaxy"}].TGS != "/v1/media/files/81.tgs" {
		t.Fatalf("trait media: %v", urls)
	}
	if err := os.WriteFile(filepath.Join(s.media.dir, "blocked.txt"), []byte("70\n81\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if w := mediaGet(s, "/v1/media/files/70.tgs", ""); w.Code != 404 {
		t.Fatalf("takedown: %d", w.Code)
	}
	if list := mediaGet(s, "/v1/media/gifts", "operator-key"); !strings.Contains(list.Body.String(), `"gifts":[]`) || len(s.media.traitMedia("8")) != 0 {
		t.Fatalf("takedown list: %s", list.Body)
	}
}

func TestMediaHasItsOwnOpenLimit(t *testing.T) {
	s, _ := mediaFixture(t)
	limited := 0
	for range mediaBurst + 40 {
		if mediaGet(s, "/v1/media/files/70.webp", "").Code == 429 {
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("open media requests were never limited")
	}
}
