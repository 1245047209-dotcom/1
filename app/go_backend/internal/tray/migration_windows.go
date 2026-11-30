package tray

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

func readShortcut(path string) (string, string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := coInitialize.Call(0, 2)
	if uint32(hr) != 0x80010106 {
		if err := hresult("初始化 COM", hr); err != nil {
			return "", "", err
		}
		defer coUninitialize.Call()
	}
	var link *comObject
	hr, _, _ = coCreate.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1,
		uintptr(unsafe.Pointer(&iidShellLink)), uintptr(unsafe.Pointer(&link)))
	if err := hresult("创建快捷方式对象", hr); err != nil {
		return "", "", err
	}
	if link == nil {
		return "", "", errors.New("Windows 未返回快捷方式对象")
	}
	defer comCall(link, 2)
	var file *comObject
	if err := hresult("读取快捷方式存储", comCall(link, 0, uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&file)))); err != nil {
		return "", "", err
	}
	if file == nil {
		return "", "", errors.New("Windows 未返回快捷方式存储对象")
	}
	defer comCall(file, 2)
	if err := setText(file, 5, path, 0); err != nil { // IPersistFile.Load, STGM_READ.
		return "", "", err
	}
	var target, args [32768]uint16
	if err := hresult("读取快捷方式目标", comCall(link, 3, uintptr(unsafe.Pointer(&target[0])), uintptr(len(target)), 0, 4)); err != nil {
		return "", "", err
	}
	if err := hresult("读取快捷方式参数", comCall(link, 10, uintptr(unsafe.Pointer(&args[0])), uintptr(len(args)))); err != nil {
		return "", "", err
	}
	runtime.KeepAlive(target)
	runtime.KeepAlive(args)
	return syscall.UTF16ToString(target[:]), syscall.UTF16ToString(args[:]), nil
}

func matchingPath(a, b string) bool {
	if !filepath.IsAbs(a) || !filepath.IsAbs(b) {
		return false
	}
	if strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) {
		return true
	}
	// Windows may return a long form for a legacy 8.3 shortcut target.
	left, leftErr := os.Stat(a)
	right, rightErr := os.Stat(b)
	return leftErr == nil && rightErr == nil && os.SameFile(left, right)
}

func migrateStartupLink(link, base, executable string) error {
	if _, err := os.Stat(link); err != nil {
		return absentOkay(err)
	}
	target, args, err := readShortcut(link)
	if err != nil {
		return err
	}
	legacy := matchingPath(target, filepath.Join(base, "runtime", "pythonw.exe")) ||
		matchingPath(target, filepath.Join(base, "runtime", "python.exe"))
	if !legacy || !matchingPath(strings.Trim(strings.TrimSpace(args), `"`), filepath.Join(base, "tray_app.py")) {
		return nil
	}
	// Retain Windows' approval setting associated with the shortcut's name.
	return createShortcut(link, executable, "--tray", base, "Nexus 电量托盘", filepath.Join(base, "assets", "nexus.ico"))
}

// MigrateAutostart updates only this installation's legacy tray shortcut.
func MigrateAutostart(base, executable string) error {
	startup, err := knownFolder(&folderStartup)
	if err != nil {
		return err
	}
	return migrateStartupLink(filepath.Join(startup, startupLink), base, executable)
}

// RemoveOwnedAutostart removes the tray shortcut only if it belongs to this copy.
func RemoveOwnedAutostart(executable string) error {
	startup, err := knownFolder(&folderStartup)
	if err != nil {
		return err
	}
	link := filepath.Join(startup, startupLink)
	if _, err := os.Stat(link); err != nil {
		return absentOkay(err)
	}
	target, args, err := readShortcut(link)
	if err != nil || !matchingPath(target, executable) || args != "--tray" {
		return err
	}
	return SetAutostart(executable, false)
}
