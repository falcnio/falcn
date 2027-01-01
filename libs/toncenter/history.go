package toncenter

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// A gift's ownership history from the chain (ADR 0046): the transaction that
// created its NFT and every transfer since. Only transaction coordinates, the
// two wallets and what the address book says an account is are read. Transfer
// payloads, which can carry a text comment, are never decoded.

// Kinds of an account. Empty when Toncenter reports nothing recognised.
const (
	AccountWallet   = "wallet"
	AccountSale     = "sale"     // a marketplace's sale contract
	AccountAuction  = "auction"  // a marketplace's auction contract
	AccountTelegram = "telegram" // holds the NFTs of gifts kept in Telegram
)

// TelegramCustodyAddress holds a gift NFT while the gift belongs to a Telegram
// profile (verified 2026-12-31: Telegram gives an owner name and no wallet for
// such gifts).
const TelegramCustodyAddress = "0:158136239adb15dd59df90c641f9efd312cfeb8664f218f4c3e5fce9d95e6c07"

// ownershipAssigned is the notice an NFT sends its new owner (TEP-62).
const ownershipAssigned = 0x05138d91

// TransferPageSize bounds one read of transfers. A row is about 3 KB with its
// address book, well inside the response cap.
const TransferPageSize = 200

// Change is one move of an NFT. The creating transaction has no From.
type Change struct {
	TxHash  string // lower hex
	LT      uint64
	At      time.Time
	TraceID string // lower hex; moves of one trace happened together
	From    string // raw form
	To      string
}

// Account is what the address book says about an address.
type Account struct {
	Kind   string `json:"kind,omitempty"`
	Domain string `json:"domain,omitempty"` // only a .ton one
}

// Transfers is one page of an NFT's transfers.
type Transfers struct {
	Collection string
	Changes    []Change // oldest first
	Accounts   map[string]Account
	Full       bool // the page was full, so more may follow
}

// Deployment is the transaction that created an NFT.
type Deployment struct {
	Collection string
	Change     Change
	Accounts   map[string]Account
}

// NewHistoryClient reads public chain data, with a key when there is one.
// Without one Toncenter allows about one request a second.
func NewHistoryClient(apiKey string) (*Client, error) {
	if apiKey == "" {
		return newClient(""), nil
	}
	return NewClient(apiKey)
}

// NFTTransfers reads the transfers of one NFT from the given logical time on.
func (c *Client) NFTTransfers(ctx context.Context, nft string, fromLT uint64) (Transfers, error) {
	if !canonicalAddress(nft) {
		return Transfers{}, ErrInvalid
	}
	query := url.Values{"item_address": {nft}, "sort": {"asc"}, "limit": {strconv.Itoa(TransferPageSize)}}
	if fromLT > 0 {
		query.Set("start_lt", strconv.FormatUint(fromLT, 10))
	}
	data, _, err := c.get(ctx, "/api/v3/nft/transfers", query)
	if err != nil {
		return Transfers{}, err
	}
	result, err := decodeNFTTransfers(data, nft)
	if err != nil {
		return Transfers{}, &APIError{Code: "TRANSFER_DECODE_UNAVAILABLE"}
	}
	return result, nil
}

// NFTDeployment reads the transaction that created an NFT: its first one, sent
// by the collection, in which the item told its first owner. It is nil when the
// index has no such transaction.
func (c *Client) NFTDeployment(ctx context.Context, nft string) (*Deployment, error) {
	if !canonicalAddress(nft) {
		return nil, ErrInvalid
	}
	data, _, err := c.get(ctx, "/api/v3/transactions", url.Values{"account": {nft}, "sort": {"asc"}, "limit": {"1"}})
	if err != nil {
		return nil, err
	}
	result, err := decodeDeployment(data, nft)
	if err != nil {
		return nil, &APIError{Code: "TRANSACTION_DECODE_UNAVAILABLE"}
	}
	return result, nil
}

type wireTransfer struct {
	NFT        string  `json:"nft_address"`
	Collection *string `json:"nft_collection"`
	Hash       string  `json:"transaction_hash"`
	LT         string  `json:"transaction_lt"`
	Now        int64   `json:"transaction_now"`
	Aborted    *bool   `json:"transaction_aborted"`
	From       *string `json:"old_owner"`
	To         *string `json:"new_owner"`
	Trace      string  `json:"trace_id"`
}

func decodeNFTTransfers(data []byte, nft string) (Transfers, error) {
	var root struct {
		Rows []json.RawMessage `json:"nft_transfers"`
		Book json.RawMessage   `json:"address_book"`
	}
	if selectFields(data, &root, "nft_transfers address_book") != nil || root.Rows == nil || len(root.Rows) > TransferPageSize {
		return Transfers{}, ErrInvalid
	}
	result := Transfers{Changes: []Change{}, Full: len(root.Rows) == TransferPageSize}
	var previous uint64
	for _, raw := range root.Rows {
		var row wireTransfer
		if selectFields(raw, &row, "nft_address nft_collection transaction_hash transaction_lt transaction_now transaction_aborted old_owner new_owner trace_id") != nil {
			return Transfers{}, ErrInvalid
		}
		got, err := address(row.NFT)
		if err != nil || got != nft || row.Aborted == nil || row.From == nil || row.To == nil {
			return Transfers{}, ErrInvalid
		}
		change, err := newChange(row.Hash, row.LT, row.Now, row.Trace)
		if err != nil || change.LT <= previous {
			return Transfers{}, ErrInvalid
		}
		previous = change.LT
		if *row.Aborted {
			continue
		}
		if change.From, err = address(*row.From); err != nil {
			return Transfers{}, ErrInvalid
		}
		if change.To, err = address(*row.To); err != nil {
			return Transfers{}, ErrInvalid
		}
		if row.Collection != nil {
			if result.Collection, err = address(*row.Collection); err != nil {
				return Transfers{}, ErrInvalid
			}
		}
		result.Changes = append(result.Changes, change)
	}
	accounts, err := decodeAccounts(root.Book, result.Changes)
	if err != nil {
		return Transfers{}, err
	}
	result.Accounts = accounts
	return result, nil
}

