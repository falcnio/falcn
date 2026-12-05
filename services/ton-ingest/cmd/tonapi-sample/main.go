package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/lochin-app/lochin/libs/sources"
	"github.com/lochin-app/lochin/libs/tonapi"
)

func defaultCredentials() string {
	root := os.Getenv("LOCALAPPDATA")
	if root != "" {
		return filepath.Join(root, "Lochin", "secrets", "tonapi-credentials.json")
	}
	root, _ = os.UserHomeDir()
	return filepath.Join(root, ".config", "lochin", "secrets", "tonapi-credentials.json")
}
func summary(b tonapi.Bundle, captured bool) map[string]any {
	requests := 0
	if captured {
		requests = 1
	}
	return map[string]any{"status": b.Facts.Status, "reason": b.Facts.Reason, "chain_verified": false, "source_requests": requests, "recorded_request_count": 1, "scope": "current_provider_nft_getter_only"}
}
func run(args []string) (any, error) { return runWithFactory(args, tonapi.NewClient) }
func runWithFactory(args []string, factory func(string) (*tonapi.Client, error)) (any, error) {
	flags := flag.NewFlagSet("tonapi-sample", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	nft := flags.String("nft", "", "Canonical public NFT")
	index := flags.String("expected-index", "", "Independent exact uint256 index")
	parent := flags.String("expected-collection", "", "Independent canonical parent")
	replay := flags.String("replay", "", "Normalized getter bundle")
	output := flags.String("output", "", "New normalized output")
	credentials := flags.String("credentials", defaultCredentials(), "External protected TonAPI credential file")
	if flags.Parse(args) != nil || flags.NArg() != 0 {
		return nil, tonapi.ErrInvalid
	}
	if *replay != "" {
		if *nft != "" || *index != "" || *parent != "" || *output != "" {
			return nil, tonapi.ErrInvalid
		}
		file, err := os.Open(*replay)
		if err != nil {
			return nil, tonapi.ErrInvalid
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, sources.MaxObservationBytes+1))
		var bundle tonapi.Bundle
		if err != nil || len(data) > sources.MaxObservationBytes || json.Unmarshal(data, &bundle) != nil {
			return nil, tonapi.ErrInvalid
		}
		return summary(bundle, false), nil
	}
	binding := tonapi.Binding{NFTAddress: *nft, ExpectedIndex: *index, ExpectedCollection: *parent}
	if binding.Validate() != nil || *output == "" {
		return nil, tonapi.ErrInvalid
	}
	if _, err := os.Lstat(*output); !os.IsNotExist(err) {
		return nil, tonapi.ErrInvalid
	}
	key, err := sources.ReadExternalProviderKey(*credentials, "tonapi")
	if err != nil {
		return nil, tonapi.ErrInvalid
	}
	client, err := factory(key)
	if err != nil {
		return nil, err
	}
	bundle, err := client.CaptureNFTData(context.Background(), binding)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil || len(data) > sources.MaxObservationBytes {
		return nil, tonapi.ErrInvalid
	}
	if os.MkdirAll(filepath.Dir(*output), 0700) != nil {
		return nil, tonapi.ErrInvalid
	}
	file, err := os.OpenFile(*output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, tonapi.ErrInvalid
	}
	_, err = file.Write(append(data, '\n'))
	closed := file.Close()
	if err != nil || closed != nil {
		return nil, tonapi.ErrInvalid
	}
	return summary(bundle, true), nil
}
func main() {
	result, err := run(os.Args[1:])
	if err != nil {
		result = map[string]any{"status": "unavailable", "scope": "current_provider_nft_getter_only"}
	}
	data, _ := json.MarshalIndent(result, "", "  ")
	fmt.Println(string(data))
	if err != nil {
		os.Exit(2)
	}
}
