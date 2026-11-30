package app

import (
	"crypto/sha256"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")
)

var windowSelections struct {
	sync.Mutex
	match func(uintptr) bool
}

var enumPanels = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
	if windowSelections.match(hwnd) {
		return 0
	}
	return 1
})

func wide(value string) *uint16 { return syscall.StringToUTF16Ptr(value) }

func installationKey(base string) string {
	canonical, err := filepath.EvalSymlinks(base)
	if err == nil {
		base = canonical
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.ToLower(filepath.Clean(base)))))[:24]
}

func claim(base, component string) (func(), bool, error) {
	name := `Local\NexusGo.` + component + "." + installationKey(base)
	handle, _, err := kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(wide(name))))
	if handle == 0 {
		return nil, false, err
	}
	return func() { syscall.CloseHandle(syscall.Handle(handle)) }, err != syscall.ERROR_ALREADY_EXISTS, nil
}

func propertyName(base string) string { return "NexusGo.Panel." + installationKey(base) }

func registerWindow(base string, hwnd uintptr, pid int) bool {
	var owner uint32
	user32.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&owner)))
	if owner != uint32(pid) {
		return false
	}
	value, _, _ := user32.NewProc("SetPropW").Call(hwnd, uintptr(unsafe.Pointer(wide(propertyName(base)))), 1)
	return value != 0
}

func findPanel(base string) uintptr {
	var hwnd uintptr
	property := wide(propertyName(base))
	get := user32.NewProc("GetPropW")
	// EnumWindows is synchronous. A single callback is reused for all invocations.
	windowSelections.Lock()
	defer windowSelections.Unlock()
	windowSelections.match = func(candidate uintptr) bool {
		value, _, _ := get.Call(candidate, uintptr(unsafe.Pointer(property)))
		if value != 0 {
			hwnd = candidate
			return true
		}
		return false
	}
	user32.NewProc("EnumWindows").Call(enumPanels, 0)
	windowSelections.match = nil
	return hwnd
}

func activatePanel(base string) {
	if hwnd := findPanel(base); hwnd != 0 {
		message, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(wide("NexusBatteryCenter.ActivateWarmUI"))))
		if message != 0 {
			user32.NewProc("PostMessageW").Call(hwnd, message, 0, 0)
		}
		iconic, _, _ := user32.NewProc("IsIconic").Call(hwnd)
		if iconic != 0 {
			user32.NewProc("ShowWindowAsync").Call(hwnd, 9)
		}
		user32.NewProc("SetForegroundWindow").Call(hwnd)
	}
}

func closePanel(base string) {
	if hwnd := findPanel(base); hwnd != 0 {
		user32.NewProc("PostMessageW").Call(hwnd, 0x10, 0, 0)
	}
}

func openURL(address string) error {
	result, _, _ := shell32.NewProc("ShellExecuteW").Call(0, uintptr(unsafe.Pointer(wide("open"))), uintptr(unsafe.Pointer(wide(address))), 0, 0, 1)
	if result <= 32 {
		return fmt.Errorf("无法打开浏览器")
	}
	return nil
}

func windowsDark() bool {
	var value uint32 = 1
	length := uint32(4)
	status, _, _ := advapi32.NewProc("RegGetValueW").Call(0x80000001,
		uintptr(unsafe.Pointer(wide(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`))), uintptr(unsafe.Pointer(wide("AppsUseLightTheme"))),
		16, 0, uintptr(unsafe.Pointer(&value)), uintptr(unsafe.Pointer(&length)))
	return status == 0 && value == 0
}

func startApplication(path string, args ...string) error {
	command := exec.Command(path, args...)
	command.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000}
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}

func reportError(err error) {
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(wide(err.Error()))), uintptr(unsafe.Pointer(wide("Nexus 外设电量中心"))), 0x10)
}
