//go:build !windows

package sandbox

import (
	"os/exec"
)

func piVersionCommand() *exec.Cmd {
	return exec.Command("pi", "--version")
}
