package tray

import (
	"os"
	"path/filepath"
	"strings"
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

// Exercise the real Windows Startup folder on a disposable release runner.
func TestReleaseStartupLinkFixture(t *testing.T) {
	base := os.Getenv("NEXUS_RELEASE_UPGRADE_BASE")
	step := os.Getenv("NEXUS_RELEASE_UPGRADE_STEP")
	expectedVersion := os.Getenv("NEXUS_RELEASE_UPGRADE_EXPECTED")
	if base == "" || step == "" {
		t.Skip("release upgrade fixture not requested")
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || !filepath.IsAbs(base) {
		t.Fatal("fixture requires an absolute installation path on a GitHub runner")
	}
	version, err := os.ReadFile(filepath.Join(base, "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	if installed := strings.TrimSpace(string(version)); expectedVersion == "" || installed != expectedVersion {
		t.Fatalf("installed version %q at %s; want %q", installed, step, expectedVersion)
	}
	startup, err := knownFolder(&folderStartup)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(startup, startupLink)
	switch step {
	case "create":
		legacy := filepath.Join(base, "runtime", "pythonw.exe")
		args := `"` + filepath.Join(base, "tray_app.py") + `"`
		if err := createShortcut(link, legacy, args, base, "Nexus legacy upgrade fixture", ""); err != nil {
			t.Fatal(err)
		}
	case "verify":
		target, args, err := readShortcut(link)
		if err != nil || !matchingPath(target, filepath.Join(base, "native", "NexusBackend.exe")) || args != "--tray" {
			t.Fatalf("startup link was not retargeted: %q %q, %v", target, args, err)
		}
		enabled, err := AutostartEnabled()
		if err != nil || enabled {
			t.Fatalf("disabled startup entry changed: %t, %v", enabled, err)
		}
	default:
		t.Fatalf("unknown upgrade fixture step %q", step)
	}
}
