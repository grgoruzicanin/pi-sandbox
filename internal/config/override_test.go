package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOverrideDirectory(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "config")
	target := filepath.Join(root, "dotfiles")
	files := []string{filepath.Join(link, "sync.yaml"), filepath.Join(link, "pi-sandbox", "sandbox.yaml")}
	checkDefaults := func() {
		t.Helper()
		for _, file := range files {
			if got, err := ReadOverride(file, []byte("default")); err != nil || string(got) != "default" {
				t.Fatalf("%s: got %q, %v", file, got, err)
			}
		}
	}
	checkDefaults()
	// Windows determines the link type from the existing target.
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	checkDefaults()
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if _, err := ReadOverride(file, []byte("default")); err == nil {
			t.Errorf("accepted dangling config directory for %s", file)
		}
	}
}
