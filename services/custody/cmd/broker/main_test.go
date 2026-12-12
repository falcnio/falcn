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
