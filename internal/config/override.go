// Package config reads optional launcher configuration files.
package config

import (
	"fmt"
	"os"
	"path/filepath"
)

func ReadOverride(path string, defaults []byte) ([]byte, error) {
	// Only a missing directory entry permits defaults. Once an override
	// exists, a dangling link or a failed read must not change policy.
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if err := checkParents(path); err != nil {
			return nil, err
		}
		return defaults, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		info, err = os.Stat(path)
		if err != nil {
			return nil, err
		}
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("Not a regular file: %s", path)
	}
	return os.ReadFile(path)
}

// Lstat reports a missing file even when an ancestor is a dangling link.
// Walk past absent directories without cleaning away symlink/.. components.
func checkParents(path string) error {
	for {
		dir, _ := filepath.Split(path)
		volume := filepath.VolumeName(dir)
		for len(dir) > len(volume) && os.IsPathSeparator(dir[len(dir)-1]) {
			dir = dir[:len(dir)-1]
		}
		if dir == volume {
			return nil
		}
		_, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			path = dir
			continue
		}
		if err != nil {
			return err
		}
		info, err := os.Stat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("Not a directory: %s", dir)
		}
		return nil
	}
}
