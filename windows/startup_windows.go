package main

import (
	"os"

	"golang.org/x/sys/windows/registry"
)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// startsAtSignIn tells whether Windows starts Deskbuoy when this user signs in.
func startsAtSignIn() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	_, _, err = key.GetStringValue("Deskbuoy")
	return err == nil
}

func setStartAtSignIn(on bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if !on {
		if err := key.DeleteValue("Deskbuoy"); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	own, err := os.Executable()
	if err != nil {
		return err
	}
	return key.SetStringValue("Deskbuoy", `"`+own+`" -background`)
}
