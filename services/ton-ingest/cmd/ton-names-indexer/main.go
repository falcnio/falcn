package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	_ "github.com/lib/pq"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/eventstore"
	"github.com/falcnio/falcn/libs/ids"
	"github.com/falcnio/falcn/libs/normalize"
)

// Pinned mainnet Fragment collection addresses (api/upstream/ton-fragment/info.toml).
const (
	FragmentNumbersCollection   = "EQAOQdwdw8kGftJCSFgOErM1mBjYPe4DBPq8-AhF6vr9si5N"
	FragmentUsernamesCollection = "EQCA14o1-VWhS2efqoh_9M1b_A9DtKTuoqfmkn83AbJzwnPi"
)

var (
	rawAddrRe = regexp.MustCompile(`^-?[0-9]+:[0-9a-f]{64}$`)
	posIntRe  = regexp.MustCompile(`^[1-9][0-9]*$`)
)

type tonAPIItemsResponse struct {
	NFTItems []tonAPINFTItem `json:"nft_items"`
}

type tonAPINFTItem struct {
	Address  string          `json:"address"`
	Owner    *tonAPIAccount  `json:"owner"`
	Metadata *tonAPIMetadata `json:"metadata"`
	Sale     *tonAPISale     `json:"sale"`
	DNS      string          `json:"dns"`
}

type tonAPIAccount struct {
	Address string `json:"address"`
}

type tonAPIMetadata struct {
	Name string `json:"name"`
}

type tonAPISale struct {
	Owner *tonAPIAccount `json:"owner"`
	Price *tonAPIPrice   `json:"price"`
}

type tonAPIPrice struct {
	CurrencyType string `json:"currency_type"`
	Value        string `json:"value"`
}

type runSummary struct {
	Kind       string `json:"kind"`
	Collection string `json:"collection"`
	Pages      int    `json:"pages"`
	Fetched    int    `json:"fetched"`
	Appended   int    `json:"appended"`
	Deduped    int    `json:"deduped"`
	Skipped    int    `json:"skipped"`
	NextOffset int    `json:"next_offset"`
	Exhausted  bool   `json:"exhausted"`
	DryRun     bool   `json:"dry_run"`
}

func normalizeRawAddress(s string) *string {
	v := strings.ToLower(strings.TrimSpace(s))
	if !rawAddrRe.MatchString(v) {
		return nil
	}
	return &v
}

// itemToNamePayload converts one TonAPI Fragment NFT item into a validated
// NameStateChangedPayload. Malformed items return an error so callers count
// them as skipped without inventing fields.
func itemToNamePayload(kind string, item tonAPINFTItem) (events.NameStateChangedPayload, error) {
	nftAddr := normalizeRawAddress(item.Address)
	if nftAddr == nil {
		return events.NameStateChangedPayload{}, errors.New("invalid nft_address")
	}

	rawName := ""
	if item.Metadata != nil {
		rawName = strings.TrimSpace(item.Metadata.Name)
	}
	var value string
	switch kind {
	case events.NameNumber:
		compact := strings.ReplaceAll(rawName, " ", "")
		compact = strings.ReplaceAll(compact, "-", "")
		norm, err := ids.Number(compact)
		if err != nil {
			return events.NameStateChangedPayload{}, err
		}
		value = norm
	case events.NameUsername:
		candidate := rawName
		if candidate == "" && strings.HasSuffix(strings.ToLower(item.DNS), ".t.me") {
			candidate = strings.TrimSuffix(strings.ToLower(item.DNS), ".t.me")
		}
		norm, err := ids.Username(candidate)
		if err != nil {
			return events.NameStateChangedPayload{}, err
		}
		value = norm
	default:
		return events.NameStateChangedPayload{}, errors.New("unsupported kind")
	}

	var ownerWallet *string
	if item.Sale != nil && item.Sale.Owner != nil {
		ownerWallet = normalizeRawAddress(item.Sale.Owner.Address)
	}
	if ownerWallet == nil && item.Owner != nil {
		ownerWallet = normalizeRawAddress(item.Owner.Address)
	}

	toState := "owned"
	var priceNative *string
	var currency *string
	if item.Sale != nil && item.Sale.Price != nil &&
		strings.EqualFold(item.Sale.Price.CurrencyType, "native") &&
		posIntRe.MatchString(strings.TrimSpace(item.Sale.Price.Value)) {
		toState = "for_sale"
		p := strings.TrimSpace(item.Sale.Price.Value)
		c := "GRAM"
		priceNative = &p
		currency = &c
	}

	payload := events.NameStateChangedPayload{
		Kind:        kind,
		Value:       value,
		ToState:     toState,
		PriceNative: priceNative,
		Currency:    currency,
		OwnerWallet: ownerWallet,
		NFTAddress:  nftAddr,
	}
	if err := payload.Validate(); err != nil {
		return events.NameStateChangedPayload{}, err
	}
	return payload, nil
}

