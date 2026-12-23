//go:build bundled

package engine

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/grgoruzicanin/pi-sandbox/internal/release"
	msb "github.com/superradcompany/microsandbox/sdk/go"
)

func TestOfflineRuntime(t *testing.T) {
	// Release the loaded native library before the parent cleans up on Windows.
	root := os.Getenv("PI_TEST_RUNTIME_HOME")
	if root == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestOfflineRuntime$")
		cmd.Env = append(os.Environ(), "PI_TEST_RUNTIME_HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	for _, key := range []string{"HOME", "USERPROFILE", "MSB_HOME", "MSB_PATH", "MSB_LIBKRUNFW_PATH", "MSB_AGENTD_PATH"} {
		t.Setenv(key, root)
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	c, err := local()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Volumes().Create(context.Background(), "retained"); err != nil {
		t.Fatal(err)
	}
	var names bytes.Buffer
	if err := ListVolumes(&names); err != nil || names.String() != "retained\n" {
		t.Fatalf("volume list: %q, %v", names.String(), err)
	}
	resolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("MSB_HOME") != filepath.Join(resolved, ".pi-sandbox", "state") {
		t.Fatal("state must not depend on version")
	}
	pair, err := release.Pair()
	if err != nil {
		t.Fatal(err)
	}
	for i, key := range []string{"MSB_PATH", "MSB_LIBKRUNFW_PATH"} {
		path := os.Getenv(key)
		if filepath.Base(filepath.Dir(filepath.Dir(path))) != "v"+msb.SDKVersion() {
			t.Fatal(path)
		}
		if err := verify(path, pair[i]); err != nil {
			t.Fatal(err)
		}
	}
	path := os.Getenv("MSB_PATH")
	if err := os.WriteFile(path, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := local(); err != nil {
		t.Fatal(err)
	}
	if err := verify(path, pair[0]); err != nil {
		t.Fatal(err)
	}
	if err := RemoveVolume("retained"); err != nil {
		t.Fatal(err)
	}
	pair[0].SHA256 = "bad"
	if _, err := provision(t.TempDir(), pair); err == nil {
		t.Fatal("accepted invalid embedded asset")
	}
}
