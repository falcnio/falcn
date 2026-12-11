package toncenter

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// DecodeAccountCode selects only state/code/block facts. The account is request
// context: v2 does not echo it, and this function does not verify a state proof.
func DecodeAccountCode(data []byte, expected Head) (AccountCode, error) {
	var root struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	var result struct {
		State     *string         `json:"state"`
		Suspended *bool           `json:"suspended"`
		Code      *string         `json:"code"`
		Block     json.RawMessage `json:"block_id"`
	}
	if expected.Workchain != -1 || expected.Seqno == 0 || expected.Seqno > math.MaxInt32 || !canonicalHash(expected.RootHash) || selectFields(data, &root, "ok result") != nil || !root.OK || selectFields(root.Result, &result, "state suspended code block_id") != nil {
		return AccountCode{}, ErrInvalid
	}
	block, err := decodeCodeBlock(result.Block, expected)
	if err != nil {
		return AccountCode{}, ErrInvalid
	}
	a := AccountCode{Block: block, State: result.State, Suspended: result.Suspended}
	if a.Validate() != nil {
		return AccountCode{}, ErrInvalid
	}
	if result.State != nil && *result.State == "active" && result.Suspended != nil && !*result.Suspended && result.Code != nil && *result.Code != "" {
		info, err := HashCodeBOC(*result.Code)
		if err != nil {
			return AccountCode{}, ErrInvalid
		}
		a.Code = &info
		a.Reference, err = AuctionABIForCodeHash(info.CodeHash)
		if err != nil {
			return AccountCode{}, ErrInvalid
		}
	}
	return a, a.Validate()
}

func decodeCodeBlock(data []byte, expected Head) (CodeBlock, error) {
	var block struct {
		Workchain *int32  `json:"workchain"`
		Shard     string  `json:"shard"`
		Seqno     *uint32 `json:"seqno"`
		RootHash  string  `json:"root_hash"`
		FileHash  *string `json:"file_hash"`
	}
	if expected.Workchain != -1 || expected.Seqno == 0 || expected.Seqno > math.MaxInt32 || !canonicalHash(expected.RootHash) || selectFields(data, &block, "workchain shard seqno root_hash file_hash") != nil || block.Workchain == nil || block.Seqno == nil {
		return CodeBlock{}, ErrInvalid
	}
	rootHash, err := normalizeHash(block.RootHash)
	if err != nil {
		return CodeBlock{}, ErrInvalid
	}
	fileHash, err := normalizedOptionalHash(block.FileHash)
	if err != nil {
		return CodeBlock{}, ErrInvalid
	}
	b := CodeBlock{*block.Workchain, block.Shard, *block.Seqno, rootHash, fileHash}
	if !b.matches(expected) {
		return CodeBlock{}, ErrInvalid
	}
	return b, nil
}

// friendlyAddress converts a canonical raw address to the user-friendly
// bounceable form (tag 0x11, workchain, hash, CRC16-XMODEM) that the v2
// account endpoint accepts in its request body. Bundles keep the canonical
// raw form; this conversion is wire-only.
func friendlyAddress(raw string) (string, error) {
	if !canonicalAddress(raw) {
		return "", ErrInvalid
	}
	parts := strings.Split(raw, ":")
	workchain, err := strconv.ParseInt(parts[0], 10, 8)
	if err != nil {
		return "", ErrInvalid
	}
	hash, err := hex.DecodeString(parts[1])
	if err != nil || len(hash) != 32 {
		return "", ErrInvalid
	}
	payload := make([]byte, 0, 36)
	payload = append(payload, 0x11, byte(int8(workchain)))
	payload = append(payload, hash...)
	crc := crc16XMODEM(payload)
	payload = append(payload, byte(crc>>8), byte(crc))
	return base64.RawURLEncoding.EncodeToString(payload), nil
}

func crc16XMODEM(data []byte) uint16 {
	var crc uint16
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// CaptureCode makes two bounded reads: head, then exact account/seqno state.
// A returned block mismatch fails closed without a current-state fallback.
func (c *Client) CaptureCode(ctx context.Context, account string) (CodeBundle, error) {
	if !canonicalAddress(account) {
		return CodeBundle{}, ErrInvalid
	}
	friendly, err := friendlyAddress(account)
	if err != nil {
		return CodeBundle{}, err
	}
	if err := ctx.Err(); err != nil {
		return CodeBundle{}, err
	}
	data, first, err := c.get(ctx, membershipHeadEndpoint, nil)
	if err != nil {
		return CodeBundle{}, err
	}
	head, err := DecodeHead(data)
	if err != nil || head == nil || head.Seqno > math.MaxInt32 {
		return CodeBundle{}, &APIError{Code: "CODE_HEAD_UNAVAILABLE"}
	}
	payload, _ := json.Marshal(struct {
		Address string `json:"address"`
		Seqno   uint32 `json:"seqno"`
	}{friendly, head.Seqno})
	data, second, err := c.request(ctx, "POST", accountCodeEndpoint, accountCodeEndpoint, bytes.NewReader(payload))
	if err != nil {
		return CodeBundle{}, err
	}
	state, err := DecodeAccountCode(data, *head)
	if ctx.Err() != nil {
		return CodeBundle{}, ctx.Err()
	}
	if err != nil {
		return CodeBundle{}, &APIError{Code: "ACCOUNT_CODE_DECODE_UNAVAILABLE"}
	}
	return NewCodeBundle(CodeSnapshot{account, *head, state, []Call{first, second}}, "recorded-toncenter-code-v1")
}
