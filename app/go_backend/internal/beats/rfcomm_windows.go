package beats

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	afBluetooth   = 32
	rfcomm        = 3
	fionbio       = 0x8004667E
	wsaWouldBlock = 10035
	wsaInProgress = 10036
	wsaAlready    = 10037
	noMoreDevices = syscall.Errno(259)
)

type bluetoothSearch struct {
	Size                                                   uint32
	Authenticated, Remembered, Unknown, Connected, Inquiry uint32
	InquiryTimeout                                         byte
	Radio                                                  uintptr
}

type bluetoothDevice struct {
	Size                                        uint32
	Address                                     uint64
	Class, Connected, Remembered, Authenticated uint32
	LastSeen, LastUsed                          syscall.Systemtime
	Name                                        [248]uint16
}

type bluetoothLookup struct {
	first, next, close *syscall.LazyProc
}

var lookup = sync.OnceValues(func() (bluetoothLookup, error) {
	dll, err := systemDLL("bthprops.cpl")
	if err != nil {
		return bluetoothLookup{}, err
	}
	procs := bluetoothLookup{dll.NewProc("BluetoothFindFirstDevice"), dll.NewProc("BluetoothFindNextDevice"),
		dll.NewProc("BluetoothFindDeviceClose")}
	for _, proc := range []*syscall.LazyProc{procs.first, procs.next, procs.close} {
		if err := proc.Find(); err != nil {
			return bluetoothLookup{}, err
		}
	}
	return procs, nil
})

func systemDLL(name string) (*syscall.LazyDLL, error) {
	directory := make([]uint16, 32768)
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemDirectoryW")
	size, _, lastErr := proc.Call(uintptr(unsafe.Pointer(&directory[0])), uintptr(len(directory)))
	if size == 0 || size >= uintptr(len(directory)) {
		return nil, fmt.Errorf("读取 Windows 系统文件夹: %w", lastErr)
	}
	return syscall.NewLazyDLL(filepath.Join(syscall.UTF16ToString(directory[:size]), name)), nil
}

func ensurePaired(ctx context.Context, address uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	procs, err := lookup()
	if err != nil {
		return err
	}
	// Query only cached authenticated devices, with no new Bluetooth inquiry.
	params := bluetoothSearch{Authenticated: 1}
	params.Size = uint32(unsafe.Sizeof(params))
	info := bluetoothDevice{}
	info.Size = uint32(unsafe.Sizeof(info))
	handle, _, err := procs.first.Call(uintptr(unsafe.Pointer(&params)), uintptr(unsafe.Pointer(&info)))
	if handle == 0 {
		if errors.Is(err, noMoreDevices) || errors.Is(err, syscall.ERROR_NOT_FOUND) {
			return errors.New("耳机未在 Windows 配对")
		}
		return fmt.Errorf("读取 Windows 蓝牙配对状态: %w", err)
	}
	defer procs.close.Call(handle)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if info.Address == address && info.Authenticated != 0 {
			return nil
		}
		ok, _, err := procs.next.Call(handle, uintptr(unsafe.Pointer(&info)))
		if ok != 0 {
			continue
		}
		if errors.Is(err, noMoreDevices) {
			return errors.New("耳机未在 Windows 配对")
		}
		return fmt.Errorf("读取 Windows 蓝牙配对状态: %w", err)
	}
}

type socketAPI struct {
	socket, close, ioctl, connect, selectReady, getOption, send, recv, lastError *syscall.LazyProc
}

var sockets = sync.OnceValues(func() (socketAPI, error) {
	dll, err := systemDLL("ws2_32.dll")
	if err != nil {
		return socketAPI{}, err
	}
	api := socketAPI{
		socket: dll.NewProc("WSASocketW"), close: dll.NewProc("closesocket"),
		ioctl: dll.NewProc("ioctlsocket"), connect: dll.NewProc("connect"),
		selectReady: dll.NewProc("select"), getOption: dll.NewProc("getsockopt"),
		send: dll.NewProc("send"), recv: dll.NewProc("recv"), lastError: dll.NewProc("WSAGetLastError"),
	}
	procs := []*syscall.LazyProc{api.socket, api.close, api.ioctl, api.connect, api.selectReady,
		api.getOption, api.send, api.recv, api.lastError}
	for _, proc := range procs {
		if err := proc.Find(); err != nil {
			return socketAPI{}, err
		}
	}
	var data syscall.WSAData
	if err := syscall.WSAStartup(0x0202, &data); err != nil {
		return socketAPI{}, err
	}
	return api, nil
})

func (s socketAPI) errorCode() syscall.Errno {
	code, _, _ := s.lastError.Call()
	return syscall.Errno(code)
}

