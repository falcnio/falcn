package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/falcnio/falcn/libs/events"
)

func TestItemToNamePayloadNumberOwned(t *testing.T) {
	item := tonAPINFTItem{
		Address:  "0:6be366ae463f1729f81c6bd5c30d457e5c01873a9c50f2c6f22b41e7d0fea84d",
		Owner:    &tonAPIAccount{Address: "0:464bfdd23d1b59def74e0d7c82c4973ad4d6f6112545688adf11c06e747cafa0"},
		Metadata: &tonAPIMetadata{Name: "+888 0768 4929"},
	}
	got, err := itemToNamePayload(events.NameNumber, item)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Kind != events.NameNumber || got.Value != "88807684929" || got.ToState != "owned" {
		t.Fatalf("got=%+v", got)
	}
	if got.OwnerWallet == nil || *got.OwnerWallet != item.Owner.Address {
		t.Fatalf("owner=%v", got.OwnerWallet)
	}
	if got.PriceNative != nil || got.Currency != nil {
		t.Fatalf("unexpected price on owned item: %+v", got)
	}
}

func TestItemToNamePayloadUsernameForSale(t *testing.T) {
	item := tonAPINFTItem{
		Address:  "0:8f76b98377b90a50bdfc1cd7d16751dc7f5f998ec05e1f0ae24552760d833b7d",
		Owner:    &tonAPIAccount{Address: "0:71315f35cfe3911c7bbc651e1113135316c7eadf7280ee0105d7e2d9f80d46a7"},
		Metadata: &tonAPIMetadata{Name: "@Katrinakaif"},
		Sale: &tonAPISale{
			Owner: &tonAPIAccount{Address: "0:e10225471558a1cbb59cf73c8265cbe2aca02f804c1a893992dff468d21c15e9"},
			Price: &tonAPIPrice{CurrencyType: "native", Value: "30000000000000"},
		},
	}
	got, err := itemToNamePayload(events.NameUsername, item)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Kind != events.NameUsername || got.Value != "katrinakaif" || got.ToState != "for_sale" {
		t.Fatalf("got=%+v", got)
	}
	if got.PriceNative == nil || *got.PriceNative != "30000000000000" || got.Currency == nil || *got.Currency != "GRAM" {
		t.Fatalf("price=%v currency=%v", got.PriceNative, got.Currency)
	}
	if got.OwnerWallet == nil || *got.OwnerWallet != item.Sale.Owner.Address {
		t.Fatalf("expected sale owner wallet, got=%v", got.OwnerWallet)
	}
}

func TestItemToNamePayloadRejectsMalformed(t *testing.T) {
	bad := tonAPINFTItem{
		Address:  "not-an-address",
		Metadata: &tonAPIMetadata{Name: "+888 0768 4929"},
	}
	if _, err := itemToNamePayload(events.NameNumber, bad); err == nil {
		t.Fatal("expected error for invalid nft_address")
	}
	badUser := tonAPINFTItem{
		Address:  "0:8f76b98377b90a50bdfc1cd7d16751dc7f5f998ec05e1f0ae24552760d833b7d",
		Metadata: &tonAPIMetadata{Name: "@1starts_with_digit"},
	}
	if _, err := itemToNamePayload(events.NameUsername, badUser); err == nil {
		t.Fatal("expected error for username starting with digit")
	}
}

func TestRunDryRunPagination(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		offset := r.URL.Query().Get("offset")
		var resp tonAPIItemsResponse
		if offset == "0" {
			resp.NFTItems = []tonAPINFTItem{
				{
					Address:  "0:6be366ae463f1729f81c6bd5c30d457e5c01873a9c50f2c6f22b41e7d0fea84d",
					Owner:    &tonAPIAccount{Address: "0:464bfdd23d1b59def74e0d7c82c4973ad4d6f6112545688adf11c06e747cafa0"},
					Metadata: &tonAPIMetadata{Name: "+888 0768 4929"},
				},
				{
					Address:  "bad",
					Metadata: &tonAPIMetadata{Name: "+888 0000 0001"},
				},
			}
		} else {
			resp.NFTItems = []tonAPINFTItem{
				{
					Address:  "0:1111111111111111111111111111111111111111111111111111111111111111",
					Metadata: &tonAPIMetadata{Name: "+888 0768 4930"},
				},
			}
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	summary, err := run(context.Background(), srv.Client(), nil, events.NameNumber, FragmentNumbersCollection, srv.URL, "", 2, 0, 0, 0, true)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	if summary.Pages != 2 || summary.Fetched != 3 || summary.Appended != 2 || summary.Skipped != 1 || !summary.Exhausted || summary.NextOffset != 3 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}
