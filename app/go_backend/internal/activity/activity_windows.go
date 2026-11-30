package activity

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	wmInputDeviceChange = 0x00fe
	wmInput             = 0x00ff
	wmTimer             = 0x0113
	ridHeader           = 0x10000005
	ridiDeviceName      = 0x20000007
	ridevRemove         = 0x00000001
	ridevInputSink      = 0x00000100
	ridevDeviceNotify   = 0x00002000
	rawKeyboard         = 1
	winError            = ^uint32(0)
)

var (
	kernel32                  = syscall.NewLazyDLL("kernel32.dll")
	user32Path, user32PathErr = systemDLL("user32.dll")
	user32                    = syscall.NewLazyDLL(user32Path)
	getModuleHandle           = kernel32.NewProc("GetModuleHandleW")
	registerClass             = user32.NewProc("RegisterClassW")
	unregisterClass           = user32.NewProc("UnregisterClassW")
	createWindow              = user32.NewProc("CreateWindowExW")
	destroyWindow             = user32.NewProc("DestroyWindow")
	defaultWindowProc         = user32.NewProc("DefWindowProcW")
	getMessage                = user32.NewProc("GetMessageW")
	translateMessage          = user32.NewProc("TranslateMessage")
	dispatchMessage           = user32.NewProc("DispatchMessageW")
	postQuitMessage           = user32.NewProc("PostQuitMessage")
	setTimer                  = user32.NewProc("SetTimer")
	killTimer                 = user32.NewProc("KillTimer")
	registerRawInput          = user32.NewProc("RegisterRawInputDevices")
	getRawData                = user32.NewProc("GetRawInputData")
	getRawDeviceInfo          = user32.NewProc("GetRawInputDeviceInfoW")
	getRawDeviceList          = user32.NewProc("GetRawInputDeviceList")
	classSequence             atomic.Uint32
	collectors                sync.Map
	procedure                 = syscall.NewCallback(windowProcedure)
)

type windowClass struct {
	Style                              uint32
	Procedure                          uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
}

type message struct {
	Window         uintptr
	ID             uint32
	WParam, LParam uintptr
	Time           uint32
	X, Y           int32
	Private        uint32
}

type rawDevice struct {
	Page, Usage uint16
	Flags       uint32
	Window      uintptr
}

type rawHeader struct {
	Kind, Size    uint32
	Device, Param uintptr
}

type rawListEntry struct {
	Device uintptr
	Kind   uint32
}

type collector struct {
	context   context.Context
	file      string
	clock     *clock
	devices   map[uintptr]bool
	available bool
}

// Run publishes receiver activity until ctx is canceled. The caller selects a
// single owning process for the heartbeat file. The collector reads raw-input
// headers only and does not request key data.
func Run(ctx context.Context, file string) error {
	if ctx.Err() != nil {
		return nil
	}
	if user32PathErr != nil {
		return user32PathErr
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	name, err := syscall.UTF16PtrFromString(fmt.Sprintf("NexusKeyboardActivity_%d_%d", os.Getpid(), classSequence.Add(1)))
	if err != nil {
		return err
	}
	instance, _, callErr := getModuleHandle.Call(0)
	if instance == 0 {
		return fmt.Errorf("activity module handle: %w", callErr)
	}
	class := windowClass{Procedure: procedure, Instance: instance, Name: name}
	if result, _, callErr := registerClass.Call(uintptr(unsafe.Pointer(&class))); result == 0 {
		return fmt.Errorf("register activity window: %w", callErr)
	}
	defer func() { unregisterClass.Call(uintptr(unsafe.Pointer(name)), instance) }()
	const hwndMessage = ^uintptr(2)
	hwnd, _, callErr := createWindow.Call(0, uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, instance, 0)
	if hwnd == 0 {
		return fmt.Errorf("create activity window: %w", callErr)
	}
	defer destroyWindow.Call(hwnd)
	observer := &collector{context: ctx, file: file, clock: newClock(time.Now())}
	collectors.Store(hwnd, observer)
	defer collectors.Delete(hwnd)
	device := rawDevice{Page: 1, Usage: 6, Flags: ridevInputSink | ridevDeviceNotify, Window: hwnd}
	if result, _, callErr := registerRawInput.Call(uintptr(unsafe.Pointer(&device)), 1, unsafe.Sizeof(device)); result == 0 {
		return fmt.Errorf("register receiver activity: %w", callErr)
	}
	defer func() {
		device.Flags, device.Window = ridevRemove, 0
		registerRawInput.Call(uintptr(unsafe.Pointer(&device)), 1, unsafe.Sizeof(device))
	}()
	if result, _, callErr := setTimer.Call(hwnd, 1, 1000, 0); result == 0 {
		return fmt.Errorf("create activity timer: %w", callErr)
	}
	defer killTimer.Call(hwnd, 1)
	observer.refreshDevices()
	observer.publish(time.Now())
	var event message
	for {
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&event)), 0, 0, 0)
		switch int32(result) {
		case -1:
			return fmt.Errorf("read activity message: %w", err)
		case 0:
			return nil
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&event)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&event)))
	}
}

