package gateway

import (
	_ "embed"
	"net/http"
)

//go:embed web/index.html
var webIndex []byte

// webApp serves the embedded v0 web client (Phase 1): a thin static page
// over the public JSON API. It carries no data of its own.
func (s *Server) webApp(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' https://nft.fragment.com; frame-ancestors 'none'")
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(webIndex)
}
