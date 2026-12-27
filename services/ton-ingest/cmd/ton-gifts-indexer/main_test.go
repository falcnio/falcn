package main

import (
	"testing"
	"time"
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
