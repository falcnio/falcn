package tonapi

import (
	"context"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/falcnio/falcn/libs/sources"
)

// NormalizeAddress returns the raw "workchain:hex" form of a raw or friendly
// mainnet address.
func NormalizeAddress(value string) (string, error) { return normalizeWireAddress(value) }

// CaptureCollectionItemsPage makes exactly one bounded, no-redirect,
// no-retry GET for one offset page of a collection's indexed items.
// Failures are typed RequestErrors (RATE_LIMITED for 429,
// HTTP_UNAVAILABLE for other non-200 including 5xx and redirects,
// TRANSPORT_UNAVAILABLE for transport/timeout failures and
// COLLECTION_ITEMS_DECODE_UNAVAILABLE for oversize or malformed
// bodies); context cancellation returns the context error. The
// returned Call always carries endpoint/observed_at/elapsed metadata
// on transport outcomes. Credentials travel only in the Authorization
// header of the header configured at NewClient (external file).
func (c *Client) CaptureCollectionItemsPage(ctx context.Context, collectionAddress string, offset, limit int) (CollectionPage, Call, error) {
	call := Call{Endpoint: CollectionItemsEndpoint}
	if !validPageParams(collectionAddress, offset, limit) {
		return CollectionPage{}, call, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return CollectionPage{}, call, err
	}
	query := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	target := c.base() + "/v2/nfts/collections/" + collectionAddress + "/items?" + query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return CollectionPage{}, call, ErrInvalid
	}
	request.Header.Set("Authorization", "Bearer "+c.key)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Lochin-TonAPI-Sample/1")
	started := time.Now()
	response, err := c.http.Do(request)
	call.ObservedAt = c.now().UTC()
	call.ElapsedMS = math.Round(time.Since(started).Seconds()*100000) / 100
	if err != nil {
		if ctx.Err() != nil {
			return CollectionPage{}, call, ctx.Err()
		}
		return CollectionPage{}, call, &RequestError{Code: "TRANSPORT_UNAVAILABLE"}
	}
	defer response.Body.Close()
	if err := ctx.Err(); err != nil {
		return CollectionPage{}, call, err
	}
	if response.StatusCode != http.StatusOK {
		code := "HTTP_UNAVAILABLE"
		if response.StatusCode == http.StatusTooManyRequests {
			code = "RATE_LIMITED"
		}
		return CollectionPage{}, call, &RequestError{code, response.StatusCode}
	}
	data, readErr := io.ReadAll(io.LimitReader(response.Body, sources.MaxObservationBytes+1))
	call.ElapsedMS = math.Round(time.Since(started).Seconds()*100000) / 100
	if err := ctx.Err(); err != nil {
		return CollectionPage{}, call, err
	}
	if readErr != nil || len(data) > sources.MaxObservationBytes {
		return CollectionPage{}, call, &RequestError{Code: "COLLECTION_ITEMS_DECODE_UNAVAILABLE"}
	}
	page, err := DecodeCollectionItemsPage(data, collectionAddress, offset, limit)
	if ctx.Err() != nil {
		return CollectionPage{}, call, ctx.Err()
	}
	if err != nil {
		return CollectionPage{}, call, &RequestError{Code: "COLLECTION_ITEMS_DECODE_UNAVAILABLE"}
	}
	return page, call, nil
}
