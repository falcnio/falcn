// Package projector applies canonical events from the durable log to the
// current-state tables (plan section 8.2 M2). One transaction per batch:
// event application and the checkpoint advance commit together, so replay
// after a crash re-applies safely and checkpoints never claim unapplied
// work. Event families this version does not project are skipped but still
// advance the checkpoint (processed and deliberately not projected).
package projector

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/ids"
)

var ErrInvalid = errors.New("invalid event for projection")

const (
	projectionName    = "catalog-items"
	projectionVersion = 1
	partitionKey      = "all"
)

// Projector applies events to collections/attributes/items.
type Projector struct {
	db *sql.DB
}

func New(db *sql.DB) (*Projector, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	return &Projector{db: db}, nil
}

type pendingEvent struct {
	seq        uint64
	eventID    string
	typ        string
	eventTime  interface{} // time.Time from pq
	ingestedAt interface{}
	payload    []byte
}

// Apply processes up to limit events after the checkpoint in one transaction
// and returns how many changed state vs were skipped.
func (p *Projector) Apply(ctx context.Context, limit int) (applied, skipped int, err error) {
	if p == nil || p.db == nil || limit <= 0 {
		return 0, 0, ErrInvalid
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO projection_checkpoints (projection, version, partition_key, last_seq)
		VALUES ($1,$2,$3,0) ON CONFLICT (projection,version,partition_key) DO NOTHING`,
		projectionName, projectionVersion, partitionKey); err != nil {
		return 0, 0, err
	}
	var lastSeq uint64
	if err := tx.QueryRowContext(ctx, `
		SELECT last_seq FROM projection_checkpoints
		WHERE projection=$1 AND version=$2 AND partition_key=$3 FOR UPDATE`,
		projectionName, projectionVersion, partitionKey).Scan(&lastSeq); err != nil {
		return 0, 0, err
	}

	rows, err := tx.QueryContext(ctx, `
		SELECT seq, event_id, event_type, event_time, ingested_at, payload
		FROM events WHERE seq > $1 ORDER BY seq LIMIT $2`, lastSeq, limit)
	if err != nil {
		return 0, 0, err
	}
	var batch []pendingEvent
	for rows.Next() {
		var r pendingEvent
		if err := rows.Scan(&r.seq, &r.eventID, &r.typ, &r.eventTime, &r.ingestedAt, &r.payload); err != nil {
			rows.Close()
			return 0, 0, err
		}
		batch = append(batch, r)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, 0, err
	}
	rows.Close()

	for _, r := range batch {
		handled, err := p.applyOne(ctx, tx, r)
		if err != nil {
			return 0, 0, err
		}
		if handled {
			applied++
		} else {
			skipped++
		}
		lastSeq = r.seq
	}
	if len(batch) > 0 {
		if _, err := tx.ExecContext(ctx, `
			UPDATE projection_checkpoints SET last_seq=$4, updated_at=now()
			WHERE projection=$1 AND version=$2 AND partition_key=$3`,
			projectionName, projectionVersion, partitionKey, lastSeq); err != nil {
			return 0, 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return applied, skipped, nil
}

func (p *Projector) applyOne(ctx context.Context, tx *sql.Tx, r pendingEvent) (bool, error) {
	switch r.typ {
	case "catalog.collection_added":
		var payload events.CollectionAddedPayload
		if err := json.Unmarshal(r.payload, &payload); err != nil || payload.Validate() != nil {
			return false, ErrInvalid
		}
		giftID, err := strconv.ParseInt(payload.GiftID, 10, 64)
		if err != nil {
			return false, ErrInvalid
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO collections (gift_id, id, title) VALUES ($1, $2, $3)
			ON CONFLICT (gift_id) DO NOTHING`, giftID, "gift-"+payload.GiftID, nullableString(payload.Title))
		return err == nil, err
	case "catalog.supply_changed":
		var payload events.SupplyChangedPayload
		if err := json.Unmarshal(r.payload, &payload); err != nil || payload.Validate() != nil {
			return false, ErrInvalid
		}
		giftID, err := strconv.ParseInt(payload.GiftID, 10, 64)
		if err != nil {
			return false, ErrInvalid
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO collections (gift_id, id, issued, total) VALUES ($1, $2, $3, $4)
			ON CONFLICT (gift_id) DO UPDATE SET issued=EXCLUDED.issued, total=EXCLUDED.total`,
			giftID, "gift-"+payload.GiftID, nullableUint32(payload.NewIssued), nullableUint32(payload.NewTotal))
		return err == nil, err
	case "item.minted":
		return p.applyMinted(ctx, tx, r)
	case "item.owner_changed":
		return p.applyOwnerChanged(ctx, tx, r)
	case "listing.created":
		return p.applyListingCreated(ctx, tx, r)
	case "listing.price_changed":
		return p.applyListingPriceChanged(ctx, tx, r)
	case "listing.removed":
		return p.applyListingRemoved(ctx, tx, r)
	case "name.state_changed":
		return p.applyNameState(ctx, tx, r)
	default:
		return false, nil
	}
}

func (p *Projector) applyMinted(ctx context.Context, tx *sql.Tx, r pendingEvent) (bool, error) {
	var payload events.ItemMintedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil || payload.Validate() != nil {
		return false, ErrInvalid
	}
	giftID, err := strconv.ParseInt(payload.GiftID, 10, 64)
	if err != nil {
		return false, ErrInvalid
	}
	slug, err := ids.ParseGiftSlug(payload.Slug)
	if err != nil {
		return false, ErrInvalid
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO collections (gift_id, id, slug_prefix) VALUES ($1, $2, $3)
		ON CONFLICT (gift_id) DO UPDATE SET slug_prefix=COALESCE(collections.slug_prefix, EXCLUDED.slug_prefix)`,
		giftID, "gift-"+payload.GiftID, slug.Prefix); err != nil {
		return false, err
	}
	modelID, err := p.upsertAttribute(ctx, tx, giftID, 1, payload.Attributes.Model)
	if err != nil {
		return false, err
	}
	patternID, err := p.upsertAttribute(ctx, tx, giftID, 2, payload.Attributes.Pattern)
	if err != nil {
		return false, err
	}
	backdropID, err := p.upsertAttribute(ctx, tx, giftID, 3, payload.Attributes.Backdrop)
	if err != nil {
		return false, err
	}
	crafted := payload.Origin == events.OriginCraft
	_, err = tx.ExecContext(ctx, `
		INSERT INTO items (gift_id, num, slug, model_id, pattern_id, backdrop_id,
			state, owner_kind, nft_address, crafted, last_seq, checked_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,1,3,$7,$8,$9,$10,$10)
		ON CONFLICT (gift_id, num) DO NOTHING`,
		giftID, payload.Num, payload.Slug, modelID, patternID, backdropID,
		nullableString(payload.NFTAddress), crafted, r.seq, r.eventTime)
	if err != nil {
		return false, err
	}
	return true, nil
}

