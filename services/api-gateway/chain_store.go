package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/eventstore"
	"github.com/falcnio/falcn/libs/normalize"
	"github.com/falcnio/falcn/libs/toncenter"
)

// DBChainStore keeps gift chain history: the changes in the event log, and how
// far each gift was read beside them (ADR 0046).
type DBChainStore struct {
	db  *sql.DB
	log *eventstore.Store
}

// NewDBChainStore fails until migration 020 is applied.
func NewDBChainStore(ctx context.Context, db *sql.DB) (*DBChainStore, error) {
	var ready bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('gift_chain_reads') IS NOT NULL`).Scan(&ready); err != nil {
		return nil, err
	}
	if !ready {
		return nil, errors.New("gift chain tables are missing; apply migration 020")
	}
	log, err := eventstore.New(db)
	if err != nil {
		return nil, err
	}
	return &DBChainStore{db: db, log: log}, nil
}

// Chain rebuilds what was read of one gift from its events. A gift whose NFT
// address changed has not been read.
func (s *DBChainStore) Chain(ctx context.Context, slug, nft string) (ChainRecord, error) {
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	record := ChainRecord{Slug: slug, NFTAddress: nft}
	var lastLT string
	var accounts []byte
	err := s.db.QueryRowContext(ctx, `SELECT last_lt::text, more, accounts, read_at
		FROM gift_chain_reads WHERE slug = $1 AND nft_address = $2`, slug, nft).Scan(&lastLT, &record.More, &accounts, &record.ReadAt)
	if errors.Is(err, sql.ErrNoRows) {
		return ChainRecord{}, ErrNotFound
	}
	if err != nil {
		return ChainRecord{}, err
	}
	if record.LastLT, err = strconv.ParseUint(lastLT, 10, 64); err != nil {
		return ChainRecord{}, err
	}
	if err := json.Unmarshal(accounts, &record.Accounts); err != nil {
		return ChainRecord{}, err
	}
	// The slug index (migration 013) narrows this to one gift's events.
	rows, err := s.db.QueryContext(ctx, `SELECT event_time, payload FROM events
		WHERE payload->>'slug' = $1 AND payload->>'slug' IS NOT NULL AND event_type = 'item.owner_changed'
		AND payload->>'basis' = $2 AND payload->>'nft_address' = $3`, slug, events.BasisHistory, nft)
	if err != nil {
		return ChainRecord{}, err
	}
	defer rows.Close()
	var changes []toncenter.Change
	for rows.Next() {
		var at time.Time
		var encoded []byte
		if err := rows.Scan(&at, &encoded); err != nil {
			return ChainRecord{}, err
		}
		var payload events.OwnerChangedPayload
		if err := json.Unmarshal(encoded, &payload); err != nil || payload.Validate() != nil {
			return ChainRecord{}, errors.New("stored gift history is malformed")
		}
		lt, err := strconv.ParseUint(payload.LT, 10, 64)
		if err != nil {
			return ChainRecord{}, err
		}
		change := toncenter.Change{TxHash: payload.TxHash, LT: lt, At: at.UTC(), TraceID: payload.TraceID, To: *payload.ToWallet}
		if payload.FromWallet != nil {
			change.From = *payload.FromWallet
		}
		record.Collection = payload.CollectionAddress
		changes = append(changes, change)
	}
	if err := rows.Err(); err != nil {
		return ChainRecord{}, err
	}
	record.Changes = mergeChanges(nil, changes)
	return record, nil
}

// SaveChain appends the new changes, oldest first, then records how far the gift
// was read. A change already in the log is a redelivery, so stopping half way is
// safe: the next read asks again from the earlier position.
func (s *DBChainStore) SaveChain(ctx context.Context, record ChainRecord, fresh []toncenter.Change, now time.Time) error {
	for _, change := range fresh {
		event, err := normalize.History(normalize.PastTransfer{
			Slug: record.Slug, NFTAddress: record.NFTAddress, CollectionAddress: record.Collection,
			From: change.From, To: change.To, TxHash: change.TxHash, LT: strconv.FormatUint(change.LT, 10),
			TraceID: change.TraceID, At: change.At,
		}, now)
		if err != nil {
			return err
		}
		if _, _, err := s.log.Append(ctx, event, now); err != nil {
			return err
		}
	}
	accounts, err := json.Marshal(record.Accounts)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO gift_chain_reads (slug, nft_address, last_lt, more, accounts, read_at)
		VALUES ($1, $2, $3::numeric, $4, $5, $6)
		ON CONFLICT (slug) DO UPDATE SET nft_address = EXCLUDED.nft_address, last_lt = EXCLUDED.last_lt,
			more = EXCLUDED.more, accounts = EXCLUDED.accounts, read_at = EXCLUDED.read_at`,
		record.Slug, record.NFTAddress, strconv.FormatUint(record.LastLT, 10), record.More, accounts, record.ReadAt)
	return err
}
