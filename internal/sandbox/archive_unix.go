//go:build !windows

package sandbox

import "os"

func temporaryArchive() (*os.File, func(), error) {
	file, err := os.CreateTemp("", "pi-sandbox-*")
	if err != nil {
		return nil, nil, err
	}
	if err := os.Remove(file.Name()); err != nil {
		file.Close()
		os.Remove(file.Name())
		return nil, nil, err
	}
	return file, func() { file.Close() }, nil
}
