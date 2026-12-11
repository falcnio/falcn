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

//go:embed upstream/ton-getgems/*
var getgemsReference embed.FS

// GetgemsReferences exposes read-only, revision-pinned Getgems catalog
// metadata. These are code-hash references, not verification of deployed
// account code.
func GetgemsReferences() fs.FS {
	root, _ := fs.Sub(getgemsReference, "upstream/ton-getgems")
	return root
}

//go:embed upstream/ton-fragment/*
var fragmentReference embed.FS

// FragmentReferences exposes read-only, revision-pinned Fragment catalog
// metadata (username/number collections and items). These are code-hash
// references, not verification of deployed account code.
func FragmentReferences() fs.FS {
	root, _ := fs.Sub(fragmentReference, "upstream/ton-fragment")
	return root
}
