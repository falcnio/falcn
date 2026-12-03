// Package fakes serves deterministic, synthetic Lochin observations. This HTTP
// protocol does not emulate MTProto or a TON provider's public REST API.
package fakes

import (
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

const DatasetID = "lochin-synthetic-v1"
const DatasetHeader = "Lochin-Fixture-Dataset"
const FaultHeader = "Lochin-Fixture-Fault"

//go:embed fixtures/*.json
var fixtures embed.FS

type Handler struct {
	kind      string
	provider  string
	catalog   sources.Catalog
	gifts     map[string]sources.Gift
	transfers []sources.Transfer
	mux       *http.ServeMux
}

func NewHandler(kind, provider string) (*Handler, error) {
	if kind != "telegram" && kind != "ton" {
		return nil, errors.New("fixture kind must be telegram or ton")
	}
	if provider == "" {
		provider = "telegram"
		if kind == "ton" {
			provider = "tonapi"
		}
	}
	meta := sources.Meta{SchemaVersion: 1, Source: kind, Provider: provider, ObservedAt: time.Date(2026, 12, 1, 0, 1, 0, 0, time.UTC)}
	if meta.Validate(meta.ObservedAt, kind) != nil {
		return nil, errors.New("invalid fixture provider")
	}
	h := &Handler{kind: kind, provider: provider, gifts: make(map[string]sources.Gift), mux: http.NewServeMux()}
	catalogJSON, _ := fixtures.ReadFile("fixtures/catalog.json")
	giftsJSON, _ := fixtures.ReadFile("fixtures/gifts.json")
	transfersJSON, _ := fixtures.ReadFile("fixtures/transfers.json")
	var gifts []sources.Gift
	if json.Unmarshal(catalogJSON, &h.catalog) != nil || h.catalog.Validate(meta.ObservedAt) != nil || json.Unmarshal(giftsJSON, &gifts) != nil || json.Unmarshal(transfersJSON, &h.transfers) != nil {
		return nil, sources.ErrInvalidObservation
	}
	for _, gift := range gifts {
		if gift.Validate(meta.ObservedAt) != nil {
			return nil, sources.ErrInvalidObservation
		}
		h.gifts[gift.Slug] = gift
	}
	for _, transfer := range h.transfers {
		if transfer.Validate(meta.ObservedAt) != nil {
			return nil, sources.ErrInvalidObservation
		}
	}
	h.mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, r *http.Request) {
		h.reply(w, 200, map[string]string{"fixture": DatasetID, "kind": h.kind, "status": "ok"})
	})
	h.mux.HandleFunc("GET /__fixtures/v1/catalog", h.catalogResponse)
	h.mux.HandleFunc("GET /__fixtures/v1/gifts/{slug}", h.giftResponse)
	h.mux.HandleFunc("GET /__fixtures/v1/transfers", h.transferResponse)
	h.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { h.problem(w, 404, sources.NotFound, 0) })
	return h, nil
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set(DatasetHeader, DatasetID)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) fault(w http.ResponseWriter, r *http.Request) bool {
	switch r.Header.Get(FaultHeader) {
	case "":
		return false
	case "flood_wait":
		h.problem(w, 429, sources.FloodWait, 2500)
	case "session_revoked":
		h.problem(w, 401, sources.SessionRevoked, 0)
	case "provider_outage":
		h.problem(w, 503, sources.Unavailable, 1000)
	case "malformed_payload":
		h.reply(w, 200, map[string]any{"fixture": DatasetID, "data": map[string]bool{"unsupported_required_shape": true}})
	default:
		h.problem(w, 400, sources.InvalidObservation, 0)
	}
	return true
}

func (h *Handler) catalogResponse(w http.ResponseWriter, r *http.Request) {
	if h.kind != "telegram" {
		h.problem(w, 404, sources.NotFound, 0)
		return
	}
	if h.fault(w, r) {
		return
	}
	catalog := h.catalog
	if r.URL.Query().Get("hash") == catalog.Hash {
		catalog.NotModified = true
		catalog.Collections = []sources.Collection{}
	}
	h.reply(w, 200, map[string]any{"fixture": DatasetID, "data": catalog})
}

func (h *Handler) giftResponse(w http.ResponseWriter, r *http.Request) {
	if h.kind != "telegram" {
		h.problem(w, 404, sources.NotFound, 0)
		return
	}
	if h.fault(w, r) {
		return
	}
	gift, exists := h.gifts[r.PathValue("slug")]
	if !exists {
		h.problem(w, 404, sources.NotFound, 0)
		return
	}
	h.reply(w, 200, map[string]any{"fixture": DatasetID, "data": gift})
}

func (h *Handler) transferResponse(w http.ResponseWriter, r *http.Request) {
	if h.kind != "ton" {
		h.problem(w, 404, sources.NotFound, 0)
		return
	}
	if h.fault(w, r) {
		return
	}
	limit := 2
	if value := r.URL.Query().Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > sources.MaxPageSize {
			h.problem(w, 400, sources.InvalidObservation, 0)
			return
		}
		limit = parsed
	}
	offset := 0
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(cursor)
		value := strings.TrimPrefix(string(decoded), DatasetID+":")
		parsed, parseErr := strconv.Atoi(value)
		if err != nil || parseErr != nil || string(decoded) != DatasetID+":"+strconv.Itoa(parsed) || parsed < 1 || parsed >= len(h.transfers) {
			h.problem(w, 400, sources.InvalidCursor, 0)
			return
		}
		offset = parsed
	}
	end := min(offset+limit, len(h.transfers))
	page := sources.TransferPage{Transfers: make([]sources.Transfer, 0, end-offset)}
	for _, transfer := range h.transfers[offset:end] {
		transfer.Provider = h.provider
		page.Transfers = append(page.Transfers, transfer)
	}
	if end < len(h.transfers) {
		next := base64.RawURLEncoding.EncodeToString([]byte(DatasetID + ":" + strconv.Itoa(end)))
		page.NextCursor = &next
	}
	h.reply(w, 200, map[string]any{"fixture": DatasetID, "data": page})
}

func (h *Handler) problem(w http.ResponseWriter, status int, code sources.ErrorCode, retry int64) {
	h.reply(w, status, map[string]any{"fixture": DatasetID, "error": sources.Error{Code: code, RetryAfterMS: retry}})
}

func (h *Handler) reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
