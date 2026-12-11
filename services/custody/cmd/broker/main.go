// Command broker is the authenticated custody sidecar (ADR 0038): the only
// process that holds key material. It binds loopback only, stores wrapped
// per-subject DEKs on disk, and exposes typed protect/project/forget
// operations for the owner-identity boundary. Workers never see keys.
package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/lochin-app/lochin/libs/privacy"
	"github.com/lochin-app/lochin/libs/sources"
)

type bindingWire struct {
	Scope     string `json:"scope"`
	SubjectID string `json:"subject_id"`
}

func (w bindingWire) binding() privacy.Binding {
	return privacy.Binding{Scope: w.Scope, SubjectID: w.SubjectID}
}

type protectRequest struct {
	Binding  bindingWire `json:"binding"`
	Identity struct {
		PeerKind    string  `json:"peer_kind"`
		PeerID      string  `json:"peer_id"`
		DisplayName *string `json:"display_name"`
	} `json:"identity"`
}

type projectRequest struct {
	Binding  bindingWire     `json:"binding"`
	Envelope json.RawMessage `json:"envelope"`
	Policy   string          `json:"policy"`
}

type forgetRequest struct {
	Binding bindingWire `json:"binding"`
}

type server struct {
	broker *privacy.Broker
	token  [32]byte
	hasTok bool
	logger *slog.Logger
}

func (s *server) authorized(r *http.Request) bool {
	if !s.hasTok {
		return true
	}
	digest := sha256.Sum256([]byte(r.Header.Get("X-Custody-Token")))
	return subtle.ConstantTimeCompare(digest[:], s.token[:]) == 1
}

func writeProblem(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func decodeStrict(w http.ResponseWriter, r *http.Request, out any, required, optional []string) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64*1024))
	if err != nil || sources.DecodeObject(data, out, required, optional) != nil {
		writeProblem(w, 400, "VALIDATION_FAILED")
		return false
	}
	return true
}

func (s *server) protect(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeProblem(w, 401, "UNAUTHORIZED")
		return
	}
	var req protectRequest
	if !decodeStrict(w, r, &req, []string{"binding", "identity"}, nil) {
		return
	}
	identity, err := privacy.NewOwnerIdentity(req.Identity.PeerKind, req.Identity.PeerID, req.Identity.DisplayName)
	if err != nil {
		writeProblem(w, 400, "VALIDATION_FAILED")
		return
	}
	envelope, err := s.broker.Protect(r.Context(), req.Binding.binding(), identity)
	if err != nil {
		writeProblem(w, 503, "UNAVAILABLE")
		return
	}
	writeJSON(w, 200, envelope)
}

func (s *server) project(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeProblem(w, 401, "UNAUTHORIZED")
		return
	}
	var req projectRequest
	if !decodeStrict(w, r, &req, []string{"binding", "envelope", "policy"}, nil) {
		return
	}
	var envelope privacy.Envelope
	if err := json.Unmarshal(req.Envelope, &envelope); err != nil {
		writeProblem(w, 400, "VALIDATION_FAILED")
		return
	}
	var policy privacy.Disclosure
	switch req.Policy {
	case "redact":
		policy = privacy.RedactPersonal
	case "reveal":
		policy = privacy.RevealApprovedPublic
	default:
		writeProblem(w, 400, "VALIDATION_FAILED")
		return
	}
	view, err := s.broker.ProjectOwner(r.Context(), req.Binding.binding(), envelope, policy)
	if err != nil {
		writeProblem(w, 503, "UNAVAILABLE")
		return
	}
	writeJSON(w, 200, view)
}

func (s *server) forget(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeProblem(w, 401, "UNAUTHORIZED")
		return
	}
	var req forgetRequest
	if !decodeStrict(w, r, &req, []string{"binding"}, nil) {
		return
	}
	if err := s.broker.Forget(r.Context(), req.Binding.binding()); err != nil {
		writeProblem(w, 503, "UNAVAILABLE")
		return
	}
	writeJSON(w, 200, map[string]bool{"forgotten": true})
}

func loadMasterKey(path string) ([32]byte, error) {
	var master [32]byte
	data, err := os.ReadFile(path)
	if err != nil {
		return master, err
	}
	text := strings.TrimSpace(string(data))
	if decoded, err := hex.DecodeString(text); err == nil && len(decoded) == 32 {
		copy(master[:], decoded)
		return master, nil
	}
	if len(text) == 32 {
		copy(master[:], text)
		return master, nil
	}
	return master, errors.New("master key file must contain 32 raw bytes or 64 hex chars")
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	keyFile := os.Getenv("LOCHIN_CUSTODY_KEY_FILE")
	dir := os.Getenv("LOCHIN_CUSTODY_DIR")
	addr := os.Getenv("LOCHIN_HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8091"
	}
	if keyFile == "" || dir == "" || !isLoopback(addr) {
		fmt.Fprintln(os.Stderr, "custody broker requires LOCHIN_CUSTODY_KEY_FILE, LOCHIN_CUSTODY_DIR and a loopback LOCHIN_HTTP_ADDR")
		os.Exit(2)
	}
	master, err := loadMasterKey(keyFile)
	if err != nil {
		logger.Error("custody master key unavailable")
		os.Exit(1)
	}
	store, err := privacy.NewFileKeyStore(dir, master)
	if err != nil {
		logger.Error("custody store unavailable")
		os.Exit(1)
	}
	broker, err := privacy.NewBroker(store)
	if err != nil {
		logger.Error("custody broker unavailable")
		os.Exit(1)
	}
	s := &server{broker: broker, logger: logger}
	if token := os.Getenv("LOCHIN_CUSTODY_TOKEN"); token != "" {
		s.token = sha256.Sum256([]byte(token))
		s.hasTok = true
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/protect", s.protect)
	mux.HandleFunc("POST /v1/project", s.project)
	mux.HandleFunc("POST /v1/forget", s.forget)
	server := &http.Server{
		Addr: addr, Handler: mux,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	logger.Info("custody broker starting", "addr", addr, "auth", s.hasTok)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("custody broker failed")
		os.Exit(1)
	}
}
