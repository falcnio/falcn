// Package tonapi captures bounded public getter facts, not ownership or content.
package tonapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

var ErrInvalid = errors.New("invalid or unsupported TonAPI getter observation")

const Endpoint = "/v2/blockchain/accounts/{account_id}/methods/get_nft_data"

type Binding struct {
	NFTAddress         string `json:"nft_address"`
	ExpectedIndex      string `json:"expected_index"`
	ExpectedCollection string `json:"expected_collection"`
}

func canonicalAddress(value string) bool {
	parts := strings.Split(value, ":")
	if len(parts) != 2 || len(parts[1]) != 64 {
		return false
	}
	wc, err := strconv.ParseInt(parts[0], 10, 8)
	if err != nil || strconv.FormatInt(wc, 10) != parts[0] {
		return false
	}
	data, err := hex.DecodeString(parts[1])
	return err == nil && hex.EncodeToString(data) == parts[1]
}
func uint256(value string) bool {
	if !regexp.MustCompile(`^(0|[1-9][0-9]{0,77})$`).MatchString(value) {
		return false
	}
	n, ok := new(big.Int).SetString(value, 10)
	return ok && n.Sign() >= 0 && n.BitLen() <= 256
}
func (b Binding) Validate() error {
	if !canonicalAddress(b.NFTAddress) || !canonicalAddress(b.ExpectedCollection) || !uint256(b.ExpectedIndex) {
		return ErrInvalid
	}
	return nil
}

type State struct {
	ExitCode          int32   `json:"exit_code"`
	Initialized       *bool   `json:"initialized"`
	Index             *string `json:"index"`
	CollectionAddress *string `json:"collection_address"`
}

func succeeded(code int32) bool { return code == 0 || code == 1 }
func (s State) Validate() error {
	if !succeeded(s.ExitCode) {
		if s.Initialized != nil || s.Index != nil || s.CollectionAddress != nil {
			return ErrInvalid
		}
		return nil
	}
	if s.Initialized == nil || s.Index == nil || !uint256(*s.Index) || s.CollectionAddress != nil && !canonicalAddress(*s.CollectionAddress) {
		return ErrInvalid
	}
	return nil
}

type Call struct {
	Endpoint   string    `json:"endpoint"`
	ObservedAt time.Time `json:"observed_at"`
	ElapsedMS  float64   `json:"elapsed_ms"`
}
type Snapshot struct {
	Binding Binding `json:"binding"`
	State   State   `json:"state"`
	Call    Call    `json:"call"`
}
type Facts struct {
	Status        string `json:"status"`
	Reason        string `json:"reason"`
	ChainVerified bool   `json:"chain_verified"`
}
type Bundle struct {
	SchemaVersion uint16   `json:"schema_version"`
	Dataset       string   `json:"dataset"`
	Privacy       string   `json:"privacy"`
	Snapshot      Snapshot `json:"snapshot"`
	SnapshotHash  string   `json:"snapshot_sha256"`
	Facts         Facts    `json:"facts"`
}

func facts(s Snapshot) (Facts, error) {
	if s.Binding.Validate() != nil || s.State.Validate() != nil || s.Call.Endpoint != Endpoint || s.Call.ObservedAt.IsZero() || s.Call.ObservedAt.Location() != time.UTC || math.IsNaN(s.Call.ElapsedMS) || math.IsInf(s.Call.ElapsedMS, 0) || s.Call.ElapsedMS < 0 || s.Call.ElapsedMS > 30000 {
		return Facts{}, ErrInvalid
	}
	f := Facts{Status: "unavailable", Reason: "getter_failed"}
	switch {
	case !succeeded(s.State.ExitCode):
	case !*s.State.Initialized:
		f.Reason = "item_not_initialized"
	case s.State.CollectionAddress == nil:
		f.Reason = "parent_unavailable"
	case *s.State.Index != s.Binding.ExpectedIndex:
		f.Status, f.Reason = "mismatch", "index_disagrees"
	case *s.State.CollectionAddress != s.Binding.ExpectedCollection:
		f.Status, f.Reason = "mismatch", "parent_disagrees"
	default:
		f.Status, f.Reason = "matched", "provider_getter_facts_agree"
	}
	return f, nil
}
func snapshotHash(s Snapshot) string {
	data, _ := json.Marshal(s)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}
