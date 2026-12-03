// ton-sample captures public NFT facts for Phase 0 replay, not production ingest.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/lochin-app/lochin/libs/sources"
	"github.com/lochin-app/lochin/libs/toncenter"
)

func credentialsPath() string {
	if root := os.Getenv("LOCALAPPDATA"); root != "" {
		return filepath.Join(root, "Lochin", "secrets", "dev-credentials.json")
	}
	root, _ := os.UserHomeDir()
	return filepath.Join(root, ".config", "lochin", "secrets", "dev-credentials.json")
}

func loadKey(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", toncenter.ErrInvalid
	}
	absolute, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", toncenter.ErrInvalid
	}
	wd, _ := os.Getwd()
	for root := wd; ; root = filepath.Dir(root) {
		if data, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil && strings.Contains(string(data), "module github.com/lochin-app/lochin") {
			if strings.EqualFold(filepath.VolumeName(root), filepath.VolumeName(absolute)) {
				rel, err := filepath.Rel(root, absolute)
				if err != nil || rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel) {
					return "", toncenter.ErrInvalid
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
		return "", toncenter.ErrInvalid
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 65537))
	if err != nil || len(data) > 65536 || sources.ValidateJSON(data) != nil {
		return "", toncenter.ErrInvalid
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
	if sources.DecodeObject(data, &config, []string{"schema_version", "chain"}, nil, "telegram") != nil || config.Version != 1 || sources.DecodeObject(config.Chain, &chain, []string{"provider", "api_key"}, nil) != nil || chain.Provider != "toncenter" {
		return "", toncenter.ErrInvalid
	}
	return chain.APIKey, nil
}

func run() (any, error) {
	path := flag.String("credentials", credentialsPath(), "External protected development credential file")
	output := flag.String("output", "", "New public-fact sample file; existing files are refused")
	replay := flag.String("replay", "", "Replay an existing sanitized bundle offline")
	flag.Parse()
	if *replay != "" {
		file, err := os.Open(*replay)
		if err != nil {
			return nil, toncenter.ErrInvalid
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, sources.MaxObservationBytes+1))
		if err != nil {
			return nil, toncenter.ErrInvalid
		}
		var bundle toncenter.Bundle
		if json.Unmarshal(data, &bundle) != nil {
			return nil, toncenter.ErrInvalid
		}
		return map[string]any{"status": "replayed", "msg_index": bundle.Facts.MsgIndex, "finality": bundle.Facts.Finality, "reason": bundle.Facts.Reason}, nil
	}
	if *output == "" {
		return nil, toncenter.ErrInvalid
	}
	if _, err := os.Lstat(*output); !os.IsNotExist(err) {
		return nil, toncenter.ErrInvalid
	}
	key, err := loadKey(*path)
	if err != nil {
		return nil, &toncenter.APIError{Code: "CREDENTIAL_CONFIG_UNAVAILABLE"}
	}
	client, err := toncenter.NewClient(key)
	if err != nil {
		return nil, err
	}
	bundle, err := client.Capture(context.Background())
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil || len(data) > sources.MaxObservationBytes {
		return nil, toncenter.ErrInvalid
	}
	if os.MkdirAll(filepath.Dir(*output), 0700) != nil {
		return nil, toncenter.ErrInvalid
	}
	file, err := os.OpenFile(*output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, toncenter.ErrInvalid
	}
	_, err = file.Write(append(data, '\n'))
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return nil, toncenter.ErrInvalid
	}
	return map[string]any{"status": "captured", "request_count": len(bundle.Calls), "msg_index": bundle.Facts.MsgIndex, "finality": bundle.Facts.Finality, "reason": bundle.Facts.Reason, "ownership_payload_retained": false, "scope": "generic_nft_sample_only"}, nil
}

func main() {
	value, err := run()
	if err != nil {
		value = map[string]any{"status": "unavailable", "detail": "Credential, provider or observation unavailable; no raw response retained."}
		if failure, ok := err.(*toncenter.APIError); ok {
			value = map[string]any{"status": "unavailable", "code": failure.Code, "http_status": failure.HTTPStatus, "retry_after_seconds": failure.RetryAfterSeconds}
		}
	}
	data, _ := json.MarshalIndent(value, "", "  ")
	fmt.Println(string(data))
	if err != nil {
		os.Exit(2)
	}
}
