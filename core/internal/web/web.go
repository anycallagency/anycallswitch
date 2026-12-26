// Package web ships the panel (plain HTML, CSS and JS, no build step) inside the binary.
package web

import (
	"embed"
	"io/fs"
	"os"
)

//go:embed static
var files embed.FS

// FS returns the panel files; dir overrides them from disk for development.
func FS(dir string) fs.FS {
	if dir != "" {
		return os.DirFS(dir)
	}
	sub, _ := fs.Sub(files, "static")
	return sub
}
