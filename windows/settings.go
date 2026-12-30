package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// settings are choices that must survive a restart. None of them are secret.
type settings struct {
	LinkOn    bool   `json:"linkOn"`
	Name      string `json:"name"`
	SetupDone bool   `json:"setupDone"`
	SignedIn  bool   `json:"signedIn"`
	Awake     bool   `json:"awake"`  // keep the PC from falling asleep while the link is on
	Files     bool   `json:"files"`  // let the viewer send and get files
	Direct    bool   `json:"direct"` // send video straight to the browser when the networks allow it
}

var settingsLock sync.Mutex

func settingsPath() string { return filepath.Join(dataFolder, "settings.json") }

func loadSettings() settings {
	s := settings{Name: "my-desk", Awake: true, Direct: true} // missing values keep these
	if data, err := os.ReadFile(settingsPath()); err == nil {
		json.Unmarshal(data, &s)
	}
	return s
}

func changeSettings(edit func(*settings)) {
	settingsLock.Lock()
	defer settingsLock.Unlock()
	s := loadSettings()
	edit(&s)
	data, err := json.Marshal(s)
	if err == nil {
		err = writeFile(settingsPath(), data)
	}
	if err != nil {
		logf("Could not save settings: %v", err)
	}
}
