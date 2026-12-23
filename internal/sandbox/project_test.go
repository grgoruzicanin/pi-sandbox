package sandbox

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSandboxName(t *testing.T) {
	// Sandbox names must stay stable so retained session volumes reattach.
	for slot, want := range map[string]string{
		"main": "pi-53a8b2fbb191ec525e60",
		"test": "pi-b0036f6f6c299716cec5",
	} {
		if got := sandboxName("/tmp", slot); got != want {
			t.Errorf("slot %s: got %s, want %s", slot, got, want)
		}
	}
}

func TestPathContainment(t *testing.T) {
	root := filepath.Join(t.TempDir(), "project")
	child := filepath.Join(root, "child")
	if err := os.MkdirAll(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(root+"-sibling", 0700); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path string
		want bool
	}{
		{root, true},
		{child, true},
		{root + "-sibling", false},
		{filepath.Dir(root), false},
	} {
		if got, err := within(info, tc.path); err != nil || got != tc.want {
			t.Errorf("within(%q, %q) = %v, %v; want %v", root, tc.path, got, err, tc.want)
		}
	}
}

func TestCaseInsensitiveMountBoundaries(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if err := os.MkdirAll(filepath.Join(home, ".pi-sandbox", "state"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(root, "HOME"), filepath.Join(home, ".PI-SANDBOX", "state")} {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			t.Skip("case-sensitive filesystem")
		} else if err != nil {
			t.Fatal(err)
		}
		if _, err := New(path); err == nil {
			t.Errorf("allowed unsafe mount %q", path)
		}
	}
}

func TestDefaultEnvironmentResolvesSymlinkBeforeParent(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "actual", "child")
	if err := os.MkdirAll(target, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable (Windows may require Developer Mode): %v", err)
	}
	base := link + filepath.FromSlash("/..")
	defaultDir := func(config string) string {
		return filepath.Join(config, "pi-sandbox", "environments", "default")
	}
	for _, tc := range []struct{ name, xdg, override, wantDir string }{
		{"xdg", base, "", defaultDir(filepath.Dir(target))},
		{"home", "", "", defaultDir(filepath.Join(filepath.Dir(target), ".config"))},
		{"override", "", base + "/custom", filepath.Join(filepath.Dir(target), "custom")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", base)
			t.Setenv("USERPROFILE", base)
			t.Setenv("XDG_CONFIG_HOME", tc.xdg)
			t.Setenv("PI_SANDBOX_ENVIRONMENT", tc.override)
			s, err := New(target)
			if err != nil {
				t.Fatal(err)
			}
			wantHome, err := filepath.EvalSymlinks(filepath.Dir(target))
			if err != nil {
				t.Fatal(err)
			}
			if s.home != wantHome {
				t.Errorf("host home = %q, want %q", s.home, wantHome)
			}
			if err := s.initEnvironment(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(tc.wantDir, "sandbox.yaml")); err != nil {
				t.Fatal(err)
			}
			want, err := filepath.EvalSymlinks(tc.wantDir)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := resolve(s.environmentDir); err != nil || got != want {
				t.Fatalf("resolved environment directory to %q, %v; want %q", got, err, want)
			}
		})
	}
}

func TestEnvironmentDefaults(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(t.TempDir(), "custom")
	t.Setenv("PI_SANDBOX_ENVIRONMENT", dir)
	check := func(environment string) {
		t.Helper()
		s, err := New(project)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.initEnvironment(); err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]string{"sandbox.yaml": environment, "sync.yaml": string(defaultSync)} {
			got, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil || string(got) != want {
				t.Fatalf("unexpected %s: %q, %v", name, got, err)
			}
		}
	}
	check(string(defaultEnvironment))
	const custom = "image: custom\n"
	write(t, filepath.Join(dir, "sandbox.yaml"), custom)
	if err := os.Remove(filepath.Join(dir, "sync.yaml")); err != nil {
		t.Fatal(err)
	}
	check(custom)
}

func TestMountBoundaries(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	name := "repo\n"
	if runtime.GOOS == "windows" {
		name = "repo with spaces"
	}
	project := filepath.Join(home, name)
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.VolumeName(root) + string(filepath.Separator), root, home, ""} {
		if _, err := projectPath(path, home); err == nil {
			t.Errorf("allowed unsafe mount %q", path)
		}
	}
	if got, err := projectPath(project, home); err != nil || got != project {
		t.Fatalf("resolved project to %q, %v", got, err)
	}
	t.Run("symlink boundaries", func(t *testing.T) {
		link := filepath.Join(root, "link")
		if err := os.Symlink(project, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if _, err := projectPath(link+"/..", home); err == nil {
			t.Error("allowed home through symlink/..")
		}
		if got, err := projectPath(link, home); err != nil || got != project {
			t.Fatalf("resolved link to %q, %v", got, err)
		}
	})
}

func TestPrivateStorageLinks(t *testing.T) {
	for _, name := range []string{"state", "runtime"} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			root := filepath.Join(home, ".pi-sandbox")
			if err := os.Mkdir(root, 0700); err != nil {
				t.Fatal(err)
			}
			project := t.TempDir()
			private := filepath.Join(project, "private")
			if err := os.Mkdir(private, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(private, filepath.Join(root, name)); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			for _, path := range []string{project, private} {
				if _, err := New(path); err == nil {
					t.Errorf("mounted private %s via %s", name, path)
				}
			}
		})
	}
}
