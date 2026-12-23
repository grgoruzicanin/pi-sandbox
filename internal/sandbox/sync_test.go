package sandbox

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/grgoruzicanin/pi-sandbox/internal/testutil"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestSyncConfigLink(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sync.yaml")
	if _, err := readSyncConfig(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("selection", file); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := readSyncConfig(file); err == nil {
		t.Fatal("used defaults for dangling sync.yaml")
	}
	write(t, file, "paths: []")
	if cfg, err := readSyncConfig(file); err != nil || len(cfg.Paths) != 0 {
		t.Fatalf("linked selection: %+v, %v", cfg, err)
	}
}

func TestInvalidSyncConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sync.yaml")
	for _, data := range []string{
		"", "null", "paths: [", "paths: settings.json", "path: [settings.json]",
		"required_paths:\n  - settings.json\n  -\n", "required_paths: null",
		"paths: [settings.json, null]", "paths:", "agent_dir: ~",
		"agent_dir: ~/first\nagent_dir: ~/second", "paths: []\n---\npaths: [auth.json]",
	} {
		write(t, file, data)
		if _, err := readSyncConfig(file); err == nil || !strings.Contains(err.Error(), file) {
			t.Errorf("expected config error with filename for %q, got %v", data, err)
		}
	}
}

func TestSyncConfigDefaultsAndLiteralPaths(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sync.yaml")
	write(t, file, `paths: ["null", "~"]
required_paths: []`)
	cfg, err := readSyncConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AgentDir != "" || len(cfg.RequiredPaths) != 0 || len(cfg.Paths) != 2 || cfg.Paths[0] != "null" || cfg.Paths[1] != "~" {
		t.Fatalf("unexpected sync config: %+v", cfg)
	}
}

func TestBundledConfigExcludesSensitiveFiles(t *testing.T) {
	agent := t.TempDir()
	for _, name := range []string{"settings.json", "auth.json", "models.json", "mcp.json", "mcp-auth.json", "trust.json"} {
		write(t, filepath.Join(agent, name), "{}")
	}

	cfg, err := readSyncConfig(filepath.Join(t.TempDir(), "sync.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	plan, err := cfg.plan(agent, "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.paths) != 1 || plan.paths[0] != "settings.json" {
		t.Fatalf("bundled config selected %q, want only settings.json", plan.paths)
	}
}

func TestArchive(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "config", "settings.json"), "secret")
	write(t, filepath.Join(root, "config", "run"), "executable")
	for _, path := range []string{
		"node_modules/pkg/file", ".git/config", "nested/addon.node",
		"library.so", "library.dylib", "program.dll", "program.exe", "excluded.so/child",
		"nested/deep/node_modules/pkg/file", "nested/deep/.git/config", "nested/deep/excluded.dll/child",
	} {
		write(t, filepath.Join(root, "config", filepath.FromSlash(path)), "excluded")
	}
	t.Setenv("PATH", t.TempDir())
	for _, paths := range [][]string{
		nil,
		{"config", "config/excluded.so/child", "config/nested/deep/node_modules/pkg/file"},
	} {
		plan := syncPlan{paths: paths}
		var data bytes.Buffer
		if err := plan.writeArchive(&data, root); err != nil {
			t.Fatal(err)
		}
		members := map[string]*tar.Header{}
		reader := tar.NewReader(&data)
		for {
			header, err := reader.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if excludedSyncPath(strings.TrimSuffix(header.Name, "/")) {
				t.Fatalf("included excluded member %q", header.Name)
			}
			members[header.Name] = header
			if header.Name == "config/settings.json" {
				content, err := io.ReadAll(reader)
				if err != nil || string(content) != "secret" {
					t.Fatalf("contents: %q, %v", content, err)
				}
			}
		}
		if len(paths) == 0 {
			if len(members) != 0 {
				t.Fatal("nonempty archive for empty plan")
			}
			continue
		}
		for _, name := range []string{"config/", "config/settings.json", "config/run"} {
			if members[name] == nil {
				t.Fatalf("missing member %q", name)
			}
		}
		if runtime.GOOS != "windows" && members["config/run"].Mode&0100 == 0 {
			t.Fatal("executable mode lost")
		}
	}
}

type archiveCountingWriter struct {
	bytes.Buffer
	writes int
	err    error
}

func (w *archiveCountingWriter) Write(data []byte) (int, error) {
	w.writes++
	if w.err != nil {
		return 0, w.err
	}
	return w.Buffer.Write(data)
}

