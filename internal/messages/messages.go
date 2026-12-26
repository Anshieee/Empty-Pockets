// Package messages holds the plain-word text for each finding ID. The texts are in en.json,
// so that a translator does not need to edit Go code.
package messages

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed en.json
var enJSON []byte

var en = func() map[string]string {
	m := map[string]string{}
	if err := json.Unmarshal(enJSON, &m); err != nil {
		panic("internal/messages/en.json: " + err.Error())
	}
	return m
}()

// lookup tries the full ID first and then the ID without the format name. So "exif.gps" is
// the text for "jpeg.exif.gps" and "png.exif.gps", and one format can still have its own text.
func lookup(id string) (string, bool) {
	if s, ok := en[id]; ok {
		return s, true
	}
	_, rest, _ := strings.Cut(id, ".")
	s, ok := en[rest]
	return s, ok
}

// Text says in plain words what the finding means.
func Text(id string) string {
	if s, ok := lookup(id); ok {
		return s
	}
	return "This file contains hidden data (" + id + ")."
}

// Has reports whether the ID has a text. Tests use it.
func Has(id string) bool {
	_, ok := lookup(id)
	return ok
}

// Reason says why a kept item stays.
func Reason(id string) string {
	s, _ := lookup(id + ".reason")
	return s
}
