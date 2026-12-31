package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/lib/pq"

	"github.com/falcnio/falcn/libs/money"
)

// Each item contributes one attribute per kind. Compute counts and floors
// from the same snapshot, keeping multiple venue offers distinct from items.
const attributeStatsQuery = `
    WITH observations AS MATERIALIZED (
        SELECT i.item_id, a.attr_id, l.market, l.currency, l.price_native, l.is_stale
        FROM items i
        CROSS JOIN LATERAL (VALUES (1,i.model_id),(2,i.pattern_id),(3,i.backdrop_id)) a(kind,attr_id)
        LEFT JOIN listings l ON l.item_id=i.item_id AND l.status=1
        WHERE i.gift_id=$1 AND ($2::int=0 OR a.kind=$2)
    ), counts AS (
        SELECT attr_id, count(DISTINCT item_id) AS items,
            count(DISTINCT item_id) FILTER (WHERE market IS NOT NULL) AS listed
        FROM observations GROUP BY attr_id
    ), floors AS (
        SELECT DISTINCT ON (attr_id,currency) attr_id,market,currency,price_native
        FROM observations WHERE NOT is_stale
        ORDER BY attr_id,currency,price_native,market
    )
    SELECT a.attr_id,a.kind,a.name,a.rarity_permille,a.rarity_tier,a.backdrop_id,a.doc_id::text,a.colors,
        COALESCE(c.items,0),COALESCE(c.listed,0),f.market,f.currency,f.price_native::text
    FROM attributes a
    LEFT JOIN counts c ON c.attr_id=a.attr_id
    LEFT JOIN floors f ON f.attr_id=a.attr_id
    WHERE a.gift_id=$1 AND ($2=0 OR a.kind=$2)
    ORDER BY a.kind,a.name,f.currency`

func (s *DBItemSource) CollectionAttributes(ctx context.Context, id string, kind string) (CollectionAttributes, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	collection, err := s.collectionByID(ctx, s.db, id)
	if err != nil {
		return CollectionAttributes{}, err
	}
	kinds := []string{"", "model", "pattern", "backdrop"}
	kindID := slices.Index(kinds, kind)
	if kindID < 0 {
		return CollectionAttributes{}, ErrNotFound
	}
	rows, err := s.db.QueryContext(ctx, attributeStatsQuery, collection.GiftID, kindID)
	if err != nil {
		return CollectionAttributes{}, err
	}
	defer rows.Close()
	result := CollectionAttributes{CollectionID: collection.ID, Attributes: []AttributeStat{}}
	var previous int
	for rows.Next() {
		var attrID, code int
		var stat AttributeStat
		var permille, tier, backdropID, market, currency sql.NullInt64
		var docID, price sql.NullString
		var colors []byte
		if err := rows.Scan(&attrID, &code, &stat.Name, &permille, &tier, &backdropID, &docID, &colors,
			&stat.ItemCount, &stat.ListedCount, &market, &currency, &price); err != nil {
			return CollectionAttributes{}, err
		}
		if previous != attrID {
			stat.Kind = kinds[code]
			stat.Floors = []ListingFloor{}
			if permille.Valid {
				value := uint16(permille.Int64)
				stat.Rarity.Permille = &value
			}
			if tier.Valid {
				value := tierName(int(tier.Int64))
				stat.Rarity.Tier = &value
			}
			if backdropID.Valid {
				value := uint32(backdropID.Int64)
				stat.BackdropID = &value
			}
			if docID.Valid {
				stat.DocumentID = &docID.String
			}
			if len(colors) != 0 {
				var decoded map[string]string
				if json.Unmarshal(colors, &decoded) == nil {
					stat.Colors = decoded
				}
			}
			result.Attributes = append(result.Attributes, stat)
			previous = attrID
		}
		if market.Valid {
			amount, err := money.FromMinor(currencyName(int(currency.Int64)), price.String)
			if err != nil {
				return CollectionAttributes{}, err
			}
			current := &result.Attributes[len(result.Attributes)-1]
			current.Floors = append(current.Floors, ListingFloor{Market: marketName(int(market.Int64)), Price: amount})
		}
	}
	return result, rows.Err()
}

