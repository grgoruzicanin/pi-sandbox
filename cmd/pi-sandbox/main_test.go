package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalCommands(t *testing.T) {
	if os.Getenv("PI_TEST_LAUNCHER") == "1" {
		os.Args = append([]string{os.Args[0]}, os.Args[3:]...)
		main()
		return
	}
	dir, home := t.TempDir(), t.TempDir()
	t.Setenv("PI_TEST_LAUNCHER", "1")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", home)
	for _, tc := range []struct {
		args []string
		want string
		fail bool
	}{
		{[]string{"name"}, "pi-", false},
		{[]string{"--help"}, "pi-sandbox exec", false},
		{[]string{"help", "secret"}, "secret set|remove github", false},
		{[]string{"--version"}, "pi-sandbox ", false},
		{[]string{"exec"}, "expected -- COMMAND", true},
		{[]string{"run", home}, "Refusing to mount", true},
	} {
		cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestLocalCommands$", "--"}, tc.args...)...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if (err != nil) != tc.fail || !strings.Contains(string(out), tc.want) {
			t.Errorf("%q: %v: %s", tc.args, err, out)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".pi-sandbox")); !os.IsNotExist(err) {
		t.Fatal("local commands initialized the runtime")
	}
}
