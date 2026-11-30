package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testDownloadRelease() (*Release, []byte) {
	data := make([]byte, 140*1024)
	copy(data, "MZ")
	binary.LittleEndian.PutUint32(data[60:], 64)
	copy(data[64:], "PE\x00\x00")
	digest := sha256.Sum256(data)
	return &Release{Tag: "v74.0", InstallerName: testInstaller, DownloadURL: testBaseURL + testInstaller,
		Size: int64(len(data)), SHA256: hex.EncodeToString(digest[:])}, data
}

func assetResponse(data []byte) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data))}
}

func TestDownloadUsesChecksumAssetAndAtomicallyReplaces(t *testing.T) {
	release, fixture := testDownloadRelease()
	expected := release.SHA256
	release.SHA256 = ""
	release.ChecksumURL = testBaseURL + "Nexus-v74.0-SHA256.txt"
	directory := t.TempDir()
	target := filepath.Join(directory, release.InstallerName)
	if err := os.WriteFile(target, []byte("old installer"), 0600); err != nil {
		t.Fatal(err)
	}
	checksumRequests, installerRequests := 0, 0
	client := &http.Client{Transport: transportFunc(func(request *http.Request) (*http.Response, error) {
		switch request.URL.String() {
		case release.ChecksumURL:
			checksumRequests++
			return assetResponse([]byte("\ufeff" + strings.ToUpper(expected) + " *" + release.InstallerName + "\r\n")), nil
		case release.DownloadURL:
			installerRequests++
			return assetResponse(fixture), nil
		default:
			t.Fatalf("unexpected request: %s", request.URL)
			return nil, nil
		}
	})}
	var progress int64
	path, checksum, err := download(context.Background(), client, testRepository, release, directory, func(received, total int64) {
		if total != release.Size || progress >= received || received > total {
			t.Fatalf("invalid progress: %d -> %d / %d", progress, received, total)
		}
		before, err := os.ReadFile(target)
		if err != nil || string(before) != "old installer" {
			t.Fatalf("installer became visible before verification: %v %q", err, before)
		}
		progress = received
	})
	if err != nil || path != target || checksum != expected || progress != release.Size || checksumRequests != 1 || installerRequests != 1 {
		t.Fatalf("bad download result: %q %q %v, read %d bytes, requests %d/%d", path, checksum, err, progress, checksumRequests, installerRequests)
	}
	if err := Verify(target, release.Size, expected); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(directory); err != nil || len(entries) != 1 || entries[0].Name() != release.InstallerName {
		t.Fatalf("partial download left behind: %v %v", entries, err)
	}
}

func TestCancelledAndInvalidDownloadsDiscardPartial(t *testing.T) {
	for _, test := range []struct {
		name    string
		cancel  bool
		corrupt bool
	}{
		{name: "canceled", cancel: true},
		{name: "invalid digest", corrupt: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			release, fixture := testDownloadRelease()
			if test.corrupt {
				fixture[len(fixture)-1] = 1
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			directory := t.TempDir()
			client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
				return assetResponse(fixture), nil
			})}
			path, checksum, err := download(ctx, client, testRepository, release, directory, func(received, _ int64) {
				if test.cancel && received > 0 {
					cancel()
				}
			})
			if path != "" || checksum != "" || err == nil || (test.cancel && !errors.Is(err, ErrDownloadCanceled)) {
				t.Fatalf("bad download result: %q %q %v", path, checksum, err)
			}
			if entries, err := os.ReadDir(directory); err != nil || len(entries) != 0 {
				t.Fatalf("partial or invalid download left behind: %v %v", entries, err)
			}
		})
	}
}

func TestDownloadedReleaseMetadataIsRevalidated(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("download attempted for invalid release metadata")
		return nil, nil
	})}
	for _, address := range []string{
		"https://example.com/" + testInstaller,
		"https://github.com/other/nexus/releases/download/v74.0/" + testInstaller,
		testBaseURL + "unexpected.exe",
	} {
		release, _ := testDownloadRelease()
		release.DownloadURL = address
		if _, _, err := download(context.Background(), client, testRepository, release, t.TempDir(), nil); err == nil {
			t.Fatalf("invalid URL accepted: %s", address)
		}
	}
	release, _ := testDownloadRelease()
	line := release.SHA256 + "  " + release.InstallerName + "\n"
	if _, err := parseChecksum([]byte(line+line), release.InstallerName); err == nil {
		t.Fatal("duplicate checksum accepted")
	}
}

func TestInstalledDirectoryRequiresUninstallerPair(t *testing.T) {
	directory := t.TempDir()
	if isInstalledDirectory(directory) {
		t.Fatal("source directory accepted")
	}
	for index, name := range []string{"unins001.exe", "unins001.dat"} {
		if err := os.WriteFile(filepath.Join(directory, name), []byte("test marker"), 0600); err != nil {
			t.Fatal(err)
		}
		if isInstalledDirectory(directory) != (index == 1) {
			t.Fatalf("incorrect marker recognition after adding %s", name)
		}
	}
}

func TestAutomaticUpdateScheduleAndIgnoredTags(t *testing.T) {
	theTime := time.Unix(1_800_000_000, 250_000_000)
	state := State{AutoCheck: true, LastCheck: 1_800_000_000.25, NotifiedTag: "v74.1", IgnoredTag: "v74.2"}
	if state.Due(theTime.Add(CheckInterval-time.Second), false) || !state.Due(theTime.Add(CheckInterval), false) ||
		!state.Due(theTime.Add(-time.Second), false) || !state.Due(theTime, true) {
		t.Fatal("incorrect update check eligibility")
	}
	if state.Notify("v74.1", false) || state.Notify("v74.2", false) || !state.Notify("v74.3", false) || !state.Notify("v74.2", true) {
		t.Fatal("incorrect release notification eligibility")
	}
	state.AutoCheck = false
	if state.Due(theTime.Add(CheckInterval), false) || state.Notify("v74.3", false) {
		t.Fatal("automatic updates were disabled")
	}
}