func TestArchiveBuffering(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "config", "file"), "data")
	plan := syncPlan{paths: []string{"config"}}
	var output archiveCountingWriter
	if err := plan.writeArchive(&output, root); err != nil {
		t.Fatal(err)
	}
	if output.writes != 1 {
		t.Fatalf("small archive used %d writes, want 1", output.writes)
	}
	reader := tar.NewReader(&output.Buffer)
	for {
		_, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}

	failure := errors.New("archive write failed")
	for _, paths := range [][]string{nil, {"config"}} {
		output := archiveCountingWriter{err: failure}
		if err := (&syncPlan{paths: paths}).writeArchive(&output, root); !errors.Is(err, failure) {
			t.Fatalf("lost buffered write error: %v", err)
		}
	}

	// Exercise both buffer rollover and errors raised before the final flush.
	content := strings.Repeat("data", 32*1024)
	write(t, filepath.Join(root, "large"), content)
	plan.paths = []string{"large"}
	output = archiveCountingWriter{}
	if err := plan.writeArchive(&output, root); err != nil {
		t.Fatal(err)
	}
	reader = tar.NewReader(&output.Buffer)
	if _, err := reader.Next(); err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(reader); err != nil || string(data) != content {
		t.Fatalf("large file contents: got %d bytes, %v", len(data), err)
	}
	output = archiveCountingWriter{err: failure}
	if err := plan.writeArchive(&output, root); !errors.Is(err, failure) {
		t.Fatalf("lost mid-archive write error: %v", err)
	}
}

func TestArchiveSymlinks(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "config", "file"), "data")
	if err := os.Symlink("file", filepath.Join(root, "config", "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := os.Symlink(root, filepath.Join(root, "config", "directory-link")); err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	if err := (&syncPlan{paths: []string{"config"}}).writeArchive(&data, root); err != nil {
		t.Fatal(err)
	}
	reader := tar.NewReader(&data)
	links := 0
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Typeflag == tar.TypeSymlink {
			links++
		}
		if strings.HasPrefix(header.Name, "config/directory-link/") {
			t.Fatal("followed directory symlink")
		}
	}
	if links != 2 {
		t.Fatalf("got %d symlinks, want 2", links)
	}
}

func TestArchiveRequiredPathsAndFailure(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "addon.node"), "excluded")
	plan := syncPlan{paths: []string{"addon.node"}, required: []string{"addon.node"}}
	var data bytes.Buffer
	if err := plan.writeArchive(&data, root); err != nil {
		t.Fatal(err)
	}
	if err := plan.verifyArchive(&data); err == nil || !strings.Contains(err.Error(), "addon.node") {
		t.Fatalf("expected required path error, got %v", err)
	}
	if err := (&syncPlan{paths: []string{"missing"}}).writeArchive(io.Discard, root); err == nil {
		t.Fatal("accepted missing file")
	}
}

func TestTemporaryArchive(t *testing.T) {
	file, cleanup, err := temporaryArchive()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if _, err := file.WriteString("secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if data, err := io.ReadAll(file); err != nil || string(data) != "secret" {
		t.Fatalf("archive contents: %q, %v", data, err)
	}
	name := file.Name()
	cleanup()
	if _, err := os.Stat(name); !os.IsNotExist(err) {
		t.Fatalf("archive left on disk: %v", err)
	}
}

func TestPortableSyncPaths(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "config", "1.0.0"), "")
	cfg := syncConfig{Paths: []string{"missing"}, RequiredPaths: []string{"config/{version}"}}
	plan, err := cfg.plan(root, "1.0.0")
	if err != nil || len(plan.paths) != 1 || plan.paths[0] != "config/1.0.0" {
		t.Fatalf("plan: %+v, %v", plan, err)
	}
	for _, path := range []string{
		"", ".", "..", "/abs", "a/../b", "a//b", "a/",
		`a\b`, "C:/file", "bin/pi", "install", "npm", "git", "bad\x00path",
	} {
		cfg := syncConfig{Paths: []string{path}}
		if _, err := cfg.plan(root, "1.0.0"); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
}

func TestPortableHostVersion(t *testing.T) {
	root := t.TempDir()
	for _, version := range []string{"1.0.0", "1.2.3-beta.1+build"} {
		write(t, filepath.Join(root, "install", "current-version"), version+"\n")
		if got, err := hostVersion(root); err != nil || got != version {
			t.Fatalf("version: %q, %v", got, err)
		}
	}
	write(t, filepath.Join(root, "install", "current-version"), "../invalid")
	if _, err := hostVersion(root); err == nil {
		t.Fatal("accepted invalid version")
	}
}

func TestPortableGlobalPi(t *testing.T) {
	root := t.TempDir()
	testutil.Command(t, root, "pi", `package main; import "fmt"; func main() { fmt.Println("1.2.3") }`)
	t.Setenv("PATH", root)
	if got, err := hostVersion(filepath.Join(root, "absent")); err != nil || got != "1.2.3" {
		t.Fatalf("global version: %q, %v", got, err)
	}
}

