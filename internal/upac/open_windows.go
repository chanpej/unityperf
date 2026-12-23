package upac

import (
	"os"
	"syscall"
)

// openShared lets other programs, and our own export, rename or delete the
// archive while it is open. os.Open does not.
func openShared(path string) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return os.Open(path) // Handles long paths and reports the usual errors.
	}
	return os.NewFile(uintptr(handle), path), nil
}