func decodeDeployment(data []byte, nft string) (*Deployment, error) {
	var root struct {
		Rows []json.RawMessage `json:"transactions"`
		Book json.RawMessage   `json:"address_book"`
	}
	if selectFields(data, &root, "transactions address_book") != nil || root.Rows == nil || len(root.Rows) > 1 {
		return nil, ErrInvalid
	}
	if len(root.Rows) == 0 {
		return nil, nil
	}
	var row struct {
		Account  string            `json:"account"`
		Hash     string            `json:"hash"`
		LT       string            `json:"lt"`
		Now      int64             `json:"now"`
		Trace    string            `json:"trace_id"`
		Before   string            `json:"orig_status"`
		After    string            `json:"end_status"`
		Emulated *bool             `json:"emulated"`
		Finality *string           `json:"finality"`
		Desc     json.RawMessage   `json:"description"`
		In       json.RawMessage   `json:"in_msg"`
		Out      []json.RawMessage `json:"out_msgs"`
	}
	if selectFields(root.Rows[0], &row, "account hash lt now trace_id orig_status end_status emulated finality description in_msg out_msgs") != nil {
		return nil, ErrInvalid
	}
	var description struct {
		Aborted *bool `json:"aborted"`
	}
	var incoming struct {
		Source *string `json:"source"`
	}
	if got, err := address(row.Account); err != nil || got != nft ||
		selectFields(row.Desc, &description, "aborted") != nil || description.Aborted == nil ||
		selectFields(row.In, &incoming, "source") != nil {
		return nil, ErrInvalid
	}
	// Not a creation: a history without a mint is shown as incomplete.
	born := (row.Before == "nonexist" || row.Before == "uninit") && row.After == "active"
	settled := row.Finality == nil || *row.Finality == "finalized"
	if !born || !settled || *description.Aborted || row.Emulated != nil && *row.Emulated || incoming.Source == nil {
		return nil, nil
	}
	change, err := newChange(row.Hash, row.LT, row.Now, row.Trace)
	if err != nil {
		return nil, ErrInvalid
	}
	collection, err := address(*incoming.Source)
	if err != nil {
		return nil, ErrInvalid
	}
	for _, raw := range row.Out {
		var message struct {
			Opcode      json.RawMessage `json:"opcode"`
			Destination *string         `json:"destination"`
		}
		if selectFields(raw, &message, "opcode destination") != nil {
			return nil, ErrInvalid
		}
		opcode, err := decodeOpcode(message.Opcode)
		if err != nil || opcode != ownershipAssigned || message.Destination == nil {
			continue
		}
		if change.To, err = address(*message.Destination); err != nil {
			return nil, ErrInvalid
		}
		accounts, err := decodeAccounts(root.Book, []Change{change})
		if err != nil {
			return nil, err
		}
		return &Deployment{Collection: collection, Change: change, Accounts: accounts}, nil
	}
	return nil, nil
}

func newChange(hash, lt string, now int64, trace string) (Change, error) {
	txHash, err := normalizeHash(hash)
	if err != nil || !validLT(lt) || now <= 0 || now > 4294967295 {
		return Change{}, ErrInvalid
	}
	traceID, err := normalizeHash(trace)
	if err != nil {
		return Change{}, ErrInvalid
	}
	n, _ := strconv.ParseUint(lt, 10, 64)
	return Change{TxHash: txHash, LT: n, At: time.Unix(now, 0).UTC(), TraceID: traceID}, nil
}

// decodeAccounts describes the addresses the changes name. An address the book
// says nothing about has no entry.
func decodeAccounts(book json.RawMessage, changes []Change) (map[string]Account, error) {
	used := map[string]bool{}
	for _, change := range changes {
		used[change.To] = true
		if change.From != "" {
			used[change.From] = true
		}
	}
	var rows map[string]json.RawMessage
	if len(book) > 0 && json.Unmarshal(book, &rows) != nil {
		return nil, ErrInvalid
	}
	accounts := map[string]Account{}
	for key, raw := range rows {
		wallet, err := address(key)
		if err != nil || !used[wallet] {
			continue
		}
		var row struct {
			Domain     *string  `json:"domain"`
			Interfaces []string `json:"interfaces"`
		}
		if selectFields(raw, &row, "domain interfaces") != nil {
			return nil, ErrInvalid
		}
		account := Account{Kind: accountKind(row.Interfaces), Domain: tonDomain(row.Domain)}
		if account != (Account{}) {
			accounts[wallet] = account
		}
	}
	if used[TelegramCustodyAddress] {
		accounts[TelegramCustodyAddress] = Account{Kind: AccountTelegram}
	}
	return accounts, nil
}

func accountKind(interfaces []string) string {
	for _, name := range interfaces {
		switch {
		case strings.Contains(name, "auction"):
			return AccountAuction
		case strings.HasPrefix(name, "nft_sale"):
			return AccountSale
		case strings.HasPrefix(name, "wallet"):
			return AccountWallet
		}
	}
	return ""
}

// tonDomain keeps a TON domain only: a .t.me one is a Telegram username.
func tonDomain(domain *string) string {
	if domain == nil {
		return ""
	}
	name := strings.ToLower(strings.TrimSpace(*domain))
	if len(name) > 128 || !strings.HasSuffix(name, ".ton") {
		return ""
	}
	return name
}