func systemDLL(name string) (string, error) {
	var directory [32768]uint16
	length, _, err := kernel32.NewProc("GetSystemDirectoryW").Call(uintptr(unsafe.Pointer(&directory[0])), uintptr(len(directory)))
	if length == 0 || length >= uintptr(len(directory)) {
		return "", fmt.Errorf("find Windows system directory: %w", err)
	}
	return filepath.Join(syscall.UTF16ToString(directory[:length]), name), nil
}

func windowProcedure(hwnd, msg, wp, lp uintptr) uintptr {
	if value, ok := collectors.Load(hwnd); ok {
		observer := value.(*collector)
		switch msg {
		case wmInput:
			observer.noteInput(lp)
		case wmInputDeviceChange:
			now := time.Now()
			observer.refreshDevices()
			observer.clock.reset(now)
			observer.publish(now)
			return 0
		case wmTimer:
			if observer.context.Err() != nil {
				postQuitMessage.Call(0)
				return 0
			}
			observer.publish(time.Now())
			return 0
		}
	}
	result, _, _ := defaultWindowProc.Call(hwnd, msg, wp, lp)
	return result
}

func (observer *collector) publish(now time.Time) {
	_ = writeHeartbeat(observer.file, observer.clock.snapshot(now, observer.available))
}

func (observer *collector) noteInput(handle uintptr) {
	var header rawHeader
	size := uint32(unsafe.Sizeof(header))
	result, _, _ := getRawData.Call(handle, ridHeader, uintptr(unsafe.Pointer(&header)),
		uintptr(unsafe.Pointer(&size)), unsafe.Sizeof(header))
	if uint32(result) == uint32(unsafe.Sizeof(header)) && header.Kind == rawKeyboard && observer.matches(header.Device) {
		observer.clock.note(time.Now())
	}
}

func (observer *collector) matches(handle uintptr) bool {
	if handle == 0 {
		return false
	}
	if match, ok := observer.devices[handle]; ok {
		return match
	}
	var size uint32
	result, _, _ := getRawDeviceInfo.Call(handle, ridiDeviceName, 0, uintptr(unsafe.Pointer(&size)))
	if uint32(result) == winError || size == 0 || size > 4096 {
		return false
	}
	name := make([]uint16, size+1)
	result, _, _ = getRawDeviceInfo.Call(handle, ridiDeviceName, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&size)))
	match := uint32(result) != winError && isTargetName(syscall.UTF16ToString(name))
	observer.devices[handle] = match
	return match
}

func (observer *collector) refreshDevices() {
	observer.devices = make(map[uintptr]bool)
	observer.available = false
	for attempt := 0; attempt < 3; attempt++ {
		var count uint32
		entrySize := unsafe.Sizeof(rawListEntry{})
		result, _, _ := getRawDeviceList.Call(0, uintptr(unsafe.Pointer(&count)), entrySize)
		if uint32(result) == winError || count == 0 || count > 4096 {
			return
		}
		entries := make([]rawListEntry, count)
		result, _, _ = getRawDeviceList.Call(uintptr(unsafe.Pointer(&entries[0])), uintptr(unsafe.Pointer(&count)), entrySize)
		if uint32(result) == winError || result > uintptr(len(entries)) {
			continue
		}
		for _, entry := range entries[:result] {
			if entry.Kind == rawKeyboard && observer.matches(entry.Device) {
				observer.available = true
			}
		}
		return
	}
}
