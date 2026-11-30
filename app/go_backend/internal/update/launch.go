package update

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// ErrInstallFile identifies an installer that needs to be downloaded again.
var ErrInstallFile = errors.New("安装包需要重新下载")

var uninstallerName = regexp.MustCompile(`(?i)^unins[0-9]{3}\.exe$`)

type installerFileError string

func (err installerFileError) Error() string { return string(err) }
func (err installerFileError) Unwrap() error { return ErrInstallFile }

// LaunchInstaller starts the verified installer after explicit UI confirmation.
// Only installed copies with Inno Setup's uninstaller files are eligible.
func LaunchInstaller(path string, release *Release, checksum, installDir string) error {
	if runtime.GOOS != "windows" {
		return errors.New("只能在 Windows 上安装更新")
	}
	if err := validateInstaller(release, Repository); err != nil {
		return installerFileError(err.Error())
	}
	if !signedDigest.MatchString(checksum) || (release.SHA256 != "" && checksum != release.SHA256) {
		return installerFileError(errChecksum.Error())
	}
	path, err := filepath.Abs(path)
	if err != nil || filepath.Base(path) != release.InstallerName {
		return installerFileError("已下载的安装包无法读取，请重新下载")
	}
	if err := Verify(path, release.Size, checksum); err != nil {
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			return installerFileError("已下载的安装包无法读取，请重新下载")
		}
		return installerFileError(err.Error())
	}
	installDir, err = filepath.Abs(installDir)
	if err != nil || !isInstalledDirectory(installDir) {
		return errors.New("源码运行模式请手动安装，自动覆盖更新仅用于安装版")
	}
	cmd := exec.Command(path, "/SP-", "/NORESTART", "/DIR="+installDir)
	cmd.Dir = filepath.Dir(path)
	if err := cmd.Start(); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return installerFileError("已下载的安装包已找不到，请重新下载")
		}
		return errors.New("无法启动安装程序，请重新尝试")
	}
	_ = cmd.Process.Release()
	return nil
}

func isInstalledDirectory(directory string) bool {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.Type().IsRegular() && uninstallerName.MatchString(name) {
			data := strings.TrimSuffix(name, filepath.Ext(name)) + ".dat"
			if info, err := os.Lstat(filepath.Join(directory, data)); err == nil && info.Mode().IsRegular() {
				return true
			}
		}
	}
	return false
}
