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
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	_ "github.com/lib/pq"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/eventstore"
	"github.com/falcnio/falcn/libs/normalize"
	"github.com/falcnio/falcn/libs/sources"
	"github.com/falcnio/falcn/libs/toncenter"
)

var (
	rawAddrRe  = regexp.MustCompile(`^-?[0-9]+:[0-9a-f]{64}$`)
	posIntRe   = regexp.MustCompile(`^[1-9][0-9]*$`)
	lowerHex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type tonAPIAccount struct {
	Address  string `json:"address"`
	Name     string `json:"name"`
	IsWallet bool   `json:"is_wallet"`
}

type tonAPISale struct {
	Market *tonAPIAccount `json:"market"`
	Owner  *tonAPIAccount `json:"owner"`
	Price  *tonAPIPrice   `json:"price"`
}

type tonAPIPrice struct {
	CurrencyType string `json:"currency_type"`
	Value        string `json:"value"`
}

type tonAPICollection struct {
	Address string `json:"address"`
	Name    string `json:"name"`
}

type tonAPINFTItem struct {
	Address    string            `json:"address"`
	Owner      *tonAPIAccount    `json:"owner"`
	Collection *tonAPICollection `json:"collection"`
	Sale       *tonAPISale       `json:"sale"`
}

type tonAPIItemsResponse struct {
	NFTItems []tonAPINFTItem `json:"nft_items"`
}

type tonAPIHistoryResponse struct {
	Events []tonAPIHistoryEvent `json:"events"`
}

type tonAPIHistoryEvent struct {
	EventID   string             `json:"event_id"`
	Timestamp int64              `json:"timestamp"`
	LT        uint64             `json:"lt"`
	Actions   []tonAPIHistoryAct `json:"actions"`
	InProg    bool               `json:"in_progress"`
}

type tonAPIHistoryAct struct {
	Type            string                `json:"type"`
	Status          string                `json:"status"`
	NFTItemTransfer *tonAPINFTTransferAct `json:"NftItemTransfer"`
}

type tonAPINFTTransferAct struct {
	Sender    *tonAPIAccount `json:"sender"`
	Recipient *tonAPIAccount `json:"recipient"`
	NFT       string         `json:"nft"`
}

type knownItem struct {
	GiftID     string
	Slug       string
	Num        uint32
	NFTAddress string
	// Owner is the stored holder wallet and State the items.state value;
	// sales mode only.
	Owner *string
	State int
}

type collectionTarget struct {
	GiftID        string
	Title         string
	TonCollection string
	SampleNFT     string
}

// contractHolder is a gift waiting for its holding contract to be read.
type contractHolder struct {
	item   knownItem
	holder normalize.Holder
}

// toncenterPace stays under Toncenter's anonymous limit of one request a second.
const toncenterPace = 1500 * time.Millisecond

type runSummary struct {
	Mode              string `json:"mode"`
	Collections       int    `json:"collections"`
	Pages             int    `json:"pages"`
	Fetched           int    `json:"fetched"`
	Matched           int    `json:"matched"`
	ListingsAppended  int    `json:"listings_appended"`
	ListingsDeduped   int    `json:"listings_deduped"`
	TransfersAppended int    `json:"transfers_appended"`
	TransfersDeduped  int    `json:"transfers_deduped"`
	OwnersChanged     int    `json:"owners_changed"`
	OwnersUnchanged   int    `json:"owners_unchanged"`
	OwnersUnknown     int    `json:"owners_unknown"`
	HeldByTelegram    int    `json:"held_by_telegram"`
	SaleSellers       int    `json:"sale_sellers"`
	Skipped           int    `json:"skipped"`
	DryRun            bool   `json:"dry_run"`
}

func normalizeRawAddress(s string) *string {
	v := strings.ToLower(strings.TrimSpace(s))
	if !rawAddrRe.MatchString(v) {
		return nil
	}
	return &v
}

func classifyMarket(sale *tonAPISale) string {
	if sale == nil || sale.Market == nil {
		return ""
	}
	name := strings.ToLower(strings.TrimSpace(sale.Market.Name))
	switch {
	case strings.Contains(name, "getgems"):
		return "getgems"
	case strings.Contains(name, "fragment"):
		return "fragment"
	default:
		return ""
	}
}

func saleToListing(item knownItem, sale *tonAPISale, observedAt time.Time) (sources.Listing, bool) {
	market := classifyMarket(sale)
	if market == "" || sale.Price == nil {
		return sources.Listing{}, false
	}
	if !strings.EqualFold(sale.Price.CurrencyType, "native") {
		return sources.Listing{}, false
	}
	price := strings.TrimSpace(sale.Price.Value)
	if !posIntRe.MatchString(price) {
		return sources.Listing{}, false
	}
	return sources.Listing{
		Meta: sources.Meta{
			SchemaVersion: 1,
			Source:        "ton",
			Provider:      "tonapi",
			ObservedAt:    observedAt,
		},
		GiftID:         item.GiftID,
		Slug:           item.Slug,
		Num:            item.Num,
		Market:         market,
		Currency:       "GRAM",
		PriceNative:    price,
		ListedAt:       observedAt,
		PriceChangedAt: observedAt,
	}, true
}

// telegramMinter is the address TonAPI names "Fragment Gift Minter". A gift NFT
// held by it belongs to a Telegram profile (verified 2026-12-31: Telegram gives
// an owner name and no wallet for such gifts).
const telegramMinter = "0:158136239adb15dd59df90c641f9efd312cfeb8664f218f4c3e5fce9d95e6c07"

const itemInTelegram = 1

// accountBatch bounds one Toncenter account-state request.
const accountBatch = 200

type accountState struct {
	Address  string `json:"address"`
	CodeHash string `json:"code_hash"`
	DataBOC  string `json:"data_boc"`
}

// needsContractCheck says a holder is a contract TonAPI reports no sale for, so
// it may be a sale contract standing in for the seller.
func needsContractCheck(holder normalize.Holder, nft tonAPINFTItem) bool {
	return nft.Sale == nil && holder.IsWallet != nil && !*holder.IsWallet
}

// sellerOf replaces a Telegram sale contract with the seller it names. Any other
// contract is the holder itself. A sale contract that cannot be read, or that
// names another gift, leaves the owner unknown.
func sellerOf(holder normalize.Holder, account accountState) (normalize.Holder, bool) {
	if account.CodeHash != toncenter.TelegramSaleCodeHash {
		return holder, account.CodeHash != ""
	}
	seller, nft, err := toncenter.DecodeTelegramSale(account.DataBOC)
	if err != nil || nft != holder.NFTAddress {
		return normalize.Holder{}, false
	}
	// The seller's name and kind were not reported; keep what is stored.
	holder.Wallet, holder.Label, holder.IsWallet = seller, nil, nil
	return holder, true
}

func fetchAccountStates(ctx context.Context, client *http.Client, base string, addresses []string) (map[string]accountState, error) {
	query := url.Values{"include_boc": {"true"}, "address": addresses}
	var resp struct {
		Accounts []accountState `json:"accounts"`
	}
	if err := httpGetJSON(ctx, client, base+"/api/v3/accountStates?"+query.Encode(), "", &resp); err != nil {
		return nil, err
	}
	out := make(map[string]accountState, len(resp.Accounts))
	for _, account := range resp.Accounts {
		if address := normalizeRawAddress(account.Address); address != nil {
			out[*address] = account
		}
	}
	return out, nil
}

// holderOf says who owns a collection page's NFT. A gift on sale is held by the
// sale contract, so the seller is the owner; without a reported seller the
// owner is unknown rather than the contract.
func holderOf(item knownItem, collection string, nft tonAPINFTItem, observedAt time.Time) (normalize.Holder, bool) {
	account := nft.Owner
	if nft.Sale != nil {
		account = nft.Sale.Owner
	}
	if account == nil {
		return normalize.Holder{}, false
	}
	wallet := normalizeRawAddress(account.Address)
	if wallet == nil {
		return normalize.Holder{}, false
	}
	return normalize.Holder{
		Slug: item.Slug, NFTAddress: strings.ToLower(item.NFTAddress), CollectionAddress: collection,
		Previous: item.Owner, Wallet: *wallet, Label: publicLabel(account.Name),
		IsWallet: &account.IsWallet, ObservedAt: observedAt,
	}, true
}

// publicLabel keeps the provider's name for an address. t.me names are left
// out so that a wallet is never tied to a Telegram username here.
func publicLabel(name string) *string {
	name = strings.TrimSpace(name)
	if name == "" || strings.HasSuffix(strings.ToLower(name), ".t.me") || utf8.RuneCountInString(name) > 128 {
		return nil
	}
	return &name
}

func historyToTransfers(nftAddr, collAddr string, hist []tonAPIHistoryEvent, observedAt time.Time) []sources.Transfer {
	var out []sources.Transfer
	nftNorm := normalizeRawAddress(nftAddr)
	collNorm := normalizeRawAddress(collAddr)
	if nftNorm == nil || collNorm == nil {
		return nil
	}
	for _, ev := range hist {
		if ev.InProg || ev.LT == 0 || ev.Timestamp <= 0 {
			continue
		}
		txHash := strings.ToLower(strings.TrimSpace(ev.EventID))
		if !lowerHex64.MatchString(txHash) {
			continue
		}
		evTime := time.Unix(ev.Timestamp, 0).UTC()
		if evTime.After(observedAt) {
			evTime = observedAt
		}
		for idx, act := range ev.Actions {
			if act.Type != "NftItemTransfer" || act.Status != "ok" || act.NFTItemTransfer == nil {
				continue
			}
			tr := act.NFTItemTransfer
			var fromW, toW *string
			if tr.Sender != nil {
				fromW = normalizeRawAddress(tr.Sender.Address)
			}
			if tr.Recipient != nil {
				toW = normalizeRawAddress(tr.Recipient.Address)
			}
			if fromW == nil && toW == nil {
				continue
			}
			out = append(out, sources.Transfer{
				Meta: sources.Meta{
					SchemaVersion: 1,
					Source:        "ton",
					Provider:      "tonapi",
					ObservedAt:    observedAt,
				},
				NFTAddress:        *nftNorm,
				CollectionAddress: *collNorm,
				FromWallet:        fromW,
				ToWallet:          toW,
				TxHash:            txHash,
				LT:                strconv.FormatUint(ev.LT, 10),
				MsgIndex:          uint32(idx),
				EventTime:         evTime,
				Finality:          events.Final,
			})
		}
	}
	return out
}

func httpGetJSON(ctx context.Context, client *http.Client, endpoint, apiKey string, dst any) error {
	var lastErr error
	for attempt := 0; attempt < 5; attempt++ {
		if attempt > 0 {
			wait := time.Duration(1<<uint(attempt)) * time.Second
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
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
			return fmt.Errorf("tonapi http %d", resp.StatusCode)
		}
		return json.Unmarshal(body, dst)
	}
	return lastErr
}

func appendTransferPair(ctx context.Context, store *eventstore.Store, tr sources.Transfer, now time.Time) (appended int, deduped int, err error) {
	pendingTr := tr
	pendingTr.Finality = events.Pending
	pendingEvt, err := normalize.OwnerChanged(pendingTr, now)
	if err != nil {
		return 0, 0, err
	}
	finalEvt, err := normalize.OwnerChanged(tr, now)
	if err != nil {
		return 0, 0, err
	}
	_, d1, err := store.Append(ctx, pendingEvt, now)
	if err != nil {
		return 0, 0, err
	}
	_, d2, err := store.Append(ctx, finalEvt, now)
	if err != nil {
		return 0, 0, err
	}
	if d1 && d2 {
		return 0, 1, nil
	}
	return 1, 0, nil
}

func loadCollectionTargets(ctx context.Context, db *sql.DB, filterTitle string, maxColls int) ([]collectionTarget, error) {
	q := `
		SELECT c.gift_id::text, COALESCE(c.title, ''), COALESCE(c.ton_collection, ''),
		       MIN(i.nft_address) AS sample_nft
		FROM collections c
		JOIN items i ON i.gift_id = c.gift_id AND i.nft_address IS NOT NULL
		WHERE ($1 = '' OR LOWER(COALESCE(c.title, '')) = LOWER($1) OR c.gift_id::text = $1)
		GROUP BY c.gift_id, c.title, c.ton_collection
		ORDER BY c.gift_id`
	rows, err := db.QueryContext(ctx, q, filterTitle)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []collectionTarget
	for rows.Next() {
		var t collectionTarget
		if err := rows.Scan(&t.GiftID, &t.Title, &t.TonCollection, &t.SampleNFT); err != nil {
			return nil, err
		}
		out = append(out, t)
		if maxColls > 0 && len(out) >= maxColls {
			break
		}
	}
	return out, rows.Err()
}

func loadKnownItemsByNFT(ctx context.Context, db *sql.DB, giftID string) (map[string]knownItem, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT gift_id::text, slug, num, nft_address, CASE WHEN owner_kind=2 THEN owner_wallet END, state
		FROM items
		WHERE gift_id = $1::bigint AND nft_address IS NOT NULL`, giftID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]knownItem)
	for rows.Next() {
		var it knownItem
		if err := rows.Scan(&it.GiftID, &it.Slug, &it.Num, &it.NFTAddress, &it.Owner, &it.State); err != nil {
			return nil, err
		}
		out[strings.ToLower(it.NFTAddress)] = it
	}
	return out, rows.Err()
}

func loadHistoryTargets(ctx context.Context, db *sql.DB, slugFilter, collFilter string, limit int) ([]knownItem, error) {
	q := `
		SELECT i.gift_id::text, i.slug, i.num, i.nft_address
		FROM items i
		JOIN collections c ON c.gift_id = i.gift_id
		WHERE i.nft_address IS NOT NULL
		  AND ($1 = '' OR i.slug = $1)
		  AND ($2 = '' OR LOWER(COALESCE(c.title, '')) = LOWER($2) OR c.gift_id::text = $2)
		ORDER BY i.gift_id, i.num
		LIMIT $3`
	if limit <= 0 {
		limit = 100
	}
	rows, err := db.QueryContext(ctx, q, slugFilter, collFilter, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []knownItem
	for rows.Next() {
		var it knownItem
		if err := rows.Scan(&it.GiftID, &it.Slug, &it.Num, &it.NFTAddress); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func paceWait(ctx context.Context, pace time.Duration) error {
	if pace <= 0 {
		return nil
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(pace):
		return nil
	}
}

func main() {
	var (
		mode         = flag.String("mode", "sales", "indexer mode: sales (bulk Getgems/Fragment listings) or history (on-chain transfer history + owner_wallet)")
		collection   = flag.String("collection", "", "optional collection title or gift_id filter")
		slug         = flag.String("slug", "", "optional exact item slug filter (history mode)")
		baseURL      = flag.String("base-url", "https://tonapi.io", "TonAPI base URL")
		apiKey       = flag.String("api-key", "", "TonAPI bearer key (defaults to LOCHIN_TONAPI_KEY)")
		dbDSN        = flag.String("db-dsn", "", "Postgres DSN (defaults to LOCHIN_DATABASE_URL)")
		pageSize     = flag.Int("limit", 1000, "NFTs per page in sales mode (1..1000) or max items in history mode")
		maxColls     = flag.Int("max-collections", 0, "max collections in sales mode (0 = all)")
		maxPages     = flag.Int("max-pages", 0, "max pages per collection in sales mode (0 = until exhausted)")
		rps          = flag.Float64("rps", 1.0, "max TonAPI requests per second")
		dryRun       = flag.Bool("dry-run", false, "validate without appending events")
		owners       = flag.Bool("owners", false, "sales mode: also record holders that differ from the stored wallet")
		toncenterURL = flag.String("toncenter-url", "https://toncenter.com", "Toncenter base URL, used with -owners to read sale contracts")
	)
	flag.Parse()

	key := strings.TrimSpace(*apiKey)
	if key == "" {
		key = strings.TrimSpace(os.Getenv("LOCHIN_TONAPI_KEY"))
	}
	dsn := strings.TrimSpace(*dbDSN)
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("LOCHIN_DATABASE_URL"))
	}
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "LOCHIN_DATABASE_URL or -db-dsn is required")
		os.Exit(2)
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open db: %v\n", err)
		os.Exit(1)
	}
	defer db.Close()
	store, err := eventstore.New(db)
	if err != nil {
		fmt.Fprintf(os.Stderr, "eventstore: %v\n", err)
		os.Exit(1)
	}

	ctx := context.Background()
	client := &http.Client{Timeout: 30 * time.Second}
	var pace time.Duration
	if *rps > 0 {
		pace = time.Duration(float64(time.Second) / *rps)
	}
	base := strings.TrimRight(*baseURL, "/")
	summary := runSummary{Mode: *mode, DryRun: *dryRun}

	switch *mode {
	case "sales":
		if *pageSize < 1 || *pageSize > 1000 {
			fmt.Fprintln(os.Stderr, "-limit must be 1..1000 in sales mode")
			os.Exit(2)
		}
		targets, err := loadCollectionTargets(ctx, db, strings.TrimSpace(*collection), *maxColls)
		if err != nil {
			fmt.Fprintf(os.Stderr, "load collections: %v\n", err)
			os.Exit(1)
		}
		for _, target := range targets {
			tonColl := target.TonCollection
			if tonColl == "" {
				if err := paceWait(ctx, pace); err != nil {
					break
				}
				var sample tonAPINFTItem
				ep := fmt.Sprintf("%s/v2/nfts/%s", base, url.PathEscape(target.SampleNFT))
				if err := httpGetJSON(ctx, client, ep, key, &sample); err != nil || sample.Collection == nil {
					summary.Skipped++
					continue
				}
				norm := normalizeRawAddress(sample.Collection.Address)
				if norm == nil {
					summary.Skipped++
					continue
				}
				tonColl = *norm
				if !*dryRun {
					_, _ = db.ExecContext(ctx, `UPDATE collections SET ton_collection=$1 WHERE gift_id=$2::bigint AND ton_collection IS NULL`, tonColl, target.GiftID)
				}
			}
			known, err := loadKnownItemsByNFT(ctx, db, target.GiftID)
			if err != nil {
				summary.Skipped++
				continue
			}
			summary.Collections++
			offset := 0
			started := time.Now().UTC().Truncate(time.Second)
			complete, failed := false, false
			var contracts []contractHolder
			// record stores a holder that differs from what is known. A dry
			// run builds the event too, so bad values show up.
			record := func(it knownItem, holder normalize.Holder, now time.Time) {
				build := normalize.HolderObserved
				if holder.Wallet == telegramMinter {
					if it.State == itemInTelegram && it.Owner == nil {
						summary.OwnersUnchanged++
						return
					}
					build = normalize.HeldByTelegram
				} else if it.Owner != nil && *it.Owner == holder.Wallet {
					summary.OwnersUnchanged++
					return
				}
				evt, err := build(holder, now)
				if err == nil && !*dryRun {
					_, _, err = store.Append(ctx, evt, now)
				}
				switch {
				case err != nil:
					summary.Skipped++
					failed = true
				case holder.Wallet == telegramMinter:
					summary.HeldByTelegram++
				default:
					summary.OwnersChanged++
				}
			}
			for page := 0; *maxPages == 0 || page < *maxPages; page++ {
				if err := paceWait(ctx, pace); err != nil {
					break
				}
				var resp tonAPIItemsResponse
				ep := fmt.Sprintf("%s/v2/nfts/collections/%s/items?limit=%d&offset=%d", base, url.PathEscape(tonColl), *pageSize, offset)
				if err := httpGetJSON(ctx, client, ep, key, &resp); err != nil {
					summary.Skipped++
					break
				}
				summary.Pages++
				summary.Fetched += len(resp.NFTItems)
				now := time.Now().UTC().Truncate(time.Second)
				for _, nft := range resp.NFTItems {
					addr := normalizeRawAddress(nft.Address)
					if addr == nil {
						continue
					}
					it, ok := known[*addr]
					if !ok {
						continue
					}
					summary.Matched++
					if *owners {
						holder, known := holderOf(it, tonColl, nft, now)
						switch {
						case !known:
							summary.OwnersUnknown++
						case needsContractCheck(holder, nft):
							contracts = append(contracts, contractHolder{it, holder})
						default:
							record(it, holder, now)
						}
					}
					listing, ok := saleToListing(it, nft.Sale, now)
					if !ok {
						continue
					}
					evt, err := normalize.ListingCreated(listing, now)
					if err != nil {
						summary.Skipped++
						continue
					}
					if *dryRun {
						summary.ListingsAppended++
						continue
					}
					_, deduped, err := store.Append(ctx, evt, now)
					if err != nil {
						summary.Skipped++
						continue
					}
					if deduped {
						summary.ListingsDeduped++
					} else {
						summary.ListingsAppended++
					}
				}
				offset += len(resp.NFTItems)
				if len(resp.NFTItems) < *pageSize {
					complete = true
					break
				}
			}
			// Contracts are read together: a sale contract stands for its seller.
			for start := 0; start < len(contracts); start += accountBatch {
				batch := contracts[start:min(start+accountBatch, len(contracts))]
				addresses := make([]string, len(batch))
				for i, c := range batch {
					addresses[i] = c.holder.Wallet
				}
				if err := paceWait(ctx, toncenterPace); err != nil {
					failed = true
					break
				}
				accounts, err := fetchAccountStates(ctx, client, strings.TrimRight(*toncenterURL, "/"), addresses)
				if err != nil {
					summary.OwnersUnknown += len(batch)
					failed = true
					continue
				}
				now := time.Now().UTC().Truncate(time.Second)
				for _, c := range batch {
					holder, ok := sellerOf(c.holder, accounts[c.holder.Wallet])
					if !ok {
						summary.OwnersUnknown++
						continue
					}
					if holder.Wallet != c.holder.Wallet {
						summary.SaleSellers++
					}
					record(c.item, holder, now)
				}
			}
			// A sweep counts only if every page arrived and every change was stored.
			if *owners && !*dryRun && complete && !failed {
				if _, err := db.ExecContext(ctx, `
					INSERT INTO owner_sweeps (gift_id, completed_at) VALUES ($1::bigint, $2)
					ON CONFLICT (gift_id) DO UPDATE SET completed_at=EXCLUDED.completed_at`, target.GiftID, started); err != nil {
					summary.Skipped++
				}
			}
		}

	case "history":
		items, err := loadHistoryTargets(ctx, db, strings.TrimSpace(*slug), strings.TrimSpace(*collection), *pageSize)
		if err != nil {
			fmt.Fprintf(os.Stderr, "load history targets: %v\n", err)
			os.Exit(1)
		}
		for _, it := range items {
			if err := paceWait(ctx, pace); err != nil {
				break
			}
			var nft tonAPINFTItem
			if err := httpGetJSON(ctx, client, fmt.Sprintf("%s/v2/nfts/%s", base, url.PathEscape(it.NFTAddress)), key, &nft); err != nil || nft.Collection == nil {
				summary.Skipped++
				continue
			}
			if err := paceWait(ctx, pace); err != nil {
				break
			}
			var hist tonAPIHistoryResponse
			if err := httpGetJSON(ctx, client, fmt.Sprintf("%s/v2/nfts/%s/history?limit=100", base, url.PathEscape(it.NFTAddress)), key, &hist); err != nil {
				summary.Skipped++
				continue
			}
			summary.Fetched++
			now := time.Now().UTC().Truncate(time.Second)
			transfers := historyToTransfers(it.NFTAddress, nft.Collection.Address, hist.Events, now)
			// Append oldest first so final owner_wallet is the newest transfer.
			for i := len(transfers) - 1; i >= 0; i-- {
				if *dryRun {
					summary.TransfersAppended++
					continue
				}
				app, ded, err := appendTransferPair(ctx, store, transfers[i], now)
				if err != nil {
					if !errors.Is(err, context.Canceled) {
						summary.Skipped++
					}
					continue
				}
				summary.TransfersAppended += app
				summary.TransfersDeduped += ded
			}
		}

	default:
		fmt.Fprintf(os.Stderr, "invalid -mode %q (want sales or history)\n", *mode)
		os.Exit(2)
	}

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(summary)
}
