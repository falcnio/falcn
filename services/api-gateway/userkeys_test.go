package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type memoryKeys struct {
	mu    sync.Mutex
	keys  map[[32]byte]APIKey
	usage map[string]int64
	next  int
}

func (m *memoryKeys) Create(_ context.Context, owner, name, prefix string, digest [32]byte) (APIKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	active := 0
	for _, key := range m.keys {
		if key.Owner == owner {
			active++
		}
	}
	if active >= keysPerOwner {
		return APIKey{}, errKeyLimit
	}
	m.next++
	key := APIKey{ID: strconv.Itoa(m.next), Owner: owner, Name: name, Prefix: prefix}
	m.keys[digest] = key
	return key, nil
}
func (m *memoryKeys) List(_ context.Context, owner string) ([]APIKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []APIKey{}
	for _, key := range m.keys {
		if key.Owner == owner {
			out = append(out, key)
		}
	}
	return out, nil
}
func (m *memoryKeys) Revoke(_ context.Context, owner, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for digest, key := range m.keys {
		if key.Owner == owner && key.ID == id {
			delete(m.keys, digest)
			return nil
		}
	}
	return ErrNotFound
}
func (m *memoryKeys) Lookup(_ context.Context, digest [32]byte) (APIKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if key, ok := m.keys[digest]; ok {
		return key, nil
	}
	return APIKey{}, ErrNotFound
}
func (m *memoryKeys) Usage(_ context.Context, owner string, _ time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.usage[owner], nil
}
func (m *memoryKeys) AddUsage(_ context.Context, owner string, _ time.Time, n int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.usage[owner] += n
	return nil
}

