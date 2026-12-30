package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"deskbuoy/windows/win"
)

func filesFolder() string {
	if path := os.Getenv("DESKBUOY_FAKE_FILES"); path != "" {
		return path
	}
	downloads, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
	if err != nil {
		downloads = filepath.Join(os.Getenv("USERPROFILE"), "Downloads")
	}
	return filepath.Join(downloads, "Deskbuoy")
}

func freeSpace(folder string) (uint64, bool) {
	path, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		return 0, false
	}
	var free uint64
	return free, windows.GetDiskFreeSpaceEx(path, &free, nil, nil) == nil
}

// markAsDownload makes Windows warn before a program in it is opened, like for any download. Drives that
// cannot keep the mark, such as many USB sticks, do not keep it for a browser's downloads either.
func markAsDownload(path string) error {
	err := os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o600)
	if err != nil {
		logf("A received file could not be marked as a download")
	}
	return err
}

func renameNew(from, to string) error {
	a, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	b, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(a, b, 0) // without permission to replace
}

type realClipboard struct{}

func (realClipboard) read() (string, error)   { return win.ReadClipboard() }
func (realClipboard) write(text string) error { return win.WriteClipboard(text) }

type realPicker struct{}

func (realPicker) pick() string {
	return win.PickFile("Choose a file to send to the device that is viewing this PC")
}
func (realPicker) close() { win.ClosePicker() }
