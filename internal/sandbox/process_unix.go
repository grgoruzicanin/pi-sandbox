//go:build !windows

package sandbox

import (
	"os"
	"os/exec"
	"syscall"
)

func piVersionCommand() *exec.Cmd {
	return exec.Command(piCLI, "--version")
}

func githubCredentialCommand() string {
	return "env -u GH_TOKEN -u GITHUB_TOKEN " + ghCLI + " auth token --hostname github.com"
}

// Let sbx own the terminal, signals, and exit status.
func execSBX(args ...string) error {
	cmd := sbx(args...)
	if cmd.Err != nil {
		return cmd.Err
	}
	return syscall.Exec(cmd.Path, cmd.Args, os.Environ())
}
