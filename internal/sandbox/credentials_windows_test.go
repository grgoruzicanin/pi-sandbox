package sandbox

import (
	"os/exec"
	"syscall"
)

func credentialTestCommand(command string) *exec.Cmd {
	cmd := exec.Command("cmd.exe")
	// Go's default argv quoting uses backslashes to escape embedded quotes,
	// but cmd.exe requires a raw command line and an outer pair of quotes.
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: syscall.EscapeArg(cmd.Path) + ` /d /s /c "` + command + `"`,
	}
	return cmd
}
