//go:build !windows

package sandbox

import "os/exec"

func credentialTestCommand(command string) *exec.Cmd {
	return exec.Command("sh", "-c", command)
}
