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
	root := t.TempDir()
	for _, tc := range []struct {
		path string
		want bool
	}{
		{root, true},
		{filepath.Join(root, "child"), true},
		{root + "-sibling", false},
		{filepath.Dir(root), false},
	} {
		if got := within(root, tc.path); got != tc.want {
			t.Errorf("within(%q, %q) = %v, want %v", root, tc.path, got, tc.want)
		}
	}
	if runtime.GOOS == "windows" {
		if !within(`C:\Users\Agent\repo`, `c:\users\agent\REPO\.git`) {
			t.Error("Windows containment should ignore path case")
		}
		if within(`C:\repo`, `D:\repo\.git`) {
			t.Error("allowed a different volume")
		}
	}
}

func TestDefaultKitResolvesSymlinkBeforeParent(t *testing.T) {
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
	t.Setenv("PI_SANDBOX_KIT", "")
	for _, tc := range []struct{ name, xdg, config string }{
		{"xdg", base, filepath.Dir(target)},
		{"home", "", filepath.Join(filepath.Dir(target), ".config")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", base)
			t.Setenv("USERPROFILE", base)
			t.Setenv("XDG_CONFIG_HOME", tc.xdg)
			kit := filepath.Join(tc.config, "pi-sandbox", "kit")
			if err := os.MkdirAll(kit, 0700); err != nil {
				t.Fatal(err)
			}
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
			want, err := filepath.EvalSymlinks(kit)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := resolve(s.kit); err != nil || got != want {
				t.Fatalf("resolved kit to %q, %v; want %q", got, err, want)
			}
		})
	}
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
