package sandbox

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

type Sandbox struct {
	name, project, home, kit string
	syncGH                   bool
}

const guestHome = "/home/agent/.pi"

func require(command string) error {
	if _, err := exec.LookPath(command); err != nil {
		return fmt.Errorf("Missing required command: %s", command)
	}
	return nil
}

func sbx(args ...string) *exec.Cmd {
	cmd := exec.Command("sbx", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd
}

// Replace the launcher so sbx owns the terminal, signals and exit status.
func execSBX(args ...string) error {
	cmd := sbx(args...)
	if cmd.Err != nil {
		return cmd.Err
	}
	return syscall.Exec(cmd.Path, cmd.Args, os.Environ())
}

func output(args ...string) (string, error) {
	cmd := sbx(args...)
	cmd.Stdout = nil
	out, err := cmd.Output()
	return strings.TrimRight(string(out), "\n"), err
}

func (s *Sandbox) Name() string {
	return s.name
}

func (s *Sandbox) Launch(forceSync bool, args []string) error {
	if err := s.prepare(forceSync); err != nil {
		return err
	}
	return execSBX(append([]string{"run", "--name", s.name, "--"}, args...)...)
}

func (s *Sandbox) Shell() error {
	if err := s.prepare(false); err != nil {
		return err
	}
	return execSBX("exec", "-it", s.name, "bash")
}

func (s *Sandbox) Sync() error {
	return s.prepare(true)
}

func (s *Sandbox) Stop() error {
	if err := require("sbx"); err != nil {
		return err
	}
	return execSBX("stop", s.name)
}

func (s *Sandbox) Remove(volumes bool) error {
	if err := require("sbx"); err != nil {
		return err
	}
	if !volumes {
		return execSBX("rm", s.name)
	}
	list, err := output("volume", "ls", "-q", "--sandbox", s.name)
	if err != nil {
		return err
	}
	if err := sbx("rm", s.name).Run(); err != nil || list == "" {
		return err
	}
	return execSBX(append([]string{"volume", "rm", "--force"}, strings.Split(list, "\n")...)...)
}

func readableFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("Not a regular file: %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return f.Close()
}

func executableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	_, err = exec.LookPath(path)
	return err == nil
}

func (s *Sandbox) checkLaunch() error {
	if err := require("sbx"); err != nil {
		return err
	}
	if err := require("git"); err != nil {
		return err
	}
	if err := readableFile(filepath.Join(s.kit, "sync-paths.txt")); err != nil {
		return err
	}
	agent := filepath.Join(s.home, ".pi", "agent")
	if !executableFile(filepath.Join(agent, "bin", "pi")) ||
		readableFile(filepath.Join(agent, "install", "current-version")) != nil {
		return errors.New("This launcher expects the managed Pi install under ~/.pi/agent.")
	}
	// Non-repositories are allowed. Never widen a mount to reach Git metadata.
	if out, err := exec.Command("git", "-C", s.project, "rev-parse", "--absolute-git-dir").Output(); err == nil {
		dir := strings.TrimSuffix(string(out), "\n")
		if !strings.HasPrefix(dir, s.project+"/") {
			return fmt.Errorf("Git metadata is outside the selected directory: %s\nUse the main repository root or a standalone clone instead.", dir)
		}
	}
	return nil
}

func (s *Sandbox) create() error {
	if err := readableFile(filepath.Join(s.kit, "kit.yaml")); err != nil {
		return err
	}
	args := []string{"create", "--name", s.name, "--skills", "off", "--static-mcp", "none"}
	if image := os.Getenv("PI_SANDBOX_IMAGE"); image != "" {
		args = append(args, "--kit-arg", "image="+image, "--pull", "never")
	}
	return sbx(append(args, s.kit, s.project)...).Run()
}

//go:embed guest/status.sh
var statusScript string

func (s Sandbox) prepare(forceSync bool) error {
	// Resolve before any Join cleans ".."; keep the result local to this launch.
	kit, err := resolve(s.kit)
	if err != nil {
		return err
	}
	s.kit = kit
	if err := s.checkLaunch(); err != nil {
		return err
	}
	list, err := output("ls", "-q")
	if err != nil {
		return err
	}
	exists := slices.Contains(strings.Split(list, "\n"), s.name)
	if exists && !forceSync {
		// A failed probe must never trigger replacement.
		status, err := output("exec", s.name, "bash", "-c", statusScript, "bash", guestHome)
		if err != nil {
			return err
		}
		switch status {
		case "installed":
			return nil
		case "missing":
		default:
			return fmt.Errorf("Unexpected Pi installation status from sandbox: %s", s.name)
		}
	}
	if err := require("tar"); err != nil {
		return err
	}
	if s.syncGH {
		if err := require("gh"); err != nil {
			return err
		}
	}
	if !exists {
		if err := s.create(); err != nil {
			return err
		}
	}
	if err := s.syncPi(); err != nil {
		return err
	}
	if s.syncGH {
		return s.syncGitHub()
	}
	return nil
}

func (s *Sandbox) syncGitHub() error {
	check := sbx("exec", s.name, "gh", "--version")
	check.Stdout = nil
	if err := check.Run(); err != nil {
		return errors.New("GitHub sync requires gh in the sandbox.")
	}
	// The proxy resolves the saved login on the host, not in the sandbox.
	const credential = "env -u GH_TOKEN -u GITHUB_TOKEN gh auth token --hostname github.com"
	if err := sbx("secret", "set", "github", "--sandbox", s.name, "--force", "--command", credential).Run(); err != nil {
		return err
	}
	if err := sbx("exec", s.name, "gh", "api", "user", "--silent").Run(); err != nil {
		return err
	}
	return sbx("exec", s.name, "gh", "auth", "setup-git", "--hostname", "github.com").Run()
}
