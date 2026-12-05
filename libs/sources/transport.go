package sources

import (
	"crypto/tls"
	"net"
	"net/http"
	"time"
)

// NewHTTPTransport owns a verified TLS 1.3 policy, retaining Go's maintained
// exchange defaults. Protocol version alone does not prove hybrid negotiation.
func NewHTTPTransport() *http.Transport {
	return &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		DialContext:       (&net.Dialer{Timeout: 20 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2: true, MaxIdleConns: 10, MaxIdleConnsPerHost: 2,
		IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 10 * time.Second,
		ExpectContinueTimeout: time.Second, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13},
	}
}
