package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func locked(body func() error) error {
	if err := os.MkdirAll(dataFolder, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dataFolder, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close() // also gives up the lock
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, 1, 0, &windows.Overlapped{}); err != nil {
		return err
	}
	return body()
}