func encodeSockaddr(address uint64, service [16]byte) [30]byte {
	// SOCKADDR_BTH is byte-packed. The zero port asks Winsock to resolve the service UUID.
	var remote [30]byte
	binary.LittleEndian.PutUint16(remote[:2], afBluetooth)
	binary.LittleEndian.PutUint64(remote[2:10], address)
	copy(remote[10:26], service[:])
	return remote
}

type connection struct {
	handle uintptr
	api    socketAPI
}

func dialRFCOMM(ctx context.Context, address uint64, service [16]byte) (channel, error) {
	deadline, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	api, err := sockets()
	if err != nil {
		return nil, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const noHandleInherit = 0x80
	handle, _, _ := api.socket.Call(afBluetooth, 1, rfcomm, 0, 0, noHandleInherit)
	if handle == ^uintptr(0) {
		return nil, fmt.Errorf("创建独立电量通道: %w", api.errorCode())
	}
	c := &connection{handle: handle, api: api}
	connected := false
	defer func() {
		if !connected {
			c.Close()
		}
	}()
	mode := uint32(1)
	result, _, _ := api.ioctl.Call(handle, fionbio, uintptr(unsafe.Pointer(&mode)))
	if int32(result) < 0 {
		return nil, fmt.Errorf("设置独立电量通道: %w", api.errorCode())
	}
	remote := encodeSockaddr(address, service)
	result, _, _ = api.connect.Call(handle, uintptr(unsafe.Pointer(&remote[0])), uintptr(len(remote)))
	if int32(result) < 0 {
		code := api.errorCode()
		if code != wsaWouldBlock && code != wsaInProgress && code != wsaAlready {
			return nil, fmt.Errorf("独立电量通道暂未连接，请唤醒耳机或打开充电仓: %w", code)
		}
		if err := c.wait(deadline, true, true); err != nil {
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				return nil, errors.New("独立电量通道连接超时")
			}
			return nil, err
		}
	}
	connected = true
	return c, nil
}

func (c *connection) Close() {
	c.api.close.Call(c.handle)
}

type socketSet struct {
	Count  uint32
	Socket [64]uintptr
}

type timeval struct {
	Seconds, Microseconds int32
}

func (c *connection) wait(ctx context.Context, write, connecting bool) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		delay := 200 * time.Millisecond
		if end, ok := ctx.Deadline(); ok && time.Until(end) < delay {
			delay = time.Until(end)
			if delay <= 0 {
				return context.DeadlineExceeded
			}
		}
		set := socketSet{Count: 1, Socket: [64]uintptr{c.handle}}
		failed := set
		var readSet, writeSet, exceptSet *socketSet
		if write {
			writeSet = &set
		} else {
			readSet = &set
		}
		if connecting {
			exceptSet = &failed
		}
		timeout := timeval{Microseconds: int32(delay / time.Microsecond)}
		result, _, _ := c.api.selectReady.Call(0, uintptr(unsafe.Pointer(readSet)), uintptr(unsafe.Pointer(writeSet)),
			uintptr(unsafe.Pointer(exceptSet)), uintptr(unsafe.Pointer(&timeout)))
		if int32(result) < 0 {
			return fmt.Errorf("等待独立电量通道: %w", c.api.errorCode())
		}
		if result == 0 {
			continue
		}
		if connecting {
			const solSocket, soError = 0xffff, 0x1007
			var socketError int32
			length := int32(4)
			result, _, _ := c.api.getOption.Call(c.handle, solSocket, soError,
				uintptr(unsafe.Pointer(&socketError)), uintptr(unsafe.Pointer(&length)))
			if int32(result) < 0 {
				return fmt.Errorf("检查独立电量通道: %w", c.api.errorCode())
			}
			if socketError != 0 {
				return fmt.Errorf("独立电量通道暂不可用: %w", syscall.Errno(socketError))
			}
			if failed.Count != 0 {
				return errors.New("独立电量通道暂不可用")
			}
		}
		return nil
	}
}

func (c *connection) Send(ctx context.Context, data []byte) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for len(data) > 0 {
		if err := c.wait(ctx, true, false); err != nil {
			return err
		}
		result, _, _ := c.api.send.Call(c.handle, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0)
		if int32(result) < 0 {
			if code := c.api.errorCode(); code == wsaWouldBlock {
				continue
			} else {
				return fmt.Errorf("发送耳机查询: %w", code)
			}
		}
		if result == 0 {
			return errors.New("耳机电量通道断开")
		}
		data = data[result:]
	}
	return nil
}

func (c *connection) Recv(ctx context.Context, buffer []byte) (int, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for {
		if err := c.wait(ctx, false, false); err != nil {
			return 0, err
		}
		result, _, _ := c.api.recv.Call(c.handle, uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), 0)
		if int32(result) < 0 {
			if code := c.api.errorCode(); code == wsaWouldBlock {
				continue
			} else {
				return 0, fmt.Errorf("读取耳机电量数据: %w", code)
			}
		}
		return int(result), nil
	}
}
