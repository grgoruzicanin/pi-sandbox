package sandbox

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/grgoruzicanin/pi-sandbox/internal/engine"
)

type recorder struct {
	guest
	pending  bool
	failAt   int
	commands [][]string
	removed  string
}

func (r *recorder) Open(initialize func() error) (bool, error) {
	if !r.pending {
		return false, nil
	}
	if err := initialize(); err != nil {
		return false, err
	}
	r.pending = false
	return true, nil
}

func (r *recorder) Run(_ io.Reader, _ io.Writer, args ...string) error {
	r.commands = append(r.commands, args)
	if len(r.commands) == r.failAt {
		return engine.Exit(1)
	}
	return nil
}
func (r *recorder) WithSecretLock(fn func() error) error { return fn() }
func (r *recorder) RemoveSecret(variable string) error   { r.removed = variable; return nil }

func TestGitIdentity(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(dir, "global"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("PI_SANDBOX_SYNC_GIT", "")
	for _, args := range [][]string{{"init", "-q"}, {"config", "--global", "user.name", "Global"}, {"config", "--global", "user.email", "user@example.org"}, {"config", "user.name", "Project User"}} {
		if err := exec.Command("git", append([]string{"-C", dir}, args...)...).Run(); err != nil {
			t.Fatal(err)
		}
	}
	r := &recorder{pending: true, failAt: 2}
	s := Sandbox{guest: r, project: dir}
	if _, err := s.open(); err == nil {
		t.Fatal("ignored failed email configuration")
	}
	want := [][]string{{"git", "config", "--global", "user.name", "Project User"}, {"git", "config", "--global", "user.email", "user@example.org"}}
	if !reflect.DeepEqual(r.commands, want) {
		t.Fatalf("got %q", r.commands)
	}
	if created, err := s.open(); err != nil || !created || !reflect.DeepEqual(r.commands[2:], want) {
		t.Fatalf("retry: %v, %v, %q", created, err, r.commands)
	}
	r.commands = nil
	if _, err := s.open(); err != nil {
		t.Fatal(err)
	}
	r.pending = true
	t.Setenv("PI_SANDBOX_SYNC_GIT", "0")
	if _, err := s.open(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PI_SANDBOX_SYNC_GIT", "")
	r.pending = true
	t.Setenv("PATH", t.TempDir())
	if _, err := s.open(); err != nil {
		t.Fatal(err)
	}
	if len(r.commands) != 0 {
		t.Fatal(r.commands)
	}
}

func TestProviderRemoval(t *testing.T) {
	r := &recorder{}
	s := Sandbox{guest: r}
	t.Setenv("PATH", t.TempDir())
	if err := s.Secret("github", true); err != nil || r.removed != "GH_TOKEN" || len(r.commands) > 0 {
		t.Fatalf("unexpected removal: %+v, %v", r, err)
	}
	if err := s.Secret("unknown", false); err == nil {
		t.Fatal("accepted unknown provider")
	}
}

func TestInvalidEnvironmentIsLazy(t *testing.T) {
	project := t.TempDir()
	file := filepath.Join(project, "file")
	write(t, file, "not a directory")
	t.Setenv("PI_SANDBOX_ENVIRONMENT", filepath.Join(file, "env"))
	s, err := New(project)
	if err != nil {
		t.Fatal(err)
	}
	if s.Name() == "" {
		t.Fatal("missing sandbox name")
	}
	m := s.guest.(*engine.Machine)
	if m.InitConfig == nil || m.InitConfig() == nil {
		t.Fatal("VM creation should reject an invalid environment")
	}
	if err := s.Sync(); err == nil {
		t.Fatal("sync accepted an invalid environment")
	}
}

func TestProjectStorage(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("PI_SANDBOX_ENVIRONMENT", "")
	t.Setenv("PI_SANDBOX_SLOT", "main")
	state := filepath.Join(home, ".pi-sandbox", "state")
	if err := os.MkdirAll(state, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := New(state); err == nil {
		t.Fatal("mounted private state")
	}
	project := t.TempDir()
	s, err := New(project)
	if err != nil {
		t.Fatal(err)
	}
	m := s.guest.(*engine.Machine)
	if _, err := os.Stat(s.environmentDir); !os.IsNotExist(err) {
		t.Fatalf("expected no environment directory after New, got %v", err)
	}
	if len(m.Volumes) != 2 || m.Volumes[0].Name == m.Volumes[1].Name || len(m.DefaultConfig) == 0 {
		t.Fatal("missing creation defaults")
	}
	t.Setenv("PI_SANDBOX_SLOT", "other-slot")
	other, err := New(project)
	if err != nil {
		t.Fatal(err)
	}
	if other.volumes()[0].Name == s.volumes()[0].Name {
		t.Fatal("slots share installation")
	}
}
