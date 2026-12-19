package sandbox

import (
	"bufio"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
)

var validVersion = regexp.MustCompile(`^[a-zA-Z0-9._+-]+$`)

func missingPath(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

func rejectLink(path string) error {
	info, err := os.Lstat(path)
	if missingPath(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("Refusing to sync through symlink: %s", path)
	}
	return nil
}

func syncPaths(agent, manifest string) ([]string, error) {
	install := filepath.Join(agent, "install")
	if err := rejectLink(install); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(install, "current-version"))
	if err != nil {
		return nil, err
	}
	version, _, ok := strings.Cut(string(data), "\n")
	if !ok || version == "." || version == ".." || !validVersion.MatchString(version) {
		return nil, errors.New("Invalid managed Pi version.")
	}

	f, err := os.Open(manifest)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var paths []string
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		entry := lines.Text()
		if entry == "" || strings.HasPrefix(entry, "#") {
			continue
		}
		path, required := strings.CutPrefix(entry, "!")
		path = strings.ReplaceAll(path, "{version}", version)
		if path == "." || !fs.ValidPath(path) || strings.ContainsRune(path, 0) {
			return nil, fmt.Errorf("Invalid kit sync path: %s", entry)
		}
		// tar preserves leaf links but follows intermediate ones.
		parent := agent
		parts := strings.Split(path, "/")
		for _, part := range parts[:len(parts)-1] {
			parent = filepath.Join(parent, part)
			if err := rejectLink(parent); err != nil {
				return nil, err
			}
		}
		full := filepath.Join(agent, path)
		if _, err := os.Stat(full); missingPath(err) {
			if required {
				return nil, fmt.Errorf("Missing required sync path: %s", full)
			}
			continue
		} else if err != nil {
			return nil, err
		}
		paths = append(paths, "agent/"+path)
	}
	if err := lines.Err(); err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("No matching paths in %s", manifest)
	}
	return paths, nil
}

//go:embed guest/sync.sh
var syncScript string

func (s *Sandbox) syncPi() error {
	if err := sbx("exec", s.name, "bash", "-c", syncScript, "bash", guestHome, "--check-idle").Run(); err != nil {
		return err
	}
	root := filepath.Join(s.home, ".pi")
	paths, err := syncPaths(filepath.Join(root, "agent"), filepath.Join(s.kit, "sync-paths.txt"))
	if err != nil {
		return err
	}

	// Unlink before writing credentials. A complete-looking archive can still
	// come from a failed tar, so never stream directly to the guest.
	archive, err := os.CreateTemp("", "pi-sandbox-*")
	if err != nil {
		return err
	}
	defer archive.Close()
	if err := os.Remove(archive.Name()); err != nil {
		return err
	}
	args := []string{"-C", root, "-cf", "-", "--"}
	tar := exec.Command("tar", append(args, paths...)...)
	tar.Stdout, tar.Stderr = archive, os.Stderr
	if err := tar.Run(); err != nil {
		return fmt.Errorf("archive Pi: %w", err)
	}
	if _, err := archive.Seek(0, 0); err != nil {
		return err
	}
	install := sbx("exec", "-i", s.name, "bash", "-c", syncScript, "bash", guestHome)
	install.Stdin = archive
	return install.Run()
}
