//go:build unix

package laravelcsv

import (
	"os"
	"syscall"
)

func openUploadFile(path string) (*os.File, error) {
	// O_NONBLOCK prevents waiting on a FIFO before the regular-file check.
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), path), nil
}
