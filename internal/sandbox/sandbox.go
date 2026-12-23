// Package sandbox coordinates Pi installation and sessions on a guest.
package sandbox

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/grgoruzicanin/pi-sandbox/internal/engine"
)

type guest interface {
	Open(initialize func() error) (bool, error)
	Close()
	Stop() error
	Remove(bool) error
	Run(io.Reader, io.Writer, ...string) error
	Session([]string) error
	WithSecretLock(func() error) error
	Secret(engine.Credential) error
	SecretState(string) (engine.SecretState, error)
	SetSecretPending(string, bool) error
	RemoveSecret(string) error
}

type Sandbox struct {
	name, project, home, environmentDir string
	syncGH                              bool
	guest                               guest
}

const guestHome = "/home/node/.pi"

//go:embed environments/default/sandbox.yaml
var defaultEnvironment []byte

//go:embed environments/default/sync.yaml
var defaultSync []byte

//go:embed guest/status.sh
var statusScript string

//go:embed guest/install.sh
var installScript string

func (s *Sandbox) volumes() []engine.Volume {
	return []engine.Volume{
		{Name: s.name + "-agent", Path: guestHome, QuotaMiB: 4096},
		{Name: s.name + "-sessions", Path: guestHome + "-sessions", QuotaMiB: 2048},
	}
}

func (s *Sandbox) Name() string { return s.name }
func (s *Sandbox) Close()       { s.guest.Close() }
func (s *Sandbox) Stop() error  { return s.guest.Stop() }
func (s *Sandbox) Launch(sync bool, args []string) error {
	if err := s.prepare(sync); err != nil {
		return err
	}
	return s.guest.Session(append([]string{guestHome + "/agent/bin/pi"}, args...))
}
func (s *Sandbox) Shell() error {
	if err := s.prepare(false); err != nil {
		return err
	}
	return s.guest.Session([]string{"bash"})
}
func (s *Sandbox) Sync() error { return s.prepare(true) }

// Exec bypasses installation checks, including for manual recovery.
func (s *Sandbox) Exec(args []string) error {
	created, err := s.open()
	if err != nil {
		return err
	}
	if created && s.syncGH {
		if err := s.provision("github", provisionInitial); err != nil {
			return err
		}
	}
	return s.guest.Session(args)
}

func confirm(prompt string) bool {
	fmt.Fprint(os.Stderr, prompt+" [y/N] ")
	var answer string
	fmt.Fscanln(os.Stdin, &answer)
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes")
}

func RemoveVolume(name string, force bool) error {
	if !force && !confirm("Permanently delete volume "+name+"?") {
		return nil
	}
	return engine.RemoveVolume(name)
}

func (s *Sandbox) Remove(volumes, force bool) error {
	if !force && !confirm("Remove sandbox "+s.name+"?") {
		return nil
	}
	if err := s.guest.Remove(force); err != nil {
		return err
	}
	if !volumes || (!force && !confirm("Permanently delete credentials, configuration, packages and sessions?")) {
		fmt.Fprintln(os.Stderr, "Retained volumes keep Pi credentials, configuration, packages and sessions.")
		return nil
	}
	for _, v := range s.volumes() {
		if err := RemoveVolume(v.Name, true); err != nil {
			return err
		}
	}
	return nil
}

func (s *Sandbox) run(args ...string) error { return s.guest.Run(nil, os.Stderr, args...) }

func (s *Sandbox) open() (bool, error) {
	return s.guest.Open(s.initGit)
}

func (s *Sandbox) initGit() error {
	if os.Getenv("PI_SANDBOX_SYNC_GIT") == "0" {
		return nil
	}
	for _, key := range []string{"user.name", "user.email"} {
		value, err := exec.Command("git", "-C", s.project, "config", "--get", key).Output()
		if err != nil {
			continue
		}
		if err := s.run("git", "config", "--global", key, strings.TrimRight(string(value), "\r\n")); err != nil {
			return fmt.Errorf("configure guest Git %s: %w", key, err)
		}
	}
	return nil
}

func (s *Sandbox) prepare(sync bool) error {
	if sync {
		return s.syncPi()
	}
	created, err := s.open()
	if err != nil {
		return err
	}
	var status strings.Builder
	if err := s.guest.Run(nil, &status, "bash", "-c", statusScript, "bash", guestHome); err != nil {
		return err
	}
	state := strings.TrimSpace(status.String())
	switch state {
	case "installed", "missing":
	case "damaged":
		return fmt.Errorf("Pi installation is damaged or incomplete. Inspect ~/.pi and .pi-seed.* recovery directories with 'pi-sandbox exec -- bash' before repairing it.")
	default:
		return fmt.Errorf("unexpected Pi installation status: %q", state)
	}
	if s.syncGH {
		mode := provisionRetry
		if created || state == "missing" {
			mode = provisionInitial
		}
		if err := s.provision("github", mode); err != nil {
			return err
		}
	}
	if state == "missing" {
		return s.run("bash", "-c", installScript, "bash", guestHome)
	}
	return nil
}
