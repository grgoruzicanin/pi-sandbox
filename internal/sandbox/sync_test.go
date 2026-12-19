package sandbox

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestSyncPaths(t *testing.T) {
	root := t.TempDir()
	agent, manifest := root+"/agent", root+"/manifest"
	version := agent + "/install/current-version"
	write(t, version, "1.0+build\n")
	write(t, agent+"/install/releases/1.0+build/pi", "")
	if err := os.Symlink(root, agent+"/link"); err != nil {
		t.Fatal(err)
	}
	write(t, agent+"/npm", "not a directory")
	write(t, manifest, "# comment\nmissing\nnpm/node_modules\nnpm/node_modules/pkg\n!install/releases/{version}")
	if paths, err := syncPaths(agent, manifest); err != nil || len(paths) != 1 || paths[0] != "agent/install/releases/1.0+build" {
		t.Fatalf("got %q, %v", paths, err)
	}
	for _, path := range []string{"!missing", "!npm/node_modules", "!", ".", "..", "/abs", "a/../b", "a//b", "a/", "link/manifest"} {
		write(t, manifest, "install/current-version\n"+path)
		if _, err := syncPaths(agent, manifest); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
	write(t, manifest, "install/current-version")
	for _, v := range []string{"", ".", "..", "a/b", "a b"} {
		write(t, version, v+"\n")
		if _, err := syncPaths(agent, manifest); err == nil {
			t.Errorf("accepted version %q", v)
		}
	}
}

// Run the embedded scripts and real tar against a temporary guest tree.
// Only sbx and the guest process list are simulated.
const fakeSBX = `#!/usr/bin/env bash
set -eu
case "$1" in
  ls) [[ ! -e "$GUEST" ]] || echo test ;;
  create) mkdir "$GUEST" ;;
  exec)
    shift
    if [[ $1 == -i ]]; then
      shift
      touch "$GUEST/received"
    fi
    [[ $1 == test && $2 == bash && $3 == -c && $6 == /home/agent/.pi ]] || exit 99
    exec bash -c "$4" bash "$GUEST" "${@:7}" ;;
  *) exit 98 ;;
esac
`

func TestPrepare(t *testing.T) {
	root := t.TempDir()
	s := Sandbox{name: "test", project: root, home: root + "/home", kit: root + "/kit"}
	host := s.home + "/.pi/agent"
	guest := root + "/guest"
	t.Setenv("GUEST", guest)
	t.Setenv("PATH", root+"/bin:"+os.Getenv("PATH"))
	write(t, root+"/bin/sbx", fakeSBX)
	write(t, root+"/bin/pgrep", "#!/bin/sh\nexit \"$PGREP_STATUS\"\n")
	t.Setenv("PGREP_STATUS", "1")
	write(t, s.kit+"/kit.yaml", "")
	write(t, s.kit+"/sync-paths.txt", "!bin/pi\n!install/current-version\nsettings.json\n")
	// link/.. resolves to the kit, but lexical cleaning selects root instead.
	if err := os.Mkdir(s.kit+"/child", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(s.kit+"/child", root+"/link"); err != nil {
		t.Fatal(err)
	}
	s.kit = root + "/link/.."
	write(t, root+"/kit.yaml", "")
	write(t, root+"/sync-paths.txt", "!bin/pi\n!install/current-version\n!auth.json\n")
	write(t, host+"/install/current-version", "1.0\n")
	const pi = "#!/bin/sh\ntest \"$1\" = --version\n"
	write(t, host+"/bin/pi", pi)
	write(t, host+"/settings.json", "old")
	write(t, host+"/auth.json", "excluded")
	if err := s.prepare(false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(guest + "/agent/auth.json"); !os.IsNotExist(err) {
		t.Fatal("unexpected credential sync")
	}
	write(t, host+"/settings.json", "new")
	write(t, host+"/bin/pi", "#!/bin/sh\nexit 42\n")
	if err := s.prepare(false); err != nil {
		t.Fatalf("reuse: %v", err)
	}
	expectExit := func(t *testing.T, code int) {
		t.Helper()
		err := s.prepare(true)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != code {
			t.Fatalf("expected exit %d, got %v", code, err)
		}
	}
	expectExit(t, 42)
	if data, err := os.ReadFile(guest + "/agent/settings.json"); err != nil || string(data) != "old" {
		t.Fatalf("rollback: %q, %v", data, err)
	}
	write(t, host+"/bin/pi", pi)
	t.Run("concurrent sync", func(t *testing.T) {
		dir, err := os.Open(guest)
		if err != nil {
			t.Fatal(err)
		}
		defer dir.Close()
		if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		expectExit(t, 75)
	})
	if err := s.prepare(true); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(guest + "/agent/settings.json"); err != nil || string(data) != "new" {
		t.Fatalf("replacement: %q, %v", data, err)
	}
	if err := os.Remove(guest + "/received"); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"0", "2"} {
		t.Setenv("PGREP_STATUS", status)
		expectExit(t, 1)
	}
	t.Setenv("PGREP_STATUS", "1")
	write(t, root+"/bin/tar", "#!/bin/sh\necho partial\nexit 2\n")
	if err := s.prepare(true); err == nil || !strings.Contains(err.Error(), "archive Pi") {
		t.Fatalf("expected archive failure, got %v", err)
	}
	if _, err := os.Stat(guest + "/received"); !os.IsNotExist(err) {
		t.Fatal("sent failed archive to guest")
	}
}
