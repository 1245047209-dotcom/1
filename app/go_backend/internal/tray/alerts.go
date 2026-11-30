package tray

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type alertRecord struct {
	Version  int     `json:"version"`
	Notified bool    `json:"notified"`
	Token    *string `json:"token"`
	Level    *int    `json:"low_level"`
}

func alertPath(identity string) string {
	if identity == "" {
		return ""
	}
	return filepath.Join(identity, "low_battery_alert.json")
}

func loadWarning(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil || len(data) > 65536 {
		return false
	}
	var record alertRecord
	return json.Unmarshal(data, &record) == nil && record.Version == 1 && record.Notified
}

func storeWarning(path string, warned bool, level *int) error {
	if path == "" {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".nexus-alert-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	writeErr := json.NewEncoder(tmp).Encode(alertRecord{Version: 1, Notified: warned, Level: level})
	closeErr := tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}
