package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	Repository  = "1245047209-dotcom/1"
	ReleasesURL = "https://github.com/" + Repository + "/releases"
)

var (
	errDownload         = errors.New("下载失败，请检查网络与磁盘空间后重试")
	errDownloadSize     = errors.New("安装包大小与发布记录不符")
	errInvalidName      = errors.New("安装包文件名不正确")
	errChecksum         = errors.New("安装包校验值格式不正确")
	ErrDownloadCanceled = errors.New("下载已取消")
	checksumLine        = regexp.MustCompile(`^([0-9A-Fa-f]{64})\s+\*?(.+)$`)
	signedDigest        = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Download retrieves and verifies an installer without executing it. Progress is
// called in the downloading goroutine. Canceling ctx removes the partial file.
func Download(ctx context.Context, release *Release, directory string, progress func(received, total int64)) (path, checksum string, err error) {
	client := &http.Client{Timeout: 10 * time.Minute, CheckRedirect: redirectCheck}
	return download(ctx, client, Repository, release, directory, progress)
}

func download(ctx context.Context, client *http.Client, repository string, release *Release, directory string, progress func(received, total int64)) (string, string, error) {
	if ctx.Err() != nil {
		return "", "", ErrDownloadCanceled
	}
	if err := validateInstaller(release, repository); err != nil {
		return "", "", err
	}
	checksum, err := releaseChecksum(ctx, client, repository, release)
	if err != nil {
		return "", "", err
	}
	if directory == "" {
		directory = filepath.Join(localData(), "NexusBatteryCenter", "updates")
	}
	directory, err = filepath.Abs(directory)
	if err != nil || os.MkdirAll(directory, 0700) != nil {
		return "", "", errDownload
	}

	response, err := openAsset(ctx, client, release.DownloadURL)
	if err != nil {
		return "", "", err
	}
	defer response.Body.Close()
	if response.ContentLength >= 0 && response.ContentLength != release.Size {
		return "", "", errDownloadSize
	}
	partial, err := os.CreateTemp(directory, ".nexus-update-*.part")
	if err != nil {
		return "", "", errDownload
	}
	defer os.Remove(partial.Name())
	defer partial.Close()
	if err := copyInstaller(ctx, partial, response.Body, release.Size, progress); err != nil {
		return "", "", err
	}
	if err := partial.Sync(); err != nil {
		return "", "", errDownload
	}
	if err := partial.Close(); err != nil {
		return "", "", errDownload
	}
	if err := Verify(partial.Name(), release.Size, checksum); err != nil {
		return "", "", err
	}
	if ctx.Err() != nil {
		return "", "", ErrDownloadCanceled
	}
	target := filepath.Join(directory, release.InstallerName)
	if err := os.Rename(partial.Name(), target); err != nil {
		return "", "", errDownload
	}
	return target, checksum, nil
}

func validateInstaller(release *Release, repository string) error {
	if release == nil {
		return errMetadata
	}
	version, err := parseVersion(release.Tag)
	if err != nil || !matchesVersion(installerPattern, release.InstallerName, version) {
		return errInvalidName
	}
	if release.Size < 68 || release.Size > maxInstallerSize {
		return errDownloadSize
	}
	if err := validateAsset(release.DownloadURL, repository); err != nil {
		return err
	}
	asset, _ := url.Parse(release.DownloadURL)
	if path.Base(asset.Path) != release.InstallerName {
		return errInvalidName
	}
	return nil
}

func releaseChecksum(ctx context.Context, client *http.Client, repository string, release *Release) (string, error) {
	if release.SHA256 != "" {
		if !signedDigest.MatchString(release.SHA256) {
			return "", errChecksum
		}
		return release.SHA256, nil
	}
	if err := validateAsset(release.ChecksumURL, repository); err != nil {
		return "", err
	}
	version, _ := parseVersion(release.Tag)
	asset, _ := url.Parse(release.ChecksumURL)
	if !matchesVersion(checksumPattern, path.Base(asset.Path), version) {
		return "", errChecksum
	}
	response, err := openAsset(ctx, client, release.ChecksumURL)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	const maxChecksumSize = 64 * 1024
	input, err := io.ReadAll(io.LimitReader(response.Body, maxChecksumSize+1))
	if err != nil {
		if ctx.Err() != nil {
			return "", ErrDownloadCanceled
		}
		return "", errDownload
	}
	if len(input) > maxChecksumSize {
		return "", errors.New("校验文件过大")
	}
	return parseChecksum(input, release.InstallerName)
}

func parseChecksum(input []byte, installerName string) (string, error) {
	checksum := ""
	for _, line := range strings.Split(strings.TrimPrefix(string(input), "\ufeff"), "\n") {
		parts := checksumLine.FindStringSubmatch(strings.TrimSpace(line))
		if parts == nil || parts[2] != installerName {
			continue
		}
		if checksum != "" {
			checksum = ""
			break
		}
		checksum = strings.ToLower(parts[1])
	}
	if checksum == "" {
		return "", errors.New("校验文件中没有唯一匹配的安装包记录")
	}
	return checksum, nil
}

func openAsset(ctx context.Context, client *http.Client, address string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errAddress
	}
	request.Header.Set("User-Agent", "NexusBatteryCenter")
	request.Header.Set("Accept", "application/octet-stream")
	request.Header.Set("Accept-Encoding", "identity")
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ErrDownloadCanceled
		}
		if errors.Is(err, errAddress) {
			return nil, errAddress
		}
		return nil, errDownload
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, fmt.Errorf("GitHub 下载服务暂不可用（%d）", response.StatusCode)
	}
	return response, nil
}

func copyInstaller(ctx context.Context, target io.Writer, body io.Reader, total int64, progress func(received, total int64)) error {
	buffer := make([]byte, 128*1024)
	received := int64(0)
	for {
		if ctx.Err() != nil {
			return ErrDownloadCanceled
		}
		size, readErr := body.Read(buffer)
		if size > 0 {
			received += int64(size)
			if received > total {
				return errDownloadSize
			}
			if written, err := target.Write(buffer[:size]); err != nil || written != size {
				return errDownload
			}
			if progress != nil {
				progress(received, total)
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			if ctx.Err() != nil {
				return ErrDownloadCanceled
			}
			return errDownload
		}
	}
	if ctx.Err() != nil {
		return ErrDownloadCanceled
	}
	if received != total {
		return errDownloadSize
	}
	return nil
}

func localData() string {
	if base := os.Getenv("LOCALAPPDATA"); base != "" {
		return base
	}
	return os.TempDir()
}
