package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/gofrs/flock"
	"github.com/grgoruzicanin/pi-sandbox/internal/engine"
	"github.com/grgoruzicanin/pi-sandbox/internal/testutil"
)

func fakeGitHubCLI(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	testutil.Command(t, bin, "gh", `package main
import ("fmt"; "os"; "strings")
func main() {
  if os.Getenv("GH_TOKEN") != "" || os.Getenv("GITHUB_TOKEN") != "" {
    fmt.Fprintln(os.Stderr, "inherited token override")
    os.Exit(1)
  }
  if strings.Join(os.Args[1:], " ") != "auth token --hostname github.com" {
    os.Exit(2)
  }
  if os.Getenv("FAIL_GH") == "1" { os.Exit(23) }
  fmt.Println("saved-login")
}`)
	path := bin + string(os.PathListSeparator) + os.Getenv("PATH")
	if runtime.GOOS == "windows" {
		// No Unix utilities or third-party shells on the credential PATH.
		path = bin + string(os.PathListSeparator) + filepath.Join(os.Getenv("SystemRoot"), "System32")
	}
	t.Setenv("PATH", path)
	t.Setenv("GH_TOKEN", "environment-token")
	t.Setenv("GITHUB_TOKEN", "other-environment-token")
	t.Setenv("FAIL_GH", "0")
}

func TestGitHubCredentialCommand(t *testing.T) {
	fakeGitHubCLI(t)
	for _, fail := range []string{"0", "1"} {
		t.Setenv("FAIL_GH", fail)
		cmd := githubCredentialCommand()
		out, err := cmd.CombinedOutput()
		if fail == "0" {
			if err != nil || strings.TrimSpace(string(out)) != "saved-login" {
				t.Fatalf("credential command: %v: %s", err, out)
			}
		} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 23 {
			t.Fatalf("credential command did not propagate failure: %v: %s", err, out)
		}
		if os.Getenv("GH_TOKEN") != "environment-token" || os.Getenv("GITHUB_TOKEN") != "other-environment-token" {
			t.Fatal("credential command changed the parent environment")
		}
	}
}

type credentialGuest struct {
	engine.Machine
	checkLock func()
	state     engine.SecretState
}

func (g *credentialGuest) SecretState(string) (engine.SecretState, error) {
	g.checkLock()
	return g.state, nil
}

func (g *credentialGuest) SetSecretPending(_ string, pending bool) error {
	g.checkLock()
	g.state = ""
	if pending {
		g.state = engine.SecretPending
	}
	return nil
}

func (g *credentialGuest) Secret(engine.Credential) error {
	g.checkLock()
	return nil
}

func (g *credentialGuest) RemoveSecret(string) error {
	g.checkLock()
	g.state = engine.SecretRemoved
	return nil
}

func TestCredentialOperationLock(t *testing.T) {
	fakeGitHubCLI(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	g := &credentialGuest{Machine: engine.Machine{Name: "test"}}
	// Probe from a second file handle without timing concurrent processes.
	other := flock.New(filepath.Join(home, ".pi-sandbox", "test.lock"))
	defer other.Unlock()
	g.checkLock = func() {
		t.Helper()
		if ok, err := other.TryLock(); ok || err != nil {
			t.Fatalf("credential operation not serialized: acquired=%v, err=%v", ok, err)
		}
	}
	reads := 0
	providers["test"] = provider{variable: "TEST_TOKEN", command: func() *exec.Cmd {
		g.checkLock()
		reads++
		return githubCredentialCommand()
	}}
	defer delete(providers, "test")
	s := Sandbox{guest: g}
	if err := s.provision("test", provisionInitial); err != nil || g.state != "" || reads != 1 {
		t.Fatalf("provision: state=%q, reads=%d, err=%v", g.state, reads, err)
	}
	if err := s.Secret("test", true); err != nil {
		t.Fatal(err)
	}
	if err := s.provision("test", provisionInitial); err != nil || g.state != engine.SecretRemoved || reads != 1 {
		t.Fatalf("automatic provisioning after removal: state=%q, reads=%d, err=%v", g.state, reads, err)
	}
}
