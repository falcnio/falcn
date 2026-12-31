package events

import (
	"strings"
	"testing"
	"time"
)

func uint32p(v uint32) *uint32 { return &v }
func uint16p(v uint16) *uint16 { return &v }
func stringp(v string) *string { return &v }
func rawAddr(c string) string  { return "0:" + strings.Repeat(c, 64) }

func validMinted() ItemMintedPayload {
	return ItemMintedPayload{
		GiftID: "5000000000000000001", Slug: "FixtureBloom-1", Num: 1, Origin: OriginUpgrade,
		Attributes: MintedAttributes{
			Model:    MintedAttribute{Name: "Alpha", RarityPermille: uint16p(15), DocumentID: "6000000000000000001"},
			Pattern:  MintedAttribute{Name: "Orbit", RarityTier: "rare", DocumentID: "6000000000000000002"},
			Backdrop: MintedAttribute{Name: "Charcoal", RarityTier: "uncommon", BackdropID: uint32p(77), Colors: &MintedColors{"#2c2c2c", "#0b0b0b", "#4a4a4a", "#ffffff"}},
		},
	}
}

func TestSupplyChangedNullVersusZeroAndNoChange(t *testing.T) {
	nullToZero := SupplyChangedPayload{GiftID: "1", NewIssued: uint32p(0), NewTotal: uint32p(0)}
	if nullToZero.Validate() != nil {
		t.Fatal("null-to-observed-zero transition rejected")
	}
	allNull := SupplyChangedPayload{GiftID: "1"}
	if allNull.Validate() == nil {
		t.Fatal("all-null supply accepted as a change")
	}
	zero := SupplyChangedPayload{GiftID: "1", OldIssued: uint32p(0), OldTotal: uint32p(0), NewIssued: uint32p(0), NewTotal: uint32p(5)}
	if zero.Validate() != nil {
		t.Fatal("observed zero supply rejected")
	}
	noChange := SupplyChangedPayload{GiftID: "1", OldIssued: uint32p(3), OldTotal: uint32p(9), NewIssued: uint32p(3), NewTotal: uint32p(9)}
	if noChange.Validate() == nil {
		t.Fatal("unchanged supply accepted as a change event")
	}
	badPair := SupplyChangedPayload{GiftID: "1", NewIssued: uint32p(10), NewTotal: uint32p(9)}
	if badPair.Validate() == nil {
		t.Fatal("issued above total accepted")
	}
	if (CollectionAddedPayload{GiftID: "01"}).Validate() == nil {
		t.Fatal("noncanonical gift id accepted")
	}
	if (CollectionAddedPayload{GiftID: "1", Title: stringp(" ")}).Validate() == nil {
		t.Fatal("blank title accepted")
	}
}

