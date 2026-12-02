// Package web embeds the compiled single-page app (web/dist) into the binary.
// Run `npm run build` in this directory before `go build` to embed the real app.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var Dist embed.FS

// DistFS returns the built app rooted at dist/.
func DistFS() fs.FS {
	sub, err := fs.Sub(Dist, "dist")
	if err != nil {
		panic(err) // unreachable: "dist" is a valid, embedded path
	}
	return sub
}
