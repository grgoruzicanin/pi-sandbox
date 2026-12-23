//go:build live && linux

package engine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	msb "github.com/superradcompany/microsandbox/sdk/go"
)

// Requires KVM and outbound OCI access. This exercises the actual native
// lifecycle timer, not a Go timer or a mock of the attached exec transport.
func TestLive(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "pi-live-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	t.Setenv("HOME", root)
	t.Setenv("MSB_SECRET_STORE", "file")
	t.Setenv("PI_SANDBOX_IDLE_TIMEOUT", "5s")
	t.Setenv("PI_SANDBOX_IMAGE", "")
	m := Machine{Name: "live", Project: t.TempDir(), Volumes: []Volume{{"keep", "/data", 128}},
		ConfigFile: filepath.Join(root, "sandbox.yaml"), DefaultConfig: []byte("image: node:24-bookworm-slim\nbuild: touch /ready\n")}
	initialize := func() error { return nil }
	created, err := m.Open(initialize)
	defer func() {
		// Destroy removes the native logs, including stderr from a failed boot.
		if t.Failed() {
			dir := filepath.Join(root, ".pi-sandbox", "state", "sandboxes", m.Name, "logs")
			for _, name := range []string{"runtime.log", "kernel.log"} {
				if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
					t.Logf("%s:\n%s", name, data[max(0, len(data)-8192):])
				}
			}
		}
		m.Close()
		if err := m.Remove(true); err != nil && !msb.IsKind(err, msb.ErrSandboxNotFound) {
			t.Error(err)
		}
	}()
	if err != nil || !created {
		t.Fatalf("create: %v", err)
	}
	var out bytes.Buffer
	if err := m.stream(strings.NewReader(strings.Repeat("x\n", 1<<20)), &out,
		[]string{"sh", "-ec", "exec 0<&-; sleep 1; echo done"}, false); err != nil || out.String() != "done\n" {
		t.Fatalf("early stdin close: %q, %v", out.String(), err)
	}
	out.Reset()
	// Sync leaves the archive unread while the package installer runs.
	if err := m.Run(strings.NewReader(strings.Repeat("x", 2<<20)), &out,
		"sh", "-ec", "sleep 1 </dev/null; wc -c"); err != nil || strings.TrimSpace(out.String()) != "2097152" {
		t.Fatalf("delayed stdin read: %q, %v", out.String(), err)
	}
	out.Reset()
	if err := m.Run(strings.NewReader("saved\n"), &out, "sh", "-ec", "test -e /ready; cat > /data/file; sleep 12; cat /data/file"); err != nil || out.String() != "saved\n" {
		t.Fatalf("attached exec: %q, %v", out.String(), err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	err = m.vm.WaitForStatus(ctx, msb.SandboxStatusStopped)
	cancel()
	if err != nil {
		t.Fatalf("idle shutdown: %v", err)
	}
	m.Close()
	if err := m.Remove(false); err != nil {
		t.Fatal(err)
	}
	// A KVM change event can cause udev to reset a temporary user ACL.
	kvm, err := os.OpenFile("/dev/kvm", os.O_RDWR, 0)
	if err != nil {
		t.Fatalf("KVM access after idle shutdown: %v", err)
	}
	kvm.Close()
	failed := errors.New("initialization failed")
	if _, err := m.Open(func() error { return failed }); !errors.Is(err, failed) {
		t.Fatalf("initialization: %v", err)
	}
	m.Close()
	if created, err := m.Open(initialize); err != nil || !created {
		t.Fatalf("retry initialization: %v, %v", created, err)
	}
	out.Reset()
	if err := m.Run(nil, &out, "cat", "/data/file"); err != nil || out.String() != "saved\n" {
		t.Fatalf("reattach: %q, %v", out.String(), err)
	}
	if err := m.Secret(Credential{Variable: "TEST_KEY", Hosts: []string{"example.org"}, Value: "host-only-test-value"}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := m.Run(nil, &out, "printenv", "TEST_KEY"); err != nil || out.Len() == 0 || strings.Contains(out.String(), "host-only-test-value") {
		t.Fatalf("expected placeholder: %v", err)
	}
	if err := m.SetSecretPending("TEST_KEY", true); err != nil {
		t.Fatal(err)
	}
	if err := m.RemoveSecret("TEST_KEY"); err != nil {
		t.Fatal(err)
	}
	m.Close()
	if created, err := m.Open(func() error { return failed }); err != nil || created {
		t.Fatalf("reopen: %v, %v", created, err)
	}
	if state, err := m.SecretState("TEST_KEY"); err != nil || state != SecretRemoved {
		t.Fatalf("secret removal: %q, %v", state, err)
	}
	// Simulate the persisted state left by a killed builder.
	modifyCtx, cancelModify := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancelModify()
	if _, err := m.vm.Modify(modifyCtx, msb.ModifyOptions{LabelsRemove: []string{initLabel}}); err != nil {
		t.Fatal(err)
	}
	m.Close()
	if _, err := m.Open(initialize); err == nil || !strings.Contains(err.Error(), "initialization incomplete") {
		t.Fatalf("interrupted build: %v", err)
	}
}
