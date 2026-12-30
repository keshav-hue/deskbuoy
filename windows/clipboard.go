package main

import (
	"strings"
	"unicode/utf8"
)

// clipboard is the text clipboard of the PC. It is read only when the viewer asks.
type clipboard interface {
	read() (string, error)
	write(text string) error
}

const longestClip = 100_000

// readClipboard answers in the page's words. Someone at the lock screen has not proven that the PC is theirs.
func readClipboard(c clipboard, locked func() bool) string {
	if locked() {
		return "cliplocked"
	}
	text, err := c.read()
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\r\n", "\n"), "\uFFFD")
	switch {
	case err != nil || text == "":
		return "clipnone"
	case len(text) > longestClip:
		return "cliplong"
	}
	return "clip:" + text
}

func writeClipboard(c clipboard, text string) string {
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return "clipfailed"
	}
	// Windows programs expect both characters at the end of a line.
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	if err := c.write(text); err != nil {
		logf("Could not set the clipboard: %v", err)
		return "clipfailed"
	}
	return "clipset"
}
