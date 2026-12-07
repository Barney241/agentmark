package web

import (
	"embed"
	"io/fs"
)

//go:embed pages static
var files embed.FS

func Pages() fs.FS { return mustSub("pages") }

func Static() fs.FS { return mustSub("static") }

func mustSub(dir string) fs.FS {
	sub, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return sub
}
