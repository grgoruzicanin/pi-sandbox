package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/flock"
	msb "github.com/superradcompany/microsandbox/sdk/go"
)

func TestCreationOptions(t *testing.T) {
	t.Setenv("PI_SANDBOX_WORKDIR", "")
	m := Machine{Project: t.TempDir(), ConfigFile: filepath.Join(t.TempDir(), "sandbox.yaml"), Volumes: []Volume{{"test-agent", "/data", 4096}}}
	if err := os.WriteFile(m.ConfigFile, []byte(`image: alpine
memory_mib: 2048
cpus: 2
build: echo ready
init: {cmd: /init, args: [one], env: {A: B}}
scripts: {check: "echo ok"}
env: {LANG: C}
`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PI_SANDBOX_IMAGE", "custom:1")
	cfg, err := m.config()
	if err != nil {
		t.Fatal(err)
	}
	for raw, want := range map[string]time.Duration{"": 5 * time.Minute, "0": 0, "30s": 30 * time.Second, "2m": 2 * time.Minute} {
		t.Setenv("PI_SANDBOX_IDLE_TIMEOUT", raw)
		opts, err := m.options(cfg)
		if err != nil {
			t.Fatal(err)
		}
		var got msb.SandboxConfig
		for _, opt := range opts {
			opt(&got)
		}
		if got.Image != "custom:1" || got.IdleTimeout != want || !got.Detached || got.CPUs != 2 || got.MemoryMiB != 2048 ||
			got.Init.Cmd != "/init" || got.Init.Env["A"] != "B" || got.Scripts["sandbox-build"] == "" || got.Scripts["check"] != "echo ok" ||
			got.Env["LANG"] != "C" || len(got.Volumes) != 2 || got.Workdir != "/workspace" || got.Volumes[got.Workdir].Bind != m.Project {
			t.Fatalf("unexpected SDK options for %q: %+v", raw, got)
		}
	}
	for _, bad := range []string{"-1s", "10ms", "5", "oops"} {
		t.Setenv("PI_SANDBOX_IDLE_TIMEOUT", bad)
		if _, err := m.options(cfg); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestGuestWorkdir(t *testing.T) {
	t.Setenv("PI_SANDBOX_IDLE_TIMEOUT", "")
	m := Machine{
		Project: t.TempDir(), ConfigFile: filepath.Join(t.TempDir(), "sandbox.yaml"),
		DefaultConfig: []byte("image: alpine\nworkdir: /src/my project"),
		Volumes:       []Volume{{"test-agent", "/home/node/.pi", 4096}},
	}
	for override, want := range map[string]string{"": "/src/my project", "/home/node/code/": "/home/node/code"} {
		t.Setenv("PI_SANDBOX_WORKDIR", override)
		cfg, err := m.config()
		if err != nil {
			t.Fatal(err)
		}
		opts, err := m.options(cfg)
		if err != nil {
			t.Fatal(err)
		}
		var got msb.SandboxConfig
		for _, opt := range opts {
			opt(&got)
		}
		if got.Workdir != want || got.Volumes[want].Bind != m.Project || len(got.Volumes) != 2 {
			t.Fatalf("workdir %q, mounts %+v; want project at %q", got.Workdir, got.Volumes, want)
		}
	}
	for _, dir := range []string{"relative", `C:\project`, "/", "/home/node", "/home/node/.pi", "/home/node/.pi/agent"} {
		t.Setenv("PI_SANDBOX_WORKDIR", dir)
		if _, err := m.config(); err == nil {
			t.Errorf("accepted workdir %q", dir)
		}
	}
}

func TestMachineConfigLink(t *testing.T) {
	t.Setenv("PI_SANDBOX_IMAGE", "")
	t.Setenv("PI_SANDBOX_WORKDIR", "")
	m := Machine{ConfigFile: filepath.Join(t.TempDir(), "sandbox.yaml"), DefaultConfig: []byte("image: default")}
	if cfg, err := m.config(); err != nil || cfg.Image != "default" {
		t.Fatalf("missing override: %+v, %v", cfg, err)
	}
	if err := os.Symlink("environment", m.ConfigFile); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := m.config(); err == nil {
		t.Fatal("used defaults for dangling sandbox.yaml")
	}
	if err := os.WriteFile(m.ConfigFile, []byte("image: linked"), 0600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := m.config(); err != nil || cfg.Image != "linked" {
		t.Fatalf("linked override: %+v, %v", cfg, err)
	}
}

func TestInitializationGuard(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	m := Machine{Name: "test"}
	first, err := m.lock()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Unlock()
	other := flock.New(first.Path())
	defer other.Unlock()
	if ok, err := other.TryLock(); ok || err != nil {
		t.Fatalf("concurrent lock: %v, %v", ok, err)
	}
	if err := first.Unlock(); err != nil {
		t.Fatal(err)
	}
	if ok, err := other.TryLock(); !ok || err != nil {
		t.Fatalf("subsequent lock: %v, %v", ok, err)
	}
	if err := checkBuilt(nil); err == nil || !strings.Contains(err.Error(), "remove --force") {
		t.Fatalf("missing recovery instructions: %v", err)
	}
	for _, state := range []string{built, ready} {
		if err := checkBuilt(map[string]string{initLabel: state}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInvalidConfig(t *testing.T) {
	t.Setenv("PI_SANDBOX_IMAGE", "")
	t.Setenv("PI_SANDBOX_WORKDIR", "")
	for _, data := range []string{"", "image: x\nunknown: 1", "image: x\n---\nimage: y", "image: x\ninit: {args: [a]}"} {
		m := Machine{ConfigFile: filepath.Join(t.TempDir(), "sandbox.yaml"), DefaultConfig: []byte(data)}
		if _, err := m.config(); err == nil {
			t.Errorf("accepted %q", data)
		}
	}
}
