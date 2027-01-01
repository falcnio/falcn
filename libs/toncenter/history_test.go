package toncenter

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// Synthetic addresses, as Toncenter writes them (upper case) and as we keep them.
func wireAddress(b string) string { return "0:" + strings.Repeat(b, 32) }
func rawTestAddress(b string) string {
	return "0:" + strings.ToLower(strings.Repeat(b, 32))
}

func wireHash(b byte) string {
	return base64.StdEncoding.EncodeToString([]byte(strings.Repeat(string(b), 32)))
}
func hexHash(b byte) string { return strings.Repeat(fmt.Sprintf("%02x", b), 32) }

var (
	testNFT        = rawTestAddress("AA")
	testCollection = rawTestAddress("CC")
)

func historyClient(t *testing.T, key string, answer func(*http.Request) string) *Client {
	t.Helper()
	client, err := NewHistoryClient(key)
	if err != nil {
		t.Fatal(err)
	}
	client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(answer(r))), Header: http.Header{}}, nil
	})
	return client
}

func transferRow(lt string, from, to string, aborted bool) map[string]any {
	return map[string]any{
		"nft_address": wireAddress("AA"), "nft_collection": wireAddress("CC"),
		"transaction_hash": wireHash(lt[len(lt)-1]), "transaction_lt": lt, "transaction_now": 1_780_000_000,
		"transaction_aborted": aborted, "old_owner": wireAddress(from), "new_owner": wireAddress(to),
		"trace_id": wireHash('t'), "forward_payload": "c2VjcmV0", "decoded_forward_payload": map[string]any{"comment": "for my friend"},
	}
}