func TestItemMintedPayloadRules(t *testing.T) {
	if validMinted().Validate() != nil {
		t.Fatal("valid minted payload rejected")
	}
	cases := map[string]func(*ItemMintedPayload){
		"slug num mismatch": func(p *ItemMintedPayload) { p.Num = 2 },
		"bad origin":        func(p *ItemMintedPayload) { p.Origin = "theft" },
		"both rarities":     func(p *ItemMintedPayload) { p.Attributes.Model.RarityTier = "rare" },
		"no rarity":         func(p *ItemMintedPayload) { p.Attributes.Pattern.RarityTier = "" },
		"backdrop doc":      func(p *ItemMintedPayload) { p.Attributes.Backdrop.DocumentID = "7" },
		"model backdrop id": func(p *ItemMintedPayload) { p.Attributes.Model.BackdropID = uint32p(1) },
		"uppercase color":   func(p *ItemMintedPayload) { p.Attributes.Backdrop.Colors.Center = "#2C2C2C" },
		"bad nft":           func(p *ItemMintedPayload) { p.NFTAddress = stringp("EQfriendly") },
	}
	for name, mutate := range cases {
		payload := validMinted()
		mutate(&payload)
		if payload.Validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestListingPayloadRules(t *testing.T) {
	when := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	created := ListingCreatedPayload{GiftID: "5000000000000000001", Slug: "FixtureBloom-1", Num: 1, Market: "mrkt", Currency: "GRAM", PriceNative: "1250000000000", ListedAt: when, PriceChangedAt: when}
	if created.Validate() != nil {
		t.Fatal("valid listing-created rejected")
	}
	bad := created
	bad.PriceNative = "0"
	if bad.Validate() == nil {
		t.Fatal("zero price accepted")
	}
	bad = created
	bad.Market = "unknown-venue"
	if bad.Validate() == nil {
		t.Fatal("unknown market accepted")
	}
	bad = created
	bad.Currency = "EUR"
	if bad.Validate() == nil {
		t.Fatal("unknown currency accepted")
	}
	changed := ListingPriceChangedPayload{GiftID: created.GiftID, Slug: created.Slug, Num: 1, Market: "mrkt", Currency: "GRAM", NewPriceNative: "999", ListedAt: when, PriceChangedAt: when.Add(time.Hour)}
	if changed.Validate() != nil {
		t.Fatal("valid price-changed with null old price rejected")
	}
	// Dual-currency secondary pair: valid distinct pair passes; same
	// currency or unpaired fields fail.
	dual := created
	dual.Currency = "STARS"
	dual.PriceNative = "140000"
	starsSecond, tonPrice := "GRAM", "5000000000"
	dual.Currency2, dual.PriceNative2 = &starsSecond, &tonPrice
	if dual.Validate() != nil {
		t.Fatal("valid dual-currency listing-created rejected")
	}
	badDual := dual
	badDual.Currency2 = &dual.Currency
	if badDual.Validate() == nil {
		t.Fatal("secondary currency equal to primary accepted")
	}
	badDual = dual
	badDual.PriceNative2 = nil
	if badDual.Validate() == nil {
		t.Fatal("unpaired secondary price accepted")
	}
	removed := ListingRemovedPayload{GiftID: created.GiftID, Slug: created.Slug, Num: 1, Market: "mrkt", Reason: ListingRemovedDelisted}
	if removed.Validate() != nil {
		t.Fatal("valid removed with null last price rejected")
	}
	removed.Reason = "vanished"
	if removed.Validate() == nil {
		t.Fatal("unknown removal reason accepted")
	}
}

func TestNameStateChangedPayloadRules(t *testing.T) {
	price := "500"
	wallet := rawAddr("9")
	valid := NameStateChangedPayload{Kind: NameUsername, Value: "alice_1", ToState: "auction", PriceNative: &price, Currency: stringp("GRAM"), OwnerWallet: &wallet}
	if valid.Validate() != nil {
		t.Fatal("valid username payload rejected")
	}
	number := NameStateChangedPayload{Kind: NameNumber, Value: "88812345678", ToState: "available"}
	if number.Validate() != nil {
		t.Fatal("valid number payload rejected")
	}
	for _, mutate := range []func(*NameStateChangedPayload){
		func(p *NameStateChangedPayload) { p.Value = "Alice" },
		func(p *NameStateChangedPayload) { p.Value = "1alice" },
		func(p *NameStateChangedPayload) { p.ToState = "sold" },
		func(p *NameStateChangedPayload) { p.Currency = nil },
		func(p *NameStateChangedPayload) { p.Kind = "зеркало" },
	} {
		bad := valid
		mutate(&bad)
		if bad.Validate() == nil {
			t.Fatalf("invalid payload accepted: %+v", bad)
		}
	}
	badNumber := number
	badNumber.Value = "+888123"
	if badNumber.Validate() == nil {
		t.Fatal("plus-prefixed number accepted as canonical")
	}
}

func TestOwnerChangedPayloadRules(t *testing.T) {
	valid := OwnerChangedPayload{
		NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"),
		FromWallet: stringp(rawAddr("2")), ToWallet: stringp(rawAddr("3")),
		TxHash: strings.Repeat("a", 64), LT: "18446744073709551615", MsgIndex: 0,
	}
	if valid.Validate() != nil {
		t.Fatal("valid owner-changed payload rejected")
	}
	noWallet := valid
	noWallet.FromWallet, noWallet.ToWallet = nil, nil
	if noWallet.Validate() == nil {
		t.Fatal("wallet-less transfer accepted")
	}
	zeroLT := valid
	zeroLT.LT = "0"
	if zeroLT.Validate() == nil {
		t.Fatal("zero logical time accepted")
	}
	upperTx := valid
	upperTx.TxHash = strings.Repeat("A", 64)
	if upperTx.Validate() == nil {
		t.Fatal("uppercase tx hash accepted")
	}
	badSlug := valid
	badSlug.Slug = stringp("not a slug")
	if badSlug.Validate() == nil {
		t.Fatal("malformed slug accepted")
	}
}

func TestOwnerStatePayloadRules(t *testing.T) {
	wallet := true
	valid := OwnerChangedPayload{
		NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"),
		ToWallet: stringp(rawAddr("3")), Basis: BasisState,
		ToLabel: stringp("fixture.ton"), ToIsWallet: &wallet,
	}
	if valid.Validate() != nil {
		t.Fatal("valid state observation rejected")
	}
	for name, change := range map[string]func(*OwnerChangedPayload){
		"invented transaction": func(p *OwnerChangedPayload) { p.TxHash, p.LT = strings.Repeat("a", 64), "7" },
		"no holder":            func(p *OwnerChangedPayload) { p.ToWallet = nil },
		"empty label":          func(p *OwnerChangedPayload) { p.ToLabel = stringp("") },
		"long label":           func(p *OwnerChangedPayload) { p.ToLabel = stringp(strings.Repeat("a", 129)) },
		"unknown basis":        func(p *OwnerChangedPayload) { p.Basis = "guess" },
		"label on a transfer": func(p *OwnerChangedPayload) {
			p.Basis, p.TxHash, p.LT = "", strings.Repeat("a", 64), "7"
		},
	} {
		bad := valid
		change(&bad)
		if bad.Validate() == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}

func TestCustodyChangedPayloadRules(t *testing.T) {
	valid := CustodyChangedPayload{
		Slug: "FixtureBloom-1", NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"),
		Custody: CustodyInTelegram, Basis: BasisState,
	}
	if valid.Validate() != nil {
		t.Fatal("valid custody payload rejected")
	}
	for name, change := range map[string]func(*CustodyChangedPayload){
		"other custody": func(p *CustodyChangedPayload) { p.Custody = CustodyOnChain },
		"no basis":      func(p *CustodyChangedPayload) { p.Basis = "" },
		"bad slug":      func(p *CustodyChangedPayload) { p.Slug = "nope" },
		"bad address":   func(p *CustodyChangedPayload) { p.NFTAddress = "x" },
	} {
		bad := valid
		change(&bad)
		if bad.Validate() == nil {
			t.Fatalf("%s accepted", name)
		}
	}
}
