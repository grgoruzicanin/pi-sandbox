package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/grgoruzicanin/pi-sandbox/internal/release"
	msb "github.com/superradcompany/microsandbox/sdk/go"
)

func runtimeDir(root string) string {
	return filepath.Join(root, "runtime", "v"+msb.SDKVersion(), runtime.GOOS+"-"+runtime.GOARCH)
}

// StorageRoot keeps the mount guard and the native runtime on the same
// physical paths. Never follow links out of the private directory tree.
func StorageRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(home) {
		return "", fmt.Errorf("expected an absolute home directory")
	}
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return "", err
	}
	root := filepath.Join(home, ".pi-sandbox")
	dir := runtimeDir(root)
	for _, path := range []string{root, filepath.Join(root, "state"), filepath.Join(root, "runtime"), filepath.Dir(dir), dir} {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("expected a private directory, not a symlink or file: %s", path)
		}
	}
	return root, nil
}

func local() (*msb.LocalContext, error) {
	root, err := StorageRoot()
	if err != nil {
		return nil, err
	}
	state := filepath.Join(root, "state")
	if err := os.MkdirAll(state, 0700); err != nil {
		return nil, err
	}
	dir := runtimeDir(root)
	// Set the environment before the native resolver or FFI loader runs.
	if err := os.Setenv("MSB_HOME", state); err != nil {
		return nil, err
	}
	for _, key := range []string{"MSB_PATH", "MSB_LIBKRUNFW_PATH", "MSB_AGENTD_PATH"} {
		if err := os.Unsetenv(key); err != nil {
			return nil, err
		}
	}
	pair, err := release.Pair()
	if err != nil {
		return nil, err
	}
	paths, err := provision(dir, pair)
	if err != nil {
		return nil, fmt.Errorf("provision Microsandbox %s: %w", msb.SDKVersion(), err)
	}
	for key, path := range map[string]string{"MSB_PATH": paths.MSBPath, "MSB_LIBKRUNFW_PATH": paths.LibkrunfwPath} {
		if err := os.Setenv(key, path); err != nil {
			return nil, err
		}
	}
	resolved, err := msb.ResolveRuntime(msb.RuntimeConfig{Home: state})
	if err != nil {
		return nil, err
	}
	if resolved.MSBPath != paths.MSBPath || resolved.LibkrunfwPath != paths.LibkrunfwPath {
		return nil, fmt.Errorf("Microsandbox did not select the pinned runtime in %s", dir)
	}
	return msb.NewLocalContext(msb.LocalOptions{Home: state})
}

func verify(path string, a release.Asset) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return a.Verify(f)
}
