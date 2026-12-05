package toncenter

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
)

func tlsFixture(t *testing.T, version uint16, curves []tls.CurveID) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	// Public, SDK-supplied test certificate; no live credential or source call.
	server.TLS = &tls.Config{MinVersion: version, MaxVersion: version, CurvePreferences: curves}
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}

func trustedTransport(t *testing.T, server *httptest.Server) *http.Transport {
	t.Helper()
	transport := sourceTransport()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	transport.TLSClientConfig.RootCAs = roots
	t.Cleanup(transport.CloseIdleConnections)
	return transport
}

func TestSourceTransportNegotiatesTLS13HybridWithVerifiedLoopbackPeer(t *testing.T) {
	server := tlsFixture(t, tls.VersionTLS13, []tls.CurveID{tls.X25519MLKEM768})
	transport := trustedTransport(t, server)
	client := &http.Client{Transport: transport}
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
	response, err := client.Do(request)
	if err != nil {
		t.Fatal("verified synthetic hybrid handshake failed", err)
	}
	defer response.Body.Close()
	if response.TLS == nil || response.TLS.Version != tls.VersionTLS13 || response.TLS.CurveID != tls.X25519MLKEM768 || len(response.TLS.VerifiedChains) == 0 {
		t.Fatal("hybrid negotiation or certificate verification was not observed")
	}
}

func TestSourceTransportRejectsTLS12AndUntrustedCertificates(t *testing.T) {
	for _, scenario := range []string{"tls12", "untrusted", "wrong_hostname"} {
		t.Run(scenario, func(t *testing.T) {
			version := uint16(tls.VersionTLS13)
			if scenario == "tls12" {
				version = tls.VersionTLS12
			}
			server := tlsFixture(t, version, nil)
			transport := trustedTransport(t, server)
			if scenario == "untrusted" {
				transport.TLSClientConfig.RootCAs = x509.NewCertPool()
			}
			if scenario == "wrong_hostname" {
				transport.TLSClientConfig.ServerName = "unrelated.invalid"
			}
			request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
			response, err := (&http.Client{Transport: transport}).Do(request)
			if response != nil {
				response.Body.Close()
			}
			if err == nil {
				t.Fatal("weaker protocol or unverified certificate was accepted")
			}
		})
	}
}

func TestSourceTransportDoesNotLabelClassicalExchangeAsHybrid(t *testing.T) {
	server := tlsFixture(t, tls.VersionTLS13, []tls.CurveID{tls.X25519})
	transport := trustedTransport(t, server)
	request, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL, nil)
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		t.Fatal("verified TLS 1.3 interoperability failed", err)
	}
	defer response.Body.Close()
	if response.TLS == nil || response.TLS.CurveID != tls.X25519 {
		t.Fatal("classical key-exchange evidence was incorrectly inferred")
	}
}

func TestSourceClientsOwnTLSConfigAndDoNotInheritGlobalDowngrades(t *testing.T) {
	previous := http.DefaultTransport
	http.DefaultTransport = &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS10, InsecureSkipVerify: true}}
	t.Cleanup(func() { http.DefaultTransport = previous })
	first, err := NewClient("synthetic_key_for_tests_only")
	if err != nil {
		t.Fatal(err)
	}
	second, _ := NewClient("synthetic_key_for_tests_only")
	a, ok := first.http.Transport.(*http.Transport)
	b, other := second.http.Transport.(*http.Transport)
	if !ok || !other || a == b || a.TLSClientConfig == b.TLSClientConfig || a.TLSClientConfig.MinVersion != tls.VersionTLS13 || a.TLSClientConfig.InsecureSkipVerify || len(a.TLSClientConfig.CurvePreferences) != 0 {
		t.Fatal("source client lost its independently verified TLS policy")
	}
	a.TLSClientConfig.MinVersion = tls.VersionTLS12
	if b.TLSClientConfig.MinVersion != tls.VersionTLS13 {
		t.Fatal("mutating one client downgraded another")
	}
}
