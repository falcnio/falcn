package fakes

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/lochin-app/lochin/libs/ids"
	"github.com/lochin-app/lochin/libs/sources"
)

type Client struct {
	base  string
	fault string
	http  *http.Client
}

// NewClient is deliberately limited to loopback and the two fixture service
// names. It cannot be configured as a live Telegram or TON adapter.
func NewClient(base, fault string) (*Client, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" {
		return nil, sources.ErrInvalidObservation
	}
	switch u.Hostname() {
	case "127.0.0.1", "localhost", "::1", "fake-telegram", "fake-ton":
	default:
		return nil, sources.ErrInvalidObservation
	}
	switch fault {
	case "", "flood_wait", "session_revoked", "provider_outage", "malformed_payload":
	default:
		return nil, sources.ErrInvalidObservation
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &Client{base: strings.TrimSuffix(u.String(), "/"), fault: fault, http: &http.Client{Transport: transport, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (c *Client) Close() { c.http.CloseIdleConnections() }

var _ sources.TelegramSource = (*Client)(nil)
var _ sources.ChainSource = (*Client)(nil)

type observation interface{ Validate(time.Time) error }
type result[T any] struct {
	Fixture string `json:"fixture"`
	Data    T      `json:"data"`
}

func get[T observation](ctx context.Context, c *Client, path string) (T, error) {
	var zero T
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return zero, sources.ErrInvalidObservation
	}
	if c.fault != "" {
		req.Header.Set(FaultHeader, c.fault)
	}
	response, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		return zero, &sources.Error{Code: sources.Unavailable, RetryAfterMS: 1000}
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, sources.MaxObservationBytes+1))
	invalid := &sources.Error{Code: sources.InvalidObservation}
	if err != nil || len(data) > sources.MaxObservationBytes || response.Header.Get(DatasetHeader) != DatasetID || strings.Split(response.Header.Get("Content-Type"), ";")[0] != "application/json" {
		return zero, invalid
	}
	if response.StatusCode != 200 {
		var failure struct {
			Fixture string        `json:"fixture"`
			Error   sources.Error `json:"error"`
		}
		if sources.DecodeObject(data, &failure, []string{"fixture", "error"}, nil) != nil || failure.Fixture != DatasetID || !failure.Error.Valid() {
			return zero, invalid
		}
		code := failure.Error.Code
		matches := response.StatusCode == 429 && code == sources.FloodWait || response.StatusCode == 401 && code == sources.SessionRevoked || response.StatusCode == 503 && code == sources.Unavailable || response.StatusCode == 404 && code == sources.NotFound || response.StatusCode == 400 && (code == sources.InvalidCursor || code == sources.InvalidObservation)
		if !matches {
			return zero, invalid
		}
		return zero, &failure.Error
	}
	var payload result[T]
	if sources.DecodeObject(data, &payload, []string{"fixture", "data"}, nil) != nil || payload.Fixture != DatasetID || payload.Data.Validate(time.Now()) != nil {
		return zero, invalid
	}
	return payload.Data, nil
}

func (c *Client) Catalog(ctx context.Context, hash string) (sources.Catalog, error) {
	if len(hash) > 128 {
		return sources.Catalog{}, sources.ErrInvalidObservation
	}
	value, err := get[sources.Catalog](ctx, c, "/__fixtures/v1/catalog?"+url.Values{"hash": {hash}}.Encode())
	if err == nil && value.NotModified && (hash == "" || hash != value.Hash) {
		return sources.Catalog{}, &sources.Error{Code: sources.InvalidObservation}
	}
	return value, err
}

func (c *Client) Gift(ctx context.Context, slug string) (sources.Gift, error) {
	if _, err := ids.ParseGiftSlug(slug); err != nil {
		return sources.Gift{}, sources.ErrInvalidObservation
	}
	value, err := get[sources.Gift](ctx, c, "/__fixtures/v1/gifts/"+url.PathEscape(slug))
	if err == nil && value.Slug != slug {
		return sources.Gift{}, &sources.Error{Code: sources.InvalidObservation}
	}
	return value, err
}

func (c *Client) Transfers(ctx context.Context, cursor string, limit int) (sources.TransferPage, error) {
	if limit < 1 || limit > sources.MaxPageSize || len(cursor) > 512 {
		return sources.TransferPage{}, sources.ErrInvalidObservation
	}
	query := url.Values{"cursor": {cursor}, "limit": {strconv.Itoa(limit)}}
	value, err := get[sources.TransferPage](ctx, c, "/__fixtures/v1/transfers?"+query.Encode())
	if err == nil && (len(value.Transfers) > limit || value.NextCursor != nil && *value.NextCursor == cursor) {
		return sources.TransferPage{}, &sources.Error{Code: sources.InvalidObservation}
	}
	return value, err
}
