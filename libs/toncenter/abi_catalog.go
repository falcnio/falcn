package toncenter

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"sync"
	"time"

	"github.com/lochin-app/lochin/api"
	"github.com/lochin-app/lochin/libs/sources"
)

// AuctionABIReference is a catalog match only. It cannot prove which code ran
// at an account/height, nor authorize event publication.
type AuctionABIReference struct {
	Contract        string `json:"contract"`
	CodeHash        string `json:"code_hash"`
	CatalogRevision string `json:"catalog_revision"`
	TypesSHA256     string `json:"types_sha256"`
	Method          string `json:"method"`
}

type abiFile struct {
	Path         string `json:"path"`
	UpstreamPath string `json:"upstream_path"`
	SHA256       string `json:"sha256"`
}

type abiContract struct {
	Name              string   `json:"name"`
	CodeHashes        []string `json:"code_hashes"`
	TypesPath         string   `json:"types_path"`
	StateReply        string   `json:"state_reply"`
	Method            string   `json:"method"`
	NoAuctionExitCode int32    `json:"no_auction_exit_code"`
}

type abiPin struct {
	SchemaVersion      uint16        `json:"schema_version"`
	Repository         string        `json:"repository"`
	Revision           string        `json:"revision"`
	RetrievedAt        time.Time     `json:"retrieved_at"`
	Files              []abiFile     `json:"files"`
	Contracts          []abiContract `json:"contracts"`
	Scope              string        `json:"scope"`
	DeploymentVerified bool          `json:"deployment_verified"`
}

var loadAuctionCatalog = sync.OnceValues(func() (map[string]AuctionABIReference, error) {
	return readAuctionCatalog(api.TelemintReferences())
})

// Pin updates require an explicit source/layout review and this compiled digest.
const auctionCatalogPinSHA256 = "a32922d46e4bbbd88b676be81861a0d4f7f4eea029e3c82e2709f8f437c22d40"

func readAuctionCatalog(root fs.FS) (map[string]AuctionABIReference, error) {
	data, err := fs.ReadFile(root, "pin.json")
	digest := sha256.Sum256(data)
	if err != nil || hex.EncodeToString(digest[:]) != auctionCatalogPinSHA256 {
		return nil, ErrInvalid
	}
	var pin abiPin
	if err != nil || sources.DecodeObject(data, &pin, []string{"schema_version", "repository", "revision", "retrieved_at", "files", "contracts", "scope", "deployment_verified"}, nil) != nil || pin.SchemaVersion != 1 || pin.Repository != "https://github.com/ton-blockchain/abis" || pin.Scope != "catalog-reference-only" || pin.DeploymentVerified || pin.RetrievedAt.IsZero() || pin.RetrievedAt.Location() != time.UTC || len(pin.Revision) != 40 || len(pin.Files) != 4 || len(pin.Contracts) != 2 {
		return nil, ErrInvalid
	}
	revision, err := hex.DecodeString(pin.Revision)
	if err != nil || hex.EncodeToString(revision) != pin.Revision {
		return nil, ErrInvalid
	}
	expected := map[string]string{
		"info.toml":                         "data/telemint/info.toml",
		"telemint_nft_item.types.tolk":      "data/telemint/types/telemint_nft_item.types.tolk",
		"telegram_gift_nft_item.types.tolk": "data/telemint/telegram_gift_nft_item/types/telegram_gift_nft_item.types.tolk",
		"LICENSE.txt":                       "LICENSE",
	}
	digests := make(map[string]string)
	for _, file := range pin.Files {
		if expected[file.Path] == "" || expected[file.Path] != file.UpstreamPath || !canonicalHash(file.SHA256) || digests[file.Path] != "" {
			return nil, ErrInvalid
		}
		body, err := fs.ReadFile(root, file.Path)
		if err != nil || len(body) > 262144 {
			return nil, ErrInvalid
		}
		digest := sha256.Sum256(body)
		if hex.EncodeToString(digest[:]) != file.SHA256 {
			return nil, ErrInvalid
		}
		digests[file.Path] = file.SHA256
	}
	catalog := make(map[string]AuctionABIReference)
	seen := make(map[string]bool)
	for _, contract := range pin.Contracts {
		var types, reply string
		switch contract.Name {
		case "TelemintNftItem":
			types, reply = "telemint_nft_item.types.tolk", "TelemintAuctionStateReply"
		case "TelegramGiftNftItem":
			types, reply = "telegram_gift_nft_item.types.tolk", "TelegramGiftAuctionStateReply"
		default:
			return nil, ErrInvalid
		}
		if seen[contract.Name] || contract.TypesPath != types || contract.StateReply != reply || contract.Method != "get_telemint_auction_state" || contract.NoAuctionExitCode != 219 || len(contract.CodeHashes) == 0 || len(contract.CodeHashes) > 4 {
			return nil, ErrInvalid
		}
		seen[contract.Name] = true
		for _, hash := range contract.CodeHashes {
			if !canonicalHash(hash) || catalog[hash].CodeHash != "" {
				return nil, ErrInvalid
			}
			catalog[hash] = AuctionABIReference{contract.Name, hash, pin.Revision, digests[types], contract.Method}
		}
	}
	return catalog, nil
}

// AuctionABIForCodeHash performs a local lookup only. Unknown canonical hashes
// return nil, without guessing a family from provider type/name/opcode.
func AuctionABIForCodeHash(hash string) (*AuctionABIReference, error) {
	if !canonicalHash(hash) {
		return nil, ErrInvalid
	}
	catalog, err := loadAuctionCatalog()
	if err != nil {
		return nil, err
	}
	ref, ok := catalog[hash]
	if !ok {
		return nil, nil
	}
	return &ref, nil
}

func (r AuctionABIReference) Validate() error {
	expected, err := AuctionABIForCodeHash(r.CodeHash)
	if err != nil || expected == nil || *expected != r {
		return ErrInvalid
	}
	return nil
}

func (r *AuctionABIReference) UnmarshalJSON(data []byte) error {
	type plain AuctionABIReference
	var value plain
	if sources.DecodeObject(data, &value, []string{"contract", "code_hash", "catalog_revision", "types_sha256", "method"}, nil) != nil {
		return ErrInvalid
	}
	*r = AuctionABIReference(value)
	return r.Validate()
}

func (f *abiFile) UnmarshalJSON(data []byte) error {
	type plain abiFile
	var value plain
	if sources.DecodeObject(data, &value, []string{"path", "upstream_path", "sha256"}, nil) != nil {
		return ErrInvalid
	}
	*f = abiFile(value)
	return nil
}

func (c *abiContract) UnmarshalJSON(data []byte) error {
	type plain abiContract
	var value plain
	if sources.DecodeObject(data, &value, []string{"name", "code_hashes", "types_path", "state_reply", "method", "no_auction_exit_code"}, nil) != nil {
		return ErrInvalid
	}
	*c = abiContract(value)
	return nil
}
