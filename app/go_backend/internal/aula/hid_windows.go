package aula

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"
)

const (
	interfaceVID     = 0x3554
	interfacePID     = 0xFA09
	interfaceUsage   = 0x0002
	interfacePage    = 0xFF02
	hidStatusSuccess = 0x00110000
	perAttempt       = 700 * time.Millisecond
)

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	createMutex         = kernel32.NewProc("CreateMutexW")
	releaseMutex        = kernel32.NewProc("ReleaseMutex")
	createEvent         = kernel32.NewProc("CreateEventW")
	resetEvent          = kernel32.NewProc("ResetEvent")
	getOverlappedResult = kernel32.NewProc("GetOverlappedResult")
	getSystemDirectory  = kernel32.NewProc("GetSystemDirectoryW")
	loadHID             = sync.OnceValues(findHIDProcedures)
)

type hidProcedures struct {
	getAttributes, getPreparsed, freePreparsed, getCaps, setOutputReport *syscall.LazyProc
}

func findHIDProcedures() (hidProcedures, error) {
	var path [syscall.MAX_PATH]uint16
	length, _, callErr := getSystemDirectory.Call(uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)))
	if length == 0 {
		return hidProcedures{}, fmt.Errorf("find Windows system directory: %w", callErr)
	}
	if length >= uintptr(len(path)) {
		return hidProcedures{}, errors.New("Windows system directory path is too long")
	}
	dll := syscall.NewLazyDLL(filepath.Join(syscall.UTF16ToString(path[:length]), "hid.dll"))
	p := hidProcedures{
		getAttributes:   dll.NewProc("HidD_GetAttributes"),
		getPreparsed:    dll.NewProc("HidD_GetPreparsedData"),
		freePreparsed:   dll.NewProc("HidD_FreePreparsedData"),
		getCaps:         dll.NewProc("HidP_GetCaps"),
		setOutputReport: dll.NewProc("HidD_SetOutputReport"),
	}
	for _, proc := range []*syscall.LazyProc{p.getAttributes, p.getPreparsed, p.freePreparsed, p.getCaps, p.setOutputReport} {
		if err := proc.Find(); err != nil {
			return hidProcedures{}, fmt.Errorf("load Windows HID API: %w", err)
		}
	}
	return p, nil
}

type hidCaps struct {
	usage, usagePage        uint16
	inputBytes, outputBytes uint16
	featureBytes            uint16
	reserved                [17]uint16
	capabilityCounts        [10]uint16
}

// Read sends the battery query to an F87 Pro's selected Windows HID interface.
func Read(path string) (Reading, error) {
	// Windows HID collection paths on this receiver are ASCII. Restrict the Go
	// path to that range so its mutex name always matches Python's casefolded key.
	if !strings.HasPrefix(strings.ToLower(path), `\\?\hid#`) || len(path) != utf8.RuneCountInString(path) || !utf8.ValidString(path) {
		return Reading{}, errors.New("invalid F87 Pro HID interface path")
	}
	devicePath, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return Reading{}, fmt.Errorf("encode HID interface path: %w", err)
	}
	hid, err := loadHID()
	if err != nil {
		return Reading{}, err
	}

	runtime.LockOSThread() // Win32 mutex ownership is tied to the acquiring thread.
	defer runtime.UnlockOSThread()
	mutex, err := lockInterface(path)
	if err != nil {
		return Reading{}, err
	}
	defer syscall.CloseHandle(mutex)
	defer releaseMutex.Call(uintptr(mutex))

	output, err := openDevice(devicePath, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0)
	if err != nil {
		return Reading{}, fmt.Errorf("open HID output: %w", err)
	}
	defer syscall.CloseHandle(output)
	if err := hid.validateCollection(output); err != nil {
		return Reading{}, err
	}
	input, err := openDevice(devicePath, syscall.GENERIC_READ, syscall.FILE_FLAG_OVERLAPPED)
	if err != nil {
		return Reading{}, fmt.Errorf("open HID input: %w", err)
	}
	defer syscall.CloseHandle(input)
	eventValue, _, callErr := createEvent.Call(0, 1, 0, 0)
	if eventValue == 0 {
		return Reading{}, fmt.Errorf("create HID read event: %w", callErr)
	}
	event := syscall.Handle(eventValue)
	defer syscall.CloseHandle(event)

	request := requestReport()
	for attempt := 0; attempt < 2; attempt++ {
		if err := drainInput(input, event); err != nil {
			return Reading{}, err
		}
		if err := hid.sendReport(output, request[:]); err != nil {
			return Reading{}, err
		}
		deadline := time.Now().Add(perAttempt)
		for remaining := time.Until(deadline); remaining > 0; remaining = time.Until(deadline) {
			report, err := readReport(input, event, remaining)
			if err != nil {
				return Reading{}, err
			}
			if report == nil {
				break
			}
			if validReport(report) {
				return Reading{Raw: report}, nil
			}
		}
	}
	return Reading{}, ErrNoReport
}

func openDevice(path *uint16, access, flags uint32) (syscall.Handle, error) {
	return syscall.CreateFile(path, access, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE,
		nil, syscall.OPEN_EXISTING, flags, 0)
}

