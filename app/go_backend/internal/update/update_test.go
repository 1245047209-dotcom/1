package update

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testRepository = "owner/nexus"
	testInstaller  = "Nexus-v74.0-Windows-x64-Setup.exe"
	testBaseURL    = "https://github.com/owner/nexus/releases/download/v74.0/"
)

func document(t *testing.T, assets ...map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{"tag_name": "v74.0", "name": "Nexus v74.0", "assets": assets})
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func exampleAsset() map[string]any {
	return map[string]any{
		"name": testInstaller, "size": 1024, "state": "uploaded",
		"browser_download_url": testBaseURL + testInstaller, "digest": "sha256:" + strings.Repeat("D", 64),
	}
}

func TestParseRelease(t *testing.T) {
	asset := exampleAsset()
	metadata := document(t, asset)
	got, err := parseRelease(metadata, testRepository, "v73.9")
	if err != nil || got == nil {
		t.Fatalf("unexpected release: %#v %v", got, err)
	}
	if got.Version != "v74.0" || got.PageURL != "https://github.com/owner/nexus/releases" ||
		got.Notes != "暂无更新说明" || got.Size != 1024 || got.SHA256 != strings.Repeat("d", 64) || got.InstallerName != testInstaller {
		t.Fatalf("wrong release: %#v", got)
	}
	if got, err := parseRelease(metadata, testRepository, "v74"); err != nil || got != nil {
		t.Fatalf("same release advertised: %#v %v", got, err)
	}
	delete(asset, "digest")
	checksum := map[string]any{"name": "Nexus-v74.0-SHA256.txt", "browser_download_url": testBaseURL + "Nexus-v74.0-SHA256.txt"}
	got, err = parseRelease(document(t, asset, checksum), testRepository, "v73.9")
	if err != nil || got == nil || got.ChecksumURL != checksum["browser_download_url"] || got.SHA256 != "" {
		t.Fatalf("checksum asset not selected: %#v %v", got, err)
	}
}

func TestUnsafeOrMalformedReleaseRejected(t *testing.T) {
	for _, address := range []string{
		"http://github.com/owner/nexus/releases/download/v74.0/" + testInstaller,
		"https://github.com.evil.test/owner/nexus/releases/download/v74.0/" + testInstaller,
		"https://github.com/other/nexus/releases/download/v74.0/" + testInstaller,
		"https://github.com/owner/nexus/releases/download/%2e%2e/" + testInstaller,
		"https://github.com/owner/nexus/releases/download/v74.0/" + testInstaller + "#other",
		"https://user@github.com/owner/nexus/releases/download/v74.0/" + testInstaller,
	} {
		asset := exampleAsset()
		asset["browser_download_url"] = address
		if got, err := parseRelease(document(t, asset), testRepository, "v73.9"); err == nil || got != nil {
			t.Fatalf("unsafe address passed: %s", address)
		}
	}
	asset := exampleAsset()
	if _, err := parseRelease(document(t, asset, asset), testRepository, "v73.9"); err == nil {
		t.Fatal("duplicate installer passed")
	}
	for _, size := range []any{false, "1024", 63, maxInstallerSize + 1} {
		asset["size"] = size
		if _, err := parseRelease(document(t, asset), testRepository, "v73.9"); err == nil {
			t.Fatalf("invalid size passed: %v", size)
		}
	}
	for _, metadata := range []string{"null", "[]", `{"tag_name":"v74.0","assets":null}`, `{"tag_name":"v74.0","assets":{}}`} {
		if _, err := parseRelease([]byte(metadata), testRepository, "v73.9"); err == nil {
			t.Fatalf("invalid metadata passed: %q", metadata)
		}
	}
}

func TestRedirectAllowlist(t *testing.T) {
	for _, host := range []string{"https://github.com/new", "https://release-assets.githubusercontent.com/new", "https://objects.githubusercontent.com/new"} {
		parsed, err := url.Parse(host)
		if err != nil || redirectCheck(&http.Request{URL: parsed}, nil) != nil {
			t.Fatalf("allowlisted redirect rejected: %s", host)
		}
	}
	for _, host := range []string{"https://example.com/new", "http://github.com/new", "https://github.com:444/new"} {
		parsed, err := url.Parse(host)
		if err != nil || !errors.Is(redirectCheck(&http.Request{URL: parsed}, nil), errAddress) {
			t.Fatalf("unsafe redirect passed: %s", host)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func TestCheckUsesGitHubLatestAndLimitsBody(t *testing.T) {
	client := &http.Client{Transport: transportFunc(func(request *http.Request) (*http.Response, error) {
		if request.URL.String() != "https://api.github.com/repos/owner/nexus/releases/latest" ||
			request.Header.Get("User-Agent") != "NexusBatteryCenter/v73.9" ||
			request.Header.Get("Accept") != "application/vnd.github+json" {
			t.Fatalf("wrong request: %v %v", request.URL, request.Header)
		}
		body := strings.NewReader(strings.Repeat("x", maxMetadataSize+1))
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
	})}
	if _, err := check(context.Background(), client, "https://github.com/owner/nexus.git", "v73.9"); err == nil || err.Error() != "更新服务器回复过大" {
		t.Fatalf("wrong size-limit result: %v", err)
	}
}

func TestVerifyInstaller(t *testing.T) {
	installer := filepath.Join(t.TempDir(), testInstaller)
	data := make([]byte, 128)
	copy(data, "MZ")
	binary.LittleEndian.PutUint32(data[60:], 64)
	copy(data[64:], "PE\x00\x00")
	write := func() string {
		t.Helper()
		if err := os.WriteFile(installer, data, 0o600); err != nil {
			t.Fatal(err)
		}
		digest := sha256.Sum256(data)
		return hex.EncodeToString(digest[:])
	}
	digest := write()
	if err := Verify(installer, int64(len(data)), digest); err != nil {
		t.Fatal(err)
	}
	if err := Verify(installer, int64(len(data)-1), digest); !errors.Is(err, errInstaller) {
		t.Fatalf("wrong size accepted: %v", err)
	}
	data[len(data)-1] = 1
	write()
	if err := Verify(installer, int64(len(data)), digest); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("modified installer accepted: %v", err)
	}
	data[64] = 'X'
	if err := Verify(installer, int64(len(data)), write()); !errors.Is(err, errInstaller) {
		t.Fatalf("invalid PE signature accepted: %v", err)
	}
}
