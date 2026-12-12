package gateway

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/lochin-app/lochin/libs/ids"
	"github.com/lochin-app/lochin/libs/money"
)

// Read-only usernames/+888 numbers (plan Phase 1: read-only v0). Values are
// normalized with the same identifier rules as ingestion; invalid shapes
// are 400, unknown values 404, and no database means honest 503.

type NameDetail struct {
	Kind          string        `json:"kind"`
	Value         string        `json:"value"`
	State         string        `json:"state"`
	NFTAddress    *string       `json:"nft_address"`
	OwnerWallet   *string       `json:"owner_wallet"`
	Price         *money.Amount `json:"price"`
	AuctionEndsAt *time.Time    `json:"auction_ends_at"`
	Seq           uint64        `json:"seq"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

type NamePage struct {
	Names      []NameDetail `json:"names"`
	NextCursor *string      `json:"next_cursor"`
}

// NameSource reads projected name state.
type NameSource interface {
	Ready(context.Context) error
	Name(context.Context, string, string) (NameDetail, error)
	Names(context.Context, string, *string, *string, int) (NamePage, error)
	IndexSeq(context.Context) (uint64, error)
}

func (s *Server) nameSource() (NameSource, bool) {
	if s.options.Names == nil {
		return nil, false
	}
	return s.options.Names, true
}

func (s *Server) nameDetail(w http.ResponseWriter, r *http.Request) {
	source, ok := s.nameSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Name projection is not connected.")
		return
	}
	kind := "username"
	raw := r.PathValue("username")
	if raw == "" {
		kind = "number"
		raw = r.PathValue("number")
	}
	value, err := normalizeNameValue(kind, raw)
	if err != nil {
		s.problem(w, 400, "VALIDATION_FAILED", "Invalid name value.")
		return
	}
	detail, err := source.Name(r.Context(), kind, value)
	if errors.Is(err, ErrNotFound) {
		s.problem(w, 404, "NAME_NOT_FOUND", "Name not found.")
		return
	}
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Name projection is unavailable.")
		return
	}
	s.withNameSeq(w, r, source)
	s.json(w, 200, detail)
}

func (s *Server) namesList(w http.ResponseWriter, r *http.Request) {
	source, ok := s.nameSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Name projection is not connected.")
		return
	}
	kind := "username"
	if r.URL.Path == "/v1/numbers" {
		kind = "number"
	}
	values := r.URL.Query()
	for key := range values {
		if key != "state" && key != "limit" && key != "cursor" {
			s.problem(w, 400, "VALIDATION_FAILED", "Unsupported query parameter.")
			return
		}
	}
	state := values.Get("state")
	if state != "" {
		switch state {
		case "available", "auction", "for_sale", "owned", "assigned":
		default:
			s.problem(w, 400, "VALIDATION_FAILED", "Unknown state filter.")
			return
		}
	}
	limit := 50
	if raw := values.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 200 {
			s.problem(w, 400, "VALIDATION_FAILED", "limit must be between 1 and 200.")
			return
		}
		limit = parsed
	}
	var cursor *string
	if raw := values.Get("cursor"); raw != "" {
		decoded, err := base64.RawURLEncoding.DecodeString(raw)
		if err != nil {
			s.problem(w, 400, "VALIDATION_FAILED", "Invalid cursor.")
			return
		}
		text := string(decoded)
		cursor = &text
	}
	var statePtr *string
	if state != "" {
		statePtr = &state
	}
	page, err := source.Names(r.Context(), kind, statePtr, cursor, limit)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Name projection is unavailable.")
		return
	}
	s.withNameSeq(w, r, source)
	s.json(w, 200, page)
}

func normalizeNameValue(kind, raw string) (string, error) {
	if kind == "username" {
		return ids.Username(raw)
	}
	return ids.Number(raw)
}

func (s *Server) withNameSeq(w http.ResponseWriter, r *http.Request, source NameSource) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if seq, err := source.IndexSeq(ctx); err == nil {
		w.Header().Set("Lochin-Index-Seq", strconv.FormatUint(seq, 10))
	}
}

// DBNameSource reads the projected names table.
type DBNameSource struct {
	db *sql.DB
}

func NewDBNameSource(db *sql.DB) (*DBNameSource, error) {
	if db == nil {
		return nil, errors.New("name source requires a database")
	}
	configurePool(db)
	return &DBNameSource{db: db}, nil
}

func (s *DBNameSource) Ready(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("name projection unavailable")
	}
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		return err
	}
	return checkpointReady(ctx, s.db)
}

func (s *DBNameSource) IndexSeq(ctx context.Context) (uint64, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	var seq uint64
	err := s.db.QueryRowContext(ctx, `
		SELECT last_seq FROM projection_checkpoints
		WHERE projection='catalog-items' AND version=1 AND partition_key='all'`).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

func nullableString(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func kindID(kind string) int {
	if kind == "number" {
		return 2
	}
	return 1
}

func nameStateName(state int) string {
	switch state {
	case 1:
		return "available"
	case 2:
		return "auction"
	case 3:
		return "for_sale"
	case 5:
		return "assigned"
	default:
		return "owned"
	}
}

func nameStateNumber(state string) int {
	switch state {
	case "available":
		return 1
	case "auction":
		return 2
	case "for_sale":
		return 3
	case "assigned":
		return 5
	default:
		return 4
	}
}

const nameColumns = `kind, value, state, nft_address, owner_wallet, price_native::text, currency, auction_ends_at, last_seq, updated_at`

func scanName(scan func(...any) error) (NameDetail, error) {
	var kindInt, state int
	var value string
	var nft, wallet sql.NullString
	var priceText sql.NullString
	var currencyID sql.NullInt64
	var endsAt sql.NullTime
	var seq int64
	var updatedAt time.Time
	if err := scan(&kindInt, &value, &state, &nft, &wallet, &priceText, &currencyID, &endsAt, &seq, &updatedAt); err != nil {
		return NameDetail{}, err
	}
	detail := NameDetail{Kind: "username", Value: value, State: nameStateName(state), Seq: uint64(seq), UpdatedAt: updatedAt}
	if kindInt == 2 {
		detail.Kind = "number"
	}
	if nft.Valid {
		v := nft.String
		detail.NFTAddress = &v
	}
	if wallet.Valid {
		v := wallet.String
		detail.OwnerWallet = &v
	}
	if endsAt.Valid {
		v := endsAt.Time
		detail.AuctionEndsAt = &v
	}
	if priceText.Valid && currencyID.Valid {
		amount, err := money.FromMinor(currencyName(int(currencyID.Int64)), priceText.String)
		if err != nil {
			return NameDetail{}, err
		}
		detail.Price = &amount
	}
	return detail, nil
}

func (s *DBNameSource) Name(ctx context.Context, kind, value string) (NameDetail, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	row := s.db.QueryRowContext(ctx, `SELECT `+nameColumns+` FROM names WHERE kind=$1 AND value=$2`, kindID(kind), value)
	detail, err := scanName(row.Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return NameDetail{}, ErrNotFound
	}
	return detail, err
}

func (s *DBNameSource) Names(ctx context.Context, kind string, state, cursor *string, limit int) (NamePage, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	var stateID any
	if state != nil {
		stateID = nameStateNumber(*state)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+nameColumns+` FROM names
		WHERE kind=$1 AND ($2::int IS NULL OR state=$2) AND ($3::text IS NULL OR value>$3)
		ORDER BY value ASC LIMIT $4`, kindID(kind), stateID, nullableString(cursor), limit+1)
	if err != nil {
		return NamePage{}, err
	}
	defer rows.Close()
	page := NamePage{Names: []NameDetail{}}
	count := 0
	var lastValue string
	for rows.Next() {
		detail, err := scanName(rows.Scan)
		if err != nil {
			return NamePage{}, err
		}
		count++
		if count > limit {
			encoded := base64.RawURLEncoding.EncodeToString([]byte(lastValue))
			page.NextCursor = &encoded
			break
		}
		lastValue = detail.Value
		page.Names = append(page.Names, detail)
	}
	return page, rows.Err()
}