func encode(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestNFTTransfers(t *testing.T) {
	body := encode(t, map[string]any{
		"nft_transfers": []any{
			transferRow("101", "11", "22", false),
			transferRow("102", "22", "33", true), // did not happen
			transferRow("103", "22", "44", false),
		},
		"address_book": map[string]any{
			wireAddress("11"): map[string]any{"domain": "Seller.ton", "interfaces": []string{"wallet_v5r1"}},
			wireAddress("22"): map[string]any{"domain": nil, "interfaces": nil},
			wireAddress("44"): map[string]any{"domain": "someone.t.me", "interfaces": []string{"nft_sale_getgems_v4"}},
			wireAddress("99"): map[string]any{"domain": "unrelated.ton", "interfaces": []string{"wallet_v4r2"}},
		},
		"metadata": map[string]any{},
	})
	var asked *http.Request
	client := historyClient(t, "", func(r *http.Request) string { asked = r; return body })

	got, err := client.NFTTransfers(context.Background(), testNFT, 7)
	if err != nil {
		t.Fatal(err)
	}
	if asked.Header.Get("X-API-Key") != "" || asked.URL.Path != "/api/v3/nft/transfers" ||
		asked.URL.Query().Get("item_address") != testNFT || asked.URL.Query().Get("start_lt") != "7" || asked.URL.Query().Get("sort") != "asc" {
		t.Fatalf("request = %s %v", asked.URL, asked.Header)
	}
	if got.Full || got.Collection != testCollection || len(got.Changes) != 2 {
		t.Fatalf("got %+v", got)
	}
	first := got.Changes[0]
	if first.From != rawTestAddress("11") || first.To != rawTestAddress("22") || first.LT != 101 ||
		first.TxHash != hexHash('1') || first.TraceID != hexHash('t') || first.At.Unix() != 1_780_000_000 {
		t.Fatalf("first = %+v", first)
	}
	want := map[string]Account{
		rawTestAddress("11"): {Kind: AccountWallet, Domain: "seller.ton"},
		rawTestAddress("44"): {Kind: AccountSale}, // a .t.me domain is a Telegram username
	}
	if !reflect.DeepEqual(got.Accounts, want) {
		t.Fatalf("accounts = %+v", got.Accounts)
	}
	if encoded := encode(t, got); strings.Contains(encoded, "friend") || strings.Contains(encoded, "t.me") {
		t.Fatalf("payload or Telegram name kept: %s", encoded)
	}
}

func TestNFTTransfersSendsKeyAndRejectsChangedShape(t *testing.T) {
	other := transferRow("101", "11", "22", false)
	other["nft_address"] = wireAddress("BB")
	noTrace := transferRow("101", "11", "22", false)
	delete(noTrace, "trace_id")
	for name, body := range map[string]any{
		"another gift's row": map[string]any{"nft_transfers": []any{other}},
		"no trace":           map[string]any{"nft_transfers": []any{noTrace}},
		"out of order":       map[string]any{"nft_transfers": []any{transferRow("102", "11", "22", false), transferRow("101", "22", "33", false)}},
		"no list":            map[string]any{"error": "x"},
	} {
		client := historyClient(t, "synthetic-history-key", func(r *http.Request) string {
			if r.Header.Get("X-API-Key") != "synthetic-history-key" {
				t.Fatal("key not sent")
			}
			return encode(t, body)
		})
		if _, err := client.NFTTransfers(context.Background(), testNFT, 0); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := NewHistoryClient("short"); err == nil {
		t.Error("malformed key accepted")
	}
}

func deploymentBody(t *testing.T, change func(map[string]any)) string {
	t.Helper()
	row := map[string]any{
		"account": wireAddress("AA"), "hash": wireHash('d'), "lt": "100", "now": 1_779_000_000, "trace_id": wireHash('m'),
		"orig_status": "nonexist", "end_status": "active", "emulated": false, "finality": "finalized",
		"description": map[string]any{"aborted": false},
		"in_msg":      map[string]any{"source": wireAddress("CC"), "opcode": "0x299a3e15"},
		"out_msgs": []any{
			map[string]any{"opcode": "0x05138d91", "destination": wireAddress("11")},
			map[string]any{"opcode": "0x370fec51", "destination": wireAddress("55")},
		},
	}
	change(row)
	return encode(t, map[string]any{"transactions": []any{row}, "address_book": map[string]any{
		wireAddress("11"): map[string]any{"domain": nil, "interfaces": []string{"wallet_v4r2"}},
	}})
}

func TestNFTDeployment(t *testing.T) {
	var asked *http.Request
	body := deploymentBody(t, func(map[string]any) {})
	client := historyClient(t, "", func(r *http.Request) string { asked = r; return body })
	got, err := client.NFTDeployment(context.Background(), testNFT)
	if err != nil || got == nil {
		t.Fatal(got, err)
	}
	if asked.URL.Query().Get("account") != testNFT || asked.URL.Query().Get("sort") != "asc" || asked.URL.Query().Get("limit") != "1" {
		t.Fatal(asked.URL)
	}
	if got.Collection != testCollection || got.Change.From != "" || got.Change.To != rawTestAddress("11") ||
		got.Change.TxHash != hexHash('d') || got.Change.LT != 100 || got.Accounts[got.Change.To].Kind != AccountWallet {
		t.Fatalf("got %+v", got)
	}

	// A first transaction that is not a creation gives no mint, not an error.
	for name, change := range map[string]func(map[string]any){
		"already active": func(row map[string]any) { row["orig_status"] = "active" },
		"aborted":        func(row map[string]any) { row["description"] = map[string]any{"aborted": true} },
		"not final":      func(row map[string]any) { row["finality"] = "confirmed" },
		"no first owner": func(row map[string]any) { row["out_msgs"] = []any{} },
		"no sender":      func(row map[string]any) { row["in_msg"] = map[string]any{"source": nil} },
	} {
		body := deploymentBody(t, change)
		client := historyClient(t, "", func(*http.Request) string { return body })
		if got, err := client.NFTDeployment(context.Background(), testNFT); err != nil || got != nil {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	empty := historyClient(t, "", func(*http.Request) string { return `{"transactions":[],"address_book":{}}` })
	if got, err := empty.NFTDeployment(context.Background(), testNFT); err != nil || got != nil {
		t.Fatal(got, err)
	}
}

func TestTelegramCustodyAccount(t *testing.T) {
	custody := "0:" + strings.ToUpper(strings.TrimPrefix(TelegramCustodyAddress, "0:"))
	row := transferRow("101", "11", "22", false)
	row["new_owner"] = custody
	client := historyClient(t, "", func(*http.Request) string {
		return encode(t, map[string]any{"nft_transfers": []any{row}, "address_book": map[string]any{
			custody: map[string]any{"interfaces": []string{"wallet_highload_v3r1"}},
		}})
	})
	got, err := client.NFTTransfers(context.Background(), testNFT, 0)
	if err != nil || got.Accounts[TelegramCustodyAddress] != (Account{Kind: AccountTelegram}) {
		t.Fatal(got.Accounts, err)
	}
}