func lockInterface(path string) (syscall.Handle, error) {
	resource := fmt.Sprintf("hid:%04X:%04X:%s", interfaceVID, interfacePID, strings.ToLower(path))
	name := fmt.Sprintf(`Local\NexusDeviceQuery_v1_%x`, sha256.Sum256([]byte(resource)))
	wideName, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, err
	}
	value, _, callErr := createMutex.Call(0, 0, uintptr(unsafe.Pointer(wideName)))
	if value == 0 {
		return 0, fmt.Errorf("create HID query mutex: %w", callErr)
	}
	mutex := syscall.Handle(value)
	result, err := syscall.WaitForSingleObject(mutex, 30000)
	if err == nil && (result == syscall.WAIT_OBJECT_0 || result == syscall.WAIT_ABANDONED) {
		return mutex, nil
	}
	_ = syscall.CloseHandle(mutex)
	if err != nil {
		return 0, fmt.Errorf("wait for HID query mutex: %w", err)
	}
	return 0, errors.New("HID query mutex wait timed out")
}

func (hid hidProcedures) validateCollection(handle syscall.Handle) error {
	var attrs struct {
		size            uint32
		vendor, product uint16
		version         uint16
	}
	attrs.size = uint32(unsafe.Sizeof(attrs))
	ok, _, callErr := hid.getAttributes.Call(uintptr(handle), uintptr(unsafe.Pointer(&attrs)))
	if byte(ok) == 0 {
		return fmt.Errorf("read HID attributes: %w", callErr)
	}
	if attrs.vendor != interfaceVID || attrs.product != interfacePID {
		return errors.New("unexpected F87 Pro HID vendor or product")
	}

	var preparsed uintptr
	ok, _, callErr = hid.getPreparsed.Call(uintptr(handle), uintptr(unsafe.Pointer(&preparsed)))
	if byte(ok) == 0 || preparsed == 0 {
		return fmt.Errorf("read HID descriptor: %w", callErr)
	}
	defer hid.freePreparsed.Call(preparsed)
	var caps hidCaps
	status, _, _ := hid.getCaps.Call(preparsed, uintptr(unsafe.Pointer(&caps)))
	if uint32(status) != hidStatusSuccess {
		return fmt.Errorf("read HID capabilities: status 0x%08x", uint32(status))
	}
	if caps.usage != interfaceUsage || caps.usagePage != interfacePage ||
		caps.inputBytes != reportLength || caps.outputBytes != reportLength {
		return errors.New("unexpected F87 Pro HID collection capabilities")
	}
	return nil
}

func drainInput(handle, event syscall.Handle) error {
	for i := 0; i < 64; i++ {
		report, err := readReport(handle, event, 8*time.Millisecond)
		if err != nil || report == nil {
			return err
		}
	}
	return nil
}

func (hid hidProcedures) sendReport(handle syscall.Handle, report []byte) error {
	ok, _, _ := hid.setOutputReport.Call(uintptr(handle), uintptr(unsafe.Pointer(&report[0])), uintptr(len(report)))
	if byte(ok) != 0 {
		return nil
	}
	var written uint32
	if err := syscall.WriteFile(handle, report, &written, nil); err != nil {
		return fmt.Errorf("write F87 Pro battery query: %w", err)
	}
	if written != uint32(len(report)) {
		return errors.New("short write of F87 Pro battery query")
	}
	return nil
}

func readReport(handle, event syscall.Handle, timeout time.Duration) ([]byte, error) {
	ok, _, callErr := resetEvent.Call(uintptr(event))
	if ok == 0 {
		return nil, fmt.Errorf("reset HID read event: %w", callErr)
	}
	buffer := make([]byte, reportLength)
	overlap := syscall.Overlapped{HEvent: event}
	var count uint32
	var pin runtime.Pinner
	pin.Pin(&buffer[0])
	pin.Pin(&overlap)
	pin.Pin(&count)
	defer pin.Unpin()
	err := syscall.ReadFile(handle, buffer, &count, &overlap)
	if errors.Is(err, syscall.ERROR_IO_PENDING) {
		milliseconds := uint32((timeout + time.Millisecond - 1) / time.Millisecond)
		result, waitErr := syscall.WaitForSingleObject(event, milliseconds)
		if waitErr != nil || result != syscall.WAIT_OBJECT_0 {
			// A canceled operation still owns the buffer until Windows completes it.
			_ = syscall.CancelIoEx(handle, &overlap)
			getOverlappedResult.Call(uintptr(handle), uintptr(unsafe.Pointer(&overlap)), uintptr(unsafe.Pointer(&count)), 1)
			if waitErr != nil {
				return nil, fmt.Errorf("wait for HID read: %w", waitErr)
			}
			if result != syscall.WAIT_TIMEOUT {
				return nil, fmt.Errorf("unexpected HID read wait result: %d", result)
			}
			return nil, nil
		}
		ok, _, callErr = getOverlappedResult.Call(uintptr(handle), uintptr(unsafe.Pointer(&overlap)), uintptr(unsafe.Pointer(&count)), 0)
		if ok == 0 {
			return nil, fmt.Errorf("complete HID read: %w", callErr)
		}
	} else if err != nil {
		return nil, fmt.Errorf("read F87 Pro battery reply: %w", err)
	}
	if count == 0 || count > uint32(len(buffer)) {
		return nil, errors.New("invalid HID report length")
	}
	return buffer[:count], nil
}
