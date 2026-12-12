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

// Getgems contract families pinned from the official TON catalog.
const (
	GetgemsFixpriceSale = "fixprice_sale"
	GetgemsAuction      = "auction"
)

// GetgemsReference is a catalog match only. It cannot prove which code ran at
// an account/height, nor authorize event publication.
type GetgemsReference struct {
	Contract        string `json:"contract"`
	Family          string `json:"family"`
	CodeHash        string `json:"code_hash"`
	CatalogRevision string `json:"catalog_revision"`
	InfoSHA256      string `json:"info_sha256"`
}

type getgemsFile struct {
	Path         string `json:"path"`
	UpstreamPath string `json:"upstream_path"`
	SHA256       string `json:"sha256"`
}

type getgemsContract struct {
	Name       string   `json:"name"`
	Family     string   `json:"family"`
	CodeHashes []string `json:"code_hashes"`
	TypesPath  string   `json:"types_path"`
}

type getgemsPin struct {
	SchemaVersion      uint16            `json:"schema_version"`
	Repository         string            `json:"repository"`
	Revision           string            `json:"revision"`
	RetrievedAt        time.Time         `json:"retrieved_at"`
	Files              []getgemsFile     `json:"files"`
	Contracts          []getgemsContract `json:"contracts"`
	Scope              string            `json:"scope"`
	DeploymentVerified bool              `json:"deployment_verified"`
}

// Pin updates require an explicit source review and this compiled digest.
const getgemsCatalogPinSHA256 = "9344bf77e2e7ff850a71e59e0a0df549c466c584468424bdacd82b0b4fe5834e"

// Expected pinned families: name -> {family, upstream types path}. Hashes are
// pinned in pin.json and cross-checked against info.toml by
// ops/verify_getgems_catalog.py; Go verifies pin/file digests.
var expectedGetgemsContracts = map[string][2]string{
	"GetgemsNftFixpriceSaleV1":   {GetgemsFixpriceSale, "getgems_nft_fixprice_sale_v1/types/getgems_nft_fixprice_sale_v1.types.tolk"},
	"GetgemsNftSaleLegacy":       {GetgemsFixpriceSale, "getgems_nft_sale_legacy/types/getgems_nft_sale_legacy.types.tolk"},
	"GetgemsNftFixpriceSaleV2":   {GetgemsFixpriceSale, "getgems_nft_fixprice_sale_v2/types/getgems_nft_fixprice_sale_v2.types.tolk"},
	"GetgemsNftFixpriceSaleV3":   {GetgemsFixpriceSale, "getgems_nft_fixprice_sale_v3/types/getgems_nft_fixprice_sale_v3.types.tolk"},
	"GetgemsNftFixpriceSaleV3R2": {GetgemsFixpriceSale, "getgems_nft_fixprice_sale_v3r2/types/getgems_nft_fixprice_sale_v3r2.types.tolk"},
	"GetgemsNftFixpriceSaleV3R3": {GetgemsFixpriceSale, "getgems_nft_fixprice_sale_v3r3/types/getgems_nft_fixprice_sale_v3r3.types.tolk"},
	"GetgemsNftFixpriceSaleV4R1": {GetgemsFixpriceSale, "getgems_nft_fixprice_sale_v4r1/types/getgems_nft_fixprice_sale_v4r1.types.tolk"},
	"GetgemsNftAuctionV1":        {GetgemsAuction, "getgems_nft_auction_v1/types/getgems_nft_auction_v1.types.tolk"},
	"GetgemsNftAuctionV2":        {GetgemsAuction, "getgems_nft_auction_v2/types/getgems_nft_auction_v2.types.tolk"},
	"GetgemsNftAuctionV3R2":      {GetgemsAuction, "getgems_nft_auction_v3r2/types/getgems_nft_auction_v3r2.types.tolk"},
	"GetgemsNftAuctionV3R3":      {GetgemsAuction, "getgems_nft_auction_v3r3/types/getgems_nft_auction_v3r3.types.tolk"},
	"GetgemsNftAuctionV4R1":      {GetgemsAuction, "getgems_nft_auction_v4r1/types/getgems_nft_auction_v4r1.types.tolk"},
}

var loadGetgemsCatalog = sync.OnceValues(func() (map[string]GetgemsReference, error) {
	return readGetgemsCatalog(api.GetgemsReferences())
})

