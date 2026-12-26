// Package web holds the page files. The binary embeds them, so the page needs no network.
package web

import "embed"

//go:embed index.html app.js style.css logo.svg
var Files embed.FS
