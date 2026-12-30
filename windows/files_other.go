//go:build !windows

package main

import "os"

// Outside Windows only the checks run.

func filesFolder() string             { return os.Getenv("DESKBUOY_FAKE_FILES") }
func freeSpace(string) (uint64, bool) { return 0, false }
func markAsDownload(string) error     { return nil }

func renameNew(from, to string) error {
	if err := os.Link(from, to); err != nil {
		return err
	}
	return os.Remove(from)
}
