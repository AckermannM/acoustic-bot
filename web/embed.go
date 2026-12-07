// Package web holds the web UI. The Svelte app in this directory builds into
// dist/ui, which is embedded into the acoustic-bot binary.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// UI returns the built web UI, with index.html at its root. It is empty when
// the binary was built without running `pnpm run build` first.
func UI() fs.FS {
	ui, err := fs.Sub(dist, "dist/ui")
	if err != nil {
		panic(err) // "dist/ui" is a valid path, so this cannot happen
	}
	return ui
}
