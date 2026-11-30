package store

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel = syscall.NewLazyDLL("kernel32.dll")
	lock   = kernel.NewProc("LockFileEx")
	unlock = kernel.NewProc("UnlockFileEx")
)

func lockFile(file *os.File) (func(), error) {
	var position syscall.Overlapped
	if ok, _, err := lock.Call(file.Fd(), 2, 0, 1, 0, uintptr(unsafe.Pointer(&position))); ok == 0 {
		return nil, err
	}
	return func() { unlock.Call(file.Fd(), 0, 1, 0, uintptr(unsafe.Pointer(&position))) }, nil
}
