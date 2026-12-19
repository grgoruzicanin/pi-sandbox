package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/grgoruzicanin/pi-sandbox/internal/testutil"
)

func TestGitHubCredentialCommand(t *testing.T) {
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
	shell, args := "sh", []string{"-c"}
	path := bin + string(os.PathListSeparator) + os.Getenv("PATH")
	if runtime.GOOS == "windows" {
		shell, args = "cmd.exe", []string{"/d", "/s", "/c"}
		// No Unix utilities or third-party shells on the credential PATH.
		path = bin + string(os.PathListSeparator) + filepath.Join(os.Getenv("SystemRoot"), "System32")
	}
	shell, err := exec.LookPath(shell)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", path)
	t.Setenv("GH_TOKEN", "environment-token")
	t.Setenv("GITHUB_TOKEN", "other-environment-token")
	for _, fail := range []string{"0", "1"} {
		t.Setenv("FAIL_GH", fail)
		cmd := exec.Command(shell, append(args, githubCredentialCommand())...)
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
