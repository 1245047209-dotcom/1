// Package store maintains the existing Nexus JSON files with atomic updates.
package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func Read(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) > 4<<20 {
		return fmt.Errorf("配置文件过大")
	}
	return json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), value)
}

// Change holds an exclusive lock compatible with previous Nexus versions.
func Change[T any](path string, defaults T, edit func(*T) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	lockPath := strings.TrimSuffix(path, filepath.Ext(path)) + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	unlock, err := lockFile(lock)
	if err != nil {
		return err
	}
	defer unlock()
	if err := Read(path, &defaults); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("无法读取 %s，原文件已保留: %w", filepath.Base(path), err)
	}
	if err := edit(&defaults); err != nil {
		return err
	}
	return Write(path, defaults)
}

func Write(path string, value any) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	encoder := json.NewEncoder(temporary)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}
