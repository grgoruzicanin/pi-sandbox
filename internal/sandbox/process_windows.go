package sandbox

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

func githubCredentialCommand() string {
	// Use the native shell, not Unix env. No spaces before & in these unquoted
	// assignments: cmd would include them in the environment variable values.
	// Clear tokens each time the daemon resolves the saved login, not just
	// when registering the command.
	return `cmd.exe /d /c "set GH_TOKEN=&set GITHUB_TOKEN=&` + ghCLI + ` auth token --hostname github.com"`
}

func piVersionCommand() *exec.Cmd {
	path, err := exec.LookPath(piCLI)
	if err != nil {
		return exec.Command(piCLI, "--version")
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

// Windows cannot replace the current process. The child inherits the console
// and receives its control events directly; wait and propagate its exit status.
func execSBX(args ...string) error {
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	return sbx(args...).Run()
}
