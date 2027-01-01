package sources

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/events"
)

var observed = time.Date(2026, 12, 1, 0, 0, 10, 0, time.UTC)
var testNow = observed.Add(time.Minute)

func pointer[T any](value T) *T  { return &value }
func address(char string) string { return "0:" + strings.Repeat(char, 64) }
func sampleGift() Gift {
	return Gift{Meta: Meta{1, "telegram", "telegram", observed}, GiftID: "5000000000000000001", Slug: "FixtureBloom-1", Num: 1, Attributes: Attributes{
		Model:    Attribute{Name: "Alpha", Rarity: Rarity{Permille: pointer(uint16(15))}, DocumentID: "6000000000000000001"},
		Pattern:  Attribute{Name: "Orbit", Rarity: Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
		Backdrop: Attribute{Name: "Charcoal", Rarity: Rarity{Tier: "uncommon"}, BackdropID: pointer(uint32(77)), Colors: &Colors{"#2c2c2c", "#0b0b0b", "#4a4a4a", "#ffffff"}},
	}}
}
func sampleTransfer() Transfer {
	return Transfer{Meta: Meta{1, "ton", "tonapi", observed}, TxHash: strings.Repeat("a", 64), LT: "18446744073709551615", Finality: "pending", EventTime: observed.Add(-time.Second), NFTAddress: address("1"), CollectionAddress: address("c"), FromWallet: pointer(address("2")), ToWallet: pointer(address("3"))}
}
func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestSourceJSONRoundTripAndPrecision(t *testing.T) {
	gift := sampleGift()
	var restored Gift
	data := mustJSON(t, gift)
	if err := json.Unmarshal(data, &restored); err != nil || restored.Validate(testNow) != nil || restored.GiftID != gift.GiftID {
		t.Fatalf("gift round trip failed: %v", err)
	}
	transfer := sampleTransfer()
	var decoded Transfer
	if err := json.Unmarshal(mustJSON(t, transfer), &decoded); err != nil || decoded.Validate(testNow) != nil || decoded.LT != "18446744073709551615" {
		t.Fatalf("transfer precision lost: %v", err)
	}
	data[0] = 'x'
	if json.Unmarshal(data, &restored) == nil {
		t.Fatal("invalid JSON accepted")
	}
}

func TestClosedWireBoundaryRejectsPrivateAndAmbiguousData(t *testing.T) {
	good := string(mustJSON(t, sampleGift()))
	for name, bad := range map[string]string{
		"private owner":      strings.Replace(good, `"crafted":false`, `"owner_id":"private-marker","crafted":false`, 1),
		"nested trail":       strings.Replace(good, `"name":"Alpha"`, `"name":"Alpha","original_details":{"message":"private-marker"}`, 1),
		"missing flag":       strings.Replace(good, `,"crafted":false`, "", 1),
		"null flag":          strings.Replace(good, `"crafted":false`, `"crafted":null`, 1),
		"duplicate identity": strings.Replace(good, `"gift_id":"5000000000000000001"`, `"gift_id":"1","gift_id":"5000000000000000001"`, 1),
		"case alias":         strings.Replace(good, `"gift_id":"5000000000000000001"`, `"gift_id":"5000000000000000001","GIFT_ID":"2"`, 1),
		"numeric id":         strings.Replace(good, `"gift_id":"5000000000000000001"`, `"gift_id":5000000000000000001`, 1),
		"unknown attribute":  strings.Replace(good, `"name":"Alpha"`, `"name":"Alpha","bidder_id":"private-marker"`, 1),
		"trailing object":    good + `{}`,
	} {
		t.Run(name, func(t *testing.T) {
			var value Gift
			err := json.Unmarshal([]byte(bad), &value)
			if err == nil || strings.Contains(err.Error(), "private-marker") {
				t.Fatalf("untrusted observation accepted or echoed: %v", err)
			}
		})
	}
}

func TestMissingZeroValuedFactsDoNotBecomeObservations(t *testing.T) {
	var collection Collection
	if json.Unmarshal([]byte(`{"gift_id":"1","title":"Fixture","total":0}`), &collection) == nil {
		t.Fatal("missing issued supply defaulted to zero")
	}
	var page TransferPage
	if json.Unmarshal([]byte(`{"transfers":[]}`), &page) == nil {
		t.Fatal("missing cursor silently truncated the stream")
	}
	var transfer Transfer
	bad := strings.Replace(string(mustJSON(t, sampleTransfer())), `,"msg_index":0`, "", 1)
	if json.Unmarshal([]byte(bad), &transfer) == nil {
		t.Fatal("missing message coordinate defaulted to zero")
	}
}

func TestCatalogUnknownSupplyIsExplicitAndDistinctFromZero(t *testing.T) {
	var unknown, zero Collection
	if json.Unmarshal([]byte(`{"gift_id":"1","title":null,"issued":null,"total":null}`), &unknown) != nil || unknown.Validate() != nil || unknown.Issued != nil || unknown.Title != nil || unknown.Total != nil {
		t.Fatal("unavailable catalog facts were fabricated or rejected")
	}
	if json.Unmarshal([]byte(`{"gift_id":"1","title":"Measured","issued":0,"total":0}`), &zero) != nil || zero.Validate() != nil || zero.Issued == nil || *zero.Issued != 0 {
		t.Fatal("observed zero supply lost its meaning")
	}
	if strings.Contains(string(mustJSON(t, unknown)), `"issued":0`) {
		t.Fatal("unavailable supply serialized as an observed zero")
	}
	zero.Issued = pointer(uint32(1))
	if zero.Validate() == nil {
		t.Fatal("issued supply exceeded known total")
	}
	// Resale-stock facts: absent/null stays unavailable, negative fails.
	var resale Collection
	if json.Unmarshal([]byte(`{"gift_id":"1","title":"Measured","issued":null,"total":10,"availability_resale":900,"resell_min_stars":140000}`), &resale) != nil || resale.Validate() != nil || resale.AvailabilityResale == nil || *resale.AvailabilityResale != 900 || resale.ResellMinStars == nil || *resale.ResellMinStars != 140000 {
		t.Fatalf("resale facts lost: %+v", resale)
	}
	var resaleNull Collection
	if json.Unmarshal([]byte(`{"gift_id":"1","title":null,"issued":null,"total":null,"availability_resale":null,"resell_min_stars":null}`), &resaleNull) != nil || resaleNull.AvailabilityResale != nil || resaleNull.ResellMinStars != nil {
		t.Fatal("absent resale facts fabricated")
	}
	negative := int64(-1)
	resale.AvailabilityResale = &negative
	if resale.Validate() == nil {
		t.Fatal("negative resale stock accepted")
	}
}

// Every field the runner can write must be accepted back: the strict decoder
// lists allowed names by hand, and a missed one stops the whole backfill.
func TestEveryCollectionFieldSurvivesTheStrictDecoder(t *testing.T) {
	count := int64(1)
	full := Collection{
		Original: &events.OriginalGift{DocumentID: "5", MIMEType: "application/x-tgsticker", Stars: "250"},
		GiftID:   "1", Title: pointer("Title"), Issued: pointer(uint32(1)), Total: pointer(uint32(2)),
		AvailabilityResale: &count, ResellMinStars: &count,
	}
	for fields, i := reflect.ValueOf(full), 0; i < fields.NumField(); i++ {
		if fields.Field(i).IsZero() {
			t.Fatalf("set %s in this test", fields.Type().Field(i).Name)
		}
	}
	var back Collection
	if err := json.Unmarshal(mustJSON(t, full), &back); err != nil || !reflect.DeepEqual(full, back) || back.Validate() != nil {
		t.Fatalf("collection lost in decoding: %+v %v", back, err)
	}
	for _, bad := range []string{`"original":null`, `"original":{"document_id":"5","mime_type":"application/x-tgsticker","stars":"250","sender":"1"}`} {
		var rejected Collection
		if json.Unmarshal([]byte(`{"gift_id":"1","title":null,"issued":null,"total":null,`+bad+`}`), &rejected) == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestSourceValidityAndCatalogHashSemantics(t *testing.T) {
	catalog := Catalog{Meta: Meta{1, "telegram", "telegram", observed}, Hash: "h1", Collections: []Collection{{GiftID: "1", Title: pointer("Title"), Issued: pointer(uint32(1)), Total: pointer(uint32(1))}}}
	if catalog.Validate(testNow) != nil {
		t.Fatal("valid catalog rejected")
	}
	catalog.NotModified = true
	if catalog.Validate(testNow) == nil {
		t.Fatal("not-modified catalog carried replacement state")
	}
	catalog.Collections = []Collection{}
	if catalog.Validate(testNow) != nil {
		t.Fatal("conditional catalog rejected")
	}
	catalog.NotModified = false
	catalog.Collections = []Collection{{GiftID: "1", Title: pointer("Title"), Issued: pointer(uint32(1)), Total: pointer(uint32(1))}, {GiftID: "1", Title: pointer("Title"), Issued: pointer(uint32(1)), Total: pointer(uint32(1))}}
	if catalog.Validate(testNow) == nil {
		t.Fatal("duplicate collection accepted")
	}
	gift := sampleGift()
	gift.Num = 2
	if gift.Validate(testNow) == nil {
		t.Fatal("slug and number disagree")
	}
	gift = sampleGift()
	gift.Attributes.Model.Rarity.Tier = "rare"
	if gift.Validate(testNow) == nil {
		t.Fatal("two rarity representations accepted")
	}
	gift = sampleGift()
	gift.ObservedAt = testNow.Add(time.Second)
	if gift.Validate(testNow) == nil {
		t.Fatal("future observation accepted")
	}
	transfer := sampleTransfer()
	transfer.EventTime = transfer.ObservedAt.Add(time.Second)
	if transfer.Validate(testNow) == nil {
		t.Fatal("event later than observation accepted")
	}
}

func TestProviderFailoverAndFinalityIdentity(t *testing.T) {
	pending := sampleTransfer()
	pendingID, _ := pending.ObservationID()
	other := pending
	other.Provider = "toncenter"
	otherID, _ := other.ObservationID()
	final := pending
	final.Finality = "final"
	finalID, _ := final.ObservationID()
	supersedes, _ := final.SupersedesID()
	if pendingID != otherID || finalID == pendingID || supersedes != pendingID {
		t.Fatal("provider/finality identity is inconsistent")
	}
	if predecessor, _ := pending.SupersedesID(); predecessor != "" {
		t.Fatal("pending event superseded another event")
	}
	for _, invalid := range []string{"+0:" + strings.Repeat("a", 64), "128:" + strings.Repeat("a", 64), "0:" + strings.Repeat("A", 64), "EQFriendlyAddress", "0:abc"} {
		other.NFTAddress = invalid
		if other.Validate(testNow) == nil {
			t.Errorf("noncanonical address accepted: %q", invalid)
		}
	}
}

func TestSourceErrorsDoNotInventRetryOrQuarantinePolicy(t *testing.T) {
	flood := &Error{Code: FloodWait, RetryAfterMS: 2500}
	if !flood.Valid() || !flood.Retryable() || flood.QuarantineSession() || flood.RetryAfter() != 2500*time.Millisecond {
		t.Fatal("invalid flood wait classification")
	}
	revoked := &Error{Code: SessionRevoked}
	if !revoked.QuarantineSession() || revoked.Retryable() {
		t.Fatal("revoked session was marked retryable")
	}
	invalid := &Error{Code: FloodWait, RetryAfterMS: -1}
	if invalid.Valid() || invalid.Retryable() || invalid.RetryAfter() != 0 {
		t.Fatal("invalid retry interval accepted")
	}
	invalid.Code = "private-marker"
	if strings.Contains(invalid.Error(), "private-marker") {
		t.Fatal("unvalidated source error echoed input")
	}
	var decoded Error
	if json.Unmarshal([]byte(`{"code":"SOURCE_UNAVAILABLE"}`), &decoded) == nil {
		t.Fatal("missing retry metadata defaulted silently")
	}
}

func FuzzGiftBoundary(f *testing.F) {
	data, _ := json.Marshal(sampleGift())
	f.Add(data)
	f.Add([]byte(`{"original_details":{}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var gift Gift
		err := json.Unmarshal(data, &gift)
		if err != nil {
			if !errors.Is(err, ErrInvalidObservation) && json.Valid(data) {
				t.Fatalf("unexpected error category: %v", err)
			}
			return
		}
		if gift.Validate(testNow) != nil {
			return
		}
		roundTrip := mustJSON(t, gift)
		var restored Gift
		if json.Unmarshal(roundTrip, &restored) != nil || restored.Validate(testNow) != nil || restored.GiftID != gift.GiftID || restored.Slug != gift.Slug {
			t.Fatal("validated observation did not round trip")
		}
	})
}

// A regression smoke measurement only: this is not live upstream throughput.
func BenchmarkGiftObservationDecode(b *testing.B) {
	data, _ := json.Marshal(sampleGift())
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		var value Gift
		if json.Unmarshal(data, &value) != nil || value.Validate(testNow) != nil {
			b.Fatal("fixture decode failed")
		}
	}
}
