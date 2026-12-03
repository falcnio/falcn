package toncenter

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/lochin-app/lochin/libs/sources"
)

// Select exact consumed keys before decoding. Unknown optional fields are
// discarded; case aliases, duplicate keys, deep/oversized JSON fail closed.
func selectFields(data []byte, target any, names string) error {
	if sources.ValidateJSON(data) != nil {
		return ErrInvalid
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(data, &object) != nil || object == nil {
		return ErrInvalid
	}
	selected := make(map[string]json.RawMessage)
	for key, value := range object {
		for _, name := range strings.Fields(names) {
			if key == name {
				selected[key] = value
			} else if strings.EqualFold(key, name) {
				return ErrInvalid
			}
		}
	}
	filtered, _ := json.Marshal(selected)
	if json.Unmarshal(filtered, target) != nil {
		return ErrInvalid
	}
	return nil
}

func normalizeHash(value string) (string, error) {
	if len(value) == 64 {
		data, err := hex.DecodeString(value)
		if err == nil {
			return hex.EncodeToString(data), nil
		}
	}
	if len(value) != 43 && len(value) != 44 || strings.ContainsAny(value, "\r\n \t") {
		return "", ErrInvalid
	}
	for _, encoding := range []*base64.Encoding{base64.StdEncoding.Strict(), base64.RawStdEncoding.Strict(), base64.URLEncoding.Strict(), base64.RawURLEncoding.Strict()} {
		if data, err := encoding.DecodeString(value); err == nil && len(data) == 32 {
			return hex.EncodeToString(data), nil
		}
	}
	return "", ErrInvalid
}

func canonicalHash(value string) bool {
	normalized, err := normalizeHash(value)
	return err == nil && value == normalized
}

func address(value string) (string, error) {
	parts := strings.Split(value, ":")
	if len(parts) != 2 || len(parts[1]) != 64 {
		return "", ErrInvalid
	}
	workchain, err := strconv.ParseInt(parts[0], 10, 8)
	if err != nil || strconv.FormatInt(workchain, 10) != parts[0] {
		return "", ErrInvalid
	}
	hash, err := hex.DecodeString(parts[1])
	if err != nil {
		return "", ErrInvalid
	}
	return parts[0] + ":" + hex.EncodeToString(hash), nil
}

func canonicalAddress(value string) bool {
	normalized, err := address(value)
	return err == nil && normalized == value
}

func validLT(value string) bool {
	n, err := strconv.ParseUint(value, 10, 64)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == value
}

func validateTransfer(value Transfer) error {
	if !canonicalHash(value.TxHash) || !validLT(value.LT) || !canonicalAddress(value.NFTAddress) || value.CollectionAddress != nil && !canonicalAddress(*value.CollectionAddress) || value.EventTimeUnix <= 0 || value.EventTimeUnix > 4294967295 {
		return ErrInvalid
	}
	return nil
}

func validateTransaction(value Transaction) error {
	if !canonicalHash(value.TxHash) || !validLT(value.LT) || !canonicalAddress(value.NFTAddress) || value.EventTimeUnix <= 0 || value.EventTimeUnix > 4294967295 || value.Incoming != nil && value.Incoming.Hash != nil && !canonicalHash(*value.Incoming.Hash) {
		return ErrInvalid
	}
	return nil
}

func DecodeTransfers(data []byte) ([]Transfer, error) {
	var root struct {
		Rows []json.RawMessage `json:"nft_transfers"`
	}
	if selectFields(data, &root, "nft_transfers") != nil || root.Rows == nil || len(root.Rows) > sources.MaxPageSize {
		return nil, ErrInvalid
	}
	result := make([]Transfer, 0, len(root.Rows))
	seen := make(map[string]bool)
	for _, raw := range root.Rows {
		var row struct {
			Hash       string  `json:"transaction_hash"`
			LT         string  `json:"transaction_lt"`
			NFT        string  `json:"nft_address"`
			Collection *string `json:"nft_collection"`
			Now        int64   `json:"transaction_now"`
			Aborted    *bool   `json:"transaction_aborted"`
		}
		if selectFields(raw, &row, "transaction_hash transaction_lt nft_address nft_collection transaction_now transaction_aborted") != nil {
			return nil, ErrInvalid
		}
		hash, err := normalizeHash(row.Hash)
		if err != nil {
			return nil, ErrInvalid
		}
		nft, err := address(row.NFT)
		if err != nil {
			return nil, ErrInvalid
		}
		var collection *string
		if row.Collection != nil {
			normalized, err := address(*row.Collection)
			if err != nil {
				return nil, ErrInvalid
			}
			collection = &normalized
		}
		value := Transfer{hash, row.LT, nft, collection, row.Now, row.Aborted}
		key := hash + ":" + row.LT
		if validateTransfer(value) != nil || seen[key] {
			return nil, ErrInvalid
		}
		seen[key] = true
		result = append(result, value)
	}
	return result, nil
}

func DecodeTransaction(data []byte, transfer Transfer) (*Transaction, error) {
	var root struct {
		Rows []json.RawMessage `json:"transactions"`
	}
	if validateTransfer(transfer) != nil || selectFields(data, &root, "transactions") != nil || root.Rows == nil || len(root.Rows) > 1 {
		return nil, ErrInvalid
	}
	if len(root.Rows) == 0 {
		return nil, nil
	}
	var row struct {
		Hash        string          `json:"hash"`
		LT          string          `json:"lt"`
		Account     string          `json:"account"`
		Now         int64           `json:"now"`
		MCSeqno     *uint32         `json:"mc_block_seqno"`
		Emulated    *bool           `json:"emulated"`
		Description json.RawMessage `json:"description"`
		Incoming    json.RawMessage `json:"in_msg"`
	}
	if selectFields(root.Rows[0], &row, "hash lt account now mc_block_seqno emulated description in_msg") != nil {
		return nil, ErrInvalid
	}
	hash, err := normalizeHash(row.Hash)
	if err != nil {
		return nil, ErrInvalid
	}
	nft, err := address(row.Account)
	if err != nil || hash != transfer.TxHash || row.LT != transfer.LT || nft != transfer.NFTAddress || row.Now != transfer.EventTimeUnix {
		return nil, ErrInvalid
	}
	result := &Transaction{TxHash: hash, LT: row.LT, NFTAddress: nft, EventTimeUnix: row.Now, MCSeqno: row.MCSeqno}
	result.Emulated = row.Emulated
	if len(row.Description) > 0 && !bytes.Equal(bytes.TrimSpace(row.Description), []byte("null")) {
		var description struct {
			Aborted *bool `json:"aborted"`
		}
		if selectFields(row.Description, &description, "aborted") != nil {
			return nil, ErrInvalid
		}
		result.Aborted = description.Aborted
	}
	if len(row.Incoming) > 0 && !bytes.Equal(bytes.TrimSpace(row.Incoming), []byte("null")) {
		var incoming struct {
			Hash        *string         `json:"hash"`
			Destination *string         `json:"destination"`
			Opcode      json.RawMessage `json:"opcode"`
			Bounced     *bool           `json:"bounced"`
		}
		if selectFields(row.Incoming, &incoming, "hash destination opcode bounced") != nil {
			return nil, ErrInvalid
		}
		filtered := &Incoming{Bounced: incoming.Bounced}
		if incoming.Hash != nil {
			hash, err := normalizeHash(*incoming.Hash)
			if err != nil {
				return nil, ErrInvalid
			}
			filtered.Hash = &hash
		}
		if incoming.Destination != nil {
			destination, err := address(*incoming.Destination)
			if err != nil {
				return nil, ErrInvalid
			}
			matches := destination == nft
			filtered.DestinationMatchesAccount = &matches
		}
		if len(incoming.Opcode) > 0 && !bytes.Equal(bytes.TrimSpace(incoming.Opcode), []byte("null")) {
			opcode, err := decodeOpcode(incoming.Opcode)
			if err != nil {
				return nil, ErrInvalid
			}
			filtered.Opcode = &opcode
		}
		result.Incoming = filtered
	}
	return result, validateTransaction(*result)
}

func decodeOpcode(data []byte) (uint32, error) {
	var value uint32
	if json.Unmarshal(data, &value) == nil {
		return value, nil
	}
	var encoded string
	if json.Unmarshal(data, &encoded) != nil || len(encoded) != 10 || !strings.HasPrefix(encoded, "0x") {
		return 0, ErrInvalid
	}
	n, err := strconv.ParseUint(encoded[2:], 16, 32)
	if err != nil {
		return 0, ErrInvalid
	}
	return uint32(n), nil
}

func DecodeHead(data []byte) (*Head, error) {
	var root struct {
		Last json.RawMessage `json:"last"`
	}
	if selectFields(data, &root, "last") != nil {
		return nil, ErrInvalid
	}
	if len(root.Last) == 0 || bytes.Equal(bytes.TrimSpace(root.Last), []byte("null")) {
		return nil, nil
	}
	var last struct {
		Workchain *int32  `json:"workchain"`
		Seqno     *uint32 `json:"seqno"`
		RootHash  *string `json:"root_hash"`
	}
	if selectFields(root.Last, &last, "workchain seqno root_hash") != nil {
		return nil, ErrInvalid
	}
	if last.Workchain == nil || last.Seqno == nil || last.RootHash == nil {
		return nil, nil
	}
	hash, err := normalizeHash(*last.RootHash)
	if err != nil || *last.Workchain != -1 || *last.Seqno == 0 {
		return nil, ErrInvalid
	}
	return &Head{*last.Workchain, *last.Seqno, hash}, nil
}

func strict(data []byte, target any, required, nullable string) error {
	if sources.DecodeObject(data, target, strings.Fields(required), strings.Fields(nullable)) != nil {
		return ErrInvalid
	}
	return nil
}

func (t *Transfer) UnmarshalJSON(data []byte) error {
	type plain Transfer
	var value plain
	if strict(data, &value, "tx_hash lt nft_address collection_address event_time_unix aborted", "collection_address aborted") != nil {
		return ErrInvalid
	}
	*t = Transfer(value)
	return validateTransfer(*t)
}
func (t *Transaction) UnmarshalJSON(data []byte) error {
	type plain Transaction
	var value plain
	if strict(data, &value, "tx_hash lt nft_address event_time_unix aborted emulated mc_seqno incoming", "aborted emulated mc_seqno incoming") != nil {
		return ErrInvalid
	}
	*t = Transaction(value)
	return validateTransaction(*t)
}
func (t *Incoming) UnmarshalJSON(data []byte) error {
	type plain Incoming
	var value plain
	if strict(data, &value, "hash destination_matches_account opcode bounced", "hash destination_matches_account opcode bounced") != nil {
		return ErrInvalid
	}
	*t = Incoming(value)
	return nil
}
func (t *Head) UnmarshalJSON(data []byte) error {
	type plain Head
	var value plain
	if strict(data, &value, "workchain seqno root_hash", "") != nil {
		return ErrInvalid
	}
	*t = Head(value)
	return nil
}
func (t *Snapshot) UnmarshalJSON(data []byte) error {
	type plain Snapshot
	var value plain
	if strict(data, &value, "transfer transaction head", "transaction head") != nil {
		return ErrInvalid
	}
	*t = Snapshot(value)
	return nil
}
func (t *Call) UnmarshalJSON(data []byte) error {
	type plain Call
	var value plain
	if strict(data, &value, "endpoint observed_at elapsed_ms", "") != nil {
		return ErrInvalid
	}
	*t = Call(value)
	return nil
}
func (t *Facts) UnmarshalJSON(data []byte) error {
	type plain Facts
	var value plain
	if strict(data, &value, "msg_index finality observation_id reason", "msg_index finality observation_id") != nil {
		return ErrInvalid
	}
	*t = Facts(value)
	return nil
}
