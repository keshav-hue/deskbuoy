//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
)

func locked(body func() error) error {
	if err := os.MkdirAll(dataFolder, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dataFolder, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	return body()
}
