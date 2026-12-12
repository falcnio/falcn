package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lochin-app/lochin/libs/privacy"
)

const testCustodyToken = "test-token-0123456789abcdef0123456789"

func testBroker(t *testing.T) *privacy.Broker {
	t.Helper()
	var master [32]byte
	for i := range master {
		master[i] = byte(i + 7)
	}
	store, err := privacy.NewFileKeyStore(t.TempDir(), master)
	if err != nil {
		t.Fatal(err)
	}
	broker, err := privacy.NewBroker(store)
	if err != nil {
		t.Fatal(err)
	}
	return broker
}

func muxFor(s *server) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/protect", s.protect)
	mux.HandleFunc("POST /v1/project", s.project)
	mux.HandleFunc("POST /v1/session/protect", s.sessionProtect)
	mux.HandleFunc("POST /v1/session/project", s.sessionProject)
	mux.HandleFunc("POST /v1/forget", s.forget)
	return mux
}

func testServer(t *testing.T) (*server, http.Handler) {
	t.Helper()
	digest, err := tokenDigest(testCustodyToken)
	if err != nil {
		t.Fatal(err)
	}
	s := &server{broker: testBroker(t), token: digest, hasTok: true}
	return s, muxFor(s)
}

func call(handler http.Handler, path, body, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("X-Custody-Token", token)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func TestBrokerSidecarProtectProjectForget(t *testing.T) {
	_, handler := testServer(t)
	binding := `{"scope":"test-scope","subject_id":"123e4567-e89b-42d3-a456-426614174000"}`
	protectBody := `{"binding":` + binding + `,"identity":{"peer_kind":"user","peer_id":"8800001"}}`
	if w := call(handler, "/v1/protect", protectBody, ""); w.Code != 401 {
		t.Fatalf("unauthenticated protect: %d", w.Code)
	}
	w := call(handler, "/v1/protect", protectBody, testCustodyToken)
	if w.Code != 200 {
		t.Fatalf("protect: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "8800001") {
		t.Fatal("plaintext peer id in protect response")
	}
	envelope := bytes.NewBuffer(nil)
	envelope.Write(w.Body.Bytes())
	projectBody, _ := json.Marshal(map[string]any{
		"binding":  json.RawMessage(binding),
		"envelope": json.RawMessage(envelope.Bytes()),
		"policy":   "reveal",
	})
	w = call(handler, "/v1/project", string(projectBody), testCustodyToken)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "8800001") {
		t.Fatalf("reveal: %d %s", w.Code, w.Body.String())
	}
	projectBody, _ = json.Marshal(map[string]any{
		"binding":  json.RawMessage(binding),
		"envelope": json.RawMessage(envelope.Bytes()),
		"policy":   "redact",
	})
	w = call(handler, "/v1/project", string(projectBody), testCustodyToken)
	if w.Code != 200 || strings.Contains(w.Body.String(), "8800001") {
		t.Fatalf("redact leaked: %d %s", w.Code, w.Body.String())
	}
	w = call(handler, "/v1/forget", `{"binding":`+binding+`}`, testCustodyToken)
	if w.Code != 200 {
		t.Fatalf("forget: %d %s", w.Code, w.Body.String())
	}
	projectBody, _ = json.Marshal(map[string]any{
		"binding":  json.RawMessage(binding),
		"envelope": json.RawMessage(envelope.Bytes()),
		"policy":   "reveal",
	})
	w = call(handler, "/v1/project", string(projectBody), testCustodyToken)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"unavailable"`) {
		t.Fatalf("post-forget reveal: %d %s", w.Code, w.Body.String())
	}
}

func TestBrokerSidecarSessionProtectProjectForget(t *testing.T) {
	_, handler := testServer(t)
	binding := `{"scope":"telegram-session","subject_id":"123e4567-e89b-42d3-a456-426614174000"}`
	secret := "1synthetic-session-string-value"
	body := `{"binding":` + binding + `,"session_string":"` + secret + `"}`
	if w := call(handler, "/v1/session/protect", body, ""); w.Code != 401 {
		t.Fatalf("unauthenticated session protect: %d", w.Code)
	}
	// Session reveal requires the configured token, never just loopback.
	projectProbe := `{"binding":` + binding + `,"envelope":{}}`
	if w := call(handler, "/v1/session/project", projectProbe, ""); w.Code != 401 {
		t.Fatalf("unauthenticated session project: %d", w.Code)
	}
	if w := call(handler, "/v1/session/project", projectProbe, "wrong-token-wrong-token-wrong-tok"); w.Code != 401 {
		t.Fatalf("wrong-token session project: %d", w.Code)
	}
	w := call(handler, "/v1/session/protect", body, testCustodyToken)
	if w.Code != 200 || strings.Contains(w.Body.String(), secret) {
		t.Fatalf("session protect: %d %s", w.Code, w.Body.String())
	}
	envelope := w.Body.Bytes()
	projectBody, _ := json.Marshal(map[string]any{
		"binding":  json.RawMessage(binding),
		"envelope": json.RawMessage(envelope),
	})
	w = call(handler, "/v1/session/project", string(projectBody), testCustodyToken)
	if w.Code != 200 || !strings.Contains(w.Body.String(), secret) {
		t.Fatalf("session project: %d %s", w.Code, w.Body.String())
	}
	// Wrong scope is rejected at the typed boundary.
	wrongScope := `{"scope":"test-scope","subject_id":"123e4567-e89b-42d3-a456-426614174000"}`
	wrongBody, _ := json.Marshal(map[string]any{
		"binding":        json.RawMessage(wrongScope),
		"session_string": secret,
	})
	if w := call(handler, "/v1/session/protect", string(wrongBody), testCustodyToken); w.Code != 503 {
		t.Fatalf("wrong-scope session protect: %d %s", w.Code, w.Body.String())
	}
	if w := call(handler, "/v1/forget", `{"binding":`+binding+`}`, testCustodyToken); w.Code != 200 {
		t.Fatalf("session forget: %d %s", w.Code, w.Body.String())
	}
	projectBody, _ = json.Marshal(map[string]any{
		"binding":  json.RawMessage(binding),
		"envelope": json.RawMessage(envelope),
	})
	if w := call(handler, "/v1/session/project", string(projectBody), testCustodyToken); w.Code != 503 {
		t.Fatalf("post-forget session project: %d %s", w.Code, w.Body.String())
	}
}

func TestBrokerLoopbackGuard(t *testing.T) {
	if isLoopback("0.0.0.0:8091") || isLoopback(":8091") || isLoopback("example.com:8091") {
		t.Fatal("non-loopback bind accepted")
	}
	if !isLoopback("127.0.0.1:8091") || !isLoopback("localhost:8091") || !isLoopback("[::1]:8091") {
		t.Fatal("loopback bind rejected")
	}
}

func TestValidateBindAddrPolicy(t *testing.T) {
	cases := []struct {
		name             string
		addr             string
		token            string
		allowNonLoopback bool
		wantOK           bool
		wantLoopback     bool
	}{
		// Loopback binds are unchanged by the opt-in.
		{name: "loopback ipv4 default", addr: "127.0.0.1:8091", token: testCustodyToken, wantOK: true, wantLoopback: true},
		{name: "loopback localhost default", addr: "localhost:8091", token: testCustodyToken, wantOK: true, wantLoopback: true},
		{name: "loopback ipv6 default", addr: "[::1]:8091", token: testCustodyToken, wantOK: true, wantLoopback: true},
		{name: "loopback with opt-in still loopback", addr: "127.0.0.1:8091", token: testCustodyToken, allowNonLoopback: true, wantOK: true, wantLoopback: true},
		// Non-loopback binds are refused by default.
		{name: "non-loopback refused default", addr: "10.0.0.5:8091", token: testCustodyToken, wantOK: false},
		{name: "wildcard ipv4 refused default", addr: "0.0.0.0:8091", token: testCustodyToken, wantOK: false},
		{name: "wildcard empty host refused default", addr: ":8091", token: testCustodyToken, wantOK: false},
		{name: "wildcard ipv6 refused default", addr: "[::]:8091", token: testCustodyToken, wantOK: false},
		// Non-loopback binds need opt-in on top of a valid token.
		{name: "non-loopback ok with opt-in and token", addr: "10.0.0.5:8091", token: testCustodyToken, allowNonLoopback: true, wantOK: true, wantLoopback: false},
		{name: "wildcard ipv4 ok with opt-in and token", addr: "0.0.0.0:8091", token: testCustodyToken, allowNonLoopback: true, wantOK: true, wantLoopback: false},
		{name: "wildcard empty host ok with opt-in and token", addr: ":8091", token: testCustodyToken, allowNonLoopback: true, wantOK: true, wantLoopback: false},
		{name: "wildcard ipv6 ok with opt-in and token", addr: "[::]:8091", token: testCustodyToken, allowNonLoopback: true, wantOK: true, wantLoopback: false},
		// Token gate first: opt-in never rescues a short/missing token,
		// even for a non-loopback bind, and loopback still needs a token.
		{name: "non-loopback refused opt-in short token", addr: "0.0.0.0:8091", token: "short", allowNonLoopback: true, wantOK: false},
		{name: "non-loopback refused opt-in missing token", addr: "10.0.0.5:8091", token: "", allowNonLoopback: true, wantOK: false},
		{name: "loopback refused missing token", addr: "127.0.0.1:8091", token: "", wantOK: false},
		{name: "loopback refused whitespace token", addr: "127.0.0.1:8091", token: " " + strings.Repeat("a", minCustodyTokenLen), wantOK: false},
		// Malformed or ambiguous addresses are always refused.
		{name: "malformed missing port", addr: "127.0.0.1", token: testCustodyToken, allowNonLoopback: true, wantOK: false},
		{name: "malformed empty addr", addr: "", token: testCustodyToken, allowNonLoopback: true, wantOK: false},
		{name: "malformed empty port", addr: "127.0.0.1:", token: testCustodyToken, allowNonLoopback: true, wantOK: false},
		{name: "malformed non-numeric port", addr: "127.0.0.1:abc", token: testCustodyToken, allowNonLoopback: true, wantOK: false},
		{name: "malformed zero port", addr: "127.0.0.1:0", token: testCustodyToken, allowNonLoopback: true, wantOK: false},
		{name: "malformed port too large", addr: "127.0.0.1:99999", token: testCustodyToken, allowNonLoopback: true, wantOK: false},
		{name: "malformed extra colon", addr: "127.0.0.1:8091:extra", token: testCustodyToken, allowNonLoopback: true, wantOK: false},
		{name: "hostname refused default", addr: "example.com:8091", token: testCustodyToken, wantOK: false},
		{name: "hostname refused even with opt-in", addr: "example.com:8091", token: testCustodyToken, allowNonLoopback: true, wantOK: false},
	}
	for _, tc := range cases {
		loopback, err := validateBindAddr(tc.addr, tc.token, tc.allowNonLoopback)
		if tc.wantOK && err != nil {
			t.Errorf("%s: unexpectedly refused: %v", tc.name, err)
			continue
		}
		if !tc.wantOK && err == nil {
			t.Errorf("%s: unexpectedly allowed (loopback=%v)", tc.name, loopback)
			continue
		}
		if tc.wantOK && loopback != tc.wantLoopback {
			t.Errorf("%s: loopback=%v, want %v", tc.name, loopback, tc.wantLoopback)
		}
	}
}

func TestCustodyTokenDigestRequiresStrongToken(t *testing.T) {
	for _, bad := range []string{
		"",
		"short",
		strings.Repeat("a", minCustodyTokenLen-1),
		" " + strings.Repeat("a", minCustodyTokenLen),
		strings.Repeat("a", minCustodyTokenLen) + " ",
	} {
		if _, err := tokenDigest(bad); err == nil {
			t.Fatalf("weak custody token accepted (length %d)", len(bad))
		}
	}
	if _, err := tokenDigest(strings.Repeat("a", minCustodyTokenLen)); err != nil {
		t.Fatal("minimum-length custody token rejected")
	}
	if _, err := tokenDigest(testCustodyToken); err != nil {
		t.Fatal("test custody token rejected")
	}
}

func TestBrokerFailClosedWithoutConfiguredToken(t *testing.T) {
	// A server with no token digest is a misconfiguration main must
	// never start; if one exists, every endpoint still rejects.
	s := &server{broker: testBroker(t)}
	handler := muxFor(s)
	binding := `{"scope":"telegram-session","subject_id":"123e4567-e89b-42d3-a456-426614174000"}`
	bodies := map[string]string{
		"/v1/protect":         `{"binding":` + binding + `,"identity":{"peer_kind":"user","peer_id":"8800001"}}`,
		"/v1/project":         `{"binding":` + binding + `,"envelope":{},"policy":"reveal"}`,
		"/v1/session/protect": `{"binding":` + binding + `,"session_string":"1synthetic-session-string-value"}`,
		"/v1/session/project": `{"binding":` + binding + `,"envelope":{}}`,
		"/v1/forget":          `{"binding":` + binding + `}`,
	}
	for path, body := range bodies {
		for _, tok := range []string{"", testCustodyToken, "wrong-token-wrong-token-wrong-tok"} {
			if w := call(handler, path, body, tok); w.Code != 401 {
				t.Fatalf("tokenless server %s token-len=%d: %d", path, len(tok), w.Code)
			}
		}
	}
}
