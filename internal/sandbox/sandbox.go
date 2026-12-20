package sandbox

import (
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type Sandbox struct {
	name, project, home, kit string
	agent, version           string
	syncGH                   bool
}

const guestHome = "/home/agent/.pi"

// Executable names used by the launcher, independent of its public subcommands.
const (
	sbxCLI  = "sbx"
	gitCLI  = "git"
	ghCLI   = "gh"
	piCLI   = "pi"
	bashCLI = "bash"
)

func require(command string) error {
	if _, err := exec.LookPath(command); err != nil {
		return fmt.Errorf("Missing required command: %s", command)
	}
	return nil
}

func sbx(args ...string) *exec.Cmd {
	cmd := exec.Command(sbxCLI, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd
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
	return execSBX("exec", "-it", s.name, bashCLI)
}

func (s *Sandbox) Sync() error {
	return s.prepare(true)
}

// RunSBX forwards arguments without selecting or preparing a sandbox.
func RunSBX(args ...string) error {
	if err := require(sbxCLI); err != nil {
		return err
	}
	return execSBX(args...)
}

func (s *Sandbox) Stop() error {
	return RunSBX("stop", s.name)
}

func (s *Sandbox) Remove(volumes, force bool) error {
	if err := require(sbxCLI); err != nil {
		return err
	}
	rm := []string{"rm"}
	if force {
		rm = append(rm, "--force")
	}
	removeSandbox := append(rm, s.name)
	if !volumes {
		return execSBX(removeSandbox...)
	}
	list, err := output("volume", "ls", "-q", "--sandbox", s.name)
	if err != nil {
		return err
	}
	if err := sbx(removeSandbox...).Run(); err != nil || list == "" {
		return err
	}
	if !force {
		fmt.Fprintln(os.Stderr, "Deleting retained volumes permanently removes saved Pi sessions.")
	}
	removeVolumes := append([]string{"volume"}, rm...)
	return execSBX(append(removeVolumes, strings.Split(list, "\n")...)...)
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

func (s *Sandbox) checkLaunch() error {
	if err := require(sbxCLI); err != nil {
		return err
	}
	if err := require(gitCLI); err != nil {
		return err
	}
	if err := readableFile(filepath.Join(s.kit, "sync-paths.txt")); err != nil {
		return err
	}
	// Non-repositories are allowed. Never widen a mount to reach Git metadata.
	if out, err := exec.Command(gitCLI, "-C", s.project, "rev-parse", "--absolute-git-dir").Output(); err == nil {
		dir := filepath.Clean(filepath.FromSlash(strings.TrimSuffix(strings.TrimSuffix(string(out), "\n"), "\r")))
		if !within(s.project, dir) {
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
		status, err := output("exec", s.name, bashCLI, "-c", statusScript, bashCLI, guestHome)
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
	if s.syncGH {
		if err := require(ghCLI); err != nil {
			return err
		}
	}
	s.agent, err = s.agentDir()
	if err != nil {
		return err
	}
	s.version, err = hostVersion(s.agent)
	if err != nil {
		return err
	}
	if !exists {
		if err := s.create(); err != nil {
			return err
		}
	}
	return s.syncPi()
}

func (s *Sandbox) syncGitHub() error {
	check := sbx("exec", s.name, ghCLI, "--version")
	check.Stdout = nil
	if err := check.Run(); err != nil {
		return fmt.Errorf("GitHub sync requires %s in the sandbox.", ghCLI)
	}
	// The proxy resolves the saved login on the host, not in the sandbox.
	if err := sbx("secret", "set", "github", "--sandbox", s.name, "--force", "--command", githubCredentialCommand()).Run(); err != nil {
		return err
	}
	if err := sbx("exec", s.name, ghCLI, "api", "user", "--silent").Run(); err != nil {
		return err
	}
	return sbx("exec", s.name, ghCLI, "auth", "setup-git", "--hostname", "github.com").Run()
}
