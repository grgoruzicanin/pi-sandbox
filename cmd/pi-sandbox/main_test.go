package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/grgoruzicanin/pi-sandbox/internal/testutil"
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

const fakeSBX = `package main
import ("fmt"; "os"; "strings")
func main() {
  args := os.Args[1:]
  log, err := os.OpenFile(os.Getenv("LOG"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
  if err != nil { panic(err) }
  defer log.Close()
  if len(args) == 0 || args[0] == "--help" {
    fmt.Fprintln(log, strings.Join(args, " "))
    return
  }
  switch args[0] {
  case "exec":
    if len(args) == 7 && args[1] == os.Getenv("NAME") && args[2] == "bash" && args[3] == "-c" {
      fmt.Fprintln(log, "probe")
      if os.Getenv("FAIL") == "probe" { os.Exit(42) }
      fmt.Println("installed")
      return
    }
  case "run":
    fmt.Fprint(log, strings.Join(args, "\x00")+"\x00")
    return
  }
  fmt.Fprintln(log, strings.Join(args, " "))
  switch args[0] {
  case "ls":
    if os.Getenv("FAIL") == "ls" { os.Exit(42) }
    fmt.Println(os.Getenv("NAME"))
  case "volume":
    if os.Getenv("FAIL") == "volume "+args[1] { os.Exit(42) }
    if os.Getenv("FAIL") == "empty" { return }
    if args[1] == "ls" { fmt.Print("first\nsecond\n") }
  case "rm":
    if os.Getenv("FAIL") == "rm" { os.Exit(42) }
  default: os.Exit(99)
  }
}
`

func TestLifecycle(t *testing.T) {
	root := t.TempDir()
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(root+"/"+path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"repo/sub", "home", "kit", "bin"} {
		if err := os.MkdirAll(root+"/"+dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Command(t, filepath.Join(root, "bin"), "sbx", fakeSBX)
	write("kit/sync.yaml", "paths: [settings.json]\n")
	write("kit/kit.yaml", "")
	t.Setenv("PATH", filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("USERPROFILE", filepath.Join(root, "home"))
	t.Setenv("PI_SANDBOX_KIT", filepath.Join(root, "kit"))
	t.Setenv("LOG", filepath.Join(root, "calls"))
	t.Setenv("FAIL", "")
	t.Setenv("TEST_LAUNCHER", "1")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CEILING_DIRECTORIES", root)
	env := os.Environ()
	launcher := func(args ...string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestLauncherProcess$", "--"}, args...)...)
		cmd.Dir, cmd.Env = root+"/repo", env
		return cmd
	}
	out, err := launcher("name").CombinedOutput()
	if err != nil {
		t.Fatalf("name: %v: %s", err, out)
	}
	name := strings.TrimSpace(string(out))
	env = append(env, "NAME="+name)

	t.Run("local commands bypass project setup and sbx", func(t *testing.T) {
		write("calls", "")
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"help"}, "Usage:"},
			{[]string{"help", "sync"}, "Usage: pi-sandbox sync"},
			{[]string{"sync", "--help"}, "Usage: pi-sandbox sync"},
			{[]string{"shell", "-h"}, "Usage: pi-sandbox shell"},
			{[]string{"rm", "--volumes", "--force", "-h"}, "Pi sessions"},
			{[]string{"help", "sbx"}, "Usage: pi-sandbox sbx"},
			{[]string{"version"}, "pi-sandbox "},
			{[]string{"--version"}, "pi-sandbox "},
		} {
			cmd := launcher(tc.args...)
			cmd.Dir = filepath.Join(root, "home")
			if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), tc.want) {
				t.Errorf("%q: %v: %s", tc.args, err, out)
			}
		}
		if out, err := launcher("help", "unknown").CombinedOutput(); err == nil || !strings.Contains(string(out), "Unknown help topic") {
			t.Errorf("unknown topic: %v: %s", err, out)
		}
		if got, err := os.ReadFile(root + "/calls"); err != nil || len(got) != 0 {
			t.Errorf("unexpected sbx calls: %q, %v", got, err)
		}
	})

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

	t.Run("sbx bypasses project setup", func(t *testing.T) {
		write("calls", "")
		cmd := launcher("sbx", "ls")
		cmd.Dir = filepath.Join(root, "home")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("sbx ls from home: %v: %s", err, out)
		}
		if got, err := os.ReadFile(root + "/calls"); err != nil || string(got) != "ls\n" {
			t.Fatalf("calls: %q, %v; want only sbx ls", got, err)
		}
	})

	for _, tc := range []struct {
		label, fail string
		args        []string
		code        int
		calls       string
	}{
		{"bare sbx", "", []string{"sbx"}, 0, "\n"},
		{"sbx help", "", []string{"sbx", "--help"}, 0, "--help\n"},
		{"sbx arguments", "", []string{"sbx", "run", "--name", "two words", "--", "", "--sync"}, 0,
			"run\x00--name\x00two words\x00--\x00\x00--sync\x00"},
		{"sbx failure", "ls", []string{"sbx", "ls"}, 42, "ls\n"},
		{"failed listing", "ls", nil, 42, "ls -q\n"},
		{"failed probe", "probe", nil, 42, "ls -q\nprobe\n"},
		{"keep volumes", "", []string{"rm"}, 0, "rm " + name + "\n"},
		{"force keeps volumes", "", []string{"rm", "-f"}, 0, "rm --force " + name + "\n"},
		{"remove volumes", "", []string{"rm", "--volumes"}, 0,
			"volume ls -q --sandbox " + name + "\nrm " + name + "\nvolume rm first second\n"},
		{"force both removals", "", []string{"rm", "--volumes", "--force"}, 0,
			"volume ls -q --sandbox " + name + "\nrm --force " + name + "\nvolume rm --force first second\n"},
		{"failed volume listing", "volume ls", []string{"rm", "--volumes"}, 42,
			"volume ls -q --sandbox " + name + "\n"},
		{"no volumes", "empty", []string{"rm", "--volumes"}, 0,
			"volume ls -q --sandbox " + name + "\nrm " + name + "\n"},
		{"failed removal", "rm", []string{"rm", "--volumes"}, 42,
			"volume ls -q --sandbox " + name + "\nrm " + name + "\n"},
		{"failed volume removal", "volume rm", []string{"rm", "--volumes"}, 42,
			"volume ls -q --sandbox " + name + "\nrm " + name + "\nvolume rm first second\n"},
		{"forward arguments", "", []string{"--", "--continue", "two words", "", "--"}, 0,
			"ls -q\nprobe\nrun\x00--name\x00" + name + "\x00--\x00--continue\x00two words\x00\x00--\x00"},
		{"forward Pi help", "", []string{"run", "--", "--help"}, 0,
			"ls -q\nprobe\nrun\x00--name\x00" + name + "\x00--\x00--help\x00"},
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
