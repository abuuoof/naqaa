package main

import (
	"embed"
	"io/fs"
)

//go:embed assets/lists/*.gz
var listFiles embed.FS

//go:embed ui
var uiFiles embed.FS

//go:embed notes/*.md
var noteFiles embed.FS

//go:embed assets/extension.zip
var extensionZip []byte

//go:embed assets/tray-on.ico
var iconOn []byte

//go:embed assets/tray-off.ico
var iconOff []byte

func uiFS() fs.FS {
	f, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		panic(err)
	}
	return f
}