func TestUserKeysRoutesAndLimits(t *testing.T) {
	store := &memoryKeys{keys: map[[32]byte]APIKey{}, usage: map[string]int64{}}
	clock := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	server := New(Options{APIKeys: []string{"operator-key"}, Keys: store, RateBurst: 1000, Now: func() time.Time { return clock },
		UserLimits: UserLimits{PerSecond: 1, Burst: 20, PerDay: 40, LookupsPerHour: 1}})
	call := func(method, path, key, owner, body string) *httptest.ResponseRecorder {
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, reader)
		if key != "" {
			req.Header.Set("X-API-Key", key)
		}
		if owner != "" {
			req.Header.Set("Falcn-Owner", owner)
		}
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		return w
	}
	create := func() (string, string) {
		w := call("POST", "/v1/account/keys", "operator-key", "github:42", `{"name":"bot"}`)
		if w.Code != 201 {
			t.Fatalf("create: %d %s", w.Code, w.Body)
		}
		var made struct {
			Secret string `json:"secret"`
			Key    APIKey `json:"key"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &made); err != nil || !strings.HasPrefix(made.Secret, "falcn_") || len(made.Secret) < 40 {
			t.Fatalf("secret: %q %v", made.Secret, err)
		}
		if !strings.HasPrefix(made.Secret, made.Key.Prefix) || strings.Contains(w.Body.String(), "key_hash") {
			t.Fatalf("key view: %s", w.Body)
		}
		return made.Secret, made.Key.ID
	}
	secret, id := create()

	if w := call("GET", "/v1/status", secret, "", ""); w.Code != 200 || w.Header().Get("Falcn-Quota-Remaining") != "39" {
		t.Fatalf("user status: %d %q", w.Code, w.Header().Get("Falcn-Quota-Remaining"))
	}
	for _, denied := range [][2]string{{"GET", "/v1/account/keys"}, {"GET", "/metrics"}, {"POST", "/v1/items:refreshTelegram"}, {"POST", "/v1/account/keys"}} {
		if w := call(denied[0], denied[1], secret, "github:42", ""); w.Code != 403 {
			t.Fatalf("%v: %d", denied, w.Code)
		}
	}
	if w := call("GET", "/v1/status", "falcn_wrong", "", ""); w.Code != 401 {
		t.Fatalf("unknown key: %d", w.Code)
	}
	// One live lookup an hour; the refused one costs nothing.
	if w := call("GET", "/v1/usernames:unowned?q=abcd", secret, "", ""); w.Code == 429 {
		t.Fatalf("first lookup refused: %s", w.Body)
	}
	if w := call("GET", "/v1/usernames/abcd/purchase", secret, "", ""); w.Code != 429 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("second lookup: %d", w.Code)
	}
	// Burst 20 minus 1 and 10: nine left, so a second search must wait.
	if w := call("POST", "/v1/items:search", secret, "", "{}"); w.Code == 429 {
		t.Fatalf("search refused early: %s", w.Body)
	}
	if w := call("POST", "/v1/items:search", secret, "", "{}"); w.Code != 429 {
		t.Fatalf("burst not enforced: %d", w.Code)
	}
	clock = clock.Add(time.Minute)
	// 16 of 40 units used; a second key shares the same account quota.
	other, _ := create()
	for i := 0; i < 4; i++ {
		clock = clock.Add(10 * time.Second)
		if w := call("POST", "/v1/items:search", other, "", "{}"); w.Code == 429 {
			t.Fatalf("search %d refused: %s", i, w.Body)
		}
	}
	clock = clock.Add(time.Minute)
	if w := call("POST", "/v1/items:search", secret, "", "{}"); w.Code != 429 || !strings.Contains(w.Body.String(), "QUOTA_EXCEEDED") {
		t.Fatalf("daily quota: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/v1/account/keys", "operator-key", "github:42", ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"used_today":36`) {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	create()
	if w := call("POST", "/v1/account/keys", "operator-key", "github:42", `{"name":"fourth"}`); w.Code != 409 {
		t.Fatalf("key limit: %d", w.Code)
	}
	for _, bad := range []struct {
		owner, body string
	}{{"", `{"name":"x"}`}, {"someone", `{"name":"x"}`}, {"github:42", `{"name":""}`}, {"github:42", `{"name":"x","extra":1}`}} {
		if w := call("POST", "/v1/account/keys", "operator-key", bad.owner, bad.body); w.Code != 400 {
			t.Fatalf("bad %+v: %d", bad, w.Code)
		}
	}
	// Another account cannot delete the key; its owner can, and it stops at once.
	if w := call("DELETE", "/v1/account/keys/"+id, "operator-key", "github:7", ""); w.Code != 404 {
		t.Fatalf("foreign delete: %d", w.Code)
	}
	if w := call("DELETE", "/v1/account/keys/"+id, "operator-key", "github:42", ""); w.Code != 204 {
		t.Fatalf("delete: %d", w.Code)
	}
	clock = clock.Add(24 * time.Hour)
	if w := call("GET", "/v1/status", secret, "", ""); w.Code != 401 {
		t.Fatalf("deleted key still works: %d", w.Code)
	}
	if w := call("GET", "/v1/status", other, "", ""); w.Code != http.StatusOK {
		t.Fatalf("new day: %d %s", w.Code, w.Body)
	}
}

func TestOnlyListedRoutesAreOpenToUserKeys(t *testing.T) {
	for _, path := range []string{"/v1/collections", "/v1/collections:grid", "/v1/collections/x/attributes", "/v1/items/A-1", "/v1/items/A-1/history", "/v1/usernames/a/purchase", "/v1/usernames/abcd/fragment", "/v1/numbers", "/v1/usernames:unowned", "/v1/usernames:search", "/v1/usernames:stored", "/v1/numbers:search", "/v1/numbers:stored", "/v1/numbers/8888888/fragment", "/v1/fx", "/v1/coverage"} {
		if !userRoute("GET", path) {
			t.Errorf("%s should be open", path)
		}
	}
	for _, c := range [][2]string{{"GET", "/metrics"}, {"GET", "/v1/account/keys"}, {"POST", "/v1/items:refreshTelegram"}, {"DELETE", "/v1/items"}, {"GET", "/v1/items/a/b/c"}, {"POST", "/v1/items"}} {
		if userRoute(c[0], c[1]) {
			t.Errorf("%v should be closed", c)
		}
	}
}