func readGetgemsCatalog(root fs.FS) (map[string]GetgemsReference, error) {
	data, err := fs.ReadFile(root, "pin.json")
	digest := sha256.Sum256(data)
	if err != nil || hex.EncodeToString(digest[:]) != getgemsCatalogPinSHA256 {
		return nil, ErrInvalid
	}
	var pin getgemsPin
	if sources.DecodeObject(data, &pin, []string{"schema_version", "repository", "revision", "retrieved_at", "files", "contracts", "scope", "deployment_verified"}, nil) != nil || pin.SchemaVersion != 1 || pin.Repository != "https://github.com/ton-blockchain/abis" || pin.Scope != "catalog-reference-only" || pin.DeploymentVerified || pin.RetrievedAt.IsZero() || pin.RetrievedAt.Location() != time.UTC || len(pin.Revision) != 40 || len(pin.Files) != 5 || len(pin.Contracts) != len(expectedGetgemsContracts) {
		return nil, ErrInvalid
	}
	revision, err := hex.DecodeString(pin.Revision)
	if err != nil || hex.EncodeToString(revision) != pin.Revision {
		return nil, ErrInvalid
	}
	expectedFiles := map[string]string{
		"info.toml":   "data/getgems/info.toml",
		"LICENSE.txt": "LICENSE",
		"getgems_nft_fixprice_sale_v4r1.types.tolk": "data/getgems/getgems_nft_fixprice_sale_v4r1/types/getgems_nft_fixprice_sale_v4r1.types.tolk",
		"getgems_nft_auction_v3r3.types.tolk":       "data/getgems/getgems_nft_auction_v3r3/types/getgems_nft_auction_v3r3.types.tolk",
		"getgems_nft_auction_v4r1.types.tolk":       "data/getgems/getgems_nft_auction_v4r1/types/getgems_nft_auction_v4r1.types.tolk",
	}
	digests := make(map[string]string)
	for _, file := range pin.Files {
		if expectedFiles[file.Path] == "" || expectedFiles[file.Path] != file.UpstreamPath || !canonicalHash(file.SHA256) || digests[file.Path] != "" {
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
	catalog := make(map[string]GetgemsReference)
	seen := make(map[string]bool)
	for _, contract := range pin.Contracts {
		expected, ok := expectedGetgemsContracts[contract.Name]
		if !ok || seen[contract.Name] || contract.Family != expected[0] || contract.TypesPath != expected[1] || len(contract.CodeHashes) == 0 || len(contract.CodeHashes) > 4 {
			return nil, ErrInvalid
		}
		seen[contract.Name] = true
		for _, hash := range contract.CodeHashes {
			if !canonicalHash(hash) || catalog[hash].CodeHash != "" {
				return nil, ErrInvalid
			}
			catalog[hash] = GetgemsReference{contract.Name, contract.Family, hash, pin.Revision, digests["info.toml"]}
		}
	}
	return catalog, nil
}

// GetgemsReferenceForCodeHash performs a local lookup only. Unknown canonical
// hashes return nil, without guessing a family.
func GetgemsReferenceForCodeHash(hash string) (*GetgemsReference, error) {
	if !canonicalHash(hash) {
		return nil, ErrInvalid
	}
	catalog, err := loadGetgemsCatalog()
	if err != nil {
		return nil, err
	}
	ref, ok := catalog[hash]
	if !ok {
		return nil, nil
	}
	return &ref, nil
}

func (r GetgemsReference) Validate() error {
	expected, err := GetgemsReferenceForCodeHash(r.CodeHash)
	if err != nil || expected == nil || *expected != r {
		return ErrInvalid
	}
	return nil
}

func (r *GetgemsReference) UnmarshalJSON(data []byte) error {
	type plain GetgemsReference
	var value plain
	if sources.DecodeObject(data, &value, []string{"contract", "family", "code_hash", "catalog_revision", "info_sha256"}, nil) != nil {
		return ErrInvalid
	}
	*r = GetgemsReference(value)
	return r.Validate()
}

func (f *getgemsFile) UnmarshalJSON(data []byte) error {
	type plain getgemsFile
	var value plain
	if sources.DecodeObject(data, &value, []string{"path", "upstream_path", "sha256"}, nil) != nil {
		return ErrInvalid
	}
	*f = getgemsFile(value)
	return nil
}

func (c *getgemsContract) UnmarshalJSON(data []byte) error {
	type plain getgemsContract
	var value plain
	if sources.DecodeObject(data, &value, []string{"name", "family", "code_hashes", "types_path"}, nil) != nil {
		return ErrInvalid
	}
	*c = getgemsContract(value)
	return nil
}
