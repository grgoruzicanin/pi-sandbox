package sandbox

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/grgoruzicanin/pi-sandbox/internal/engine"
)

var ErrProjectNotFound = errors.New("project directory not found")

func New(directory string) (*Sandbox, error) {
	state, err := engine.StorageRoot()
	if err != nil {
		return nil, err
	}
	home := filepath.Dir(state)
	project, err := projectPath(directory, home)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %w", ErrProjectNotFound, err)
	}
	if err != nil {
		return nil, err
	}
	// Ancestors of the private root are already covered by the home guard.
	private, err := os.Stat(state)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if private != nil {
		protected, err := within(private, project)
		if err != nil {
			return nil, err
		}
		if protected {
			return nil, errors.New("Refusing to mount private sandbox state.")
		}
	}
	xdg := env("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	environmentDir := env("PI_SANDBOX_ENVIRONMENT", xdg+filepath.FromSlash("/pi-sandbox/environments/default"))
	if runtime.GOOS == "windows" {
		// Win32 collapses ".." before following symlinks. Resolve through the
		// last parent component, leaving the possibly missing suffix for MkdirAll.
		environmentDir = filepath.FromSlash(environmentDir)
		if i := strings.LastIndex(environmentDir+`\`, `\..\`); i >= 0 {
			parent, err := resolve(environmentDir[:i+3])
			if err != nil {
				return nil, fmt.Errorf("resolve environment directory: %w", err)
			}
			environmentDir = filepath.Join(parent, environmentDir[i+3:])
		}
	}
	name := sandboxName(project, env("PI_SANDBOX_SLOT", "main"))
	s := &Sandbox{
		name:           name,
		project:        project,
		home:           home,
		environmentDir: environmentDir,
		syncGH:         os.Getenv("PI_SANDBOX_SYNC_GH") == "1",
	}
	s.guest = &engine.Machine{
		Name: name, Project: project, ConfigFile: environmentDir + filepath.FromSlash("/sandbox.yaml"),
		DefaultConfig: defaultEnvironment, InitConfig: s.initEnvironment, Volumes: s.volumes(),
		Env: map[string]string{
			"HOME":                        "/home/node",
			"PI_CODING_AGENT_DIR":         guestHome + "/agent",
			"PI_CODING_AGENT_SESSION_DIR": guestHome + "-sessions",
			"PATH":                        guestHome + "/agent/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		},
	}
	return s, nil
}

func (s *Sandbox) initEnvironment() error {
	if err := seedEnvironment(s.environmentDir); err != nil {
		return fmt.Errorf("initialize sandbox environment: %w", err)
	}
	return nil
}

func seedEnvironment(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := seedFile(dir, "sandbox.yaml", defaultEnvironment); err != nil {
		return err
	}
	return seedFile(dir, "sync.yaml", defaultSync)
}

func seedFile(dir, name string, data []byte) error {
	path := dir + string(filepath.Separator) + name
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		return err
	}
	// Publish only complete files, without replacing edits or a concurrent launcher's file.
	f, err := os.CreateTemp(dir, "."+name+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Link(f.Name(), path); !os.IsExist(err) {
		return err
	}
	return nil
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
		if filepath.VolumeName(path) != "" {
			return "", fmt.Errorf("Expected an absolute or relative directory path: %s", path)
		}
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		if runtime.GOOS == "windows" && strings.HasPrefix(filepath.FromSlash(path), `\`) {
			path = filepath.VolumeName(cwd) + path
		} else {
			path = cwd + string(filepath.Separator) + path
		}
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
	containsHome, err := within(info, resolvedHome)
	if err != nil {
		return "", err
	}
	if filepath.Dir(project) == project || containsHome {
		return "", errors.New("Refusing to mount your home directory or one of its ancestors.")
	}
	return project, nil
}

// Both paths are resolved, but their spelling can still differ on a
// case-insensitive filesystem. Compare the directory identities instead.
func within(directory os.FileInfo, path string) (bool, error) {
	for {
		info, err := os.Stat(path)
		if err != nil {
			return false, err
		}
		if os.SameFile(directory, info) {
			return true, nil
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false, nil
		}
		path = parent
	}
}

func sandboxName(project, slot string) string {
	digest := sha256.Sum256([]byte(project + "\x00" + slot))
	return fmt.Sprintf("pi-%x", digest[:10])
}
