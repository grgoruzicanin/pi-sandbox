package cli

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestUnknownArgumentSuggestsHelp(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(cwd); err != nil {
			t.Errorf("restore working directory: %v", err)
		}
	})

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := Run([]string{"unknown-command"}); err == nil || !strings.Contains(err.Error(), "pi-sandbox --help") {
		t.Errorf("expected help suggestion for unknown command, got %v", err)
	}
	for _, args := range [][]string{{"--unknown"}, {"repo", "extra"}, {"stop", "--unknown"}} {
		_, err := parse(args)
		if err == nil || !strings.Contains(err.Error(), "pi-sandbox --help") {
			t.Errorf("parse(%q): expected help suggestion, got %v", args, err)
		}
	}
	for _, args := range [][]string{{"stop", "stop"}, {"--sync", "missing"}, {"./missing"}} {
		if err := Run(args); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Run(%q): expected missing directory error, got %v", args, err)
		}
	}
	missingHome := filepath.Join(home, "missing-home")
	t.Setenv("HOME", missingHome)
	t.Setenv("USERPROFILE", missingHome)
	if err := Run([]string{"unknown-command"}); err == nil || !strings.Contains(err.Error(), "missing-home") {
		t.Errorf("expected missing home error, got %v", err)
	}
}

func TestUnknownOptionSuggestsOnlyHelp(t *testing.T) {
	_, err := parse([]string{"--synch"})
	if err == nil || err.Error() != "Unknown option: --synch\n"+helpHint {
		t.Errorf("unexpected option error: %v", err)
	}
}

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want options
	}{
		{nil, options{action: "run", directory: "."}},
		{[]string{"run"}, options{action: "run", directory: "."}},
		{[]string{"run", "./project"}, options{action: "run", directory: "./project"}},
		{[]string{"run", "--sync", "./project", "--", "--continue"}, options{action: "run", directory: "./project", syncBeforeLaunch: true, piArgs: []string{"--continue"}}},
		{[]string{"./run"}, options{action: "run", directory: "./run"}},
		{[]string{"version"}, options{action: "version", directory: "."}},
		{[]string{"help", "--help"}, options{action: "help", directory: ".", helpTopic: "help"}},
		{[]string{"--version"}, options{action: "version", directory: "."}},
		{[]string{"--", "--version"}, options{action: "run", directory: ".", piArgs: []string{"--version"}}},
		{[]string{"--", "--continue"}, options{action: "run", directory: ".", piArgs: []string{"--continue"}}},
		{[]string{"--", "fix the tests"}, options{action: "run", directory: ".", piArgs: []string{"fix the tests"}}},
		{[]string{"./project", "--", "--resume"}, options{action: "run", directory: "./project", piArgs: []string{"--resume"}}},
		{[]string{"--sync", "a b", "--", "--help", ""}, options{action: "run", directory: "a b", syncBeforeLaunch: true, piArgs: []string{"--help", ""}}},
		{[]string{"name"}, options{action: "name", directory: "."}},
		{[]string{"sync", "repo"}, options{action: "sync", directory: "repo"}},
		{[]string{"shell"}, options{action: "shell", directory: "."}},
		{[]string{"stop"}, options{action: "stop", directory: "."}},
		{[]string{"./stop"}, options{action: "run", directory: "./stop"}},
		{[]string{"remove"}, options{action: "remove", directory: "."}},
		{[]string{"remove", "--volumes", "repo"}, options{action: "remove", directory: "repo", volumes: true}},
		{[]string{"remove", "-f", "--volumes", "repo"}, options{action: "remove", directory: "repo", volumes: true, force: true}},
		{[]string{"exec", "repo", "--", "echo", "a b", "--", ""}, options{action: "exec", directory: "repo", piArgs: []string{"echo", "a b", "--", ""}}},
		{[]string{"secret", "remove", "github"}, options{action: "secret", directory: ".", operation: "remove", resource: "github"}},
		{[]string{"volume", "rm", "-f", "test"}, options{action: "volume", directory: ".", force: true, resource: "test"}},
		{[]string{"volumes"}, options{action: "volumes", directory: "."}},
	} {
		got, err := parse(tc.args)
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("parse(%q) = %+v, %v; want %+v", tc.args, got, err, tc.want)
		}
	}
	for _, args := range [][]string{
		{"--version", "."}, {"--version", "--", "x"}, {"--version", "--help"},
		{"--help", "."}, {"--continue"}, {"a", "b"}, {"shell", "--", "x"},
		{"sync", "--", "x"}, {"remove", ".", "--volumes"}, {"--volumes"},
		{"exec"}, {"exec", "--"}, {"exec", "--", ""}, {"volume", "rm"}, {"volumes", "repo"}, {"secret", "remove"},
		{"--"},
		{"stop", "--volumes"}, {"name", "--sync"},
		{"run", "--force"}, {"stop", "-f"}, {"remove", "--force", "-f"},
		{"version", "repo"}, {"help", "remove", "extra"},
		{"help", "remove", "--help"}, {"help", "unknown", "-h"},
		{"--name"}, {"--sync-only"}, {"--shell"}, {"--stop"}, {"--remove"},
	} {
		if _, err := parse(args); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}
