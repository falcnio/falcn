package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/falcnio/falcn/libs/money"
)

// What is read from Fragment is kept and served by our own API (ADR 0043).

// StoredName is a username or number as last seen on Fragment.
type StoredName struct {
	Username string        `json:"username,omitempty"`
	Number   string        `json:"number,omitempty"`
	Status   string        `json:"status"`
	Price    *money.Amount `json:"price,omitempty"`
	EndsAt   *time.Time    `json:"ends_at,omitempty"`
	SoldAt   *time.Time    `json:"sold_at,omitempty"`
	Resale   bool          `json:"resale,omitempty"`
	SeenAt   time.Time     `json:"seen_at"`
}

type StoredNames struct {
	Results []StoredName `json:"results"`
	Next    string       `json:"next,omitempty"`
}

// kind is username or number throughout.
type FragmentStore interface {
	// SaveNames keeps the rows of a search or market list.
	SaveNames(ctx context.Context, kind string, names []MarketName, seen time.Time) error
	// SavePage keeps a name's page and adds its entries to the history.
	SavePage(ctx context.Context, page FragmentPage) error
	// Page returns the last stored page with every entry seen, or ErrNotFound.
	Page(ctx context.Context, kind, value string) (FragmentPage, error)
	// Stored lists names in order, after the given one.
	Stored(ctx context.Context, kind, status, after string, limit int) ([]StoredName, error)
	// NextDue is the name whose page most needs reading, or ErrNotFound.
	NextDue(ctx context.Context, now time.Time) (kind, value string, err error)
	// Tried records a failed read, so that one name cannot hold up the rest.
	Tried(ctx context.Context, kind, value string, at time.Time) error
	// SaveGift keeps a gift's page and adds its ownership changes to the history.
	SaveGift(ctx context.Context, gift FragmentGift) error
	// Gift returns the last stored page with every change seen, or ErrNotFound.
	Gift(ctx context.Context, slug string) (FragmentGift, error)
}

type DBFragmentStore struct{ db *sql.DB }

// NewDBFragmentStore fails until migration 018 is applied.
func NewDBFragmentStore(ctx context.Context, db *sql.DB) (*DBFragmentStore, error) {
	var ready bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('fragment_entries') IS NOT NULL`).Scan(&ready); err != nil {
		return nil, err
	}
	if !ready {
		return nil, errors.New("fragment tables are missing; apply migration 018")
	}
	return &DBFragmentStore{db: db}, nil
}

func minorUnits(amount *money.Amount) *string {
	if amount == nil {
		return nil
	}
	units := amount.MinorUnits()
	return &units
}

func gramAmount(units sql.NullString) *money.Amount {
	if !units.Valid {
		return nil
	}
	amount, err := money.FromMinor("GRAM", units.String)
	if err != nil {
		return nil
	}
	return &amount
}

func (s *DBFragmentStore) SaveNames(ctx context.Context, kind string, names []MarketName, seen time.Time) error {
	type row struct {
		Value  string     `json:"value"`
		Status string     `json:"status"`
		Price  *string    `json:"price"`
		EndsAt *time.Time `json:"ends_at"`
		SoldAt *time.Time `json:"sold_at"`
		Resale bool       `json:"resale"`
	}
	// One statement cannot change a row twice.
	rows, taken := []row{}, map[string]bool{}
	for _, name := range names {
		if !taken[name.value()] {
			taken[name.value()] = true
			rows = append(rows, row{name.value(), name.Status, minorUnits(name.Price), name.EndsAt, name.SoldAt, name.Resale})
		}
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO fragment_names (kind, value, status, price, ends_at, sold_at, resale, seen_at)
		SELECT $3::smallint, r.value, r.status, r.price, r.ends_at, r.sold_at, r.resale, $2::timestamptz
		FROM jsonb_to_recordset($1::jsonb) AS r(value text, status text, price numeric, ends_at timestamptz, sold_at timestamptz, resale boolean)
		ON CONFLICT (kind, value) DO UPDATE SET status = excluded.status, price = excluded.price, ends_at = excluded.ends_at,
			sold_at = excluded.sold_at, resale = excluded.resale, seen_at = excluded.seen_at
		WHERE fragment_names.seen_at <= excluded.seen_at`, string(encoded), seen, kindID(kind))
	return err
}

