package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lochin-app/lochin/libs/privacy"
)

func testServer(t *testing.T) (*server, http.Handler) {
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
	s := &server{broker: broker, hasTok: true}
	s.token = sha256.Sum256([]byte("test-token"))
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/protect", s.protect)
	mux.HandleFunc("POST /v1/project", s.project)
	mux.HandleFunc("POST /v1/forget", s.forget)
	return s, mux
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
	w := call(handler, "/v1/protect", protectBody, "test-token")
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
	w = call(handler, "/v1/project", string(projectBody), "test-token")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "8800001") {
		t.Fatalf("reveal: %d %s", w.Code, w.Body.String())
	}
	projectBody, _ = json.Marshal(map[string]any{
		"binding":  json.RawMessage(binding),
		"envelope": json.RawMessage(envelope.Bytes()),
		"policy":   "redact",
	})
	w = call(handler, "/v1/project", string(projectBody), "test-token")
	if w.Code != 200 || strings.Contains(w.Body.String(), "8800001") {
		t.Fatalf("redact leaked: %d %s", w.Code, w.Body.String())
	}
	w = call(handler, "/v1/forget", `{"binding":`+binding+`}`, "test-token")
	if w.Code != 200 {
		t.Fatalf("forget: %d %s", w.Code, w.Body.String())
	}
	projectBody, _ = json.Marshal(map[string]any{
		"binding":  json.RawMessage(binding),
		"envelope": json.RawMessage(envelope.Bytes()),
		"policy":   "reveal",
	})
	w = call(handler, "/v1/project", string(projectBody), "test-token")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"state":"unavailable"`) {
		t.Fatalf("post-forget reveal: %d %s", w.Code, w.Body.String())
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
