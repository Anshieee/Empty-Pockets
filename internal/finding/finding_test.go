package finding

import (
	"strings"
	"testing"
)

func TestClip(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                   "plain",
		"two\nlines\t":            "two lines",
		"red \x1b[31m":            "red ?[31m",
		"turn \u202e around":      "turn ? around",
		"bad \xff byte":           "bad ? byte",
		"नमस्ते":                  "नमस्ते",
		strings.Repeat("a", 1000): strings.Repeat("a", 200) + "...",
	} {
		if got := Clip(in); got != want {
			t.Errorf("Clip(%q) = %q, want %q", in, got, want)
		}
	}
}
