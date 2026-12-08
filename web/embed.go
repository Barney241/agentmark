package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"sync"
)

//go:embed pages static
var files embed.FS

func Pages() fs.FS { return mustSub("pages") }

func Static() fs.FS { return mustSub("static") }

var AssetVersion = sync.OnceValue(func() string { return contentHash(Static()) })

func contentHash(fsys fs.FS) string {
	digest := sha256.New()
	err := fs.WalkDir(fsys, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		body, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		digest.Write([]byte(path))
		digest.Write([]byte{0})
		digest.Write(body)
		digest.Write([]byte{0})
		return nil
	})
	if err != nil {
		panic(err)
	}
	return hex.EncodeToString(digest.Sum(nil))[:12]
}

func mustSub(dir string) fs.FS {
	sub, err := fs.Sub(files, dir)
	if err != nil {
		panic(err)
	}
	return sub
}
