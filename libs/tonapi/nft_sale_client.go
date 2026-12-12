package tonapi

import (
	"context"
	"io"
	"math"
	"net/http"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

// CaptureNFTSale makes exactly one bounded, no-redirect, no-retry GET
// for one NFT item's documented sale fact (GET /v2/nfts/{account_id}).
// It mirrors CaptureCollectionItemsPage's transport discipline: the
// shared 1 MiB observation cap, credentials only in the Authorization
// header of the header configured at NewClient (external file), and
// typed RequestErrors (RATE_LIMITED for 429, HTTP_UNAVAILABLE for
// other non-200 including redirects, TRANSPORT_UNAVAILABLE for
// transport/timeout failures and NFT_SALE_DECODE_UNAVAILABLE for
// oversize or malformed bodies); context cancellation returns the
// context error. The address must be canonical raw form, as for the
// collection reader. A nil Sale in the result means the provider
// reported no active sale for the item.
func (c *Client) CaptureNFTSale(ctx context.Context, address string) (NFTSale, Call, error) {
	call := Call{Endpoint: NFTItemEndpoint}
	if !canonicalAddress(address) {
		return NFTSale{}, call, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return NFTSale{}, call, err
	}
	target := c.base() + "/v2/nfts/" + address
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return NFTSale{}, call, ErrInvalid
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
			return NFTSale{}, call, ctx.Err()
		}
		return NFTSale{}, call, &RequestError{Code: "TRANSPORT_UNAVAILABLE"}
	}
	defer response.Body.Close()
	if err := ctx.Err(); err != nil {
		return NFTSale{}, call, err
	}
	if response.StatusCode != http.StatusOK {
		code := "HTTP_UNAVAILABLE"
		if response.StatusCode == http.StatusTooManyRequests {
			code = "RATE_LIMITED"
		}
		return NFTSale{}, call, &RequestError{code, response.StatusCode}
	}
	data, readErr := io.ReadAll(io.LimitReader(response.Body, sources.MaxObservationBytes+1))
	call.ElapsedMS = math.Round(time.Since(started).Seconds()*100000) / 100
	if err := ctx.Err(); err != nil {
		return NFTSale{}, call, err
	}
	if readErr != nil || len(data) > sources.MaxObservationBytes {
		return NFTSale{}, call, &RequestError{Code: "NFT_SALE_DECODE_UNAVAILABLE"}
	}
	sale, err := DecodeNFTSaleForAddress(data, address)
	if ctx.Err() != nil {
		return NFTSale{}, call, ctx.Err()
	}
	if err != nil {
		return NFTSale{}, call, &RequestError{Code: "NFT_SALE_DECODE_UNAVAILABLE"}
	}
	return sale, call, nil
}
