// Command broker is the authenticated custody sidecar (ADR 0038): the only
// process that holds key material. It binds loopback by default, stores
// wrapped per-subject DEKs on disk, and exposes typed protect/project/
// forget operations for the owner-identity boundary. Workers never see
// keys. Startup fails closed without a LOCHIN_CUSTODY_TOKEN of at least
// 32 characters; every endpoint, including session reveal, requires it.
// A non-loopback bind is refused unless the operator explicitly opts in
// with LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1 on top of the token gate
// (see validateBindAddr); loopback binds are unchanged.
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
	"strconv"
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

// minCustodyTokenLen is the minimum LOCHIN_CUSTODY_TOKEN length. The
// broker refuses to start with a missing or weaker token.
const minCustodyTokenLen = 32

func tokenDigest(value string) ([32]byte, error) {
	var digest [32]byte
	if len(value) < minCustodyTokenLen || strings.TrimSpace(value) != value {
		return digest, errors.New("custody token must be at least 32 characters with no surrounding whitespace")
	}
	return sha256.Sum256([]byte(value)), nil
}

// authorized fails closed: a server without a configured token digest
// (misconfiguration; main refuses to start one) rejects every request.
func (s *server) authorized(r *http.Request) bool {
	if s == nil || !s.hasTok {
		return false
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

type sessionProtectRequest struct {
	Binding       bindingWire `json:"binding"`
	SessionString string      `json:"session_string"`
}

type sessionProjectRequest struct {
	Binding  bindingWire     `json:"binding"`
	Envelope json.RawMessage `json:"envelope"`
}

func (s *server) sessionProtect(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeProblem(w, 401, "UNAUTHORIZED")
		return
	}
	var req sessionProtectRequest
	if !decodeStrict(w, r, &req, []string{"binding", "session_string"}, nil) {
		return
	}
	secret, err := privacy.NewTelegramSessionSecret(req.SessionString)
	if err != nil {
		writeProblem(w, 400, "VALIDATION_FAILED")
		return
	}
	envelope, err := s.broker.ProtectTelegramSession(r.Context(), req.Binding.binding(), secret)
	if err != nil {
		writeProblem(w, 503, "UNAVAILABLE")
		return
	}
	writeJSON(w, 200, envelope)
}

func (s *server) sessionProject(w http.ResponseWriter, r *http.Request) {
	if !s.authorized(r) {
		writeProblem(w, 401, "UNAUTHORIZED")
		return
	}
	var req sessionProjectRequest
	if !decodeStrict(w, r, &req, []string{"binding", "envelope"}, nil) {
		return
	}
	var envelope privacy.Envelope
	if err := json.Unmarshal(req.Envelope, &envelope); err != nil {
		writeProblem(w, 400, "VALIDATION_FAILED")
		return
	}
	secret, err := s.broker.ProjectTelegramSession(r.Context(), req.Binding.binding(), envelope)
	if err != nil {
		writeProblem(w, 503, "UNAVAILABLE")
		return
	}
	// The session string crosses only this token-checked broker
	// boundary into the worker's memory. Never log it.
	writeJSON(w, 200, map[string]string{"session_string": secret.Reveal()})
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
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// allowNonLoopbackBindEnv is the explicit operator opt-in for a
// non-loopback bind. Only the exact value "1" enables it; anything
// else (unset, "0", "true") leaves the default refusal in place.
const allowNonLoopbackBindEnv = "LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND"

// validateBindAddr is the pure broker bind policy. It returns whether
// addr is a loopback bind. Checks run in startup order:
//
//  1. Token gate first (existing startup order): token must satisfy
//     tokenDigest (>=32 chars, no surrounding whitespace), whether or
//     not the bind is loopback or the opt-in is set.
//  2. Unambiguous parse: addr must split into host:port with a decimal
//     port in 1-65535, and the host must be an IP literal, "localhost",
//     or empty (wildcard). A DNS hostname is refused even with the
//     opt-in: resolution could make it loopback or not, so it never
//     parses unambiguously.
//  3. Loopback binds (127.0.0.0/8, ::1, localhost) are always allowed.
//     Non-loopback binds — including wildcards ("", 0.0.0.0, ::) —
//     are refused by default and allowed only with allowNonLoopback.
func validateBindAddr(addr, token string, allowNonLoopback bool) (loopback bool, err error) {
	if _, err := tokenDigest(token); err != nil {
		return false, errors.New("custody broker requires a valid LOCHIN_CUSTODY_TOKEN (>=32 characters, no surrounding whitespace)")
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil || portStr == "" {
		return false, fmt.Errorf("malformed bind address %q", addr)
	}
	for _, r := range portStr {
		if r < '0' || r > '9' {
			return false, fmt.Errorf("malformed bind address %q: port must be decimal", addr)
		}
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return false, fmt.Errorf("malformed bind address %q: port out of range", addr)
	}
	if strings.EqualFold(host, "localhost") {
		return true, nil
	}
	if host == "" {
		// Wildcard bind (":port"): listens on every interface, so it
		// is non-loopback. It parses unambiguously and needs opt-in.
		if !allowNonLoopback {
			return false, errors.New("non-loopback bind refused without LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1")
		}
		return false, nil
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false, fmt.Errorf("ambiguous bind address %q: host must be an IP literal or localhost", addr)
	}
	if ip.IsLoopback() {
		return true, nil
	}
	if !allowNonLoopback {
		return false, errors.New("non-loopback bind refused without LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1")
	}
	return false, nil
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	keyFile := os.Getenv("LOCHIN_CUSTODY_KEY_FILE")
	dir := os.Getenv("LOCHIN_CUSTODY_DIR")
	addr := os.Getenv("LOCHIN_HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8091"
	}
	// Token gate first (unchanged startup order): a missing or weak
	// token exits 2 before any bind validation runs.
	tokenValue := os.Getenv("LOCHIN_CUSTODY_TOKEN")
	token, err := tokenDigest(tokenValue)
	if err != nil {
		fmt.Fprintln(os.Stderr, "custody broker requires LOCHIN_CUSTODY_TOKEN set to at least 32 characters (no surrounding whitespace)")
		os.Exit(2)
	}
	// Bind policy second: loopback by default; non-loopback only with
	// the explicit LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1 opt-in on
	// top of the token gate above.
	loopback, err := validateBindAddr(addr, tokenValue, os.Getenv(allowNonLoopbackBindEnv) == "1")
	if keyFile == "" || dir == "" || err != nil {
		fmt.Fprintln(os.Stderr, "custody broker requires LOCHIN_CUSTODY_KEY_FILE, LOCHIN_CUSTODY_DIR and a valid LOCHIN_HTTP_ADDR (loopback unless LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1)")
		os.Exit(2)
	}
	if !loopback {
		logger.Warn("custody broker binding non-loopback address", "addr", addr, "opt_in_env", allowNonLoopbackBindEnv)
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
	s := &server{broker: broker, token: token, hasTok: true, logger: logger}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/protect", s.protect)
	mux.HandleFunc("POST /v1/project", s.project)
	mux.HandleFunc("POST /v1/session/protect", s.sessionProtect)
	mux.HandleFunc("POST /v1/session/project", s.sessionProject)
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
