package typesenseindexer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// Stats are counts only -- never slugs, documents, or credentials -- so
// they are safe to log and return from the CLI.
type Stats struct {
	RowsRead        int64 `json:"rows_read"`
	Documents       int64 `json:"documents"` // mapped documents sent (or, in dry-run, that would be sent)
	Batches         int64 `json:"batches"`
	Retries         int64 `json:"retries"`
	SkippedOverflow int64 `json:"skipped_overflow"`
	SkippedInvalid  int64 `json:"skipped_invalid"`
}

// Runner streams rows from a RowSource, maps them, and upserts them in
// bounded batches. Batching/retry semantics:
//
//   - Rows are fetched in keyset (gift_id, num) pages of BatchSize
//     (default DefaultBatchSize=1000; -limit caps total rows read for
//     smoke runs). Each non-empty mapped batch is ONE import request --
//     the chunked-import lesson of the 12M bench applied at indexer
//     scale; a whole-projection body is never built.
//   - A batch that fails with HTTP 429 or 5xx is retried ONCE after
//     RetryBackoff. Any other failure (4xx, per-document failures,
//     transport/decode) fails the run immediately with the typed client
//     error; counts gathered so far are returned alongside it.
const defaultRetryBackoff = time.Second

// Runner executes one backfill. Exactly one of DryRun semantics applies:
// with DryRun=true no Typesense client is called (Client may be nil) and
// mapped documents are written as NDJSON lines to DryRunOut.
type Runner struct {
	Source           RowSource
	Client           *Client
	BatchSize        int           // <=0 means DefaultBatchSize
	Limit            int64         // <=0 means unlimited rows; >0 caps rows read (smoke)
	DryRun           bool          // print mapped docs instead of importing; no network
	DryRunOut        io.Writer     // required (=io.Discard default) when DryRun
	RetryBackoff     time.Duration // wait before the single retry; 0 = default (1s), <0 = no wait
	CreateCollection bool          // create the collection first (409 tolerated); ignored error in dry-run
	Logger           *slog.Logger  // counts-only per-batch logs; nil means slog.Default
}

func (r *Runner) logger() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.Default()
}

// Run executes the backfill until the source is exhausted, Limit rows are
// read, or a batch fails. It returns the counts gathered even on error.
func (r *Runner) Run(ctx context.Context) (Stats, error) {
	var stats Stats
	batchSize := r.BatchSize
	if batchSize == 0 {
		batchSize = DefaultBatchSize
	}
	if batchSize < 0 {
		return stats, errors.New("typesense-indexer: batch size must be >= 0 (0 = default)")
	}
	if r.Limit < 0 {
		return stats, errors.New("typesense-indexer: limit must be >= 0 (0 = unlimited)")
	}
	if r.CreateCollection && r.DryRun {
		return stats, errors.New("typesense-indexer: -create cannot be combined with -dry-run (dry-run makes no network calls)")
	}
	if r.Source == nil && !r.DryRun {
		return stats, errors.New("typesense-indexer: row source is required")
	}
	if !r.DryRun && r.Client == nil {
		return stats, errors.New("typesense-indexer: typesense client is required (or use dry-run)")
	}
	backoff := r.RetryBackoff
	if backoff == 0 {
		backoff = defaultRetryBackoff
	} else if backoff < 0 {
		backoff = 0
	}
	out := r.DryRunOut
	if out == nil {
		out = io.Discard
	}

	if r.CreateCollection && !r.DryRun {
		if err := r.Client.CreateCollection(ctx); err != nil {
			if status, ok := ErrorStatusCode(err); ok && status == http.StatusConflict {
				r.logger().Info("typesense-indexer collection already exists", "collection", r.Client.Collection())
			} else {
				return stats, fmt.Errorf("typesense-indexer: create collection: %w", err)
			}
		} else {
			r.logger().Info("typesense-indexer collection created", "collection", r.Client.Collection())
		}
	}

	if r.Source == nil {
		// Dry-run without a database: schema-only output is handled by
		// the caller; there is nothing to sample.
		return stats, nil
	}

	cursor := Cursor{}
	for {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		fetch := batchSize
		if r.Limit > 0 {
			remaining := r.Limit - stats.RowsRead
			if remaining <= 0 {
				break
			}
			if int64(fetch) > remaining {
				fetch = int(remaining)
			}
		}
		rows, next, err := r.Source.Fetch(ctx, cursor, fetch)
		if err != nil {
			return stats, fmt.Errorf("typesense-indexer: fetch rows: %w", err)
		}
		if len(rows) == 0 {
			break
		}
		cursor = next
		stats.RowsRead += int64(len(rows))

		docs := make([]Document, 0, len(rows))
		for _, row := range rows {
			doc, mapErr := MapDocument(row)
			if mapErr != nil {
				if skip, ok := IsSkipError(mapErr); ok {
					switch skip.Reason {
					case SkipReasonOverflow:
						stats.SkippedOverflow++
					default:
						stats.SkippedInvalid++
					}
					continue
				}
				return stats, mapErr
			}
			docs = append(docs, doc)
		}

		if r.DryRun {
			for _, doc := range docs {
				line, err := json.Marshal(doc)
				if err != nil {
					return stats, &ClientError{Kind: ErrKindDecode, Err: err}
				}
				if _, err := out.Write(append(line, '\n')); err != nil {
					return stats, fmt.Errorf("typesense-indexer: write dry-run sample: %w", err)
				}
			}
			stats.Documents += int64(len(docs))
			stats.Batches++
		} else if len(docs) > 0 {
			if err := r.importBatch(ctx, docs, &stats, backoff); err != nil {
				return stats, err
			}
			stats.Documents += int64(len(docs))
			stats.Batches++
		}
		r.logger().Info("typesense-indexer batch",
			"rows_read", stats.RowsRead,
			"documents", stats.Documents,
			"batches", stats.Batches,
			"retries", stats.Retries,
			"skipped_overflow", stats.SkippedOverflow,
			"skipped_invalid", stats.SkippedInvalid,
			"dry_run", r.DryRun,
		)
		if len(rows) < fetch {
			break // short page = end of projection (RowSource contract)
		}
	}
	return stats, nil
}

// importBatch sends one batch, retrying ONCE on HTTP 429/5xx after
// backoff. The retry resends the identical NDJSON batch; upsert makes
// that idempotent.
func (r *Runner) importBatch(ctx context.Context, docs []Document, stats *Stats, backoff time.Duration) error {
	err := r.Client.ImportDocuments(ctx, docs)
	if err == nil || !IsRetryable(err) {
		return err
	}
	stats.Retries++
	if backoff > 0 {
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return r.Client.ImportDocuments(ctx, docs)
}