func NewBundle(s Snapshot, dataset string) (Bundle, error) {
	f, err := facts(s)
	if err != nil {
		return Bundle{}, err
	}
	b := Bundle{1, dataset, "nft-getter-public-facts-only-v1", s, snapshotHash(s), f}
	return b, b.Validate()
}
func (b Bundle) Validate() error {
	f, err := facts(b.Snapshot)
	if err != nil || b.SchemaVersion != 1 || b.Dataset != "synthetic-tonapi-nft-getter-v1" && b.Dataset != "recorded-tonapi-nft-getter-v1" || b.Privacy != "nft-getter-public-facts-only-v1" || b.SnapshotHash != snapshotHash(b.Snapshot) || b.Facts != f {
		return ErrInvalid
	}
	return nil
}
func selected(data []byte, target any, names string) error {
	if sources.ValidateJSON(data) != nil {
		return ErrInvalid
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil || fields == nil {
		return ErrInvalid
	}
	filtered := map[string]json.RawMessage{}
	for key, value := range fields {
		for _, name := range strings.Fields(names) {
			if key == name {
				filtered[key] = value
			} else if strings.EqualFold(key, name) {
				return ErrInvalid
			}
		}
	}
	clean, _ := json.Marshal(filtered)
	if json.Unmarshal(clean, target) != nil {
		return ErrInvalid
	}
	return nil
}
func number(data []byte) (*big.Int, error) {
	var v struct {
		Type string `json:"type"`
		Num  string `json:"num"`
	}
	if selected(data, &v, "type num") != nil || v.Type != "num" || len(v.Num) > 80 {
		return nil, ErrInvalid
	}
	if !regexp.MustCompile(`^-?(?:0|[1-9][0-9]*|0x[0-9a-fA-F]+)$`).MatchString(v.Num) {
		return nil, ErrInvalid
	}
	negative := strings.HasPrefix(v.Num, "-")
	digits := strings.TrimPrefix(v.Num, "-")
	base := 10
	if strings.HasPrefix(digits, "0x") {
		base = 16
		digits = digits[2:]
	}
	n, ok := new(big.Int).SetString(digits, base)
	if !ok || n.BitLen() > 256 || negative && n.Sign() == 0 {
		return nil, ErrInvalid
	}
	if negative {
		n.Neg(n)
	}
	return n, nil
}
func parent(data []byte) (*string, error) {
	var v struct {
		Type  string  `json:"type"`
		Cell  *string `json:"cell"`
		Slice *string `json:"slice"`
	}
	if selected(data, &v, "type cell slice") != nil || v.Type != "cell" || (v.Cell == nil) == (v.Slice == nil) {
		return nil, ErrInvalid
	}
	text := v.Cell
	if text == nil {
		text = v.Slice
	}
	if len(*text) > 512 {
		return nil, ErrInvalid
	}
	encoded := *text
	if len(encoded)%2 == 0 && strings.HasPrefix(strings.ToLower(encoded), "b5ee9c72") {
		data, err := hex.DecodeString(encoded)
		if err != nil {
			return nil, ErrInvalid
		}
		encoded = base64.StdEncoding.EncodeToString(data)
	}
	value, err := sources.DecodeAddressBOC(encoded)
	if err != nil {
		return nil, ErrInvalid
	}
	return value, nil
}

// DecodeNFTData never decodes/hashes/copies owner slot 3, content slot 4 or decoded enrichment.
func DecodeNFTData(data []byte) (State, error) {
	var v struct {
		Success  *bool             `json:"success"`
		ExitCode *int32            `json:"exit_code"`
		Stack    []json.RawMessage `json:"stack"`
	}
	if selected(data, &v, "success exit_code stack") != nil || v.Success == nil || v.ExitCode == nil || *v.Success != succeeded(*v.ExitCode) {
		return State{}, ErrInvalid
	}
	s := State{ExitCode: *v.ExitCode}
	if !succeeded(s.ExitCode) {
		return s, nil
	}
	if len(v.Stack) != 5 {
		return State{}, ErrInvalid
	}
	init, err := number(v.Stack[0])
	if err != nil || init.Sign() != 0 && init.Cmp(big.NewInt(-1)) != 0 {
		return State{}, ErrInvalid
	}
	index, err := number(v.Stack[1])
	if err != nil || index.Sign() < 0 {
		return State{}, ErrInvalid
	}
	collection, err := parent(v.Stack[2])
	if err != nil {
		return State{}, ErrInvalid
	}
	initialized, value := init.Sign() != 0, index.String()
	s.Initialized, s.Index, s.CollectionAddress = &initialized, &value, collection
	return s, s.Validate()
}
func decodeClosed(data []byte, target any, keys, nullable string) error {
	if sources.DecodeObject(data, target, strings.Fields(keys), strings.Fields(nullable)) != nil {
		return ErrInvalid
	}
	return nil
}
func (b *Binding) UnmarshalJSON(data []byte) error {
	type plain Binding
	var v plain
	if decodeClosed(data, &v, "nft_address expected_index expected_collection", "") != nil {
		return ErrInvalid
	}
	*b = Binding(v)
	return b.Validate()
}
func (s *State) UnmarshalJSON(data []byte) error {
	type plain State
	var v plain
	if decodeClosed(data, &v, "exit_code initialized index collection_address", "initialized index collection_address") != nil {
		return ErrInvalid
	}
	*s = State(v)
	return s.Validate()
}
func (c *Call) UnmarshalJSON(data []byte) error {
	type plain Call
	var v plain
	if decodeClosed(data, &v, "endpoint observed_at elapsed_ms", "") != nil {
		return ErrInvalid
	}
	*c = Call(v)
	return nil
}
func (s *Snapshot) UnmarshalJSON(data []byte) error {
	type plain Snapshot
	var v plain
	if decodeClosed(data, &v, "binding state call", "") != nil {
		return ErrInvalid
	}
	*s = Snapshot(v)
	return nil
}
func (f *Facts) UnmarshalJSON(data []byte) error {
	type plain Facts
	var v plain
	if decodeClosed(data, &v, "status reason chain_verified", "") != nil {
		return ErrInvalid
	}
	*f = Facts(v)
	return nil
}
func (b *Bundle) UnmarshalJSON(data []byte) error {
	type plain Bundle
	var v plain
	if decodeClosed(data, &v, "schema_version dataset privacy snapshot snapshot_sha256 facts", "") != nil {
		return ErrInvalid
	}
	*b = Bundle(v)
	return b.Validate()
}
