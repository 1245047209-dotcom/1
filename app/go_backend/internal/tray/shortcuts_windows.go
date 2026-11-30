package tray

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	startupLink    = "电量托盘.lnk"
	approvedKey    = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\StartupFolder`
	runKey         = `Software\Microsoft\Windows\CurrentVersion\Run`
	legacyRunValue = "DeviceBatteryTray"
)

var (
	ole32           = syscall.NewLazyDLL("ole32.dll")
	advapi32        = syscall.NewLazyDLL("advapi32.dll")
	coInitialize    = ole32.NewProc("CoInitializeEx")
	coUninitialize  = ole32.NewProc("CoUninitialize")
	coCreate        = ole32.NewProc("CoCreateInstance")
	coFree          = ole32.NewProc("CoTaskMemFree")
	knownFolderPath = shell32.NewProc("SHGetKnownFolderPath")
	regCreateKey    = advapi32.NewProc("RegCreateKeyExW")
	regSetValue     = advapi32.NewProc("RegSetValueExW")
	regDeleteValue  = advapi32.NewProc("RegDeleteValueW")
)

type guid struct {
	A    uint32
	B, C uint16
	D    [8]byte
}

var (
	folderDesktop  = guid{0xB4BFCC3A, 0xDB2C, 0x424C, [8]byte{0xB0, 0x29, 0x7F, 0xE9, 0x9A, 0x87, 0xC6, 0x41}}
	folderStartup  = guid{0xB97D20BB, 0xF46A, 0x4C97, [8]byte{0xBA, 0x10, 0x5E, 0x36, 0x08, 0x43, 0x08, 0x54}}
	folderPrograms = guid{0xA77F5D77, 0x2E2B, 0x44C3, [8]byte{0xA6, 0xA2, 0xAB, 0xA6, 0x01, 0x05, 0x4A, 0x51}}
	clsidShellLink = guid{0x00021401, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidShellLink   = guid{0x000214F9, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	iidPersistFile = guid{0x0000010B, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

func hresult(call string, result uintptr) error {
	if int32(result) < 0 {
		return fmt.Errorf("%s: HRESULT 0x%08X", call, uint32(result))
	}
	return nil
}

func knownFolder(id *guid) (string, error) {
	var ptr *uint16
	result, _, _ := knownFolderPath.Call(uintptr(unsafe.Pointer(id)), 0, 0, uintptr(unsafe.Pointer(&ptr)))
	if err := hresult("读取 Windows 文件夹", result); err != nil {
		return "", err
	}
	if ptr == nil {
		return "", errors.New("Windows 文件夹路径为空")
	}
	defer coFree.Call(uintptr(unsafe.Pointer(ptr)))
	for length := 0; length < 32768; length++ {
		if *(*uint16)(unsafe.Add(unsafe.Pointer(ptr), length*2)) == 0 {
			if length == 0 {
				break
			}
			return syscall.UTF16ToString(unsafe.Slice(ptr, length)), nil
		}
	}
	return "", errors.New("Windows 文件夹路径无效")
}

type comObject struct {
	table *[21]uintptr
}

func comCall(obj *comObject, index int, args ...uintptr) uintptr {
	arguments := append([]uintptr{uintptr(unsafe.Pointer(obj))}, args...)
	result, _, _ := syscall.SyscallN(obj.table[index], arguments...)
	runtime.KeepAlive(obj)
	return result
}

func setText(obj *comObject, index int, value string, rest ...uintptr) error {
	p, err := syscall.UTF16PtrFromString(value)
	if err != nil {
		return err
	}
	result := comCall(obj, index, append([]uintptr{uintptr(unsafe.Pointer(p))}, rest...)...)
	runtime.KeepAlive(p)
	return hresult("设置快捷方式属性", result)
}

func createShortcut(path, target, args, workdir, description, icon string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".nexus-*.lnk")
	if err != nil {
		return err
	}
	name := temporary.Name()
	defer os.Remove(name)
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := saveShortcut(name, target, args, workdir, description, icon); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func saveShortcut(path, target, args, workdir, description, icon string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	result, _, _ := coInitialize.Call(0, 2)
	if uint32(result) != 0x80010106 { // RPC_E_CHANGED_MODE means this thread already has a COM apartment.
		if err := hresult("初始化 COM", result); err != nil {
			return err
		}
		defer coUninitialize.Call()
	}
	var link *comObject
	result, _, _ = coCreate.Call(uintptr(unsafe.Pointer(&clsidShellLink)), 0, 1,
		uintptr(unsafe.Pointer(&iidShellLink)), uintptr(unsafe.Pointer(&link)))
	if err := hresult("创建快捷方式", result); err != nil {
		return err
	}
	if link == nil {
		return errors.New("Windows 未返回快捷方式对象")
	}
	defer comCall(link, 2)
	for _, property := range []struct {
		index int
		value string
	}{{20, target}, {11, args}, {9, workdir}, {7, description}} {
		if property.value != "" {
			if err := setText(link, property.index, property.value); err != nil {
				return err
			}
		}
	}
	if icon != "" {
		if err := setText(link, 17, icon, 0); err != nil {
			return err
		}
	}
	var file *comObject
	result = comCall(link, 0, uintptr(unsafe.Pointer(&iidPersistFile)), uintptr(unsafe.Pointer(&file)))
	if err := hresult("打开快捷方式存储", result); err != nil {
		return err
	}
	if file == nil {
		return errors.New("Windows 未返回快捷方式存储对象")
	}
	defer comCall(file, 2)
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	result = comCall(file, 6, uintptr(unsafe.Pointer(p)), 1)
	runtime.KeepAlive(p)
	return hresult("保存快捷方式", result)
}

func queryRegistry(key, name string) (uint32, []byte, error) {
	var handle syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(key), 0, syscall.KEY_QUERY_VALUE, &handle); err != nil {
		return 0, nil, err
	}
	defer syscall.RegCloseKey(handle)
	var kind, count uint32
	p := wide(name)
	if err := syscall.RegQueryValueEx(handle, p, nil, &kind, nil, &count); err != nil {
		return 0, nil, err
	}
	if count == 0 {
		return kind, nil, nil
	}
	if count > 65536 {
		return 0, nil, errors.New("启动项注册表内容过大")
	}
	data := make([]byte, count)
	if err := syscall.RegQueryValueEx(handle, p, nil, &kind, &data[0], &count); err != nil {
		return 0, nil, err
	}
	return kind, data[:count], nil
}

func deleteRegistry(key, name string) error {
	var handle syscall.Handle
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, wide(key), 0, syscall.KEY_SET_VALUE, &handle); err != nil {
		return absentOkay(err)
	}
	defer syscall.RegCloseKey(handle)
	nameText := wide(name)
	result, _, _ := regDeleteValue.Call(uintptr(handle), uintptr(unsafe.Pointer(nameText)))
	runtime.KeepAlive(nameText)
	if result != 0 {
		return absentOkay(syscall.Errno(result))
	}
	return nil
}

func markApproved() error {
	var handle syscall.Handle
	name := wide(approvedKey)
	result, _, _ := regCreateKey.Call(syscall.HKEY_CURRENT_USER, uintptr(unsafe.Pointer(name)), 0, 0,
		0, syscall.KEY_SET_VALUE, 0, uintptr(unsafe.Pointer(&handle)), 0)
	runtime.KeepAlive(name)
	if result != 0 {
		return syscall.Errno(result)
	}
	defer syscall.RegCloseKey(handle)
	name = wide(startupLink)
	data := [12]byte{2}
	result, _, _ = regSetValue.Call(uintptr(handle), uintptr(unsafe.Pointer(name)), 0, syscall.REG_BINARY,
		uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	runtime.KeepAlive(name)
	runtime.KeepAlive(data)
	if result != 0 {
		return syscall.Errno(result)
	}
	return nil
}

func absentOkay(err error) error {
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ERROR_PATH_NOT_FOUND) {
		return nil
	}
	return err
}

// AutostartEnabled reads the Windows Startup shortcut and its Task Manager approval.
func AutostartEnabled() (bool, error) {
	path, err := knownFolder(&folderStartup)
	if err != nil {
		return false, err
	}
	info, err := os.Stat(filepath.Join(path, startupLink))
	if err == nil && !info.IsDir() {
		for _, name := range []string{startupLink, "电量托盘"} {
			kind, value, err := queryRegistry(approvedKey, name)
			if err != nil && absentOkay(err) != nil {
				return false, err
			}
			if kind == syscall.REG_BINARY && len(value) != 0 {
				return value[0] != 3 && value[0] != 7, nil
			}
		}
		return true, nil
	}
	if err != nil && absentOkay(err) != nil {
		return false, err
	}
	kind, value, err := queryRegistry(runKey, legacyRunValue)
	if err != nil && absentOkay(err) != nil {
		return false, err
	}
	return (kind == syscall.REG_SZ || kind == syscall.REG_EXPAND_SZ) && len(value) > 2, nil
}

// SetAutostart writes or removes the per-user Windows Startup shortcut.
func SetAutostart(executable string, enabled bool) error {
	path, err := knownFolder(&folderStartup)
	if err != nil {
		return err
	}
	link := filepath.Join(path, startupLink)
	if enabled {
		executable, err = filepath.Abs(executable)
		if err != nil {
			return err
		}
		if err := createShortcut(link, executable, "--tray", filepath.Dir(executable), "Nexus 电量托盘", ""); err != nil {
			return err
		}
		if err := markApproved(); err != nil {
			return err
		}
	} else {
		if err := absentOkay(os.Remove(link)); err != nil {
			return err
		}
		if err := errors.Join(deleteRegistry(approvedKey, startupLink), deleteRegistry(approvedKey, "电量托盘")); err != nil {
			return err
		}
	}
	return deleteRegistry(runKey, legacyRunValue)
}

// RebuildDesktopLinks recreates the panel and tray shortcuts on the user's desktop.
func RebuildDesktopLinks(executable, iconPath string) error {
	desktop, err := knownFolder(&folderDesktop)
	if err != nil {
		return err
	}
	return rebuildLinks(desktop, executable, iconPath)
}

// RebuildStartMenuLinks recreates the panel and tray entries under Start's Programs folder.
func RebuildStartMenuLinks(executable, iconPath string) error {
	programs, err := knownFolder(&folderPrograms)
	if err != nil {
		return err
	}
	return rebuildLinks(filepath.Join(programs, "Nexus"), executable, iconPath)
}

func rebuildLinks(directory, executable, iconPath string) error {
	executable, err := filepath.Abs(executable)
	if err != nil {
		return err
	}
	var issue error
	for _, link := range []struct {
		title, args string
	}{
		{"Nexus 外设电量中心", ""},
		{"Nexus 电量托盘", "--tray"},
	} {
		path := filepath.Join(directory, link.title+".lnk")
		err := createShortcut(path, executable, link.args, filepath.Dir(executable), link.title, iconPath)
		if err != nil {
			issue = errors.Join(issue, fmt.Errorf("%s: %w", link.title, err))
		}
	}
	return issue
}
