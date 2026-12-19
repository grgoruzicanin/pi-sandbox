package main

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

// Run in a child because the launcher replaces itself with sbx on success.
func TestLauncherProcess(t *testing.T) {
	if os.Getenv("TEST_LAUNCHER") != "1" {
		return
	}
	os.Args = append([]string{"pi-sandbox"}, os.Args[3:]...)
	main()
	os.Exit(0)
}

const fakeSBX = `#!/bin/sh
set -eu
case "$1" in
  exec)
    if [ "$2" = "$NAME" ] && [ "$#" = 7 ] && [ "$3" = bash ] && [ "$4" = -c ]; then
      echo probe >> "$LOG"
      if [ "$FAIL" = probe ]; then exit 42; fi
      echo installed
      exit 0
    fi ;;
  run)
    printf '%s\0' "$@" >> "$LOG"
    exit 0 ;;
esac
echo "$*" >> "$LOG"
case "$1" in
  ls)
    if [ "$FAIL" = ls ]; then exit 42; fi
    echo "$NAME" ;;
  volume)
    if [ "$2" = ls ]; then printf 'first\nsecond\n'; fi ;;
  rm)
    if [ "$FAIL" = rm ]; then exit 42; fi ;;
  *) exit 99 ;;
esac
`

func TestLifecycle(t *testing.T) {
	root := t.TempDir()
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(root+"/"+path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"repo/sub", "home/.pi/agent/bin", "home/.pi/agent/install", "kit", "bin"} {
		if err := os.MkdirAll(root+"/"+dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write("bin/sbx", fakeSBX)
	write("home/.pi/agent/install/current-version", "1.0\n")
	write("kit/sync-paths.txt", "!bin/pi\n")
	write("kit/kit.yaml", "")
	env := []string{
		"PATH=" + root + "/bin:" + os.Getenv("PATH"), "HOME=" + root + "/home",
		"PI_SANDBOX_KIT=" + root + "/kit", "LOG=" + root + "/calls", "TEST_LAUNCHER=1",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CEILING_DIRECTORIES=" + root,
	}
	launcher := func(args ...string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestLauncherProcess$", "--"}, args...)...)
		cmd.Dir, cmd.Env = root+"/repo", env
		return cmd
	}
	out, err := launcher("--name").CombinedOutput()
	if err != nil {
		t.Fatalf("--name: %v: %s", err, out)
	}
	name := strings.TrimSpace(string(out))
	env = append(env, "NAME="+name)

	t.Run("reject executable FIFO as Pi", func(t *testing.T) {
		pi := root + "/home/.pi/agent/bin/pi"
		if err := syscall.Mkfifo(pi, 0700); err != nil {
			t.Fatal(err)
		}
		defer os.Remove(pi)
		out, err := launcher().CombinedOutput()
		if err == nil || !strings.Contains(string(out), "expects the managed Pi install") {
			t.Errorf("expected managed Pi rejection, got %v: %s", err, out)
		}
	})
	write("home/.pi/agent/bin/pi", "")

	t.Run("Git boundaries", func(t *testing.T) {
		git := func(args ...string) {
			t.Helper()
			cmd := exec.Command("git", args...)
			cmd.Dir, cmd.Env = root+"/repo", env
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		git("init", "-q")
		git("-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "initial")
		git("worktree", "add", "--detach", "../worktree")
		for _, dir := range []string{"sub", "../worktree"} {
			write("calls", "")
			out, err := launcher(dir).CombinedOutput()
			if err == nil || !strings.Contains(string(out), "Git metadata is outside the selected directory") {
				t.Errorf("%s: expected Git boundary rejection, got %v: %s", dir, err, out)
			}
			if got, err := os.ReadFile(root + "/calls"); err != nil || len(got) != 0 {
				t.Errorf("%s: unexpected sbx calls: %q, %v", dir, got, err)
			}
		}
	})

	for _, tc := range []struct {
		label, fail string
		args        []string
		code        int
		calls       string
	}{
		{"failed listing", "ls", nil, 42, "ls -q\n"},
		{"failed probe", "probe", nil, 42, "ls -q\nprobe\n"},
		{"remove volumes", "", []string{"--rm", "--volumes"}, 0,
			"volume ls -q --sandbox " + name + "\nrm " + name + "\nvolume rm --force first second\n"},
		{"failed removal", "rm", []string{"--rm", "--volumes"}, 42,
			"volume ls -q --sandbox " + name + "\nrm " + name + "\n"},
		{"forward arguments", "", []string{"--", "--continue", "two words", "", "--"}, 0,
			"ls -q\nprobe\nrun\x00--name\x00" + name + "\x00--\x00--continue\x00two words\x00\x00--\x00"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			write("calls", "")
			cmd := launcher(tc.args...)
			cmd.Env = append(cmd.Env, "FAIL="+tc.fail)
			out, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.code {
				t.Fatalf("want exit %d, got %v: %s", tc.code, err, out)
			}
			if got, err := os.ReadFile(root + "/calls"); err != nil || string(got) != tc.calls {
				t.Fatalf("calls: %q, %v; want %q", got, err, tc.calls)
			}
		})
	}
}
