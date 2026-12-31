package main

import (
	"strings"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/normalize"
	"github.com/falcnio/falcn/libs/toncenter"
)

func TestSaleToListingGetgemsAndFragment(t *testing.T) {
	now := time.Date(2026, 12, 27, 16, 0, 0, 0, time.UTC)
	it := knownItem{
		GiftID:     "5936013938331222567",
		Slug:       "PlushPepe-1",
		Num:        1,
		NFTAddress: "0:a165010745c220dd9bc030b8d6041928f7777be260969cd5b8bf9b42cca65218",
	}
	sale := &tonAPISale{
		Market: &tonAPIAccount{Name: "Getgems Sales"},
		Price:  &tonAPIPrice{CurrencyType: "native", Value: "15000000000000"},
	}
	listing, ok := saleToListing(it, sale, now)
	if !ok {
		t.Fatal("expected valid getgems listing")
	}
	if listing.Market != "getgems" || listing.Currency != "GRAM" || listing.PriceNative != "15000000000000" {
		t.Fatalf("unexpected listing: %+v", listing)
	}
	if err := listing.Validate(now); err != nil {
		t.Fatalf("listing validation failed: %v", err)
	}

	// Non-native / unknown market rejected cleanly.
	if _, ok := saleToListing(it, &tonAPISale{Market: &tonAPIAccount{Name: "UnknownMarket"}, Price: sale.Price}, now); ok {
		t.Fatal("expected unknown market to be skipped")
	}
}

func TestHistoryToTransfersExtractsCanonicalFinal(t *testing.T) {
	now := time.Date(2026, 12, 27, 16, 0, 0, 0, time.UTC)
	nft := "0:a165010745c220dd9bc030b8d6041928f7777be260969cd5b8bf9b42cca65218"
	coll := "0:8305b4186efde7f754f0cb00510fd62b24db8d5666c3dd2a6ba6aea15880c756"
	sender := "0:158136239adb15dd59df90c641f9efd312cfeb8664f218f4c3e5fce9d95e6c07"
	recipient := "0:464bfdd23d1b59def74e0d7c82c4973ad4d6f6112545688adf11c06e747cafa0"
	tx := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	hist := []tonAPIHistoryEvent{
		{
			EventID:   tx,
			Timestamp: now.Add(-time.Hour).Unix(),
			LT:        55123456000001,
			Actions: []tonAPIHistoryAct{
				{
					Type:   "NftItemTransfer",
					Status: "ok",
					NFTItemTransfer: &tonAPINFTTransferAct{
						Sender:    &tonAPIAccount{Address: sender},
						Recipient: &tonAPIAccount{Address: recipient},
						NFT:       nft,
					},
				},
			},
		},
		{
			EventID:   "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
			Timestamp: now.Add(-time.Minute).Unix(),
			LT:        55123456000002,
			InProg:    true, // skipped while in progress
		},
	}

	got := historyToTransfers(nft, coll, hist, now)
	if len(got) != 1 {
		t.Fatalf("got %d transfers, want 1", len(got))
	}
	if err := got[0].Validate(now); err != nil {
		t.Fatalf("transfer validation failed: %v", err)
	}
	if got[0].ToWallet == nil || *got[0].ToWallet != recipient {
		t.Fatalf("unexpected recipient: %v", got[0].ToWallet)
	}
}

func TestHolderOf(t *testing.T) {
	address := func(c string) string { return "0:" + strings.Repeat(c, 64) }
	now := time.Date(2026, 12, 27, 16, 0, 0, 0, time.UTC)
	item := knownItem{Slug: "FixtureBloom-1", NFTAddress: address("1")}
	collection := address("c")

	holder, ok := holderOf(item, collection, tonAPINFTItem{Owner: &tonAPIAccount{Address: address("2"), Name: "fixture.ton", IsWallet: true}}, now)
	if !ok || holder.Wallet != address("2") || holder.Label == nil || *holder.Label != "fixture.ton" || holder.IsWallet == nil || !*holder.IsWallet {
		t.Fatalf("holder=%+v ok=%v", holder, ok)
	}
	// On sale: the contract holds it, the seller owns it.
	contract := &tonAPIAccount{Address: address("4")}
	sold := tonAPINFTItem{Owner: contract, Sale: &tonAPISale{Owner: &tonAPIAccount{Address: address("5"), Name: "someone.t.me", IsWallet: true}}}
	holder, ok = holderOf(item, collection, sold, now)
	if !ok || holder.Wallet != address("5") || holder.Label != nil {
		t.Fatalf("seller=%+v ok=%v", holder, ok)
	}
	if _, ok := holderOf(item, collection, tonAPINFTItem{Owner: contract, Sale: &tonAPISale{}}, now); ok {
		t.Fatal("sale contract recorded as owner")
	}
	if _, ok := holderOf(item, collection, tonAPINFTItem{}, now); ok {
		t.Fatal("missing owner recorded")
	}
}

func TestSellerOfSaleContracts(t *testing.T) {
	address := func(c string) string { return "0:" + strings.Repeat(c, 64) }
	no, yes := false, true
	label := "some.ton"
	holder := normalize.Holder{NFTAddress: address("1"), Wallet: address("4"), Label: &label, IsWallet: &no}
	if !needsContractCheck(holder, tonAPINFTItem{}) || needsContractCheck(holder, tonAPINFTItem{Sale: &tonAPISale{}}) {
		t.Fatal("only unexplained contracts need a check")
	}
	wallet := holder
	wallet.IsWallet = &yes
	if needsContractCheck(wallet, tonAPINFTItem{}) {
		t.Fatal("a wallet was queued as a contract")
	}
	// Some other contract is the holder itself.
	if got, ok := sellerOf(holder, accountState{CodeHash: "other"}); !ok || got.Wallet != holder.Wallet {
		t.Fatalf("other contract: %+v ok=%v", got, ok)
	}
	// Unknown code, or a sale contract that cannot be read, names no owner.
	for _, account := range []accountState{{}, {CodeHash: toncenter.TelegramSaleCodeHash, DataBOC: "bad"}} {
		if got, ok := sellerOf(holder, account); ok {
			t.Fatalf("owner guessed: %+v", got)
		}
	}
}
