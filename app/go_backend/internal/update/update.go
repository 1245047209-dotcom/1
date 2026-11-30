package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxMetadataSize  = 2 * 1024 * 1024
	maxInstallerSize = 512 * 1024 * 1024
)

var (
	repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100}$`)
	versionPattern    = regexp.MustCompile(`^v?([0-9]+)(?:\.([0-9]+))?(?:\.([0-9]+))?$`)
	installerPattern  = regexp.MustCompile(`^Nexus-v([0-9]+(?:\.[0-9]+){0,2})-Windows-x64-Setup\.exe$`)
	checksumPattern   = regexp.MustCompile(`^Nexus-v([0-9]+(?:\.[0-9]+){0,2})-SHA256\.txt$`)
	digestPattern     = regexp.MustCompile(`^sha256:[0-9a-fA-F]{64}$`)
	errAddress        = errors.New("更新地址不是允许的 HTTPS 地址")
	errMetadata       = errors.New("更新服务器回复格式不正确")
	errInstaller      = errors.New("下载内容不是完整的 Windows 安装程序")
)

// Release is the update metadata consumed by the panel and tray.
type Release struct {
	Tag           string `json:"tag"`
	Version       string `json:"version"`
	Name          string `json:"name"`
	Notes         string `json:"notes"`
	PageURL       string `json:"page_url"`
	InstallerName string `json:"installer_name"`
	DownloadURL   string `json:"download_url"`
	Size          int64  `json:"size"`
	SHA256        string `json:"sha256"`
	ChecksumURL   string `json:"checksum_url"`
}

type version [3]uint64

func parseVersion(value string) (version, error) {
	parts := versionPattern.FindStringSubmatch(strings.TrimSpace(value))
	var result version
	if parts != nil {
		for i, part := range parts[1:] {
			if part == "" {
				continue
			}
			value, err := strconv.ParseUint(part, 10, 64)
			if err != nil {
				return version{}, errors.New("版本号格式不正确")
			}
			result[i] = value
		}
		return result, nil
	}
	return result, errors.New("版本号格式不正确")
}

func (v version) newerThan(other version) bool {
	for i, component := range v {
		if component != other[i] {
			return component > other[i]
		}
	}
	return false
}

func repositoryName(value string) (string, error) {
	name := strings.TrimRight(strings.TrimSuffix(strings.TrimSpace(value), ".git"), "/")
	name = strings.TrimPrefix(name, "https://github.com/")
	if !repositoryPattern.MatchString(name) || strings.HasSuffix(name, "/.") || strings.HasSuffix(name, "/..") {
		return "", errors.New("GitHub 仓库地址格式不正确")
	}
	return name, nil
}

func approvedHTTPS(address *url.URL) bool {
	if address == nil || address.Scheme != "https" || address.User != nil || address.Opaque != "" ||
		(address.Port() != "" && address.Port() != "443") {
		return false
	}
	switch strings.ToLower(address.Hostname()) {
	case "api.github.com", "github.com", "release-assets.githubusercontent.com",
		"objects.githubusercontent.com", "github-releases.githubusercontent.com":
		return true
	}
	return false
}

func validateAsset(address, repository string) error {
	parsed, err := url.Parse(address)
	if err != nil || !approvedHTTPS(parsed) || !strings.EqualFold(parsed.Hostname(), "github.com") {
		return errAddress
	}
	prefix := "/" + strings.ToLower(repository) + "/releases/download/"
	if !strings.HasPrefix(strings.ToLower(parsed.Path), prefix) || parsed.Fragment != "" || strings.Contains(parsed.Path, `\`) {
		return errors.New("安装包不属于配置的 GitHub 仓库")
	}
	for _, part := range strings.Split(parsed.Path, "/") {
		if part == "." || part == ".." {
			return errors.New("安装包不属于配置的 GitHub 仓库")
		}
	}
	return nil
}

func redirectCheck(request *http.Request, previous []*http.Request) error {
	if !approvedHTTPS(request.URL) {
		return errAddress
	}
	if len(previous) >= 10 {
		return errors.New("更新服务器重定向次数过多")
	}
	return nil
}

// Check retrieves metadata for the latest release. An absent or non-newer release returns nil.
func Check(ctx context.Context, repository, installed string) (*Release, error) {
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: redirectCheck}
	return check(ctx, client, repository, installed)
}

func check(ctx context.Context, client *http.Client, repository, installed string) (*Release, error) {
	repo, err := repositoryName(repository)
	if err != nil {
		return nil, err
	}
	if _, err := parseVersion(installed); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "NexusBatteryCenter/"+strings.TrimSpace(installed))
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, errAddress) {
			return nil, errAddress
		}
		return nil, errors.New("无法连接 GitHub，请检查网络后重试")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, nil
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, errors.New("GitHub 暂时限制请求次数，请稍后重试")
	default:
		return nil, fmt.Errorf("GitHub 更新服务暂不可用（%d）", response.StatusCode)
	}
	metadata, err := io.ReadAll(io.LimitReader(response.Body, maxMetadataSize+1))
	if err != nil {
		return nil, errors.New("无法连接 GitHub，请检查网络后重试")
	}
	if len(metadata) > maxMetadataSize {
		return nil, errors.New("更新服务器回复过大")
	}
	return parseRelease(bytes.TrimPrefix(metadata, []byte("\xef\xbb\xbf")), repo, installed)
}

type releaseAsset struct {
	Name        string          `json:"name"`
	State       json.RawMessage `json:"state"`
	Size        json.RawMessage `json:"size"`
	Digest      json.RawMessage `json:"digest"`
	DownloadURL json.RawMessage `json:"browser_download_url"`
}

type releaseDocument struct {
	Draft      bool            `json:"draft"`
	Prerelease bool            `json:"prerelease"`
	Tag        string          `json:"tag_name"`
	Name       string          `json:"name"`
	Body       string          `json:"body"`
	Assets     json.RawMessage `json:"assets"`
}

func matchesVersion(pattern *regexp.Regexp, name string, target version) bool {
	parts := pattern.FindStringSubmatch(name)
	if parts == nil {
		return false
	}
	candidate, err := parseVersion(parts[1])
	return err == nil && candidate == target
}

func jsonText(value json.RawMessage) string {
	var text string
	if json.Unmarshal(value, &text) != nil {
		return ""
	}
	return text
}

func parseRelease(metadata []byte, repository, installed string) (*Release, error) {
	var doc *releaseDocument
	if err := json.Unmarshal(metadata, &doc); err != nil || doc == nil {
		return nil, errMetadata
	}
	if doc.Draft || doc.Prerelease {
		return nil, nil
	}
	latest, err := parseVersion(doc.Tag)
	if err != nil {
		return nil, err
	}
	current, err := parseVersion(installed)
	if err != nil || !latest.newerThan(current) {
		return nil, err
	}
	var rawAssets []json.RawMessage
	if len(doc.Assets) != 0 && (bytes.Equal(bytes.TrimSpace(doc.Assets), []byte("null")) || json.Unmarshal(doc.Assets, &rawAssets) != nil) {
		return nil, errors.New("更新附件格式不正确")
	}
	assets := make([]releaseAsset, 0, len(rawAssets))
	for _, raw := range rawAssets {
		var asset *releaseAsset
		if json.Unmarshal(raw, &asset) == nil && asset != nil {
			assets = append(assets, *asset)
		}
	}
	var installer *releaseAsset
	for i := range assets {
		asset := &assets[i]
		if !matchesVersion(installerPattern, asset.Name, latest) || (len(asset.State) != 0 && jsonText(asset.State) != "uploaded") {
			continue
		}
		if installer != nil {
			return nil, errors.New("此版本没有唯一匹配的 Windows x64 安装包，请联系发布者")
		}
		installer = asset
	}
	if installer == nil {
		return nil, errors.New("此版本没有唯一匹配的 Windows x64 安装包，请联系发布者")
	}
	var size int64
	if err := json.Unmarshal(installer.Size, &size); err != nil || size < 64 || size > maxInstallerSize {
		return nil, errors.New("安装包大小不正确")
	}
	var checksum, checksumURL string
	if digest := jsonText(installer.Digest); digestPattern.MatchString(digest) {
		checksum = strings.ToLower(digest[len("sha256:"):])
	} else {
		for _, asset := range assets {
			if matchesVersion(checksumPattern, asset.Name, latest) {
				checksumURL = jsonText(asset.DownloadURL)
				if err := validateAsset(checksumURL, repository); err != nil {
					return nil, err
				}
				break
			}
		}
		if checksumURL == "" {
			return nil, errors.New("发布者未提供安装包 SHA-256 校验信息")
		}
	}
	downloadURL := jsonText(installer.DownloadURL)
	if err := validateAsset(downloadURL, repository); err != nil {
		return nil, err
	}
	return &Release{
		Tag: doc.Tag, Version: doc.Tag,
		Name: limitText(doc.Name, doc.Tag, 200), Notes: limitText(doc.Body, "暂无更新说明", 12000),
		PageURL: "https://github.com/" + repository + "/releases", InstallerName: installer.Name,
		DownloadURL: downloadURL, Size: size, SHA256: checksum, ChecksumURL: checksumURL,
	}, nil
}

func limitText(text, fallback string, limit int) string {
	if text == "" {
		return fallback
	}
	count := 0
	for index := range text {
		if count == limit {
			return text[:index]
		}
		count++
	}
	return text
}

// Verify validates the size, executable header, and SHA-256 of an installer on disk.
func Verify(path string, size int64, checksum string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != size || size < 68 || size > maxInstallerSize {
		return errInstaller
	}
	var header [64]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return errInstaller
	}
	offset := int64(binary.LittleEndian.Uint32(header[60:]))
	if string(header[:2]) != "MZ" || offset < 64 || offset > size-4 {
		return errInstaller
	}
	var signature [4]byte
	if _, err := file.ReadAt(signature[:], offset); err != nil || signature != [4]byte{'P', 'E', 0, 0} {
		return errInstaller
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	digest := sha256.New()
	count, err := io.Copy(digest, io.LimitReader(file, size+1))
	if err != nil {
		return err
	}
	if count != size {
		return errInstaller
	}
	if hex.EncodeToString(digest.Sum(nil)) != checksum {
		return errors.New("安装包 SHA-256 校验失败，请重新下载")
	}
	return nil
}