func (s *DBFragmentStore) SavePage(ctx context.Context, page FragmentPage) error {
	page.Stored = false
	kind, value := page.name()
	encoded, err := json.Marshal(page)
	if err != nil {
		return err
	}
	price := page.MinimumBid
	if page.AskingPrice != nil {
		price = page.AskingPrice
	}
	if page.SalePrice != nil {
		price = page.SalePrice
	}
	type row struct {
		History     int       `json:"history"`
		At          time.Time `json:"at"`
		Wallet      string    `json:"wallet"`
		Price       *string   `json:"price"`
		Transferred bool      `json:"transferred"`
		WalletName  *string   `json:"wallet_name"`
	}
	rows := []row{}
	for history, entries := range [][]FragmentEntry{page.Bids, page.Ownership, page.Offers} {
		for _, entry := range entries {
			next := row{History: history + 1, At: entry.At, Price: minorUnits(entry.Price), Transferred: entry.Transferred}
			if entry.Wallet != nil {
				next.Wallet = entry.Wallet.Address
				if entry.Wallet.Name != "" {
					name := entry.Wallet.Name
					next.WalletName = &name
				}
			}
			rows = append(rows, next)
		}
	}
	entries, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO fragment_names (kind, value, status, price, ends_at, sold_at, seen_at, page, page_read_at)
		VALUES ($8, $1, $2, $3, $4, $5, $6, $7, $6)
		ON CONFLICT (kind, value) DO UPDATE SET status = excluded.status, price = excluded.price, ends_at = excluded.ends_at,
			sold_at = coalesce(excluded.sold_at, fragment_names.sold_at), seen_at = excluded.seen_at,
			page = excluded.page, page_read_at = excluded.page_read_at
		WHERE fragment_names.seen_at <= excluded.seen_at`,
		value, page.Status, minorUnits(price), page.EndsAt, page.PurchasedAt, page.ObservedAt, string(encoded), kindID(kind)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO fragment_entries (kind, value, history, at, wallet, price, transferred, wallet_name, first_seen_at)
		SELECT $4::smallint, $1::text, r.history, r.at, r.wallet, r.price, r.transferred, r.wallet_name, $3::timestamptz
		FROM jsonb_to_recordset($2::jsonb) AS r(history smallint, at timestamptz, wallet text, price numeric, transferred boolean, wallet_name text)
		ON CONFLICT DO NOTHING`, value, string(entries), page.ObservedAt, kindID(kind)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *DBFragmentStore) Page(ctx context.Context, kind, value string) (FragmentPage, error) {
	var encoded []byte
	err := s.db.QueryRowContext(ctx, `SELECT page FROM fragment_names WHERE kind = $2 AND value = $1 AND page IS NOT NULL`, value, kindID(kind)).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return FragmentPage{}, ErrNotFound
	}
	if err != nil {
		return FragmentPage{}, err
	}
	var page FragmentPage
	if err := json.Unmarshal(encoded, &page); err != nil {
		return FragmentPage{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT history, at, wallet, price::text, transferred, wallet_name
		FROM fragment_entries WHERE kind = $2 AND value = $1 ORDER BY at DESC, price DESC NULLS LAST LIMIT 1000`, value, kindID(kind))
	if err != nil {
		return FragmentPage{}, err
	}
	defer rows.Close()
	page.Bids, page.Ownership, page.Offers = []FragmentEntry{}, []FragmentEntry{}, []FragmentEntry{}
	for rows.Next() {
		var history int
		var entry FragmentEntry
		var wallet string
		var price, name sql.NullString
		if err := rows.Scan(&history, &entry.At, &wallet, &price, &entry.Transferred, &name); err != nil {
			return FragmentPage{}, err
		}
		entry.At, entry.Price = entry.At.UTC(), gramAmount(price)
		if wallet != "" {
			entry.Wallet = &FragmentWallet{Address: wallet, Name: name.String}
		}
		switch history {
		case 1:
			page.Bids = append(page.Bids, entry)
		case 2:
			page.Ownership = append(page.Ownership, entry)
		default:
			page.Offers = append(page.Offers, entry)
		}
	}
	return page, rows.Err()
}

func (s *DBFragmentStore) Stored(ctx context.Context, kind, status, after string, limit int) ([]StoredName, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT value, status, price::text, ends_at, sold_at, resale, seen_at FROM fragment_names
		WHERE kind = $4 AND ($1 = '' OR status = $1) AND value > $2 ORDER BY value LIMIT $3`, status, after, limit, kindID(kind))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names := []StoredName{}
	for rows.Next() {
		var name StoredName
		var price sql.NullString
		var ends, sold sql.NullTime
		var value string
		if err := rows.Scan(&value, &name.Status, &price, &ends, &sold, &name.Resale, &name.SeenAt); err != nil {
			return nil, err
		}
		if kind == "number" {
			name.Number = value
		} else {
			name.Username = value
		}
		name.Price, name.SeenAt = gramAmount(price), name.SeenAt.UTC()
		if ends.Valid {
			at := ends.Time.UTC()
			name.EndsAt = &at
		}
		if sold.Valid {
			at := sold.Time.UTC()
			name.SoldAt = &at
		}
		names = append(names, name)
	}
	return names, rows.Err()
}

