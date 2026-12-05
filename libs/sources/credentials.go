package sources

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ReadExternalProviderKey reads only a provider-bound key from a bounded file
// outside this checkout. It never prints config or changes file permissions.
func ReadExternalProviderKey(path, provider string) (string, error) {
	if provider != "tonapi" && provider != "toncenter" {
		return "", ErrInvalidObservation
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", ErrInvalidObservation
	}
	absolute, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", ErrInvalidObservation
	}
	wd, _ := os.Getwd()
	for root := wd; ; root = filepath.Dir(root) {
		if data, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil && strings.Contains(string(data), "module github.com/lochin-app/lochin") {
			if strings.EqualFold(filepath.VolumeName(root), filepath.VolumeName(absolute)) {
				rel, err := filepath.Rel(root, absolute)
				if err != nil || rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel) {
					return "", ErrInvalidObservation
				}
			}
			break
		}
		if filepath.Dir(root) == root {
			break
		}
	}
	file, err := os.Open(absolute)
	if err != nil {
		return "", ErrInvalidObservation
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 65537))
	if err != nil || len(data) > 65536 {
		return "", ErrInvalidObservation
	}
	var config struct {
		Version  uint16          `json:"schema_version"`
		Telegram json.RawMessage `json:"telegram"`
		Chain    json.RawMessage `json:"chain"`
	}
	var chain struct {
		Provider string `json:"provider"`
		APIKey   string `json:"api_key"`
	}
	if DecodeObject(data, &config, []string{"schema_version", "chain"}, nil, "telegram") != nil || config.Version != 1 || DecodeObject(config.Chain, &chain, []string{"provider", "api_key"}, nil) != nil || chain.Provider != provider {
		return "", ErrInvalidObservation
	}
	return chain.APIKey, nil
}
