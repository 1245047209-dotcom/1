package tray

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateOnlyOwnedStartupLink(t *testing.T) {
	base := t.TempDir()
	link := filepath.Join(base, "test.lnk")
	for _, relative := range []string{"runtime/pythonw.exe", "native/NexusBackend.exe", "other/pythonw.exe"} {
		file := filepath.Join(base, relative)
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := `"` + filepath.Join(base, "tray_app.py") + `"`
	executable := filepath.Join(base, "native", "NexusBackend.exe")
	legacy := filepath.Join(base, "runtime", "pythonw.exe")
	unowned := filepath.Join(base, "other", "pythonw.exe")
	for _, target := range []string{unowned, legacy} {
		if err := createShortcut(link, target, args, base, "fixture", ""); err != nil {
			t.Fatal(err)
		}
		if err := migrateStartupLink(link, base, executable); err != nil {
			t.Fatal(err)
		}
		found, gotArgs, err := readShortcut(link)
		expected, expectedArgs := unowned, args
		if target == legacy {
			expected, expectedArgs = executable, "--tray"
		}
		if err != nil || !matchingPath(found, expected) || gotArgs != expectedArgs {
			t.Fatalf("link target %q %q, error %v; want %q %q", found, gotArgs, err, expected, expectedArgs)
		}
	}
}
