package web

import (
	"embed"
	"io/fs"
)

//go:embed static/*
var rawFS embed.FS

func StaticFS() fs.FS {
	sub, _ := fs.Sub(rawFS, "static")
	return sub
}
