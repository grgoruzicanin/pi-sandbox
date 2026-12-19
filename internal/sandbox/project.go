package sandbox

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func New(directory string) (*Sandbox, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	// Resolve once before mount checks or Join can clean symlink/.. components.
	home, err = resolve(home)
	if err != nil {
		return nil, err
	}
	project, err := projectPath(directory, home)
	if err != nil {
		return nil, err
	}
	// Preserve XDG_CONFIG_HOME until prepare resolves the kit path.
	config := env("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	return &Sandbox{
		name:    sandboxName(project, env("PI_SANDBOX_SLOT", "main")),
		project: project,
		home:    home,
		kit:     env("PI_SANDBOX_KIT", config+filepath.FromSlash("/pi-sandbox/kit")),
		syncGH:  os.Getenv("PI_SANDBOX_SYNC_GH") == "1",
	}, nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func resolve(path string) (string, error) {
	if path == "" {
		return "", errors.New("Empty directory path.")
	}
	// Cleaning ".." before resolving symlinks can select the wrong mount.
	if !filepath.IsAbs(path) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		path = cwd + "/" + path
	}
	return filepath.EvalSymlinks(path)
}

func projectPath(path, resolvedHome string) (string, error) {
	project, err := resolve(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(project)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("Not a directory: %s", project)
	}
	if project == "/" || project == resolvedHome || strings.HasPrefix(resolvedHome, project+"/") {
		return "", errors.New("Refusing to mount your home directory or one of its ancestors.")
	}
	return project, nil
}

func sandboxName(project, slot string) string {
	digest := sha256.Sum256([]byte(project + "\x00" + slot))
	return fmt.Sprintf("pi-%x", digest[:10])
}
