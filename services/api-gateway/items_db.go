package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/lib/pq"

	"github.com/falcnio/falcn/libs/freshness"
	"github.com/falcnio/falcn/libs/money"
)

// DBItemSource reads projected collections/items from PostgreSQL. It is the
// v0 backing store behind ItemSource; the Typesense adapter (ADR 0030
// stopgap) implements the same interface later without handler changes.
type DBItemSource struct {
	db  *sql.DB
	now func() time.Time
	// counts reuses exact search totals until the projection moves.
	counts countCache
}

// queryTimeout bounds every projected-state DB path (item, search, names,
// collections) independently of the HTTP server write timeout, so a slow
// projection query fails fast with an honest 503 instead of holding the
// handler until the socket times out.
const queryTimeout = 5 * time.Second

// Heavy aggregate reads get wider budgets: Search runs checkpoint, total,
// page and up to 8 facet queries inside one snapshot, and Collections/
// Items attach per-row listing/floor facts. Under projection load (the
// projector and bundle sinks writing the same Postgres) these legitimately
// exceed 5s; failing them fast made the web catalog/search unusable while
// small reads still succeeded. Detail, names, coverage and FX reads keep
// the tight queryTimeout above. These are ceilings, not targets: queries
// still return as soon as Postgres answers.
const (
	searchQueryTimeout = 20 * time.Second
	listQueryTimeout   = 15 * time.Second
)

func dbQueryCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, queryTimeout)
}

func dbSearchCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, searchQueryTimeout)
}

func dbListCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, listQueryTimeout)
}

// configurePool bounds the shared *sql.DB used by all gateway DB sources.
// Called by each source constructor with identical values (idempotent on
// the shared pool) and mirrored in cmd/gateway startup.
func configurePool(db *sql.DB) {
	if db == nil {
		return
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)
}

// dbQuerier is satisfied by both *sql.DB and *sql.Tx, letting read paths run
// either directly or inside a repeatable-read snapshot.
type dbQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func NewDBItemSource(db *sql.DB) (*DBItemSource, error) {
	if db == nil {
		return nil, errors.New("item source requires a database")
	}
	configurePool(db)
	return &DBItemSource{db: db, now: time.Now}, nil
}

func (s *DBItemSource) clock() time.Time {
	if s != nil && s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}

