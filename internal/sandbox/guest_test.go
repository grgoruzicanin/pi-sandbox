package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuestScriptsLFCheckout(t *testing.T) {
	// Exercise the attributes from this working tree, including uncommitted
	// edits, without touching the real repository's index or configuration.
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-q")
	git("config", "core.autocrlf", "true")
	git("config", "core.safecrlf", "false")
	attributes, err := os.ReadFile(filepath.Join("..", "..", ".gitattributes"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, ".gitattributes"), string(attributes))
	for name, script := range map[string]string{"status.sh": statusScript, "sync.sh": syncScript} {
		if strings.ContainsRune(script, '\r') {
			t.Errorf("%s embeds carriage returns", name)
		}
		path := filepath.Join(root, "internal", "sandbox", "guest", name)
		// Start with CRLF to verify normalization as well as checkout behavior.
		write(t, path, strings.ReplaceAll(strings.ReplaceAll(script, "\r\n", "\n"), "\n", "\r\n"))
	}
	git("add", ".")
	for _, name := range []string{"status.sh", "sync.sh"} {
		if err := os.Remove(filepath.Join(root, "internal", "sandbox", "guest", name)); err != nil {
			t.Fatal(err)
		}
	}
	git("checkout-index", "--all", "--force")
	for _, name := range []string{"status.sh", "sync.sh"} {
		data, err := os.ReadFile(filepath.Join(root, "internal", "sandbox", "guest", name))
		if err != nil {
			t.Fatal(err)
		}
		if strings.ContainsRune(string(data), '\r') {
			t.Errorf("%s checked out with carriage returns despite core.autocrlf=true", name)
		}
	}
}
