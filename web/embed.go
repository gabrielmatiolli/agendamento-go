// Package web embute o frontend compilado no executável.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

func Files() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // só acontece se o caminho acima estiver errado
	}
	return sub
}
