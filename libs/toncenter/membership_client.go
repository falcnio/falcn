package toncenter

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"math/big"
	"net/http"
	"strings"
)

const itemGetter = "get_nft_data"
const collectionGetter = "get_nft_address_by_index"

func getterResult(data []byte) (int32, []json.RawMessage, error) {
	var envelope struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	var result struct {
		ExitCode *int32            `json:"exit_code"`
		Stack    []json.RawMessage `json:"stack"`
	}
	if selectFields(data, &envelope, "ok result") != nil || !envelope.OK ||
		selectFields(envelope.Result, &result, "exit_code stack") != nil || result.ExitCode == nil {
		return 0, nil, ErrInvalid
	}
	return *result.ExitCode, result.Stack, nil
}

func getterEntry(raw json.RawMessage, tag string) (json.RawMessage, error) {
	var parts []json.RawMessage
	var actual string
	if json.Unmarshal(raw, &parts) != nil || len(parts) != 2 || json.Unmarshal(parts[0], &actual) != nil || actual != tag {
		return nil, ErrInvalid
	}
	return parts[1], nil
}

func getterNumber(raw json.RawMessage) (*big.Int, error) {
	value, err := getterEntry(raw, "num")
	var text string
	if err != nil || json.Unmarshal(value, &text) != nil || len(text) > 79 {
		return nil, ErrInvalid
	}
	base := 10
	negative := strings.HasPrefix(text, "-")
	digits := strings.TrimPrefix(text, "-")
	if strings.HasPrefix(digits, "0x") {
		base = 16
		digits = strings.TrimPrefix(digits, "0x")
	}
	number, ok := new(big.Int).SetString(digits, base)
	if !ok || number.Sign() < 0 || number.BitLen() > 256 || number.Text(base) != digits {
		return nil, ErrInvalid
	}
	if negative {
		if number.Sign() == 0 {
			return nil, ErrInvalid
		}
		number.Neg(number)
	}
	return number, nil
}

func getterAddress(raw json.RawMessage) (*string, error) {
	value, err := getterEntry(raw, "slice")
	if err != nil {
		// Legacy tonlib serialization labels both TVM slices and cells as cell.
		value, err = getterEntry(raw, "cell")
	}
	var cell struct {
		Bytes string `json:"bytes"`
	}
	if err != nil || selectFields(value, &cell, "bytes") != nil {
		return nil, ErrInvalid
	}
	return decodeGetterAddress(cell.Bytes)
}

func decodeItemGetter(data []byte) (GetterItem, error) {
	code, stack, err := getterResult(data)
	if err != nil {
		return GetterItem{}, err
	}
	result := GetterItem{ExitCode: code}
	if !getterSucceeded(code) {
		return result, nil
	}
	if len(stack) != 5 {
		return GetterItem{}, ErrInvalid
	}
	init, err := getterNumber(stack[0])
	if err != nil {
		return GetterItem{}, err
	}
	index, err := getterNumber(stack[1])
	if err != nil || index.Sign() < 0 {
		return GetterItem{}, ErrInvalid
	}
	parent, err := getterAddress(stack[2])
	if err != nil {
		return GetterItem{}, err
	}
	initialized, exactIndex := init.Sign() != 0, index.String()
	result.Initialized, result.Index, result.CollectionAddress = &initialized, &exactIndex, parent
	return result, nil
}

func decodeCollectionGetter(data []byte) (GetterCollection, error) {
	code, stack, err := getterResult(data)
	if err != nil {
		return GetterCollection{}, err
	}
	result := GetterCollection{ExitCode: code}
	if !getterSucceeded(code) {
		return result, nil
	}
	if len(stack) != 1 {
		return GetterCollection{}, ErrInvalid
	}
	result.NFTAddress, err = getterAddress(stack[0])
	return result, err
}

func (c *Client) runMembershipGetter(ctx context.Context, target, method string, seqno uint32, stack [][2]string) ([]byte, Call, error) {
	if !canonicalAddress(target) || seqno == 0 || seqno > math.MaxInt32 ||
		!(method == itemGetter && len(stack) == 0 || method == collectionGetter && len(stack) == 1 && stack[0][0] == "num" && uintDecimal(stack[0][1], 256)) {
		return nil, Call{}, ErrInvalid
	}
	payload := struct {
		Address string      `json:"address"`
		Method  string      `json:"method"`
		Stack   [][2]string `json:"stack"`
		Seqno   uint32      `json:"seqno"`
	}{target, method, stack, seqno}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, Call{}, ErrInvalid
	}
	return c.request(ctx, http.MethodPost, getterEndpoint, getterEndpoint, bytes.NewReader(data))
}

// VerifyMembership requests the two read-only getters at the same provider
// masterchain height. This checks agreement, without verifying chain proofs.
func (c *Client) VerifyMembership(ctx context.Context, discovery DiscoveryBundle) (MembershipBundle, error) {
	if err := ctx.Err(); err != nil {
		return MembershipBundle{}, err
	}
	if discovery.Validate() != nil {
		return MembershipBundle{}, ErrInvalid
	}
	snapshot := MembershipSnapshot{Discovery: discovery, Calls: []Call{}}
	if !hasMembershipAnchor(discovery) {
		return newMembershipBundle(snapshot)
	}
	data, call, err := c.get(ctx, membershipHeadEndpoint, nil)
	if err != nil {
		return MembershipBundle{}, err
	}
	head, err := DecodeHead(data)
	if err != nil || head == nil || head.Seqno > math.MaxInt32 {
		return MembershipBundle{}, &APIError{Code: "MEMBERSHIP_HEAD_UNAVAILABLE"}
	}
	snapshot.Head, snapshot.Calls = head, append(snapshot.Calls, call)
	seed := discovery.Snapshot
	data, call, err = c.runMembershipGetter(ctx, *seed.Reference.NFTAddress, itemGetter, head.Seqno, [][2]string{})
	if err != nil {
		return MembershipBundle{}, err
	}
	item, err := decodeItemGetter(data)
	if err != nil {
		return MembershipBundle{}, &APIError{Code: "ITEM_GETTER_DECODE_UNAVAILABLE"}
	}
	snapshot.Item, snapshot.Calls = &item, append(snapshot.Calls, call)
	if itemMembership(discovery, item).Reason == "collection_getter_required" {
		data, call, err = c.runMembershipGetter(ctx, seed.Collection.Address, collectionGetter, head.Seqno, [][2]string{{"num", *item.Index}})
		if err != nil {
			return MembershipBundle{}, err
		}
		collection, err := decodeCollectionGetter(data)
		if err != nil {
			return MembershipBundle{}, &APIError{Code: "COLLECTION_GETTER_DECODE_UNAVAILABLE"}
		}
		snapshot.Collection, snapshot.Calls = &collection, append(snapshot.Calls, call)
	}
	return newMembershipBundle(snapshot)
}
