package store

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestConcurrentUpdatesUseTheExistingLockAndPreserveState(t *testing.T) {
	type state struct {
		Total     int    `json:"total"`
		Selection string `json:"selected"`
	}
	path := filepath.Join(t.TempDir(), "added_devices.json")
	if err := os.WriteFile(path, []byte("\ufeff{\"total\":1,\"selected\":\"keyboard\"}"), 0600); err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for range 16 {
		group.Add(1)
		go func() {
			defer group.Done()
			if err := Change(path, state{}, func(value *state) error { value.Total++; return nil }); err != nil {
				t.Error(err)
			}
		}()
	}
	group.Wait()
	var result state
	if err := Read(path, &result); err != nil || result.Total != 17 || result.Selection != "keyboard" {
		t.Fatalf("read = %+v, %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "added_devices.lock")); err != nil {
		t.Fatal(err)
	}
}

func TestCorruptStateIsNotOverwritten(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update_state.json")
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Change(path, map[string]bool{}, func(*map[string]bool) error { t.Fatal("invalid state reached edit"); return nil }); err == nil {
		t.Fatal("corrupt file accepted")
	}
	if value, err := os.ReadFile(path); err != nil || string(value) != "broken" {
		t.Fatalf("state = %q, %v", value, err)
	}
}