func (p *Projector) upsertAttribute(ctx context.Context, tx *sql.Tx, giftID int64, kind int, a events.MintedAttribute) (int64, error) {
	var docID any
	if a.DocumentID != "" {
		parsed, err := strconv.ParseInt(a.DocumentID, 10, 64)
		if err != nil {
			return 0, ErrInvalid
		}
		docID = parsed
	}
	var colors any
	if a.Colors != nil {
		data, err := json.Marshal(a.Colors)
		if err != nil {
			return 0, ErrInvalid
		}
		colors = data
	}
	var backdropID any
	if a.BackdropID != nil {
		backdropID = *a.BackdropID
	}
	var rarityPermille any
	if a.RarityPermille != nil {
		rarityPermille = *a.RarityPermille
	}
	var rarityTier any
	if a.RarityTier != "" {
		rarityTier = tierNumber(a.RarityTier)
	}
	var id int64
	err := tx.QueryRowContext(ctx, `
		INSERT INTO attributes (gift_id, kind, name, backdrop_id, rarity_permille, rarity_tier, doc_id, colors)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (gift_id, kind, name) DO NOTHING RETURNING attr_id`,
		giftID, kind, a.Name, backdropID, rarityPermille, rarityTier, docID, colors).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	err = tx.QueryRowContext(ctx, `
		SELECT attr_id FROM attributes WHERE gift_id=$1 AND kind=$2 AND name=$3`,
		giftID, kind, a.Name).Scan(&id)
	return id, err
}

