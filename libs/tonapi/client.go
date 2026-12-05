package tonapi

import (
	"context"
	"io"
	"math"
	"net/http"
	"regexp"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

type RequestError struct {
	Code       string `json:"code"`
	HTTPStatus int    `json:"http_status"`
}

func (e *RequestError) Error() string { return "TonAPI request unavailable" }

type Client struct {
	key  string
	http *http.Client
	now  func() time.Time
}

func (c *Client) String() string   { return "TonAPIClient(redacted)" }
func (c *Client) GoString() string { return c.String() }
func NewClient(key string) (*Client, error) {
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{16,256}$`).MatchString(key) {
		return nil, ErrInvalid
	}
	return &Client{key: key, http: &http.Client{Timeout: 20 * time.Second, Transport: sources.NewHTTPTransport(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, now: func() time.Time { return time.Now().UTC() }}, nil
}
func (c *Client) CaptureNFTData(ctx context.Context, binding Binding) (Bundle, error) {
	if binding.Validate() != nil {
		return Bundle{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return Bundle{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://tonapi.io/v2/blockchain/accounts/"+binding.NFTAddress+"/methods/get_nft_data", nil)
	if err != nil {
		return Bundle{}, ErrInvalid
	}
	request.Header.Set("Authorization", "Bearer "+c.key)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Lochin-TonAPI-Sample/1")
	started := time.Now()
	response, err := c.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return Bundle{}, ctx.Err()
		}
		return Bundle{}, &RequestError{Code: "TRANSPORT_UNAVAILABLE"}
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		code := "HTTP_UNAVAILABLE"
		if response.StatusCode == 429 {
			code = "RATE_LIMITED"
		}
		return Bundle{}, &RequestError{code, response.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, sources.MaxObservationBytes+1))
	call := Call{Endpoint, c.now().UTC(), math.Round(time.Since(started).Seconds()*100000) / 100}
	if ctx.Err() != nil {
		return Bundle{}, ctx.Err()
	}
	if err != nil || len(data) > sources.MaxObservationBytes {
		return Bundle{}, ErrInvalid
	}
	state, err := DecodeNFTData(data)
	if ctx.Err() != nil {
		return Bundle{}, ctx.Err()
	}
	if err != nil {
		return Bundle{}, &RequestError{Code: "NFT_GETTER_DECODE_UNAVAILABLE"}
	}
	return NewBundle(Snapshot{binding, state, call}, "recorded-tonapi-nft-getter-v1")
}
