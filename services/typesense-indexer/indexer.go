// Package typesenseindexer backfills the ADR 0030 MVP stopgap Typesense
// collection from the Postgres projection.
//
// This is NOT the Lochin Hot Index and not a production custom index: ADR
// 0030 (docs/decisions/0030-filter-engine-gate.md) keeps Typesense only as
// the §9.6 stopgap behind the gateway search adapter, and the 12M gate
// evidence in docs/verification/2026-12-12-typesense-12m.md is unchanged by
// this indexer. The collection schema below mirrors, field for field, what
// services/api-gateway/typesense_adapter.go queries (see the field table in
// docs/verification/2026-12-12-phase1-typesense-indexer.md). Fields the
// adapter does not read are not added, except the two labelled future
// native-price fields and Typesense's mandatory id.
package typesenseindexer

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/lochin-app/lochin/libs/money"
)

// DefaultCollection matches the gateway Typesense client's default
// collection (services/api-gateway/typesense_client.go).
const DefaultCollection = "items"

// DefaultBatchSize is the default number of documents per import request.
// The 12M bench lesson (docs/verification/2026-12-12-typesense-12m.md) was
// to chunk imports rather than upload one giant body; this indexer applies
// the same rule at a much smaller, bounded default and makes the chunk size
// configurable (-batch).
const DefaultBatchSize = 1000

// CollectionSchema is the Typesense collection-create payload. Only
// attributes the adapter or the bench harness evidences are set; false
// booleans are omitted (Typesense defaults), matching the bench schema in
// ops/bench_typesense.py.
type CollectionSchema struct {
	Name   string  `json:"name"`
	Fields []Field `json:"fields"`
}

