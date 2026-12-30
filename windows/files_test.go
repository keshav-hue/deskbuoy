package main

import "testing"

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"Foto 1.jpg": "Foto 1.jpg", "../../evil.exe": "evil.exe", `C:\Windows\x.dll`: "x.dll", "a.txt:hidden": "hidden",
		"CON": "file CON", "nul.txt": "file nul.txt", "com1.tar.gz": "file com1.tar.gz", "LPT³": "file LPT³", "console.log": "console.log",
		"invoice.pdf.exe. . ": "invoice.pdf.exe", "gnp\u202Efdp.exe": "gnpfdp.exe", "what?<>|*\".txt": "what.txt", "": "file", "...": "file",
		".htaccess": "htaccess", "x\r\n\x00y.txt": "xy.txt", "ä.pdf": "ä.pdf", " .txt": "txt", "a .txt": "a.txt",
	} {
		if got := safeName(in); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}
