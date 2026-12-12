package typesenseindexer

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func int64p(v int64) *int64    { return &v }
func stringp(v string) *string { return &v }

func baseRow() Row {
	return Row{
		Slug:               "PlushPeach-42",
		GiftID:             5000000000000000001,
		Num:                42,
		CollectionPublicID: "plush-peach",
		Model:              "Model01",
		Pattern:            "Pattern01",
		Backdrop:           "Backdrop01",
		Listed:             true,
		PriceUSDMicro:      int64p(1250000),
		PriceStarsMinor:    stringp("1500"),
		PriceGramMinor:     stringp("2500000000"),
	}
}

// TestCollectionSchemaSnapshot pins the exact create payload. The adapter
// contract it must satisfy: slug query_by, collection facet as decimal
// gift_id, model/pattern/backdrop facets, listed filter, num sort/filter,
// price_usd_micro sort.
func TestCollectionSchemaSnapshot(t *testing.T) {
	got, err := json.MarshalIndent(CollectionSchemaFor("items"), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "name": "items",
  "fields": [
    {
      "name": "id",
      "type": "string"
    },
    {
      "name": "slug",
      "type": "string",
      "sort": true
    },
    {
      "name": "collection",
      "type": "int64",
      "facet": true,
      "sort": true
    },
    {
      "name": "num",
      "type": "int64",
      "sort": true
    },
    {
      "name": "model",
      "type": "string",
      "facet": true
    },
    {
      "name": "pattern",
      "type": "string",
      "facet": true
    },
    {
      "name": "backdrop",
      "type": "string",
      "facet": true
    },
    {
      "name": "listed",
      "type": "bool",
      "facet": true
    },
    {
      "name": "price_usd_micro",
      "type": "int64",
      "sort": true,
      "optional": true
    },
    {
      "name": "price_stars",
      "type": "int64",
      "sort": true,
      "optional": true
    },
    {
      "name": "price_gram",
      "type": "int64",
      "sort": true,
      "optional": true
    }
  ]
}`
	if string(got) != want {
		t.Fatalf("schema snapshot mismatch:\ngot:\n%s\nwant:\n%s", got, want)
	}
}

func TestCollectionSchemaNames(t *testing.T) {
	if got := CollectionSchemaFor("").Name; got != DefaultCollection {
		t.Fatalf("empty name = %q, want default %q", got, DefaultCollection)
	}
	if got := CollectionSchemaFor("  custom_1 ").Name; got != "custom_1" {
		t.Fatalf("custom name = %q, want custom_1", got)
	}
	// No separate gift_id field: collection (int64 gift_id) is the field
	// the adapter facets/filters/sorts on.
	for _, f := range CollectionSchemaFor("items").Fields {
		if f.Name == "gift_id" {
			t.Fatal("schema must not carry a separate gift_id field; collection is the int64 gift_id")
		}
	}
}

func TestMapDocumentTable(t *testing.T) {
	full := baseRow()
	unlisted := baseRow()
	unlisted.Listed = false
	unlisted.PriceUSDMicro, unlisted.PriceStarsMinor, unlisted.PriceGramMinor = nil, nil, nil
	usdOnly := baseRow()
	usdOnly.PriceStarsMinor, usdOnly.PriceGramMinor = nil, nil
	zeroPrice := baseRow()
	zeroPrice.PriceUSDMicro = int64p(0)
	zeroPrice.PriceStarsMinor = stringp("0")

	cases := []struct {
		name   string
		row    Row
		want   string // exact JSON; empty when skip expected
		reason SkipReason
		field  string
	}{
		{
			name: "full row",
			row:  full,
			want: `{"id":"PlushPeach-42","slug":"PlushPeach-42","collection":5000000000000000001,"num":42,"model":"Model01","pattern":"Pattern01","backdrop":"Backdrop01","listed":true,"price_usd_micro":1250000,"price_stars":1500,"price_gram":2500000000}`,
		},
		{
			name: "unlisted without prices omits all price fields",
			row:  unlisted,
			want: `{"id":"PlushPeach-42","slug":"PlushPeach-42","collection":5000000000000000001,"num":42,"model":"Model01","pattern":"Pattern01","backdrop":"Backdrop01","listed":false}`,
		},
		{
			name: "usd only omits native fields",
			row:  usdOnly,
			want: `{"id":"PlushPeach-42","slug":"PlushPeach-42","collection":5000000000000000001,"num":42,"model":"Model01","pattern":"Pattern01","backdrop":"Backdrop01","listed":true,"price_usd_micro":1250000}`,
		},
		{
			name: "zero prices are present values, not absent",
			row:  zeroPrice,
			want: `{"id":"PlushPeach-42","slug":"PlushPeach-42","collection":5000000000000000001,"num":42,"model":"Model01","pattern":"Pattern01","backdrop":"Backdrop01","listed":true,"price_usd_micro":0,"price_stars":0,"price_gram":2500000000}`,
		},
		{
			name: "native price at int64 max accepted",
			row:  func() Row { r := baseRow(); r.PriceStarsMinor = stringp("9223372036854775807"); return r }(),
			want: `{"id":"PlushPeach-42","slug":"PlushPeach-42","collection":5000000000000000001,"num":42,"model":"Model01","pattern":"Pattern01","backdrop":"Backdrop01","listed":true,"price_usd_micro":1250000,"price_stars":9223372036854775807,"price_gram":2500000000}`,
		},
		{
			name:   "native price above int64 max overflows",
			row:    func() Row { r := baseRow(); r.PriceStarsMinor = stringp("9223372036854775808"); return r }(),
			reason: SkipReasonOverflow, field: "price_stars",
		},
		{
			name:   "huge gram price (38 digits) overflows",
			row:    func() Row { r := baseRow(); r.PriceGramMinor = stringp(strings.Repeat("9", 38)); return r }(),
			reason: SkipReasonOverflow, field: "price_gram",
		},
		{
			name:   "empty slug invalid",
			row:    func() Row { r := baseRow(); r.Slug = ""; return r }(),
			reason: SkipReasonInvalid, field: "slug",
		},
		{
			name:   "empty model invalid",
			row:    func() Row { r := baseRow(); r.Model = ""; return r }(),
			reason: SkipReasonInvalid, field: "model",
		},
		{
			name:   "negative num invalid",
			row:    func() Row { r := baseRow(); r.Num = -1; return r }(),
			reason: SkipReasonInvalid, field: "num",
		},
		{
			name:   "num above adapter uint32 range invalid",
			row:    func() Row { r := baseRow(); r.Num = 4294967296; return r }(),
			reason: SkipReasonInvalid, field: "num",
		},
		{
			name:   "zero gift id invalid",
			row:    func() Row { r := baseRow(); r.GiftID = 0; return r }(),
			reason: SkipReasonInvalid, field: "collection",
		},
		{
			name:   "negative usd invalid",
			row:    func() Row { r := baseRow(); r.PriceUSDMicro = int64p(-1); return r }(),
			reason: SkipReasonInvalid, field: "price_usd_micro",
		},
		{
			name:   "non-canonical native (leading zeros) invalid",
			row:    func() Row { r := baseRow(); r.PriceGramMinor = stringp("007"); return r }(),
			reason: SkipReasonInvalid, field: "price_gram",
		},
		{
			name:   "negative native invalid",
			row:    func() Row { r := baseRow(); r.PriceStarsMinor = stringp("-5"); return r }(),
			reason: SkipReasonInvalid, field: "price_stars",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := MapDocument(tc.row)
			if tc.reason != "" {
				skip, ok := IsSkipError(err)
				if !ok {
					t.Fatalf("err = %v, want SkipError(%s)", err, tc.reason)
				}
				if skip.Reason != tc.reason || skip.Field != tc.field {
					t.Fatalf("skip = %+v, want {%s %s}", skip, tc.reason, tc.field)
				}
				if doc != (Document{}) {
					t.Fatalf("skipped row returned non-zero document %+v", doc)
				}
				return
			}
			if err != nil {
				t.Fatalf("MapDocument error: %v", err)
			}
			got, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("document JSON mismatch:\n got: %s\nwant: %s", got, tc.want)
			}
			// The public collection id must never leak into the document:
			// the adapter expects numeric gift_id in `collection`.
			if strings.Contains(string(got), tc.row.CollectionPublicID) || strings.Contains(string(got), "gift_id") {
				t.Fatalf("document leaks public collection id: %s", got)
			}
			if doc.ID != doc.Slug || doc.Collection != tc.row.GiftID {
				t.Fatalf("id/collection identity wrong: %+v", doc)
			}
		})
	}
}

func TestMapDocumentInt64Bounds(t *testing.T) {
	if math.MaxInt64 != 9223372036854775807 {
		t.Fatal("test assumes 64-bit int64")
	}
	row := baseRow()
	row.PriceStarsMinor = stringp("9223372036854775807")
	doc, err := MapDocument(row)
	if err != nil {
		t.Fatalf("MaxInt64 native price rejected: %v", err)
	}
	if doc.PriceStars == nil || *doc.PriceStars != math.MaxInt64 {
		t.Fatalf("PriceStars = %v, want MaxInt64", doc.PriceStars)
	}
}
