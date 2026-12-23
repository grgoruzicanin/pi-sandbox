package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func piVersionCommand() *exec.Cmd {
	path, err := exec.LookPath("pi")
	if err != nil {
		return exec.Command("pi", "--version")
	}
	ext := filepath.Ext(path)
	if !strings.EqualFold(ext, ".cmd") && !strings.EqualFold(ext, ".bat") {
		return exec.Command(path, "--version")
	}
	// npm uses batch shims. cmd.exe has different quoting rules from native
	// Windows programs, so supply its command line rather than Go's argv quoting.
	shell := env("COMSPEC", filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe"))
	cmd := exec.Command(shell)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: syscall.EscapeArg(shell) + ` /d /s /c ""` + path + `" --version"`,
	}
	return cmd
}