// checkpointReady reports whether a catalog-items projection checkpoint row
// exists. Ping alone would claim search readiness with the schema absent.
func checkpointReady(ctx context.Context, q dbQuerier) error {
	var ready bool
	err := q.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM projection_checkpoints
			WHERE projection='catalog-items' AND version=1 AND partition_key='all')`).Scan(&ready)
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("item projection checkpoint unavailable")
	}
	return nil
}

func (s *DBItemSource) Ready(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("item projection unavailable")
	}
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	if err := s.db.PingContext(ctx); err != nil {
		return err
	}
	return checkpointReady(ctx, s.db)
}

func (s *DBItemSource) IndexSeq(ctx context.Context) (uint64, error) {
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

func (s *DBItemSource) Collection(ctx context.Context, id string) (CollectionDetail, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	detail, err := s.collectionByID(ctx, s.db, id)
	if err != nil {
		return CollectionDetail{}, err
	}
	giftID, err := strconv.ParseInt(detail.GiftID, 10, 64)
	if err != nil {
		return CollectionDetail{}, err
	}
	if err := s.attachCollectionListings(ctx, giftID, &detail); err != nil {
		return CollectionDetail{}, err
	}
	return detail, nil
}

// collectionByID resolves the base collection row (without listings) through
// any querier, so search compilation can resolve collections inside its
// repeatable-read transaction.
func (s *DBItemSource) collectionByID(ctx context.Context, q dbQuerier, id string) (CollectionDetail, error) {
	var giftID int64
	var rowID, slugPrefix, title, tonCollection sql.NullString
	var issued, total sql.NullInt64
	err := q.QueryRowContext(ctx, `
		SELECT gift_id, id, slug_prefix, title, issued, total, ton_collection
		FROM collections
		WHERE id=$1 OR slug_prefix=$1 OR CAST(gift_id AS TEXT)=$1
		ORDER BY gift_id LIMIT 1`, id).Scan(&giftID, &rowID, &slugPrefix, &title, &issued, &total, &tonCollection)
	if errors.Is(err, sql.ErrNoRows) {
		return CollectionDetail{}, ErrNotFound
	}
	if err != nil {
		return CollectionDetail{}, err
	}
	return collectionDetail(giftID, rowID, slugPrefix, title, issued, total, tonCollection), nil
}

func marketName(id int) string {
	switch id {
	case 1:
		return "telegram"
	case 2:
		return "fragment"
	case 3:
		return "getgems"
	case 4:
		return "mrkt"
	case 5:
		return "portals"
	case 6:
		return "tonnel"
	default:
		return "unknown"
	}
}

func currencyName(id int) string {
	switch id {
	case 1:
		return "STARS"
	case 2:
		return "GRAM"
	default:
		return ""
	}
}

func currencyIDByName(name string) (int, bool) {
	switch name {
	case "STARS":
		return 1, true
	case "GRAM":
		return 2, true
	default:
		return 0, false
	}
}

// attachCollectionListings fills listed_count and per-currency floors
// (cheapest active listing per currency; absent currencies have no floor).
func (s *DBItemSource) attachCollectionListings(ctx context.Context, giftID int64, detail *CollectionDetail) error {
	counts, floors, err := s.batchCollectionListings(ctx, s.db, []int64{giftID})
	if err != nil {
		return err
	}
	applyCollectionListings(detail, counts[giftID], floors[giftID])
	return nil
}

func applyCollectionListings(detail *CollectionDetail, count int, floors []ListingFloor) {
	detail.ListedCount = count
	if floors == nil {
		floors = []ListingFloor{}
	}
	detail.Floors = floors
}

// batchCollectionListings returns listed counts and per-currency floors for
// many collections in two queries total (counts grouped by gift_id, floors
// via one window query partitioned by gift_id+currency), replacing the
// per-collection attach loop in Collections/BatchGet.
func (s *DBItemSource) batchCollectionListings(ctx context.Context, q dbQuerier, giftIDs []int64) (map[int64]int, map[int64][]ListingFloor, error) {
	counts := make(map[int64]int, len(giftIDs))
	floors := make(map[int64][]ListingFloor, len(giftIDs))
	if len(giftIDs) == 0 {
		return counts, floors, nil
	}
	countRows, err := q.QueryContext(ctx, `
		SELECT i.gift_id, count(DISTINCT i.item_id) FROM listings l JOIN items i ON i.item_id=l.item_id
		WHERE i.gift_id = ANY($1) AND l.status=1 GROUP BY i.gift_id`, pq.Array(giftIDs))
	if err != nil {
		return nil, nil, err
	}
	for countRows.Next() {
		var giftID int64
		var count int
		if err := countRows.Scan(&giftID, &count); err != nil {
			countRows.Close()
			return nil, nil, err
		}
		counts[giftID] = count
	}
	if err := countRows.Err(); err != nil {
		countRows.Close()
		return nil, nil, err
	}
	countRows.Close()

	floorRows, err := q.QueryContext(ctx, `
		SELECT gift_id, market, currency, price_text FROM (
			SELECT i.gift_id AS gift_id, l.market AS market, l.currency AS currency, l.price_native::text AS price_text,
				ROW_NUMBER() OVER (PARTITION BY i.gift_id, l.currency ORDER BY l.price_native ASC, l.market ASC) AS rn
			FROM listings l JOIN items i ON i.item_id=l.item_id
			WHERE i.gift_id = ANY($1) AND l.status=1 AND NOT l.is_stale
		) ranked WHERE rn=1 ORDER BY gift_id, currency`, pq.Array(giftIDs))
	if err != nil {
		return nil, nil, err
	}
	defer floorRows.Close()
	for floorRows.Next() {
		var giftID int64
		var market, currencyID int
		var priceText string
		if err := floorRows.Scan(&giftID, &market, &currencyID, &priceText); err != nil {
			return nil, nil, err
		}
		amount, err := money.FromMinor(currencyName(currencyID), priceText)
		if err != nil {
			return nil, nil, err
		}
		floors[giftID] = append(floors[giftID], ListingFloor{Market: marketName(market), Price: amount})
	}
	return counts, floors, floorRows.Err()
}

func collectionDetail(giftID int64, rowID, slugPrefix, title sql.NullString, issued, total sql.NullInt64, tonCollection sql.NullString) CollectionDetail {
	d := CollectionDetail{GiftID: fmt.Sprint(giftID)}
	if rowID.Valid && rowID.String != "" {
		d.ID = rowID.String
	} else {
		d.ID = fmt.Sprintf("gift-%d", giftID)
	}
	if slugPrefix.Valid {
		v := slugPrefix.String
		d.SlugPrefix = &v
	}
	if title.Valid {
		v := title.String
		d.Title = &v
	}
	if issued.Valid {
		v := uint32(issued.Int64)
		d.Issued = &v
	}
	if total.Valid {
		v := uint32(total.Int64)
		d.Total = &v
	}
	if tonCollection.Valid {
		v := tonCollection.String
		d.TONCollection = &v
	}
	return d
}

func (s *DBItemSource) Collections(ctx context.Context, cursorGiftID *int64, limit int) (CollectionPage, error) {
	return s.catalog(ctx, cursorGiftID, limit, "", false)
}

func (s *DBItemSource) catalog(ctx context.Context, cursorGiftID *int64, limit int, term string, listed bool) (CollectionPage, error) {
	ctx, cancel := dbListCtx(ctx)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `
		SELECT gift_id, id, slug_prefix, title, issued, total, ton_collection
		FROM collections c WHERE ($1::bigint IS NULL OR gift_id > $1)
		  AND ($3 = '' OR strpos(lower(title),lower($3)) > 0 OR strpos(lower(slug_prefix),lower($3)) > 0
		    OR strpos(lower(id),lower($3)) > 0 OR strpos(gift_id::text,$3) > 0)
		  AND (NOT $4 OR EXISTS (SELECT 1 FROM items i JOIN listings l ON l.item_id=i.item_id
		    WHERE i.gift_id=c.gift_id AND l.status=1))
		ORDER BY gift_id LIMIT $2`, nullableInt64(cursorGiftID), limit+1, term, listed)
	if err != nil {
		return CollectionPage{}, err
	}
	page := CollectionPage{Collections: []CollectionDetail{}}
	var giftIDs []int64
	var lastGiftID int64
	count := 0
	for rows.Next() {
		var giftID int64
		var rowID, slugPrefix, title, tonCollection sql.NullString
		var issued, total sql.NullInt64
		if err := rows.Scan(&giftID, &rowID, &slugPrefix, &title, &issued, &total, &tonCollection); err != nil {
			rows.Close()
			return CollectionPage{}, err
		}
		count++
		if count > limit {
			cursor := encodeCursor(lastGiftID, 1)
			page.NextCursor = &cursor
			break
		}
		lastGiftID = giftID
		giftIDs = append(giftIDs, giftID)
		page.Collections = append(page.Collections, collectionDetail(giftID, rowID, slugPrefix, title, issued, total, tonCollection))
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return CollectionPage{}, err
	}
	rows.Close()
	// One batched counts+floors pass for the whole page instead of two
	// queries per collection.
	counts, floors, err := s.batchCollectionListings(ctx, s.db, giftIDs)
	if err != nil {
		return CollectionPage{}, err
	}
	for i := range page.Collections {
		applyCollectionListings(&page.Collections[i], counts[giftIDs[i]], floors[giftIDs[i]])
	}
	return page, nil
}

// itemDetailFrom selects one projected item with its collection and
// attribute rows. Callers append the slug predicate ($1 equality for Item,
// ANY($1) for BatchGet) so both paths share scanItemDetailRow.
const itemDetailFrom = `
		SELECT i.item_id, i.gift_id, i.num, i.slug, i.state, i.owner_kind, i.owner_wallet,
			i.nft_address, i.crafted, i.has_theme, i.offer_min_stars::text, i.last_seq,
			i.checked_at, i.updated_at,
			c.id, c.slug_prefix, c.title, c.issued, c.total, c.ton_collection,
			ma.name, ma.rarity_permille, ma.rarity_tier, ma.doc_id, ma.empirical_permille,
			pa.name, pa.rarity_permille, pa.rarity_tier, pa.doc_id, pa.empirical_permille,
			ba.name, ba.rarity_permille, ba.rarity_tier, ba.backdrop_id, ba.colors, ba.empirical_permille,
			wl.label, wl.is_wallet, os.completed_at
		FROM items i
		JOIN collections c ON c.gift_id = i.gift_id
		JOIN attributes ma ON ma.attr_id = i.model_id
		JOIN attributes pa ON pa.attr_id = i.pattern_id
		JOIN attributes ba ON ba.attr_id = i.backdrop_id
		LEFT JOIN wallet_labels wl ON wl.wallet = i.owner_wallet
		LEFT JOIN owner_sweeps os ON os.gift_id = i.gift_id`

type itemScan struct {
	detail ItemDetail
	itemID int32
	giftID int64
}

func scanItemDetailRow(scan func(...any) error) (itemScan, error) {
	var detail ItemDetail
	var giftID int64
	var rowID, slugPrefix, title, tonCollection sql.NullString
	var issued, total sql.NullInt64
	var ownerWallet, nftAddress sql.NullString
	var offerMinStars sql.NullString
	var itemID int32
	var num int32
	var state, ownerKind int16
	var crafted, hasTheme bool
	var lastSeq int64
	var checkedAt, updatedAt time.Time
	var modelName, patternName, backdropName string
	var modelPermille, patternPermille, backdropPermille sql.NullInt64
	var modelTier, patternTier, backdropTier sql.NullInt64
	var modelDoc, patternDoc sql.NullInt64
	var backdropID sql.NullInt64
	var backdropColors []byte
	var modelEmpirical, patternEmpirical, backdropEmpirical sql.NullFloat64
	var walletLabel sql.NullString
	var isWallet sql.NullBool
	var sweptAt sql.NullTime
	err := scan(
		&itemID, &giftID, &num, &detail.Slug, &state, &ownerKind, &ownerWallet,
		&nftAddress, &crafted, &hasTheme, &offerMinStars, &lastSeq,
		&checkedAt, &updatedAt,
		&rowID, &slugPrefix, &title, &issued, &total, &tonCollection,
		&modelName, &modelPermille, &modelTier, &modelDoc, &modelEmpirical,
		&patternName, &patternPermille, &patternTier, &patternDoc, &patternEmpirical,
		&backdropName, &backdropPermille, &backdropTier, &backdropID, &backdropColors, &backdropEmpirical,
		&walletLabel, &isWallet, &sweptAt)
	if err != nil {
		return itemScan{}, err
	}
	detail.AssetType = "gift"
	detail.ID = uint32(itemID)
	detail.Num = uint32(num)
	detail.Collection = collectionDetail(giftID, rowID, slugPrefix, title, issued, total, tonCollection)
	detail.Attributes = ItemAttributes{
		Model:    attributeDetail(modelName, modelPermille, modelTier, modelDoc, nil, nil, modelEmpirical),
		Pattern:  attributeDetail(patternName, patternPermille, patternTier, patternDoc, nil, nil, patternEmpirical),
		Backdrop: attributeDetail(backdropName, backdropPermille, backdropTier, sql.NullInt64{}, &backdropID, backdropColors, backdropEmpirical),
	}
	detail.Owner = ItemOwner{Kind: ownerKindName(ownerKind)}
	if ownerKind == 2 && ownerWallet.Valid {
		v := ownerWallet.String
		detail.Owner.Wallet = &v
		if walletLabel.Valid {
			label := walletLabel.String
			detail.Owner.Label = &label
		}
		if isWallet.Valid {
			contract := !isWallet.Bool
			detail.Owner.IsContract = &contract
		}
		if sweptAt.Valid {
			checked := sweptAt.Time.UTC()
			detail.Owner.CheckedAt = &checked
		}
	}
	detail.State = stateName(state)
	if nftAddress.Valid {
		v := nftAddress.String
		detail.NFTAddress = &v
	}
	detail.Flags = ItemFlags{OnChain: state == 3, Hosted: state == 2, Crafted: crafted, Burned: state == 5, HasTheme: hasTheme}
	if offerMinStars.Valid {
		v := offerMinStars.String
		detail.OfferMinStars = &v
	}
	detail.Seq = uint64(lastSeq)
	detail.CheckedAt = checkedAt
	detail.UpdatedAt = updatedAt
	media := hotlinkMedia(detail.Slug)
	detail.Media = &media
	detail.Listings = []ListingDetail{}
	return itemScan{detail: detail, itemID: itemID, giftID: giftID}, nil
}

func (s *DBItemSource) Item(ctx context.Context, slug string) (ItemDetail, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	scanned, err := scanItemDetailRow(s.db.QueryRowContext(ctx, itemDetailFrom+` WHERE i.slug = $1`, slug).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return ItemDetail{}, ErrNotFound
	}
	if err != nil {
		return ItemDetail{}, err
	}
	detail := scanned.detail
	now := s.clock()
	detail.Freshness = assessFreshness(now, detail.CheckedAt, itemFreshnessTarget)
	if err := s.attachCollectionListings(ctx, scanned.giftID, &detail.Collection); err != nil {
		return ItemDetail{}, err
	}
	listingRows, err := s.db.QueryContext(ctx, `
		SELECT `+listingDetailColumns+`
		FROM listings l WHERE l.item_id=$1 AND l.status=1 ORDER BY l.market ASC, l.price_native ASC`, scanned.itemID)
	if err != nil {
		return ItemDetail{}, err
	}
	defer listingRows.Close()
	for listingRows.Next() {
		listing, err := scanListingDetail(listingRows.Scan, now)
		if err != nil {
			return ItemDetail{}, err
		}
		detail.Listings = append(detail.Listings, listing)
	}
	if err := listingRows.Err(); err != nil {
		return ItemDetail{}, err
	}
	return detail, nil
}

// listingDetailColumns is what Item and BatchGet select from listings (as l)
// for scanListingDetail, so both routes report a listing the same way.
const listingDetailColumns = `l.market, l.currency, l.price_native::text, l.listed_at, l.price_changed_at,
			l.confirmed_at, l.is_stale, l.currency_2, l.price_native_2::text`

// scanListingDetail reads one listingDetailColumns row and labels its age at
// now. lead receives any columns selected before them.
func scanListingDetail(scan func(...any) error, now time.Time, lead ...any) (ListingDetail, error) {
	var market, currencyID int
	var priceText string
	var listedAt, changedAt, confirmedAt time.Time
	var dbStale bool
	var currency2ID sql.NullInt64
	var price2Text sql.NullString
	if err := scan(append(lead, &market, &currencyID, &priceText, &listedAt, &changedAt, &confirmedAt, &dbStale, &currency2ID, &price2Text)...); err != nil {
		return ListingDetail{}, err
	}
	amount, err := money.FromMinor(currencyName(currencyID), priceText)
	if err != nil {
		return ListingDetail{}, err
	}
	var amount2 *money.Amount
	if currency2ID.Valid && price2Text.Valid {
		second, err := money.FromMinor(currencyName(int(currency2ID.Int64)), price2Text.String)
		if err != nil {
			return ListingDetail{}, err
		}
		amount2 = &second
	}
	fresh := assessFreshness(now, confirmedAt, listingFreshnessTarget)
	return ListingDetail{
		confirmedAt: confirmedAt,
		Market:      marketName(market), Price: amount, Price2: amount2, ListedAt: listedAt, PriceChangedAt: changedAt,
		Freshness: fresh, IsStale: dbStale || fresh.State == freshness.Stale,
	}, nil
}

func attributeDetail(name string, permille, tier, docID sql.NullInt64, backdropID *sql.NullInt64, colors []byte, empirical sql.NullFloat64) AttributeDetail {
	d := AttributeDetail{Name: name}
	if permille.Valid {
		v := uint16(permille.Int64)
		d.Rarity.Permille = &v
	}
	if tier.Valid {
		v := tierName(int(tier.Int64))
		d.Rarity.Tier = &v
	}
	if docID.Valid {
		v := fmt.Sprint(docID.Int64)
		d.DocumentID = &v
	}
	if backdropID != nil && backdropID.Valid {
		v := uint32(backdropID.Int64)
		d.BackdropID = &v
	}
	if len(colors) > 0 {
		var decoded map[string]string
		if err := json.Unmarshal(colors, &decoded); err == nil {
			d.Colors = decoded
		}
	}
	if empirical.Valid {
		v := empirical.Float64
		d.EmpiricalPermille = &v
	}
	return d
}

func ownerKindName(kind int16) string {
	switch kind {
	case 1:
		return "telegram_peer"
	case 2:
		return "ton_wallet"
	default:
		return "hidden"
	}
}

func stateName(state int16) string {
	switch state {
	case 1:
		return "in_telegram"
	case 2:
		return "hosted"
	case 3:
		return "on_chain"
	case 4:
		return "market_escrow"
	case 5:
		return "burned"
	default:
		return "unknown"
	}
}

func tierName(n int) string {
	switch n {
	case 1:
		return "uncommon"
	case 2:
		return "rare"
	case 3:
		return "epic"
	case 4:
		return "legendary"
	default:
		return ""
	}
}

// itemsListQuery applies listed and market as independent predicates:
// market alone filters by listings on that market, listed alone by any
// active listing, and both together are their conjunction
// (listed=false with a market therefore matches nothing, since a market
// listing is a listing). The previous combined clause made the market
// predicate unreachable unless listed was also set.
const offerJSON = `json_agg(json_build_object('market',l.market,'currency',l.currency,
				'price',l.price_native::text,'currency2',l.currency_2,'price2',l.price_native_2::text,
				'observed',l.confirmed_at,'stale',l.is_stale) ORDER BY l.market)`

const itemsListQuery = `
		WITH page AS MATERIALIZED (
		SELECT i.item_id, i.gift_id, i.num, i.slug, i.model_id, i.pattern_id, i.backdrop_id
		FROM items i
		WHERE ($1::bigint IS NULL OR i.gift_id = $1)
		  AND ($2::text[] IS NULL OR i.model_id IN (SELECT attr_id FROM attributes WHERE kind=1 AND ($1 IS NULL OR gift_id=$1) AND name=ANY($2)))
		  AND ($3::text[] IS NULL OR i.pattern_id IN (SELECT attr_id FROM attributes WHERE kind=2 AND ($1 IS NULL OR gift_id=$1) AND name=ANY($3)))
		  AND ($4::text[] IS NULL OR i.backdrop_id IN (SELECT attr_id FROM attributes WHERE kind=3 AND ($1 IS NULL OR gift_id=$1) AND name=ANY($4)))
		  AND ($5::bigint IS NULL OR (i.gift_id, i.num) > ($5, $6))
		  AND ($8::boolean IS NULL OR (($8) = EXISTS (
				SELECT 1 FROM listings l WHERE l.item_id=i.item_id AND l.status=1)))
		  AND ($9::int[] IS NULL OR EXISTS (
				SELECT 1 FROM listings l WHERE l.item_id=i.item_id AND l.status=1
				  AND l.market = ANY($9)))
		  AND ($11::text IS NULL OR (i.owner_wallet = $11 AND i.owner_kind = 2))
		ORDER BY i.gift_id, i.num LIMIT $7)
		SELECT i.item_id, i.gift_id, i.num, i.slug, ma.name, pa.name, ba.name,
			COALESCE((SELECT last_seq FROM projection_checkpoints
				WHERE projection='catalog-items' AND version=1 AND partition_key='all'),0),
			(SELECT ` + offerJSON + `
			 FROM listings l WHERE $10::boolean AND l.item_id=i.item_id AND l.status=1
			 AND (l.market=ANY($9) OR $9::int[] IS NULL))
		FROM page i
		JOIN attributes ma ON ma.attr_id = i.model_id
		JOIN attributes pa ON pa.attr_id = i.pattern_id
		JOIN attributes ba ON ba.attr_id = i.backdrop_id
		ORDER BY i.gift_id,i.num`

func (s *DBItemSource) Items(ctx context.Context, q ItemQuery) (ItemPage, error) {
	ctx, cancel := dbListCtx(ctx)
	defer cancel()
	query := itemsListQuery
	rows, err := s.db.QueryContext(ctx, query,
		nullableInt64(q.CollectionGiftID),
		nullableStrings(q.Models), nullableStrings(q.Patterns), nullableStrings(q.Backdrops),
		nullableInt64(q.CursorGiftID), nullableUint32(q.CursorNum), q.Limit+1,
		nullableBool(q.Listed), nullableInts(q.MarketIDs), q.IncludeOffers, nullableString(q.OwnerWallet))
	if err != nil {
		return ItemPage{}, err
	}
	defer rows.Close()
	page := ItemPage{Items: []ItemSummary{}}
	var seq uint64
	var lastGiftID int64
	var lastNum uint32
	count := 0
	for rows.Next() {
		var itemID int32
		var giftID int64
		var num int32
		var summary ItemSummary
		var offers []byte
		if err := rows.Scan(&itemID, &giftID, &num, &summary.Slug, &summary.Model, &summary.Pattern, &summary.Backdrop, &seq, &offers); err != nil {
			return ItemPage{}, err
		}
		page.indexSeq = &seq
		count++
		if count > q.Limit {
			cursor := encodeCursor(lastGiftID, lastNum)
			page.NextCursor = &cursor
			break
		}
		lastGiftID, lastNum = giftID, uint32(num)
		summary.ID = uint32(itemID)
		summary.Num = uint32(num)
		summary.GiftID = fmt.Sprint(giftID)
		if len(offers) > 0 {
			summary.Offers, err = decodeOffers(offers, s.clock())
			if err != nil {
				return ItemPage{}, err
			}
		}
		page.Items = append(page.Items, summary)
	}
	return page, rows.Err()
}

// Read only the returned page in the same search snapshot, without a
// per-item query or an extra join in the price-sort path.
func (s *DBItemSource) attachOffers(ctx context.Context, tx *sql.Tx, items []ItemSummary) error {
	ids := make([]int64, len(items))
	positions := make(map[uint32]int, len(items))
	for i, item := range items {
		ids[i] = int64(item.ID)
		positions[item.ID] = i
	}
	rows, err := tx.QueryContext(ctx, `SELECT l.item_id, `+offerJSON+`
		FROM listings l WHERE l.status=1 AND l.item_id=ANY($1::int[]) GROUP BY l.item_id`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer rows.Close()
	now := s.clock()
	for rows.Next() {
		var id uint32
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return err
		}
		offers, err := decodeOffers(data, now)
		if err != nil {
			return err
		}
		items[positions[id]].Offers = offers
	}
	return rows.Err()
}

// Read the active listings for visible gifts without loading their full
// details, traits or collection-wide floors. An empty array signals removal.
func (s *DBItemSource) Prices(ctx context.Context, slugs []string) ([]ItemPrices, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `SELECT i.slug, COALESCE((SELECT `+offerJSON+`
		FROM listings l WHERE l.item_id=i.item_id AND l.status=1), '[]'::json)
		FROM items i WHERE i.slug=ANY($1)`, pq.Array(slugs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	now := s.clock()
	items := make([]ItemPrices, 0, len(slugs))
	for rows.Next() {
		var item ItemPrices
		var data []byte
		if err := rows.Scan(&item.Slug, &data); err != nil {
			return nil, err
		}
		item.Offers, err = decodeOffers(data, now)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func decodeOffers(data []byte, now time.Time) ([]ItemOffer, error) {
	var rows []struct {
		Market, Currency, Currency2 int
		Price, Price2               string
		Observed                    time.Time
		Stale                       bool
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	offers := make([]ItemOffer, 0, len(rows))
	for _, row := range rows {
		amount, err := money.FromMinor(currencyName(row.Currency), row.Price)
		if err != nil {
			return nil, err
		}
		offer := ItemOffer{Market: marketName(row.Market), Price: amount, ObservedAt: row.Observed,
			IsStale: row.Stale || row.Observed.IsZero() || row.Observed.After(now) || now.Sub(row.Observed) > 5*listingFreshnessTarget}
		if row.Currency2 != 0 {
			second, err := money.FromMinor(currencyName(row.Currency2), row.Price2)
			if err != nil {
				return nil, err
			}
			offer.Price2 = &second
		}
		offers = append(offers, offer)
	}
	return offers, nil
}

func nullableInt64(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableUint32(v *uint32) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableStrings(v []string) any {
	if len(v) == 0 {
		return nil
	}
	return pq.Array(v)
}

func nullableBool(v *bool) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullableInts(v []int) any {
	if len(v) == 0 {
		return nil
	}
	return pq.Array(v)
}
