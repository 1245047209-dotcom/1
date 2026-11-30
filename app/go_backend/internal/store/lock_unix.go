//go:build unix

package store

import (
	"os"
	"syscall"
)

func lockFile(file *os.File) (func(), error) {
	fd := int(file.Fd())
	if err := syscall.Flock(fd, syscall.LOCK_EX); err != nil {
		return nil, err
	}
	return func() { _ = syscall.Flock(fd, syscall.LOCK_UN) }, nil
}
