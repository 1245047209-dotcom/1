package devices

import (
	"context"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	combaseDLL            = systemDLL("combase.dll")
	roInitialize          = combaseDLL.NewProc("RoInitialize")
	roUninitialize        = combaseDLL.NewProc("RoUninitialize")
	windowsCreateString   = combaseDLL.NewProc("WindowsCreateString")
	windowsDeleteString   = combaseDLL.NewProc("WindowsDeleteString")
	roGetFactory          = combaseDLL.NewProc("RoGetActivationFactory")
	iidBluetoothLEStatics = guid{0xC8CF1A19, 0xF0B6, 0x4BF0, [8]byte{0x86, 0x89, 0x41, 0x30, 0x3D, 0xE2, 0xD9, 0xF4}}
	iidAsyncInfo          = guid{0x00000036, 0, 0, [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
)

type inspectable struct {
	vtable *[32]uintptr
}

func (i *inspectable) release() {
	syscall.SyscallN(i.vtable[2], uintptr(unsafe.Pointer(i)))
}

func succeeded(result uintptr) bool { return int32(result) >= 0 }

type bleStatus struct {
	address   string
	connected *bool
}

func inspectBluetoothLE(ctx context.Context, address string) bleStatus {
	out := bleStatus{address: address}
	if unsafe.Sizeof(uintptr(0)) != 8 || ctx.Err() != nil {
		return out
	}
	numeric, err := strconv.ParseUint(address, 16, 48)
	if err != nil {
		return out
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	init, _, _ := roInitialize.Call(1) // RO_INIT_MULTITHREADED
	if !succeeded(init) {
		return out
	}
	defer roUninitialize.Call()
	const class = "Windows.Devices.Bluetooth.BluetoothLEDevice"
	encoded, err := syscall.UTF16PtrFromString(class)
	if err != nil {
		return out
	}
	var name uintptr
	hr, _, _ := windowsCreateString.Call(uintptr(unsafe.Pointer(encoded)), uintptr(len(class)), uintptr(unsafe.Pointer(&name)))
	if !succeeded(hr) {
		return out
	}
	defer windowsDeleteString.Call(name)
	var factory *inspectable
	hr, _, _ = roGetFactory.Call(name, uintptr(unsafe.Pointer(&iidBluetoothLEStatics)), uintptr(unsafe.Pointer(&factory)))
	if !succeeded(hr) || factory == nil {
		return out
	}
	defer factory.release()

	var operation *inspectable
	// IBluetoothLEDeviceStatics.FromBluetoothAddressAsync resolves a known
	// address without a GATT service discovery or a forced connection.
	hr, _, _ = syscall.SyscallN(factory.vtable[7], uintptr(unsafe.Pointer(factory)), uintptr(numeric), uintptr(unsafe.Pointer(&operation)))
	if !succeeded(hr) || operation == nil {
		return out
	}
	defer operation.release()
	var info *inspectable
	hr, _, _ = syscall.SyscallN(operation.vtable[0], uintptr(unsafe.Pointer(operation)), uintptr(unsafe.Pointer(&iidAsyncInfo)),
		uintptr(unsafe.Pointer(&info)))
	if !succeeded(hr) || info == nil {
		return out
	}
	defer info.release()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		var status uint32
		hr, _, _ = syscall.SyscallN(info.vtable[7], uintptr(unsafe.Pointer(info)), uintptr(unsafe.Pointer(&status)))
		if !succeeded(hr) || status > 1 {
			return out
		}
		if status == 1 { // Completed
			break
		}
		select {
		case <-ctx.Done():
			syscall.SyscallN(info.vtable[9], uintptr(unsafe.Pointer(info))) // Cancel
			return out
		case <-ticker.C:
		}
	}
	var device *inspectable
	hr, _, _ = syscall.SyscallN(operation.vtable[8], uintptr(unsafe.Pointer(operation)), uintptr(unsafe.Pointer(&device)))
	if !succeeded(hr) || device == nil {
		return out
	}
	defer device.release()
	var connected uint32
	hr, _, _ = syscall.SyscallN(device.vtable[9], uintptr(unsafe.Pointer(device)), uintptr(unsafe.Pointer(&connected)))
	if succeeded(hr) && connected <= 1 {
		out.connected = boolPointer(connected == 1)
	}
	return out
}

func inspectKnownBluetoothLE(parent context.Context, rows map[string]bluetoothRecord) {
	ctx, cancel := context.WithTimeout(parent, 2500*time.Millisecond)
	defer cancel()
	matches := make(chan bleStatus, len(rows))
	bounded := make(chan struct{}, 6)
	var query sync.WaitGroup
	for address, row := range rows {
		if !row.lowEnergy || row.connected != nil && *row.connected {
			continue
		}
		query.Add(1)
		go func() {
			defer query.Done()
			select {
			case bounded <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-bounded }()
			matches <- inspectBluetoothLE(ctx, address)
		}()
	}
	query.Wait()
	close(matches)
	for update := range matches {
		row := rows[update.address]
		if update.connected != nil {
			row.connected = update.connected
		}
		rows[update.address] = row
	}
}
