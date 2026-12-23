package sandbox

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/grgoruzicanin/pi-sandbox/internal/engine"
)

type provider struct {
	variable     string
	hosts        []string
	command      func() *exec.Cmd
	check, setup []string
}

var providers = map[string]provider{
	"github": {
		variable: "GH_TOKEN", hosts: []string{"api.github.com", "github.com"},
		command: githubCredentialCommand,
		check:   []string{"gh", "api", "user", "--silent"},
		setup:   []string{"gh", "auth", "setup-git", "--hostname", "github.com"},
	},
}

func githubCredentialCommand() *exec.Cmd {
	cmd := exec.Command("gh", "auth", "token", "--hostname", "github.com")
	cmd.Env = []string{}
	for _, line := range os.Environ() {
		key, _, _ := strings.Cut(line, "=")
		if !strings.EqualFold(key, "GH_TOKEN") && !strings.EqualFold(key, "GITHUB_TOKEN") {
			cmd.Env = append(cmd.Env, line)
		}
	}
	return cmd
}

func (s *Sandbox) Secret(name string, remove bool) error {
	p, ok := providers[name]
	if !ok {
		return fmt.Errorf("unknown credential provider: %s", name)
	}
	if remove {
		return s.guest.WithSecretLock(func() error {
			return s.guest.RemoveSecret(p.variable)
		})
	}
	if _, err := s.open(); err != nil {
		return err
	}
	return s.provision(name, provisionExplicit)
}

type provisionMode int

const (
	provisionRetry provisionMode = iota
	provisionInitial
	provisionExplicit
)

func (s *Sandbox) provision(name string, mode provisionMode) error {
	p := providers[name]
	return s.guest.WithSecretLock(func() error {
		// A removal may have completed while this launcher was waiting.
		if mode != provisionExplicit {
			state, err := s.guest.SecretState(p.variable)
			if err != nil {
				return err
			}
			if state == engine.SecretRemoved || (mode == provisionRetry && state != engine.SecretPending) {
				return nil
			}
		}
		return s.provisionLocked(name, p)
	})
}

func (s *Sandbox) provisionLocked(name string, p provider) error {
	if err := s.guest.SetSecretPending(p.variable, true); err != nil {
		return err
	}
	out, err := p.command().Output()
	if err != nil {
		return fmt.Errorf("read saved %s credential: %w", name, err)
	}
	value := strings.TrimSpace(string(out))
	if value == "" || strings.ContainsAny(value, "\r\n\x00") {
		return fmt.Errorf("invalid %s credential", name)
	}
	if err := s.guest.Secret(engine.Credential{Variable: p.variable, Hosts: p.hosts, Value: value}); err != nil {
		return err
	}
	for _, cmd := range [][]string{p.check, p.setup} {
		if len(cmd) > 0 {
			if err := s.run(cmd...); err != nil {
				return err
			}
		}
	}
	return s.guest.SetSecretPending(p.variable, false)
}