// Field is one Typesense collection field definition.
type Field struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Facet    bool   `json:"facet,omitempty"`
	Sort     bool   `json:"sort,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

// CollectionSchemaFor builds the stopgap collection schema for name
// (DefaultCollection when name is empty/blank). It is a pure function.
//
// Field-by-field contract with the gateway adapter
// (services/api-gateway/typesense_adapter.go):
//
//   - id: Typesense requires a string id per document; the indexer uses the
//     slug (unique per item: items PRIMARY KEY (gift_id,num) and the slug
//     trigger derives slug from prefix+num). The adapter does not read id.
//   - slug: string, sort (bench schema). The adapter's search is
//     query_by=slug and it decodes only slug from hits.
//   - collection: int64 gift_id, facet+sort. The adapter resolves public
//     collection ids through the wrapped DB source to decimal gift_id text
//     and filters collection:=N / collection:[...]; its collection facet
//     values are decimal gift_id text mapped back to public ids. There is
//     deliberately NO separate gift_id field: collection IS the gift_id,
//     and a string public-id field would be new, unread query surface.
//   - num: int64, sort. The adapter filters num over the uint32 range and
//     sorts num:{asc,desc}; int64 widens the bench int32 safely (real nums
//     come from an int32 column, so no value is lost or wrapped).
//   - model/pattern/backdrop: string facet (the adapter's facet fields).
//   - listed: bool facet (adapter filters listed:=true/false).
//   - price_usd_micro: int64 optional+sort. Best (minimum) projected USD
//     micro price across active listings; absent when no listing carries a
//     USD price, which is exactly the population the adapter's
//     price_usd_micro:>=0 filter excludes on USD price sorts.
//   - price_stars / price_gram: int64 optional+sort, FUTURE EXTENSION ONLY.
//     Best native price per currency in minor units. The adapter rejects
//     STARS/GRAM price sorts today (no bench-evidenced sortable native
//     field); these fields are indexed now so a future adapter extension
//     does not need a backfill, but nothing queries them yet.
func CollectionSchemaFor(name string) CollectionSchema {
	name = strings.TrimSpace(name)
	if name == "" {
		name = DefaultCollection
	}
	return CollectionSchema{
		Name: name,
		Fields: []Field{
			{Name: "id", Type: "string"},
			{Name: "slug", Type: "string", Sort: true},
			{Name: "collection", Type: "int64", Facet: true, Sort: true},
			{Name: "num", Type: "int64", Sort: true},
			{Name: "model", Type: "string", Facet: true},
			{Name: "pattern", Type: "string", Facet: true},
			{Name: "backdrop", Type: "string", Facet: true},
			{Name: "listed", Type: "bool", Facet: true},
			{Name: "price_usd_micro", Type: "int64", Sort: true, Optional: true},
			// Future adapter extension only; adapter rejects native sorts today.
			{Name: "price_stars", Type: "int64", Sort: true, Optional: true},
			// Future adapter extension only; adapter rejects native sorts today.
			{Name: "price_gram", Type: "int64", Sort: true, Optional: true},
		},
	}
}

// ValidCollectionName mirrors the gateway client's collection-name rule:
// 1..128 chars of [A-Za-z0-9_-].
func ValidCollectionName(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

// Cursor is a keyset position in (gift_id, num) order, the same order the
// gateway's item listing uses. The zero value (Valid=false) is the start.
type Cursor struct {
	GiftID int64
	Num    int64
	Valid  bool
}

// Row is one projected item plus its best-listing prices, mirroring the
// gateway DB shapes (items_db.go / items_search_db.go):
//
//   - GiftID is collections.gift_id (BIGINT); Num is items.num.
//   - CollectionPublicID is COALESCE(collections.id, 'gift-<gift_id>'),
//     exactly the public id the gateway returns. It is carried for source
//     fidelity but NOT emitted into the document: the adapter expects the
//     numeric gift_id in the collection field and resolves public ids
//     itself through the wrapped source.
//   - Model/Pattern/Backdrop are attribute names.
//   - Listed is EXISTS(active listing).
//   - PriceUSDMicro is the minimum listings.price_usd_micro over active
//     listings (BIGINT, nullable in the DB); nil means no USD-priced
//     listing and the field is omitted from the document, never zeroed.
//   - PriceStarsMinor / PriceGramMinor are the minimum active
//     listings.price_native per currency (currency 1=STARS, 2=GRAM) as
//     canonical minor-unit digit text, exactly as scanned from
//     price_native::text (NUMERIC(38,0)). nil means no active listing in
//     that currency. The text form is kept until mapping because native
//     prices may exceed int64.
type Row struct {
	Slug               string
	GiftID             int64
	Num                int64
	CollectionPublicID string
	Model              string
	Pattern            string
	Backdrop           string
	Listed             bool
	PriceUSDMicro      *int64
	PriceStarsMinor    *string
	PriceGramMinor     *string
}

// RowSource streams projected rows in (gift_id, num) order. Fetch returns
// up to limit rows strictly after cursor; next is the cursor after the
// last returned row (or cursor unchanged when no rows are returned). A
// short batch (len(rows) < limit) signals the end of the projection.
type RowSource interface {
	Fetch(ctx context.Context, cursor Cursor, limit int) ([]Row, Cursor, error)
}

// Document is one Typesense document. Field names/types match
// CollectionSchemaFor exactly. Optional price pointers are omitted (not
// null) when absent: Typesense optional fields must be absent rather than
// JSON null, and the adapter's USD-sort population rule relies on absence
// failing its >=0 filter.
type Document struct {
	ID            string `json:"id"`
	Slug          string `json:"slug"`
	Collection    int64  `json:"collection"`
	Num           int64  `json:"num"`
	Model         string `json:"model"`
	Pattern       string `json:"pattern"`
	Backdrop      string `json:"backdrop"`
	Listed        bool   `json:"listed"`
	PriceUSDMicro *int64 `json:"price_usd_micro,omitempty"`
	PriceStars    *int64 `json:"price_stars,omitempty"`
	PriceGram     *int64 `json:"price_gram,omitempty"`
}

// SkipReason classifies why a row produced no document. Skipped rows are
// counted by the runner and never imported partially.
type SkipReason string

const (
	// SkipReasonOverflow: a native price (NUMERIC(38,0) minor text) does
	// not fit the int64 document field. The document is skipped whole,
	// never wrapped, truncated, or clamped, because the adapter sorts on
	// these int64 fields.
	SkipReasonOverflow SkipReason = "int64_overflow"
	// SkipReasonInvalid: the row cannot form a schema-valid document
	// (empty slug/attribute, out-of-range num, non-canonical or negative
	// price). Importing it would fail the Typesense batch server-side, so
	// it is skipped and counted locally instead.
	SkipReasonInvalid SkipReason = "invalid_row"
)

// SkipError is returned by MapDocument for skipped rows. It carries only
// a reason and a schema field name -- never row values -- so it is safe to
// log.
type SkipError struct {
	Reason SkipReason
	Field  string
}

func (e *SkipError) Error() string {
	return fmt.Sprintf("typesense-indexer: row skipped (%s, field %s)", e.Reason, e.Field)
}

// maxAdapterNum mirrors the adapter's num filter range (uint32).
const maxAdapterNum = 4294967295

// MapDocument maps one projected row to a Typesense document. A nil error
// guarantees the document satisfies the schema and every price fits
// int64. On any problem it returns a *SkipError (see SkipError) and the
// zero Document.
func MapDocument(row Row) (Document, error) {
	if row.Slug == "" {
		return Document{}, &SkipError{Reason: SkipReasonInvalid, Field: "slug"}
	}
	if row.GiftID <= 0 {
		return Document{}, &SkipError{Reason: SkipReasonInvalid, Field: "collection"}
	}
	if row.Num < 0 || row.Num > maxAdapterNum {
		return Document{}, &SkipError{Reason: SkipReasonInvalid, Field: "num"}
	}
	for _, attr := range []struct{ field, value string }{
		{"model", row.Model}, {"pattern", row.Pattern}, {"backdrop", row.Backdrop},
	} {
		if attr.value == "" {
			return Document{}, &SkipError{Reason: SkipReasonInvalid, Field: attr.field}
		}
	}
	doc := Document{
		ID: row.Slug, Slug: row.Slug, Collection: row.GiftID, Num: row.Num,
		Model: row.Model, Pattern: row.Pattern, Backdrop: row.Backdrop, Listed: row.Listed,
	}
	if row.PriceUSDMicro != nil {
		if *row.PriceUSDMicro < 0 {
			return Document{}, &SkipError{Reason: SkipReasonInvalid, Field: "price_usd_micro"}
		}
		v := *row.PriceUSDMicro
		doc.PriceUSDMicro = &v
	}
	stars, err := mapNativePrice(row.PriceStarsMinor, money.Stars, "price_stars")
	if err != nil {
		return Document{}, err
	}
	doc.PriceStars = stars
	gram, err := mapNativePrice(row.PriceGramMinor, money.Gram, "price_gram")
	if err != nil {
		return Document{}, err
	}
	doc.PriceGram = gram
	return doc, nil
}

// mapNativePrice converts canonical NUMERIC(38,0) minor-unit text to the
// int64 document value. money.FromMinor enforces the canonical-digit and
// 38-digit rules of the gateway DB shapes; a value that is canonical but
// wider than int64 is an overflow skip, never a wrap.
func mapNativePrice(minor *string, currency money.Currency, field string) (*int64, error) {
	if minor == nil {
		return nil, nil
	}
	amount, err := money.FromMinor(string(currency), *minor)
	if err != nil {
		return nil, &SkipError{Reason: SkipReasonInvalid, Field: field}
	}
	v, err := strconv.ParseInt(amount.MinorUnits(), 10, 64)
	if err != nil {
		return nil, &SkipError{Reason: SkipReasonOverflow, Field: field}
	}
	return &v, nil
}

// IsSkipError reports whether err is a per-row skip (errors.As target).
func IsSkipError(err error) (*SkipError, bool) {
	var skip *SkipError
	if errors.As(err, &skip) {
		return skip, true
	}
	return nil, false
}