// NextDue puts auctions about to end first, then auctions not read for a while,
// then sales and offers never read. An auction ending within a day is read
// every half hour, a longer one every six hours.
func (s *DBFragmentStore) NextDue(ctx context.Context, now time.Time) (string, string, error) {
	var kind int
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT kind, value FROM fragment_names
		WHERE kind IN (1, 2) AND status IN ('auction','for_sale','sold') AND (
			page_read_at IS NULL
			OR (status = 'auction' AND page_read_at < $1::timestamptz - interval '6 hours')
			OR (status = 'auction' AND ends_at < $1::timestamptz + interval '1 day' AND page_read_at < $1::timestamptz - interval '30 minutes')
			OR (status = 'auction' AND ends_at < $1::timestamptz + interval '1 hour' AND page_read_at < $1::timestamptz - interval '5 minutes')
			OR (status = 'sold' AND page_read_at < sold_at))
		ORDER BY coalesce(status = 'auction' AND ends_at < $1::timestamptz + interval '1 hour', false) DESC,
			(status = 'auction') DESC, page_read_at NULLS FIRST, seen_at DESC
		LIMIT 1`, now).Scan(&kind, &value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", ErrNotFound
	}
	if kind == 2 {
		return "number", value, err
	}
	return "username", value, err
}

func (s *DBFragmentStore) Tried(ctx context.Context, kind, value string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE fragment_names SET page_read_at = $2 WHERE kind = $3 AND value = $1`, value, at, kindID(kind))
	return err
}

