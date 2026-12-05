package api

import (
	"embed"
	"io/fs"
)

//go:embed upstream/ton-telemint/*
var telemintReference embed.FS

// TelemintReferences exposes read-only, revision-pinned protocol metadata.
// These are ABI references, not verification of deployed account code.
func TelemintReferences() fs.FS {
	root, _ := fs.Sub(telemintReference, "upstream/ton-telemint")
	return root
}