var marketIDs = map[string]int{
	"telegram": 1, "fragment": 2, "getgems": 3, "mrkt": 4, "portals": 5, "tonnel": 6,
}

func currencyID(currency string) (int, bool) {
	switch currency {
	case "STARS":
		return 1, true
	case "GRAM":
		return 2, true
	}
	return 0, false
}

func (p *Projector) listingItemID(ctx context.Context, tx *sql.Tx, giftID string, num uint32) (int64, bool, error) {
	parsedGiftID, err := strconv.ParseInt(giftID, 10, 64)
	if err != nil {
		return 0, false, ErrInvalid
	}
	var itemID int64
	err = tx.QueryRowContext(ctx, `SELECT item_id FROM items WHERE gift_id=$1 AND num=$2`, parsedGiftID, num).Scan(&itemID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return itemID, err == nil, err
}

func (p *Projector) applyListingCreated(ctx context.Context, tx *sql.Tx, r pendingEvent) (bool, error) {
	var payload events.ListingCreatedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil || payload.Validate() != nil {
		return false, ErrInvalid
	}
	itemID, found, err := p.listingItemID(ctx, tx, payload.GiftID, payload.Num)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	market, ok := marketIDs[payload.Market]
	if !ok {
		return false, ErrInvalid
	}
	currency, ok := currencyID(payload.Currency)
	if !ok {
		return false, ErrInvalid
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO listings (item_id, market, currency, price_native, status,
			listed_at, price_changed_at, confirmed_at, source_event_id, last_seq)
		VALUES ($1,$2,$3,$4,1,$5,$6,$7,$8,$9)
		ON CONFLICT (item_id, market) WHERE status=1 DO NOTHING`,
		itemID, market, currency, payload.PriceNative, payload.ListedAt, payload.PriceChangedAt, r.ingestedAt, r.eventID, r.seq)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	return affected > 0, err
}

func (p *Projector) applyListingPriceChanged(ctx context.Context, tx *sql.Tx, r pendingEvent) (bool, error) {
	var payload events.ListingPriceChangedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil || payload.Validate() != nil {
		return false, ErrInvalid
	}
	itemID, found, err := p.listingItemID(ctx, tx, payload.GiftID, payload.Num)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	market, ok := marketIDs[payload.Market]
	if !ok {
		return false, ErrInvalid
	}
	currency, ok := currencyID(payload.Currency)
	if !ok {
		return false, ErrInvalid
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE listings SET price_native=$3, currency=$4, price_changed_at=$5,
			confirmed_at=$6, last_seq=$7
		WHERE item_id=$1 AND market=$2 AND status=1 AND last_seq < $7`,
		itemID, market, payload.NewPriceNative, currency, payload.PriceChangedAt, r.ingestedAt, r.seq)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	return affected > 0, err
}

func (p *Projector) applyListingRemoved(ctx context.Context, tx *sql.Tx, r pendingEvent) (bool, error) {
	var payload events.ListingRemovedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil || payload.Validate() != nil {
		return false, ErrInvalid
	}
	itemID, found, err := p.listingItemID(ctx, tx, payload.GiftID, payload.Num)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	market, ok := marketIDs[payload.Market]
	if !ok {
		return false, ErrInvalid
	}
	status := 3 // cancelled (also delisted)
	switch payload.Reason {
	case events.ListingRemovedSold:
		status = 2
	case events.ListingRemovedExpired:
		status = 4
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE listings SET status=$3, last_seq=$4
		WHERE item_id=$1 AND market=$2 AND status=1 AND last_seq < $4`,
		itemID, market, status, r.seq)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	return affected > 0, err
}

func nameStateID(state string) int {
	switch state {
	case "available":
		return 1
	case "auction":
		return 2
	case "for_sale":
		return 3
	case "assigned":
		return 5
	default: // owned
		return 4
	}
}

func (p *Projector) applyNameState(ctx context.Context, tx *sql.Tx, r pendingEvent) (bool, error) {
	var payload events.NameStateChangedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil || payload.Validate() != nil {
		return false, ErrInvalid
	}
	kind := 1
	if payload.Kind == events.NameNumber {
		kind = 2
	}
	var currencyValue any
	if payload.Currency != nil {
		id, ok := currencyID(*payload.Currency)
		if !ok {
			return false, ErrInvalid
		}
		currencyValue = id
	}
	var price any
	if payload.PriceNative != nil {
		price = *payload.PriceNative
	}
	var endsAt any
	if payload.AuctionEndsAt != nil {
		endsAt = *payload.AuctionEndsAt
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO names (kind, value, nft_address, state, owner_wallet, price_native, currency, auction_ends_at, last_seq, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		ON CONFLICT (kind, value) DO UPDATE SET
			nft_address=COALESCE(EXCLUDED.nft_address, names.nft_address),
			state=EXCLUDED.state, owner_wallet=EXCLUDED.owner_wallet,
			price_native=EXCLUDED.price_native, currency=EXCLUDED.currency,
			auction_ends_at=EXCLUDED.auction_ends_at, last_seq=EXCLUDED.last_seq,
			updated_at=EXCLUDED.updated_at
		WHERE EXCLUDED.last_seq > names.last_seq`,
		kind, payload.Value, nullableString(payload.NFTAddress), nameStateID(payload.ToState),
		nullableString(payload.OwnerWallet), price, currencyValue, endsAt, r.seq, r.eventTime)
	return err == nil, err
}

func tierNumber(tier string) int {
	switch tier {
	case "uncommon":
		return 1
	case "rare":
		return 2
	case "epic":
		return 3
	case "legendary":
		return 4
	}
	return 1
}

func (p *Projector) applyOwnerChanged(ctx context.Context, tx *sql.Tx, r pendingEvent) (bool, error) {
	var payload events.OwnerChangedPayload
	if err := json.Unmarshal(r.payload, &payload); err != nil || payload.Validate() != nil {
		return false, ErrInvalid
	}
	if payload.ToWallet == nil {
		return false, nil
	}
	var giftID int64
	var num uint32
	if payload.Slug != nil {
		slug, err := ids.ParseGiftSlug(*payload.Slug)
		if err != nil {
			return false, ErrInvalid
		}
		err = tx.QueryRowContext(ctx, `SELECT gift_id FROM collections WHERE slug_prefix=$1`, slug.Prefix).Scan(&giftID)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		num = slug.Num
	} else {
		// Transfer-only observations resolve through the item's NFT address
		// (recorded at mint). No index-based mapping is guessed: unknown
		// addresses skip.
		err := tx.QueryRowContext(ctx, `SELECT gift_id, num FROM items WHERE nft_address=$1`, payload.NFTAddress).Scan(&giftID, &num)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE items SET owner_kind=2, owner_wallet=$3, owner_subject_ref=NULL,
			last_seq=$4, checked_at=$5, updated_at=$5
		WHERE gift_id=$1 AND num=$2 AND last_seq < $4`,
		giftID, num, *payload.ToWallet, r.seq, r.eventTime)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func nullableString(v *string) any {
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
