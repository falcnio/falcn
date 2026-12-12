package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"time"

	"github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/money"
)

var kindInfo = map[string]struct {
	id   int
	fk   string
	name string
}{
	"model":    {1, "i.model_id", "model"},
	"pattern":  {2, "i.pattern_id", "pattern"},
	"backdrop": {3, "i.backdrop_id", "backdrop"},
}

func (s *DBItemSource) CollectionAttributes(ctx context.Context, id string, kind string) (CollectionAttributes, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	collection, err := s.Collection(ctx, id)
	if err != nil {
		return CollectionAttributes{}, err
	}
	giftID, err := strconv.ParseInt(collection.GiftID, 10, 64)
	if err != nil {
		return CollectionAttributes{}, err
	}
	kinds := []string{"model", "pattern", "backdrop"}
	if kind != "" {
		kinds = []string{kind}
	}
	result := CollectionAttributes{CollectionID: collection.ID, Attributes: []AttributeStat{}}
	for _, k := range kinds {
		info := kindInfo[k]
		rows, err := s.db.QueryContext(ctx, `
			SELECT a.name, a.rarity_permille, a.rarity_tier, a.backdrop_id, a.doc_id::text, a.colors,
				count(i.*),
				count(*) FILTER (WHERE EXISTS (SELECT 1 FROM listings l WHERE l.item_id=i.item_id AND l.status=1))
			FROM attributes a
			LEFT JOIN items i ON `+info.fk+`=a.attr_id AND i.gift_id=$1
			WHERE a.gift_id=$1 AND a.kind=$2
			GROUP BY a.attr_id ORDER BY a.name`, giftID, info.id)
		if err != nil {
			return CollectionAttributes{}, err
		}
		var stats []AttributeStat
		for rows.Next() {
			var name string
			var permille, tier, backdropID sql.NullInt64
			var docID sql.NullString
			var colors []byte
			var itemCount, listedCount int
			if err := rows.Scan(&name, &permille, &tier, &backdropID, &docID, &colors, &itemCount, &listedCount); err != nil {
				rows.Close()
				return CollectionAttributes{}, err
			}
			stat := AttributeStat{Kind: k, Name: name, ItemCount: itemCount, ListedCount: listedCount, Floors: []ListingFloor{}}
			if permille.Valid {
				v := uint16(permille.Int64)
				stat.Rarity.Permille = &v
			}
			if tier.Valid {
				v := tierName(int(tier.Int64))
				stat.Rarity.Tier = &v
			}
			if backdropID.Valid {
				v := uint32(backdropID.Int64)
				stat.BackdropID = &v
			}
			if docID.Valid {
				v := docID.String
				stat.DocumentID = &v
			}
			if len(colors) > 0 {
				decoded := map[string]string{}
				if err := decodeColors(colors, &decoded); err == nil {
					stat.Colors = decoded
				}
			}
			stats = append(stats, stat)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return CollectionAttributes{}, err
		}
		rows.Close()
		if err := s.attributeFloors(ctx, giftID, info.fk, stats); err != nil {
			return CollectionAttributes{}, err
		}
		result.Attributes = append(result.Attributes, stats...)
	}
	return result, nil
}

func decodeColors(data []byte, out *map[string]string) error {
	return json.Unmarshal(data, out)
}

func (s *DBItemSource) attributeFloors(ctx context.Context, giftID int64, fk string, stats []AttributeStat) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT value, market, currency, price_text FROM (
			SELECT a.name AS value, l.market AS market, l.currency AS currency, l.price_native::text AS price_text,
				ROW_NUMBER() OVER (PARTITION BY a.name, l.currency ORDER BY l.price_native ASC, l.market ASC) AS rn
			FROM attributes a
			JOIN items i ON `+fk+`=a.attr_id AND i.gift_id=$1
			JOIN listings l ON l.item_id=i.item_id AND l.status=1
			WHERE a.gift_id=$1
		) ranked WHERE rn=1 ORDER BY value, currency`, giftID)
	if err != nil {
		return err
	}
	defer rows.Close()
	byName := make(map[string]*AttributeStat, len(stats))
	for i := range stats {
		byName[stats[i].Name] = &stats[i]
	}
	for rows.Next() {
		var value, priceText string
		var market, currencyID int
		if err := rows.Scan(&value, &market, &currencyID, &priceText); err != nil {
			return err
		}
		amount, err := money.FromMinor(currencyName(currencyID), priceText)
		if err != nil {
			return err
		}
		if stat, ok := byName[value]; ok {
			stat.Floors = append(stat.Floors, ListingFloor{Market: marketName(market), Price: amount})
		}
	}
	return rows.Err()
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
		FROM events WHERE payload->>'slug'=$1 AND seq>$2 ORDER BY seq LIMIT $3`,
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
