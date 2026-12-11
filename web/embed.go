// Package web embeds the phone-side page shared by the macOS and Windows receivers.
package web

import _ "embed"

//go:embed index.html
var IndexHTML []byte

//go:embed mic.png
var MicPNG []byte

//go:embed desktop.json
var DesktopJSON []byte
