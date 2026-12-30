package main

import (
	"os"
	"strings"
	"testing"
)

func TestPageIsTheSameAsOnTheMac(t *testing.T) {
	for _, name := range []string{"index.html", "login.html", "icon.png"} {
		mac, err := os.ReadFile("../host/Sources/Deskbuoy/web/" + name)
		if err != nil {
			t.Fatal(err)
		}
		here, err := os.ReadFile("web/" + name)
		if err != nil || string(here) != string(mac) {
			t.Errorf("web/%s differs. Run scripts/windows.sh", name)
		}
	}
}

func TestPageForWindows(t *testing.T) {
	for _, change := range pageChanges {
		if n := strings.Count(sharedHome, change[0]); n != 1 {
			t.Errorf("%q is in the page %d times", change[0], n)
		}
	}
	for _, page := range [][]byte{homePage, logPage} {
		for _, word := range []string{"Mac ", "⌘", "⌥"} {
			if strings.Contains(string(page), word) {
				t.Errorf("the Windows page still says %q", word)
			}
		}
	}
}
