package main

import (
	_ "embed"
	"regexp"
	"strings"
)

// The page is the one of the Mac app. scripts/windows.sh copies it here, and a test fails if they differ.
var (
	//go:embed web/index.html
	sharedHome string
	//go:embed web/login.html
	sharedLogin string
	//go:embed web/icon.png
	icon []byte
)

var (
	wordMac  = regexp.MustCompile(`\bMac\b`)
	homePage = []byte(forWindows(sharedHome))
	logPage  = []byte(forWindows(sharedLogin))
)

// pageChanges are the places where Windows differs. The test checks that each is found exactly once.
var pageChanges = [][2]string{
	{`var SYSTEM = 'mac';`, `var SYSTEM = 'windows';`},
	{`data-mod="c">⌘<`, `data-mod="c">Ctrl<`},
	{`data-mod="o">⌥<`, `data-mod="o">Alt<`},
	{`data-mod="t">⌃<`, `data-mod="w">⊞<`},
	{`byId('sound').hidden = !soundTrack;`, `byId('sound').hidden = true;`},
	{`id="clipboard">`, `id="clipboard" hidden>`},
}

func forWindows(page string) string {
	for _, change := range pageChanges {
		page = strings.Replace(page, change[0], change[1], 1)
	}
	return wordMac.ReplaceAllString(page, "PC")
}