func TestWindowsPiShim(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows npm shim")
	}
	root := filepath.Join(t.TempDir(), "with spaces & parentheses")
	write(t, filepath.Join(root, "pi.cmd"), "@echo off\r\necho 1.2.3\r\n")
	t.Setenv("PATH", root+string(os.PathListSeparator)+os.Getenv("PATH"))
	if got, err := hostVersion(filepath.Join(root, "absent")); err != nil || got != "1.2.3" {
		t.Fatalf("shim version: %q, %v", got, err)
	}
}

func TestPortableAgentDir(t *testing.T) {
	root := t.TempDir()
	s := Sandbox{home: root}
	if got, err := s.agentDir("~/custom agent"); err != nil || got != filepath.Join(root, "custom agent") {
		t.Fatalf("agent directory: %q, %v", got, err)
	}
	if _, err := s.agentDir("relative"); err == nil {
		t.Fatal("accepted relative agent directory")
	}
}

func TestPortableNPMPins(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "settings.json"), "\uFEFF"+`{"packages":["npm:@scope/pkg"]}`)
	write(t, filepath.Join(root, "npm", "node_modules", "@scope", "pkg", "package.json"),
		`{"name":"@scope/pkg","version":"1.2.3"}`)
	if pins, err := packagePins(root, []string{"settings.json"}); err != nil || len(pins) != 1 || pins[0] != "npm:@scope/pkg@1.2.3" {
		t.Fatalf("pins: %v, %v", pins, err)
	}
}

func TestPortableGitPin(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	root := t.TempDir()
	dir := filepath.Join(root, "git", "github.com", "user", "plugin")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", dir)
	git("-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.com",
		"commit", "--allow-empty", "-m", "pin")
	head := git("-C", dir, "rev-parse", "HEAD")
	for _, source := range []string{
		"git:github.com/user/plugin", "https://github.com/user/plugin.git",
		"git:git@github.com:user/plugin", "ssh://git@github.com/user/plugin",
	} {
		if pin, err := gitPin(root, source+"@main"); err != nil || pin != source+"@"+head {
			t.Errorf("%s: %q, %v", source, pin, err)
		}
	}
	for _, source := range []string{
		"https://github.com/user/../../escape", "https://github.com/user/%5c..%5cescape",
		"https://github.com/user/C:%5cescape",
	} {
		if _, err := gitPin(root, source); err == nil {
			t.Errorf("accepted unsafe Git path: %s", source)
		}
	}
}

func TestMissingHostPi(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", root)
	if _, err := hostVersion(root); err == nil || !strings.Contains(err.Error(), "standalone") {
		t.Fatalf("expected standalone guidance, got %v", err)
	}
}

type transferGuest struct {
	guest
	path string
}

func (g transferGuest) Open(func() error) (bool, error) { return false, nil }
func (g transferGuest) Run(in io.Reader, _ io.Writer, _ ...string) error {
	if in == nil {
		return nil
	}
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	return os.WriteFile(g.path, data, 0600)
}

func TestPortableSyncTransfer(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PATH", root)
	received := filepath.Join(root, "received.tar")
	s := Sandbox{name: "test", environmentDir: root, guest: transferGuest{path: received}}
	agent := filepath.Join(root, "agent")
	t.Setenv("PI_CODING_AGENT_DIR", agent)
	write(t, filepath.Join(agent, "install", "current-version"), "1.2.3")
	write(t, filepath.Join(agent, "auth.json"), "secret")
	write(t, filepath.Join(s.environmentDir, "sync.yaml"), "required_paths: [auth.json]\n")
	if err := s.syncPi(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(received)
	if err != nil {
		t.Fatal(err)
	}
	reader := tar.NewReader(bytes.NewReader(data))
	header, err := reader.Next()
	if err != nil || header.Name != "auth.json" {
		t.Fatalf("received header: %+v, %v", header, err)
	}
	if content, err := io.ReadAll(reader); err != nil || string(content) != "secret" {
		t.Fatalf("received contents: %q, %v", content, err)
	}
	if err := os.Remove(received); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(agent, "addon.node"), "excluded")
	write(t, filepath.Join(s.environmentDir, "sync.yaml"), "required_paths: [auth.json, addon.node]\n")
	if err := s.syncPi(); err == nil {
		t.Fatal("sent archive without required member")
	}
	if _, err := os.Stat(received); !os.IsNotExist(err) {
		t.Fatalf("sent incomplete archive: %v", err)
	}
}
