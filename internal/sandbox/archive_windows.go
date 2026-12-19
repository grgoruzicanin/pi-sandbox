package sandbox

import (
	"os"
	"path/filepath"
	"syscall"
)

func temporaryArchive() (*os.File, func(), error) {
	dir, err := os.MkdirTemp("", "pi-sandbox-*")
	if err != nil {
		return nil, nil, err
	}
	name := filepath.Join(dir, "archive.tar")
	path, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		os.Remove(dir)
		return nil, nil, err
	}
	// Delete on close also removes credentials if the launcher is terminated.
	const (
		deleteAccess  = 0x00010000
		temporary     = 0x00000100
		deleteOnClose = 0x04000000
	)
	handle, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE|deleteAccess,
		0, nil, syscall.CREATE_NEW, temporary|deleteOnClose, 0)
	if err != nil {
		os.Remove(dir)
		return nil, nil, err
	}
	file := os.NewFile(uintptr(handle), name)
	return file, func() {
		file.Close()
		os.Remove(dir)
	}, nil
}
