package toncenter

import (
	"context"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/falcnio/falcn/libs/sources"
)

type APIError struct {
	Code              string  `json:"code"`
	HTTPStatus        int     `json:"http_status"`
	RetryAfterSeconds *uint32 `json:"retry_after_seconds"`
}

func (e *APIError) Error() string { return "Toncenter request unavailable" }

type Client struct {
	apiKey string
	http   *http.Client
	now    func() time.Time
}

func (c *Client) String() string   { return "ToncenterClient(redacted)" }
func (c *Client) GoString() string { return c.String() }

// sourceTransport owns its TLS policy and does not inherit a mutable global
// DefaultTransport. Keep Go's maintained key-exchange defaults (including
// hybrid ML-KEM); certificate/hostname verification is always enabled.
// TLS 1.3 alone does not establish that a peer negotiated hybrid exchange.
func sourceTransport() *http.Transport {
	return sources.NewHTTPTransport()
}

func NewClient(apiKey string) (*Client, error) {
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{16,256}$`).MatchString(apiKey) {
		return nil, ErrInvalid
	}
	return newClient(apiKey), nil
}

func newClient(apiKey string) *Client {
	return &Client{apiKey: apiKey, http: &http.Client{
		Timeout:       20 * time.Second,
		Transport:     sourceTransport(),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}, now: func() time.Time { return time.Now().UTC() }}
}

func (c *Client) get(ctx context.Context, endpoint string, query url.Values) ([]byte, Call, error) {
	target := endpoint
	if len(query) != 0 {
		target += "?" + query.Encode()
	}
	return c.request(ctx, http.MethodGet, endpoint, target, nil)
}

func (c *Client) request(ctx context.Context, method, endpoint, target string, body io.Reader) ([]byte, Call, error) {
	call := Call{Endpoint: endpoint}
	if err := ctx.Err(); err != nil {
		return nil, call, err
	}
	request, err := http.NewRequestWithContext(ctx, method, "https://toncenter.com"+target, body)
	if err != nil {
		return nil, call, ErrInvalid
	}
	if c.apiKey != "" { // absent only for the public history reader
		request.Header.Set("X-API-Key", c.apiKey)
	}
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("User-Agent", "Lochin-Toncenter-Sample/1")
	started := time.Now()
	response, err := c.http.Do(request)
	call.ObservedAt = c.now().UTC()
	if err != nil {
		if ctx.Err() != nil {
			return nil, call, ctx.Err()
		}
		return nil, call, &APIError{Code: "TRANSPORT_UNAVAILABLE"}
	}
	defer response.Body.Close()
	if err := ctx.Err(); err != nil {
		return nil, call, err
	}
	if response.StatusCode != http.StatusOK {
		failure := &APIError{Code: "HTTP_UNAVAILABLE", HTTPStatus: response.StatusCode}
		if response.StatusCode == http.StatusTooManyRequests {
			failure.Code = "RATE_LIMITED"
			if seconds, err := strconv.ParseUint(response.Header.Get("Retry-After"), 10, 32); err == nil && seconds > 0 && seconds <= 86400 {
				value := uint32(seconds)
				failure.RetryAfterSeconds = &value
			}
		}
		return nil, call, failure
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, sources.MaxObservationBytes+1))
	call.ElapsedMS = math.Round(time.Since(started).Seconds()*100000) / 100
	if err := ctx.Err(); err != nil {
		return nil, call, err
	}
	if err != nil || len(data) > sources.MaxObservationBytes {
		return nil, call, ErrInvalid
	}
	return data, call, nil
}

// Capture performs three bounded, read-only requests with no redirects/retries.
// It returns only a typed asset-fact projection, never owner identities or bodies.
func (c *Client) Capture(ctx context.Context) (Bundle, error) {
	return c.capture(ctx, "")
}

// CaptureNFT applies the existing transfer decoder to one exact observed NFT.
// The filter is checked against the returned row before any enrichment request.
func (c *Client) CaptureNFT(ctx context.Context, nftAddress string) (Bundle, error) {
	if !canonicalAddress(nftAddress) {
		return Bundle{}, ErrInvalid
	}
	return c.capture(ctx, nftAddress)
}

func (c *Client) capture(ctx context.Context, nftAddress string) (Bundle, error) {
	query := url.Values{"limit": {"1"}, "sort": {"desc"}}
	if nftAddress != "" {
		query.Set("item_address", nftAddress)
	}
	data, first, err := c.get(ctx, "/api/v3/nft/transfers", query)
	if err != nil {
		return Bundle{}, err
	}
	transfers, err := DecodeTransfers(data)
	if err != nil {
		return Bundle{}, &APIError{Code: "TRANSFER_DECODE_UNAVAILABLE"}
	}
	if len(transfers) != 1 {
		return Bundle{}, &APIError{Code: "SAMPLE_UNAVAILABLE"}
	}
	transfer := transfers[0]
	if nftAddress != "" && transfer.NFTAddress != nftAddress {
		return Bundle{}, &APIError{Code: "NFT_FILTER_MISMATCH"}
	}
	data, second, err := c.get(ctx, "/api/v3/transactions", url.Values{"hash": {transfer.TxHash}, "account": {transfer.NFTAddress}, "limit": {"1"}})
	if err != nil {
		return Bundle{}, err
	}
	tx, err := DecodeTransaction(data, transfer)
	if err != nil {
		return Bundle{}, &APIError{Code: "TRANSACTION_DECODE_UNAVAILABLE"}
	}
	data, third, err := c.get(ctx, "/api/v3/masterchainInfo", nil)
	if err != nil {
		return Bundle{}, err
	}
	head, err := DecodeHead(data)
	if err != nil {
		return Bundle{}, &APIError{Code: "HEAD_DECODE_UNAVAILABLE"}
	}
	return NewBundle(Snapshot{transfer, tx, head}, []Call{first, second, third}, "recorded-toncenter-v1")
}
