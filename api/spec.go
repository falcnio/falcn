// Package api embeds the versioned public contract into the gateway binary.
package api

import _ "embed"

//go:embed openapi.json
var OpenAPI []byte