func fetchPage(ctx context.Context, client *http.Client, baseURL, apiKey, collection string, limit, offset int) ([]tonAPINFTItem, error) {
	endpoint := fmt.Sprintf("%s/v2/nfts/collections/%s/items?limit=%d&offset=%d",
		strings.TrimRight(baseURL, "/"), url.PathEscape(collection), limit, offset)
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			wait := time.Duration(1<<uint(attempt)) * time.Second
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/json")
		if apiKey != "" {
			req.Header.Set("Authorization", "Bearer "+apiKey)
		}
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("tonapi http %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("tonapi http %d", resp.StatusCode)
		}
		var parsed tonAPIItemsResponse
		if err := json.Unmarshal(body, &parsed); err != nil {
			return nil, err
		}
		return parsed.NFTItems, nil
	}
	return nil, lastErr
}

func run(ctx context.Context, client *http.Client, store *eventstore.Store, kind, collection, baseURL, apiKey string, limit, startOffset, maxPages int, rps float64, dryRun bool) (runSummary, error) {
	summary := runSummary{
		Kind:       kind,
		Collection: collection,
		NextOffset: startOffset,
		DryRun:     dryRun,
	}
	var pace time.Duration
	if rps > 0 {
		pace = time.Duration(float64(time.Second) / rps)
	}
	offset := startOffset
	for page := 0; maxPages == 0 || page < maxPages; page++ {
		if page > 0 && pace > 0 {
			select {
			case <-ctx.Done():
				return summary, ctx.Err()
			case <-time.After(pace):
			}
		}
		items, err := fetchPage(ctx, client, baseURL, apiKey, collection, limit, offset)
		if err != nil {
			return summary, err
		}
		summary.Pages++
		summary.Fetched += len(items)
		now := time.Now().UTC().Truncate(time.Second)
		for _, item := range items {
			payload, err := itemToNamePayload(kind, item)
			if err != nil {
				summary.Skipped++
				continue
			}
			evt, err := normalize.NameStateChanged(payload, "ton", now, now)
			if err != nil {
				summary.Skipped++
				continue
			}
			if dryRun {
				summary.Appended++
				continue
			}
			_, deduped, err := store.Append(ctx, evt, now)
			if err != nil {
				return summary, err
			}
			if deduped {
				summary.Deduped++
			} else {
				summary.Appended++
			}
		}
		offset += len(items)
		summary.NextOffset = offset
		if len(items) < limit {
			summary.Exhausted = true
			break
		}
	}
	return summary, nil
}

func main() {
	var (
		kindFlag    = flag.String("kind", "number", "asset kind: number or username")
		collection  = flag.String("collection", "", "override TON collection address (defaults to pinned Fragment address)")
		baseURL     = flag.String("base-url", "https://tonapi.io", "TonAPI base URL")
		apiKey      = flag.String("api-key", "", "TonAPI bearer key (defaults to LOCHIN_TONAPI_KEY)")
		dbDSN       = flag.String("db-dsn", "", "Postgres DSN (defaults to LOCHIN_DATABASE_URL)")
		limit       = flag.Int("limit", 1000, "items per page (1..1000)")
		startOffset = flag.Int("start-offset", 0, "starting offset")
		maxPages    = flag.Int("max-pages", 0, "max pages to fetch (0 = until exhausted)")
		rps         = flag.Float64("rps", 1.0, "max requests per second")
		dryRun      = flag.Bool("dry-run", false, "validate and count without writing to Postgres")
	)
	flag.Parse()

	kind := strings.ToLower(strings.TrimSpace(*kindFlag))
	coll := strings.TrimSpace(*collection)
	switch kind {
	case events.NameNumber:
		if coll == "" {
			coll = FragmentNumbersCollection
		}
	case events.NameUsername:
		if coll == "" {
			coll = FragmentUsernamesCollection
		}
	default:
		fmt.Fprintf(os.Stderr, "invalid -kind %q (want number or username)\n", *kindFlag)
		os.Exit(2)
	}
	if *limit < 1 || *limit > 1000 {
		fmt.Fprintln(os.Stderr, "-limit must be 1..1000")
		os.Exit(2)
	}

	key := strings.TrimSpace(*apiKey)
	if key == "" {
		key = strings.TrimSpace(os.Getenv("LOCHIN_TONAPI_KEY"))
	}
	var store *eventstore.Store
	if !*dryRun {
		dsn := strings.TrimSpace(*dbDSN)
		if dsn == "" {
			dsn = strings.TrimSpace(os.Getenv("LOCHIN_DATABASE_URL"))
		}
		if dsn == "" {
			fmt.Fprintln(os.Stderr, "LOCHIN_DATABASE_URL or -db-dsn is required unless -dry-run")
			os.Exit(2)
		}
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			fmt.Fprintf(os.Stderr, "open db: %v\n", err)
			os.Exit(1)
		}
		defer db.Close()
		store, err = eventstore.New(db)
		if err != nil {
			fmt.Fprintf(os.Stderr, "eventstore: %v\n", err)
			os.Exit(1)
		}
	}

	client := &http.Client{Timeout: 30 * time.Second}
	summary, err := run(context.Background(), client, store, kind, coll, *baseURL, key, *limit, *startOffset, *maxPages, *rps, *dryRun)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(summary)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ton-names-indexer error: %v\n", err)
		os.Exit(1)
	}
}