// BatchGet loads all requested items in three queries total (items by slug
// ANY, batched collection counts/floors, listings by slug ANY) and
// reassembles aligned entries in request order, with a null item for slugs
// that are not projected and a separate copy per duplicate slug.
func (s *DBItemSource) BatchGet(ctx context.Context, slugs []string) (BatchGetResult, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	result := BatchGetResult{Requested: len(slugs), Entries: make([]BatchGetEntry, 0, len(slugs))}
	if len(slugs) == 0 {
		return result, nil
	}
	rows, err := s.db.QueryContext(ctx, itemDetailFrom+` WHERE i.slug = ANY($1)`, pq.Array(slugs))
	if err != nil {
		return BatchGetResult{}, err
	}
	found := make(map[string]itemScan, len(slugs))
	var giftIDs []int64
	seenGift := make(map[int64]bool)
	for rows.Next() {
		scanned, err := scanItemDetailRow(rows.Scan)
		if err != nil {
			rows.Close()
			return BatchGetResult{}, err
		}
		if _, dup := found[scanned.detail.Slug]; !dup {
			found[scanned.detail.Slug] = scanned
			if !seenGift[scanned.giftID] {
				seenGift[scanned.giftID] = true
				giftIDs = append(giftIDs, scanned.giftID)
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return BatchGetResult{}, err
	}
	rows.Close()

	counts, floors, err := s.batchCollectionListings(ctx, s.db, giftIDs)
	if err != nil {
		return BatchGetResult{}, err
	}
	for slug, scanned := range found {
		applyCollectionListings(&scanned.detail.Collection, counts[scanned.giftID], floors[scanned.giftID])
		found[slug] = scanned
	}

	listingRows, err := s.db.QueryContext(ctx, `
		SELECT i.slug, l.market, l.currency, l.price_native::text, l.listed_at, l.price_changed_at
		FROM listings l JOIN items i ON i.item_id=l.item_id
		WHERE i.slug = ANY($1) AND l.status=1
		ORDER BY i.slug ASC, l.market ASC, l.price_native ASC`, pq.Array(slugs))
	if err != nil {
		return BatchGetResult{}, err
	}
	defer listingRows.Close()
	for listingRows.Next() {
		var slug string
		var market, currencyID int
		var priceText string
		var listedAt, changedAt time.Time
		if err := listingRows.Scan(&slug, &market, &currencyID, &priceText, &listedAt, &changedAt); err != nil {
			return BatchGetResult{}, err
		}
		amount, err := money.FromMinor(currencyName(currencyID), priceText)
		if err != nil {
			return BatchGetResult{}, err
		}
		scanned, ok := found[slug]
		if !ok {
			continue
		}
		scanned.detail.Listings = append(scanned.detail.Listings, ListingDetail{Market: marketName(market), Price: amount, ListedAt: listedAt, PriceChangedAt: changedAt})
		found[slug] = scanned
	}
	if err := listingRows.Err(); err != nil {
		return BatchGetResult{}, err
	}

	for _, slug := range slugs {
		scanned, ok := found[slug]
		if !ok {
			result.Entries = append(result.Entries, BatchGetEntry{Slug: slug})
			continue
		}
		result.Found++
		itemCopy := scanned.detail
		if scanned.detail.Listings != nil {
			itemCopy.Listings = append([]ListingDetail{}, scanned.detail.Listings...)
		}
		result.Entries = append(result.Entries, BatchGetEntry{Slug: slug, Item: &itemCopy})
	}
	return result, nil
}

// ExistingSlugs resolves which of the given slugs are projected items in a
// single ANY query, returning stored slug -> stored slug. It backs the
// media:resolve handler without loading full item details per slug.
func (s *DBItemSource) ExistingSlugs(ctx context.Context, slugs []string) (map[string]string, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	out := make(map[string]string, len(slugs))
	if len(slugs) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT slug FROM items WHERE slug = ANY($1)`, pq.Array(slugs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		out[slug] = slug
	}
	return out, rows.Err()
}

func (s *DBItemSource) History(ctx context.Context, slug string, afterSeq uint64, limit int) (HistoryPage, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	rows, err := s.db.QueryContext(ctx, `
		SELECT seq, event_id, event_type, event_time, ingested_at, source, finality, payload
		FROM events WHERE payload->>'slug'=$1 AND payload->>'slug' IS NOT NULL AND seq>$2 ORDER BY seq LIMIT $3`,
		slug, afterSeq, limit+1)
	if err != nil {
		return HistoryPage{}, err
	}
	defer rows.Close()
	page := HistoryPage{Slug: slug, Events: []HistoryEvent{}}
	var lastSeq uint64
	count := 0
	for rows.Next() {
		var e HistoryEvent
		var eventTime, ingestedAt time.Time
		if err := rows.Scan(&e.Seq, &e.EventID, &e.EventType, &eventTime, &ingestedAt, &e.Source, &e.Finality, &e.Payload); err != nil {
			return HistoryPage{}, err
		}
		e.EventTime, e.IngestedAt = eventTime, ingestedAt
		count++
		if count > limit {
			cursor := strconv.FormatUint(lastSeq, 10)
			page.NextCursor = &cursor
			break
		}
		lastSeq = e.Seq
		page.Events = append(page.Events, e)
	}
	return page, rows.Err()
}
