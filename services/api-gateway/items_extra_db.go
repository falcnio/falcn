package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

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

func (s *DBItemSource) BatchGet(ctx context.Context, slugs []string) (BatchGetResult, error) {
	result := BatchGetResult{Requested: len(slugs), Entries: make([]BatchGetEntry, 0, len(slugs))}
	for _, slug := range slugs {
		item, err := s.Item(ctx, slug)
		if errors.Is(err, ErrNotFound) {
			result.Entries = append(result.Entries, BatchGetEntry{Slug: slug})
			continue
		}
		if err != nil {
			return BatchGetResult{}, err
		}
		result.Found++
		itemCopy := item
		result.Entries = append(result.Entries, BatchGetEntry{Slug: slug, Item: &itemCopy})
	}
	return result, nil
}

func (s *DBItemSource) History(ctx context.Context, slug string, afterSeq uint64, limit int) (HistoryPage, error) {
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
