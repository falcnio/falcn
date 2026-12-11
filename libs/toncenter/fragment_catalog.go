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

// Fragment families pinned from the official TON catalog.
const (
	FragmentUsernameCollectionFamily = "username_collection"
	FragmentNumberCollectionFamily   = "number_collection"
	FragmentUsernameItemFamily       = "username_item"
	FragmentNumberItemFamily         = "number_item"
)

// FragmentReference is a catalog match only. It cannot prove which code ran
// at an account/height, nor authorize event publication.
type FragmentReference struct {
	Contract        string `json:"contract"`
	Family          string `json:"family"`
	CodeHash        string `json:"code_hash"`
	CatalogRevision string `json:"catalog_revision"`
	InfoSHA256      string `json:"info_sha256"`
}

type fragmentFile struct {
	Path         string `json:"path"`
	UpstreamPath string `json:"upstream_path"`
	SHA256       string `json:"sha256"`
}

type fragmentContract struct {
	Name       string   `json:"name"`
	Family     string   `json:"family"`
	CodeHashes []string `json:"code_hashes"`
	TypesPath  string   `json:"types_path"`
}

type fragmentPin struct {
	SchemaVersion      uint16             `json:"schema_version"`
	Repository         string             `json:"repository"`
	Revision           string             `json:"revision"`
	RetrievedAt        time.Time          `json:"retrieved_at"`
	Files              []fragmentFile     `json:"files"`
	Contracts          []fragmentContract `json:"contracts"`
	Scope              string             `json:"scope"`
	DeploymentVerified bool               `json:"deployment_verified"`
}

// Pin updates require an explicit source review and this compiled digest.
const fragmentCatalogPinSHA256 = "6e3eae30e57eccf4f9df4254755f0b2d6f57bf535ae33f9de2694da247cdb750"

// Expected pinned contracts: name -> {family, upstream types path}.
var expectedFragmentContracts = map[string][2]string{
	"FragmentUsernameCollection": {FragmentUsernameCollectionFamily, "types/fragment_username_collection.types.tolk"},
	"FragmentNumbersCollection":  {FragmentNumberCollectionFamily, "types/fragment_numbers_collection.types.tolk"},
	"FragmentUsernameItem":       {FragmentUsernameItemFamily, "types/fragment_username_item.types.tolk"},
	"FragmentNumbersItem":        {FragmentNumberItemFamily, "types/fragment_numbers_item.types.tolk"},
}

var loadFragmentCatalog = sync.OnceValues(func() (map[string]FragmentReference, error) {
	return readFragmentCatalog(api.FragmentReferences())
})

func readFragmentCatalog(root fs.FS) (map[string]FragmentReference, error) {
	data, err := fs.ReadFile(root, "pin.json")
	digest := sha256.Sum256(data)
	if err != nil || hex.EncodeToString(digest[:]) != fragmentCatalogPinSHA256 {
		return nil, ErrInvalid
	}
	var pin fragmentPin
	if sources.DecodeObject(data, &pin, []string{"schema_version", "repository", "revision", "retrieved_at", "files", "contracts", "scope", "deployment_verified"}, nil) != nil || pin.SchemaVersion != 1 || pin.Repository != "https://github.com/ton-blockchain/abis" || pin.Scope != "catalog-reference-only" || pin.DeploymentVerified || pin.RetrievedAt.IsZero() || pin.RetrievedAt.Location() != time.UTC || len(pin.Revision) != 40 || len(pin.Files) != 2 || len(pin.Contracts) != len(expectedFragmentContracts) {
		return nil, ErrInvalid
	}
	revision, err := hex.DecodeString(pin.Revision)
	if err != nil || hex.EncodeToString(revision) != pin.Revision {
		return nil, ErrInvalid
	}
	expectedFiles := map[string]string{
		"info.toml":   "data/fragment/info.toml",
		"LICENSE.txt": "LICENSE",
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
	catalog := make(map[string]FragmentReference)
	seen := make(map[string]bool)
	for _, contract := range pin.Contracts {
		expected, ok := expectedFragmentContracts[contract.Name]
		if !ok || seen[contract.Name] || contract.Family != expected[0] || contract.TypesPath != expected[1] || len(contract.CodeHashes) == 0 || len(contract.CodeHashes) > 4 {
			return nil, ErrInvalid
		}
		seen[contract.Name] = true
		for _, hash := range contract.CodeHashes {
			if !canonicalHash(hash) || catalog[hash].CodeHash != "" {
				return nil, ErrInvalid
			}
			catalog[hash] = FragmentReference{contract.Name, contract.Family, hash, pin.Revision, digests["info.toml"]}
		}
	}
	return catalog, nil
}

// FragmentReferenceForCodeHash performs a local lookup only. Unknown
// canonical hashes return nil, without guessing a family.
func FragmentReferenceForCodeHash(hash string) (*FragmentReference, error) {
	if !canonicalHash(hash) {
		return nil, ErrInvalid
	}
	catalog, err := loadFragmentCatalog()
	if err != nil {
		return nil, err
	}
	ref, ok := catalog[hash]
	if !ok {
		return nil, nil
	}
	return &ref, nil
}

func (r FragmentReference) Validate() error {
	expected, err := FragmentReferenceForCodeHash(r.CodeHash)
	if err != nil || expected == nil || *expected != r {
		return ErrInvalid
	}
	return nil
}

func (r *FragmentReference) UnmarshalJSON(data []byte) error {
	type plain FragmentReference
	var value plain
	if sources.DecodeObject(data, &value, []string{"contract", "family", "code_hash", "catalog_revision", "info_sha256"}, nil) != nil {
		return ErrInvalid
	}
	*r = FragmentReference(value)
	return r.Validate()
}

func (f *fragmentFile) UnmarshalJSON(data []byte) error {
	type plain fragmentFile
	var value plain
	if sources.DecodeObject(data, &value, []string{"path", "upstream_path", "sha256"}, nil) != nil {
		return ErrInvalid
	}
	*f = fragmentFile(value)
	return nil
}

func (c *fragmentContract) UnmarshalJSON(data []byte) error {
	type plain fragmentContract
	var value plain
	if sources.DecodeObject(data, &value, []string{"name", "family", "code_hashes", "types_path"}, nil) != nil {
		return ErrInvalid
	}
	*c = fragmentContract(value)
	return nil
}