// SaveGift needs migration 019; without it gift pages are read and not kept.
func (s *DBFragmentStore) SaveGift(ctx context.Context, gift FragmentGift) error {
	gift.Stored = false
	encoded, err := json.Marshal(gift)
	if err != nil {
		return err
	}
	type row struct {
		At          time.Time `json:"at"`
		Position    int       `json:"position"`
		Wallet      string    `json:"wallet"`
		WalletName  *string   `json:"wallet_name"`
		Price       *string   `json:"price"`
		Minted      bool      `json:"minted"`
		Transferred bool      `json:"transferred"`
	}
	rows := []row{}
	for i, entry := range gift.Ownership {
		next := row{At: entry.At, Price: minorUnits(entry.Price), Minted: entry.Minted, Transferred: entry.Transferred}
		// Changes of one second keep the order the page gave them.
		if i > 0 && entry.At.Equal(rows[i-1].At) {
			next.Position = rows[i-1].Position + 1
		}
		if entry.Wallet != nil {
			next.Wallet = entry.Wallet.Address
			if entry.Wallet.Name != "" {
				name := entry.Wallet.Name
				next.WalletName = &name
			}
		}
		rows = append(rows, next)
	}
	entries, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A later page may no longer show the mint: what was read of it stays.
	if _, err := tx.ExecContext(ctx, `INSERT INTO fragment_gifts (slug, page, read_at) VALUES ($1, $2, $3)
		ON CONFLICT (slug) DO UPDATE SET read_at = excluded.read_at, page = CASE
			WHEN fragment_gifts.page ? 'minted_at' AND NOT excluded.page ? 'minted_at'
			THEN excluded.page || jsonb_build_object('minted_at', fragment_gifts.page->'minted_at')
			ELSE excluded.page END
		WHERE fragment_gifts.read_at <= excluded.read_at`, gift.Slug, string(encoded), gift.ObservedAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO fragment_gift_entries (slug, at, position, wallet, wallet_name, price, minted, transferred, first_seen_at)
		SELECT $1::text, r.at, r.position, r.wallet, r.wallet_name, r.price, r.minted, r.transferred, $3::timestamptz
		FROM jsonb_to_recordset($2::jsonb) AS r(at timestamptz, position smallint, wallet text, wallet_name text, price numeric, minted boolean, transferred boolean)
		ON CONFLICT DO NOTHING`, gift.Slug, string(entries), gift.ObservedAt); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *DBFragmentStore) Gift(ctx context.Context, slug string) (FragmentGift, error) {
	var encoded []byte
	err := s.db.QueryRowContext(ctx, `SELECT page FROM fragment_gifts WHERE slug = $1`, slug).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return FragmentGift{}, ErrNotFound
	}
	if err != nil {
		return FragmentGift{}, err
	}
	var gift FragmentGift
	if err := json.Unmarshal(encoded, &gift); err != nil {
		return FragmentGift{}, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT at, wallet, wallet_name, price::text, minted, transferred
		FROM fragment_gift_entries WHERE slug = $1 ORDER BY at DESC, position LIMIT 1000`, slug)
	if err != nil {
		return FragmentGift{}, err
	}
	defer rows.Close()
	gift.Ownership = []FragmentEntry{}
	for rows.Next() {
		var entry FragmentEntry
		var wallet string
		var price, name sql.NullString
		if err := rows.Scan(&entry.At, &wallet, &name, &price, &entry.Minted, &entry.Transferred); err != nil {
			return FragmentGift{}, err
		}
		entry.At, entry.Price = entry.At.UTC(), gramAmount(price)
		if wallet != "" {
			entry.Wallet = &FragmentWallet{Address: wallet, Name: name.String}
		}
		gift.Ownership = append(gift.Ownership, entry)
	}
	return gift, rows.Err()
}

func (s *Server) storedNames(w http.ResponseWriter, r *http.Request) {
	kind := "username"
	if strings.HasPrefix(r.URL.Path, "/v1/numbers") {
		kind = "number"
	}
	values := r.URL.Query()
	status := values.Get("status")
	switch {
	case status == "" || status == "auction" || status == "for_sale" || status == "sold":
	case kind == "username" && (status == "available" || status == "taken" || status == "unavailable"):
	default:
		s.problem(w, 400, "VALIDATION_FAILED", "Unknown status.")
		return
	}
	limit := 100
	if raw := values.Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 500 {
			s.problem(w, 400, "VALIDATION_FAILED", "limit must be between 1 and 500.")
			return
		}
		limit = parsed
	}
	after := values.Get("after")
	if len(after) > 32 {
		s.problem(w, 400, "VALIDATION_FAILED", "after is the next value of the previous page.")
		return
	}
	if s.options.Fragment == nil || s.options.Fragment.Store == nil || len(s.keyDigests) == 0 {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Stored names are unavailable.")
		return
	}
	ctx, cancel := dbQueryCtx(r.Context())
	defer cancel()
	names, err := s.options.Fragment.Store.Stored(ctx, kind, status, after, limit+1)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Stored names are unavailable.")
		return
	}
	page := StoredNames{Results: names}
	if len(names) > limit {
		page.Results, page.Next = names[:limit], names[limit-1].Username+names[limit-1].Number
	}
	s.json(w, 200, page)
}
