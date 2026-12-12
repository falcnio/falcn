package tonapi

import (
	"context"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

type RequestError struct {
	Code       string `json:"code"`
	HTTPStatus int    `json:"http_status"`
}

func (e *RequestError) Error() string { return "TonAPI request unavailable" }

type Client struct {
	key     string
	baseURL string
	http    *http.Client
	now     func() time.Time
}

// DefaultBaseURL is the only production TonAPI origin. Credentials are
// sent only to this origin by NewClient.
const DefaultBaseURL = "https://tonapi.io"

func validKey(key string) bool {
	return regexp.MustCompile(`^[A-Za-z0-9_-]{16,256}$`).MatchString(key)
}

func (c *Client) base() string {
	if c == nil || c.baseURL == "" {
		return DefaultBaseURL
	}
	return c.baseURL
}

func (c *Client) String() string   { return "TonAPIClient(redacted)" }
func (c *Client) GoString() string { return c.String() }
func NewClient(key string) (*Client, error) {
	if !validKey(key) {
		return nil, ErrInvalid
	}
	return &Client{key: key, baseURL: DefaultBaseURL, http: &http.Client{Timeout: 20 * time.Second, Transport: sources.NewHTTPTransport(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, now: func() time.Time { return time.Now().UTC() }}, nil
}

// NewClientWithLoopbackBaseURL builds a client pointed at a loopback
// HTTP origin (for example an httptest server). It exists so callers
// and tests can exercise the real capture/decode path without live
// network access. The origin is restricted to loopback http with no
// userinfo, path, query or fragment, so a production base URL can
// never be substituted through this constructor and credentials can
// never be redirected to a non-loopback host by it. Production code
// must use NewClient.
func NewClientWithLoopbackBaseURL(key, baseURL string) (*Client, error) {
	if !validKey(key) {
		return nil, ErrInvalid
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != "http" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" ||
		(parsed.Path != "" && parsed.Path != "/") {
		return nil, ErrInvalid
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	isLoopback := strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
	if !isLoopback {
		return nil, ErrInvalid
	}
	client, err := NewClient(key)
	if err != nil {
		return nil, err
	}
	client.baseURL = "http://" + parsed.Host
	return client, nil
}
func (c *Client) CaptureNFTData(ctx context.Context, binding Binding) (Bundle, error) {
	if binding.Validate() != nil {
		return Bundle{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return Bundle{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+"/v2/blockchain/accounts/"+binding.NFTAddress+"/methods/get_nft_data", nil)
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
