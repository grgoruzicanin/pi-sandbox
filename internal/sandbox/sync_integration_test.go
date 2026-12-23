//go:build integration && linux

package sandbox

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	"github.com/grgoruzicanin/pi-sandbox/internal/engine"
)

func TestWriteArchiveWithoutHostTools(t *testing.T) {
	root := t.TempDir()
	write(t, root+"/config/settings.json", "secret")
	write(t, root+"/config/run", "#!/bin/sh\n")
	write(t, root+"/config/nested/file with spaces", "data")
	for _, path := range []string{
		"node_modules/pkg/file", ".git/config", "nested/addon.node",
		"library.so", "library.dylib", "program.dll", "program.exe",
		"excluded.so/child",
	} {
		write(t, root+"/config/"+path, "excluded")
	}
	if err := os.Symlink("settings.json", root+"/config/link"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root, root+"/config/directory-link"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	for _, paths := range [][]string{
		nil,
		{"config", "config/node_modules/pkg/file", "config/excluded.so/child"},
	} {
		var archive bytes.Buffer
		plan := syncPlan{paths: paths}
		if err := plan.writeArchive(&archive, root); err != nil {
			t.Fatal(err)
		}
		members := make(map[string]*tar.Header)
		reader := tar.NewReader(&archive)
		for {
			header, err := reader.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if excludedSyncPath(strings.TrimSuffix(header.Name, "/")) {
				t.Fatalf("included excluded path: %s", header.Name)
			}
			members[header.Name] = header
			if header.Name == "config/settings.json" {
				data, err := io.ReadAll(reader)
				if err != nil || string(data) != "secret" {
					t.Fatalf("file contents: %q, %v", data, err)
				}
			}
		}
		if len(paths) == 0 {
			if len(members) != 0 {
				t.Fatal("nonempty archive for empty plan")
			}
			continue
		}
		for _, name := range []string{
			"config/", "config/settings.json", "config/run",
			"config/nested/", "config/nested/file with spaces",
			"config/link", "config/directory-link",
		} {
			if members[name] == nil {
				t.Fatalf("missing archive member: %s", name)
			}
		}
		if header := members["config/link"]; header.Typeflag != tar.TypeSymlink || header.Linkname != "settings.json" {
			t.Fatalf("symlink not preserved: %+v", header)
		}
		if header := members["config/directory-link"]; header.Typeflag != tar.TypeSymlink {
			t.Fatalf("directory symlink followed: %+v", header)
		}
		if members["config/run"].Mode&0100 == 0 {
			t.Fatal("executable mode lost")
		}
	}
}

func TestSyncPaths(t *testing.T) {
	root := t.TempDir()
	agent := root + "/agent"
	version := agent + "/install/current-version"
	write(t, version, "1.0.0+build\n")
	write(t, agent+"/config/1.0.0+build", "")
	if err := os.Symlink(root, agent+"/link"); err != nil {
		t.Fatal(err)
	}
	cfg := syncConfig{Paths: []string{"missing"}, RequiredPaths: []string{"config/{version}"}}
	if plan, err := cfg.plan(agent, "1.0.0+build"); err != nil || len(plan.paths) != 1 || plan.paths[0] != "config/1.0.0+build" {
		t.Fatalf("got %+v, %v", plan, err)
	}
	cfg = syncConfig{Paths: []string{"link/file"}}
	if _, err := cfg.plan(agent, "1.0.0"); err == nil {
		t.Error("accepted intermediate symlink")
	}
	for _, v := range []string{"", ".", "..", "a/b", "a b"} {
		write(t, version, v+"\n")
		if _, err := hostVersion(agent); err == nil {
			t.Errorf("accepted version %q", v)
		}
	}
}

func TestAgentDirConfig(t *testing.T) {
	root := t.TempDir()
	s := Sandbox{home: root}
	t.Setenv("PI_CODING_AGENT_DIR", root)
	file := root + "/sync.yaml"
	write(t, file, "agent_dir: ~/custom agent  # comment\n")
	cfg, err := readSyncConfig(file)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.agentDir(cfg.AgentDir); err != nil || got != root+"/custom agent" {
		t.Fatalf("configured directory: %q, %v", got, err)
	}
}

func TestUnmanagedHost(t *testing.T) {
	root := t.TempDir()
	s := Sandbox{home: root}
	t.Setenv("PI_CODING_AGENT_DIR", "")
	dir, err := s.agentDir("")
	if err != nil || dir != root+"/.pi/agent" {
		t.Fatalf("default: %q, %v", dir, err)
	}
	t.Setenv("PATH", root)
	write(t, root+"/pi", "#!/bin/sh\n[ \"$1\" = --version ] && echo 1.2.3-beta.1\n")
	if got, err := hostVersion(dir); err != nil || got != "1.2.3-beta.1" {
		t.Fatalf("global Pi: %q, %v", got, err)
	}
	t.Setenv("PI_CODING_AGENT_DIR", root)
	dir, err = s.agentDir("")
	if err != nil || dir != root {
		t.Fatalf("environment: %q, %v", dir, err)
	}
}

func initGitPackage(t *testing.T, root string) string {
	t.Helper()
	dir := root + "/git/github.com/user/plugin"
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git: %v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", dir)
	git("-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "pin")
	return git("-C", dir, "rev-parse", "HEAD")
}

func TestGitPins(t *testing.T) {
	root := t.TempDir()
	head := initGitPackage(t, root)
	for _, repo := range []string{
		"git:github.com/user/plugin",
		"https://github.com/user/plugin",
		"https://github.com/user/plugin.git",
		"git:git@github.com:user/plugin",
		"ssh://git@github.com/user/plugin",
	} {
		for _, ref := range []string{"", "/", "@main", "/@main", "@plugin@1.2.3"} {
			if got, err := gitPin(root, repo+ref); err != nil || got != repo+"@"+head {
				t.Errorf("%s: got %q, %v", repo+ref, got, err)
			}
		}
	}
	write(t, root+"/settings.json", `{"packages":["npm:missing"]}`)
	if _, err := packagePins(root, nil); err != nil {
		t.Fatalf("excluded settings: %v", err)
	}
	if _, err := packagePins(root, []string{"settings.json"}); err == nil {
		t.Fatal("silently accepted missing package")
	}
}

// Run the embedded scripts and real tar against a temporary guest tree.
// Run actual guest scripts against an isolated test directory.
type scriptGuest struct{ guest }

func (scriptGuest) WithSecretLock(fn func() error) error { return fn() }

func (scriptGuest) Open(func() error) (bool, error) {
	path := os.Getenv("GUEST")
	_, err := os.Stat(path)
	return os.IsNotExist(err) || os.Getenv("RECREATE") != "", os.MkdirAll(path, 0700)
}
func (scriptGuest) Secret(c engine.Credential) error {
	if c.Variable != "GH_TOKEN" || c.Value != "saved-login" {
		return errors.New("invalid credential")
	}
	return os.WriteFile(os.Getenv("GUEST")+"/secret", nil, 0600)
}
func (scriptGuest) SecretState(variable string) (engine.SecretState, error) {
	data, err := os.ReadFile(os.Getenv("GUEST") + "." + variable)
	if os.IsNotExist(err) {
		return "", nil
	}
	return engine.SecretState(data), err
}
func (scriptGuest) SetSecretPending(variable string, pending bool) error {
	var state engine.SecretState
	if pending {
		state = engine.SecretPending
	}
	return os.WriteFile(os.Getenv("GUEST")+"."+variable, []byte(state), 0600)
}
func (scriptGuest) RemoveSecret(variable string) error {
	if err := os.Remove(os.Getenv("GUEST") + "/secret"); err != nil {
		return err
	}
	return os.WriteFile(os.Getenv("GUEST")+"."+variable, []byte(engine.SecretRemoved), 0600)
}
func (scriptGuest) Run(in io.Reader, out io.Writer, args ...string) error {
	path := os.Getenv("GUEST")
	for i, a := range args {
		if strings.Contains(a, "saved-login") {
			return errors.New("raw credential in guest command")
		}
		if a == guestHome {
			args[i] = path
		} else if strings.HasPrefix(a, "/home/node/") {
			args[i] = path + strings.TrimPrefix(a, "/home/node")
		}
	}
	if in != nil {
		if err := os.WriteFile(path+"/received", nil, 0600); err != nil {
			return err
		}
	}
	if args[0] == "gh" {
		args = []string{"bash", "-ec", `case "$1" in
        api) test -f "$GUEST/secret"; exit "${GH_API_STATUS:-0}" ;;
        auth) [[ $2 == setup-git ]]; touch "$GUEST/git-ready" ;;
        *) exit 99 ;;
      esac`, "bash", args[1], args[2]}
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Env = append(os.Environ(), "HOME="+path)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, os.Stderr
	return cmd.Run()
}

func TestGuestNPMPinVerification(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("requires node")
	}
	root := t.TempDir()
	t.Setenv("REAL_NODE", node)
	t.Setenv("PATH", root+"/bin:"+os.Getenv("PATH"))
	write(t, root+"/bin/pgrep", "#!/bin/sh\nexit 1\n")
	write(t, root+"/bin/curl", "#!/bin/sh\nexit 0\n")
	write(t, root+"/bin/node", `#!/bin/sh
echo node >> "$NODE_CALLS"
exec "$REAL_NODE" "$@"
`)
	write(t, root+"/bin/npm", `#!/bin/bash
set -eu
[[ $1 == ci ]]
mkdir -p node_modules/.bin
cat >node_modules/.bin/pi <<'EOF'
#!/bin/bash
set -eu
case "$1" in
  --version) echo 1.0.0 ;;
  install)
    [[ $2 == npm:* ]] || exit 0
    [[ $2 != "${MISSING_PACKAGE:-}" ]] || exit 0
    spec=${2#npm:}
    dir="$PI_CODING_AGENT_DIR/npm/node_modules/${spec%@*}"
    mkdir -p "$dir"
    if [[ $2 == "${BAD_PACKAGE:-}" ]]; then
      printf '%s' "$BAD_METADATA" > "$dir/package.json"
    else
      printf '{"version":"%s"}' "${spec##*@}" > "$dir/package.json"
    fi ;;
  *) exit 99 ;;
esac
EOF
chmod +x node_modules/.bin/pi
`)
	var archive bytes.Buffer
	if err := tar.NewWriter(&archive).Close(); err != nil {
		t.Fatal(err)
	}
	const first = "npm:@scope/pkg@1.2.3"
	const second = "npm:plain@2.0.0"
	for _, tc := range []struct {
		name, bad, metadata, missing, message string
		sources                               []string
	}{
		{name: "mixed packages", sources: []string{first, "git:github.com/user/plugin@abc", second}},
		{name: "no npm packages", sources: []string{"git:github.com/user/plugin@abc"}},
		{name: "no packages"},
		{name: "first mismatch", sources: []string{first, second}, bad: first,
			metadata: `{"version":"9.0.0"}`, message: "Expected " + first + ", got 9.0.0."},
		{name: "stop at first mismatch", sources: []string{first, second}, bad: first, missing: second,
			metadata: `{"version":"9.0.0"}`, message: "Expected " + first + ", got 9.0.0."},
		{name: "second mismatch", sources: []string{first, second}, bad: second,
			metadata: `{"version":"9.0.0"}`, message: "Expected " + second + ", got 9.0.0."},
		{name: "missing metadata", sources: []string{first}, missing: first, message: "Cannot find module"},
		{name: "malformed metadata", sources: []string{first}, bad: first, metadata: "{", message: "package.json"},
		{name: "missing version", sources: []string{first}, bad: first,
			metadata: `{}`, message: "Expected " + first + ", got undefined."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			guest := t.TempDir()
			calls := guest + "/node-calls"
			t.Setenv("NODE_CALLS", calls)
			t.Setenv("BAD_PACKAGE", tc.bad)
			t.Setenv("BAD_METADATA", tc.metadata)
			t.Setenv("MISSING_PACKAGE", tc.missing)
			write(t, guest+"/agent/previous", "keep")
			args := append([]string{"-c", installScript, "bash", guest, "1.0.0"}, tc.sources...)
			cmd := exec.Command("bash", args...)
			cmd.Stdin = bytes.NewReader(archive.Bytes())
			output, err := cmd.CombinedOutput()
			if tc.message == "" {
				if err != nil {
					t.Fatalf("sync failed: %v\n%s", err, output)
				}
				if _, err := os.Stat(guest + "/agent/previous"); !os.IsNotExist(err) {
					t.Fatalf("previous installation not replaced: %v", err)
				}
			} else {
				if err == nil || !strings.Contains(string(output), tc.message) {
					t.Fatalf("expected failure containing %q, got %v\n%s", tc.message, err, output)
				}
				if data, err := os.ReadFile(guest + "/agent/previous"); err != nil || string(data) != "keep" {
					t.Fatalf("previous installation lost: %q, %v", data, err)
				}
			}
			wantCalls := 0
			for _, source := range tc.sources {
				if strings.HasPrefix(source, "npm:") {
					wantCalls = 1
					break
				}
			}
			data, err := os.ReadFile(calls)
			if err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if got := strings.Count(string(data), "node\n"); got != wantCalls {
				t.Fatalf("Node startups: got %d, want %d", got, wantCalls)
			}
		})
	}
}

func TestPrepare(t *testing.T) {
	root := t.TempDir()
	s := Sandbox{name: "test", project: root, home: root + "/home", environmentDir: root + "/environment", guest: scriptGuest{}}
	host := s.home + "/custom agent"
	guest := root + "/guest"
	node, _ := exec.LookPath("node")
	npm, _ := exec.LookPath("npm")
	t.Setenv("GUEST", guest)
	t.Setenv("PATH", root+"/bin:"+os.Getenv("PATH"))
	t.Setenv("PI_SANDBOX_SYNC_GIT", "0")
	write(t, root+"/bin/gh", "#!/bin/sh\necho saved-login\n")
	write(t, root+"/bin/pgrep", "#!/bin/sh\nexit \"$PGREP_STATUS\"\n")
	write(t, root+"/bin/curl", `#!/bin/bash
set -eu
if [[ $4 == https://pi.dev/api/installer/releases/latest ]]; then
  printf '{"version":"%s"}\n' "${LATEST:-1.10.0}" > "$6"
fi
`)
	write(t, root+"/bin/node", `#!/bin/bash
set -eu
if [[ ${3:-} == */latest.json && -z ${REAL_NODE:-} ]]; then
  echo "${LATEST:-1.10.0}"
  exit
fi
if [[ ${1:-} != -e ]]; then
  exec "$REAL_NODE" "$@"
fi
# Package verification is exercised with real Node in TestGuestNPMPinVerification.
[[ ${3:-} == npm:@scope/pkg@* ]]
`)
	write(t, root+"/bin/npm", `#!/bin/bash
set -eu
if [[ $PWD == */agent/extensions* ]]; then
  exec "$REAL_NPM" "$@"
fi
[[ $1 == ci ]]
mkdir -p node_modules/.bin
cat >node_modules/.bin/pi <<'EOF'
#!/bin/bash
set -eu
case "$1" in
  --version)
    if [[ ${FAIL_VERIFY:-} ]]; then exit 42; fi
    basename "$(dirname "$(dirname "$(dirname "$0")")")" ;;
  install)
    if [[ $2 == git:github.com/* ]]; then test -f "$GUEST/git-ready"; fi
    echo "$2" >> "$PI_CODING_AGENT_DIR/pins" ;;
  *) exit 99 ;;
esac
EOF
chmod +x node_modules/.bin/pi
`)
	t.Setenv("PGREP_STATUS", "1")
	t.Setenv("LATEST", "1.10.0")
	t.Setenv("REAL_NODE", node)
	const agentConfig = "agent_dir: ~/custom agent\n"
	const defaultConfig = agentConfig + "paths: [settings.json, extensions]\n"
	write(t, s.environmentDir+"/sync.yaml", defaultConfig)
	// link/.. resolves to environment, but lexical cleaning selects root instead.
	if err := os.Mkdir(s.environmentDir+"/child", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(s.environmentDir+"/child", root+"/link"); err != nil {
		t.Fatal(err)
	}
	s.environmentDir = root + "/link/.."
	write(t, root+"/sync.yaml", "required_paths: [auth.json]\n")
	// Pi accepts a leading UTF-8 BOM. Pin packages without changing the synced bytes.
	const old = "\uFEFF" + `{"packages":[{"source":"npm:@scope/pkg@^1","skills":[]}]}`
	const updated = `{"packages":["npm:@scope/pkg"]}`
	setVersions := func(pi, pkg string) {
		write(t, host+"/install/current-version", pi+"\n")
		write(t, host+"/npm/node_modules/@scope/pkg/package.json", `{"name":"@scope/pkg","version":"`+pkg+`"}`)
	}
	checkVersions := func(pi, pkg string) {
		t.Helper()
		for file, want := range map[string]string{"install/current-version": pi, "pins": "npm:@scope/pkg@" + pkg} {
			if got, err := os.ReadFile(guest + "/agent/" + file); err != nil || string(got) != want+"\n" {
				t.Fatalf("%s: got %q, %v; want %q", file, got, err, want)
			}
		}
	}
	t.Run("failed standalone install can retry", func(t *testing.T) {
		target := root + "/retry"
		t.Setenv("GUEST", target)
		t.Setenv("LATEST", "1.10.0-beta.1")
		if err := s.prepare(false); err == nil {
			t.Fatal("accepted prerelease")
		}
		t.Setenv("LATEST", "1.10.0")
		t.Setenv("FAIL_VERIFY", "yes")
		if err := s.prepare(false); err == nil {
			t.Fatal("ignored verification failure")
		}
		t.Setenv("FAIL_VERIFY", "")
		if err := s.prepare(false); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(target + "/agent/install/current-version"); err != nil {
			t.Fatal(err)
		}
		if err := s.prepare(false); err == nil || !strings.Contains(err.Error(), "damaged") {
			t.Fatalf("expected broken wrapper error: %v", err)
		}
		if err := os.RemoveAll(target + "/agent/install"); err != nil {
			t.Fatal(err)
		}
		if err := s.prepare(false); err == nil || !strings.Contains(err.Error(), "damaged") {
			t.Fatalf("expected missing install directory error: %v", err)
		}
	})
	t.Run("retry GitHub provisioning after recreation", func(t *testing.T) {
		target := root + "/github-retry"
		t.Setenv("GUEST", target)
		if err := s.prepare(false); err != nil {
			t.Fatal(err)
		}
		local := s
		local.syncGH = true
		t.Setenv("RECREATE", "1")
		t.Setenv("GH_API_STATUS", "42")
		var exit *exec.ExitError
		if err := local.prepare(false); !errors.As(err, &exit) || exit.ExitCode() != 42 {
			t.Fatalf("expected GitHub API failure: %v", err)
		}
		t.Setenv("RECREATE", "")
		if err := s.prepare(false); err != nil {
			t.Fatalf("launch without opt-in retried GitHub setup: %v", err)
		}
		t.Setenv("GH_API_STATUS", "0")
		if err := local.prepare(false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(target + "/git-ready"); err != nil {
			t.Fatalf("retry skipped GitHub setup: %v", err)
		}
		t.Setenv("GH_API_STATUS", "42")
		if err := local.prepare(false); err != nil {
			t.Fatalf("ordinary launch repeated GitHub setup: %v", err)
		}
	})
	for _, initial := range []string{"installed", "missing"} {
		t.Run("remove after failed GitHub verification/"+initial, func(t *testing.T) {
			target := root + "/github-remove-" + initial
			t.Setenv("GUEST", target)
			if initial == "installed" {
				if err := s.prepare(false); err != nil {
					t.Fatal(err)
				}
			}
			local := s
			local.syncGH = true
			t.Setenv("GH_API_STATUS", "42")
			var exit *exec.ExitError
			if err := local.Secret("github", false); !errors.As(err, &exit) || exit.ExitCode() != 42 {
				t.Fatalf("expected GitHub API failure: %v", err)
			}
			if err := local.Secret("github", true); err != nil {
				t.Fatal(err)
			}
			if err := local.prepare(false); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(target + "/secret"); !os.IsNotExist(err) {
				t.Fatalf("expected credential to stay removed: %v", err)
			}
		})
	}
	t.Run("standalone then sync then reuse", func(t *testing.T) {
		target := root + "/standalone"
		t.Setenv("GUEST", target)
		t.Setenv("PI_CODING_AGENT_DIR", "invalid-relative-path")
		local := s
		local.environmentDir = root + "/standalone-environment"
		write(t, local.environmentDir+"/sync.yaml", "broken: [\n")
		write(t, root+"/bin/pi", "#!/bin/sh\ntouch \"$GUEST/host-probed\"\nexit 99\n")
		if err := local.prepare(true); err == nil || !strings.Contains(err.Error(), "sync.yaml") {
			t.Fatalf("expected sync config error: %v", err)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatal("created sandbox on failed sync")
		}
		if err := local.prepare(false); err != nil {
			t.Fatal(err)
		}
		check := func(path, want string) {
			t.Helper()
			if got, err := os.ReadFile(target + "/" + path); err != nil || string(got) != want {
				t.Fatalf("%s: got %q, %v; want %q", path, got, err, want)
			}
		}
		check("agent/install/current-version", "1.10.0\n")
		write(t, target+"/agent/auth.json", "private")
		// Simulate a stale "missing" probe reaching the installer after another launch.
		if err := exec.Command("bash", "-c", installScript, "bash", target).Run(); err == nil {
			t.Fatal("fresh installer replaced an existing installation")
		}
		t.Setenv("RECREATE", "1")
		local.syncGH = true
		if err := local.prepare(false); err != nil {
			t.Fatal(err)
		}
		check("git-ready", "")
		check("agent/auth.json", "private")
		t.Setenv("RECREATE", "")
		local.syncGH = false
		write(t, local.environmentDir+"/sync.yaml", "agent_dir: ~/later\npaths: [settings.json]\n")
		write(t, s.home+"/later/install/current-version", "1.8.0")
		if err := local.prepare(true); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(s.home + "/later"); err != nil {
			t.Fatal(err)
		}
		if err := local.prepare(false); err != nil {
			t.Fatal(err)
		}
		check("agent/install/current-version", "1.8.0\n")
		for _, path := range []string{"host-probed", "agent/auth.json"} {
			if _, err := os.Stat(target + "/" + path); !os.IsNotExist(err) {
				t.Fatalf("unexpected %s", path)
			}
		}
	})
	t.Run("damaged state survives recreation", func(t *testing.T) {
		t.Setenv("RECREATE", "1")
		for _, path := range []string{"agent/auth.json", ".pi-seed.backup/previous/settings.json"} {
			target := t.TempDir()
			t.Setenv("GUEST", target)
			write(t, target+"/"+path, "keep")
			if err := s.prepare(false); err == nil || !strings.Contains(err.Error(), "damaged") {
				t.Fatalf("expected damage error for %s: %v", path, err)
			}
			if got, err := os.ReadFile(target + "/" + path); err != nil || string(got) != "keep" {
				t.Fatalf("lost %s: %v", path, err)
			}
		}
	})
	t.Run("global Pi before first host launch", func(t *testing.T) {
		target := root + "/global-guest"
		t.Setenv("GUEST", target)
		write(t, root+"/bin/pi", "#!/bin/sh\n[ \"$1\" = --version ] && echo 1.2.3\n")
		if err := s.prepare(true); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(target + "/agent/install/current-version"); err != nil || string(got) != "1.2.3\n" {
			t.Fatalf("installed version: %q, %v", got, err)
		}
		if _, err := os.Stat(host); !os.IsNotExist(err) {
			t.Fatalf("expected host agent directory to remain absent, got %v", err)
		}
		write(t, root+"/environment/sync.yaml", agentConfig+"required_paths: [auth.json]\n")
		defer write(t, root+"/environment/sync.yaml", defaultConfig)
		if err := s.prepare(true); err == nil || !strings.Contains(err.Error(), "Missing required sync path") {
			t.Fatalf("expected missing required path, got %v", err)
		}
	})
	setVersions("1.0.0", "1.2.3")
	t.Run("private GitHub package on first launch", func(t *testing.T) {
		private := s
		private.syncGH = true
		t.Setenv("GUEST", root+"/private-guest")
		initGitPackage(t, host)
		write(t, host+"/settings.json", `{"packages":["git:github.com/user/plugin"]}`)
		if err := private.prepare(true); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("local extension dependencies", func(t *testing.T) {
		if node == "" || npm == "" {
			t.Skip("requires node and npm")
		}
		target := root + "/extension-guest"
		t.Setenv("GUEST", target)
		t.Setenv("REAL_NODE", node)
		t.Setenv("REAL_NPM", npm)
		t.Setenv("npm_config_offline", "true")
		t.Setenv("npm_config_cache", root+"/npm-cache")
		local := s
		local.environmentDir = root + "/extension-environment"
		write(t, local.environmentDir+"/sync.yaml", "agent_dir: ~/local\npaths: [extensions]\n")
		write(t, s.home+"/local/install/current-version", "1.0.0\n")
		ext := s.home + "/local/extensions"
		write(t, ext+"/package.json", `{"dependencies":{"shared":"file:./fixtures/shared"}}`)
		write(t, ext+"/fixtures/shared/package.json", `{"name":"shared","version":"1.0.0"}`)
		write(t, ext+"/plugin/index.ts", `import "local-dep"`)
		write(t, ext+"/plugin/package.json", `{"dependencies":{"local-dep":"file:./dep"},"scripts":{"postinstall":"exit 1"}}`)
		write(t, ext+"/plugin/dep/package.json", `{"name":"local-dep","version":"1.0.0"}`)
		lock := ext + "/plugin/package-lock.json"
		write(t, lock, `{"lockfileVersion":3,"packages":{
			"":{"dependencies":{"local-dep":"file:./dep"}},
			"dep":{"name":"local-dep","version":"1.0.0"},
			"node_modules/local-dep":{"resolved":"dep","link":true}
		}}`)
		if err := local.prepare(true); err != nil {
			t.Fatal(err)
		}
		installed := target + "/agent/extensions"
		for _, path := range []string{"/node_modules/shared/package.json", "/plugin/node_modules/local-dep/package.json"} {
			if _, err := os.Stat(installed + path); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Stat(installed + "/package-lock.json"); !os.IsNotExist(err) {
			t.Fatalf("unexpected generated lockfile: %v", err)
		}
		// A stale lock must fail rather than silently updating dependencies.
		write(t, lock, `{"lockfileVersion":3,"packages":{}}`)
		if err := local.prepare(true); err == nil {
			t.Fatal("accepted stale extension lockfile")
		}
		if _, err := os.Stat(installed + "/plugin/node_modules/local-dep/package.json"); err != nil {
			t.Fatalf("previous installation lost: %v", err)
		}
	})
	write(t, host+"/bin/pi", "#!/bin/sh\nexit 99\n")
	write(t, host+"/extensions/node_modules/native/x", "")
	write(t, host+"/extensions/binding.node", "")
	write(t, host+"/settings.json", old)
	write(t, host+"/.hidden", "hidden config")
	write(t, host+"/auth.json", "excluded")
	t.Run("required path excluded from archive", func(t *testing.T) {
		target := root + "/excluded-guest"
		t.Setenv("GUEST", target)
		write(t, s.environmentDir+"/sync.yaml", agentConfig+"required_paths: [extensions, extensions/binding.node]\n")
		if err := s.prepare(true); err == nil || !strings.Contains(err.Error(), "extensions/binding.node") {
			t.Fatalf("expected missing archive entry, got %v", err)
		}
		if _, err := os.Stat(target + "/received"); !os.IsNotExist(err) {
			t.Fatal("sent incomplete archive to guest")
		}
	})
	write(t, s.environmentDir+"/sync.yaml", agentConfig+"required_paths: [settings.json, extensions, .hidden]\n")
	if err := s.prepare(true); err != nil {
		t.Fatal(err)
	}
	checkVersions("1.0.0", "1.2.3")
	if got, err := os.ReadFile(guest + "/agent/.hidden"); err != nil || string(got) != "hidden config" {
		t.Fatalf("hidden config: got %q, %v", got, err)
	}
	for _, path := range []string{"auth.json", "extensions/node_modules", "extensions/binding.node", "npm/node_modules"} {
		if _, err := os.Stat(guest + "/agent/" + path); !os.IsNotExist(err) {
			t.Fatalf("unexpected sync: %s", path)
		}
	}
	write(t, host+"/settings.json", updated)
	setVersions("2.0.0", "2.1.0")
	if err := s.prepare(false); err != nil {
		t.Fatalf("reuse: %v", err)
	}
	expectExit := func(t *testing.T, code int) {
		t.Helper()
		err := s.prepare(true)
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != code {
			t.Fatalf("expected exit %d, got %v", code, err)
		}
	}
	t.Setenv("FAIL_VERIFY", "yes")
	expectExit(t, 42)
	t.Setenv("FAIL_VERIFY", "")
	checkVersions("1.0.0", "1.2.3")
	if data, err := os.ReadFile(guest + "/agent/settings.json"); err != nil || string(data) != old {
		t.Fatalf("rollback: %q, %v", data, err)
	}
	t.Run("concurrent sync", func(t *testing.T) {
		dir, err := os.Open(guest)
		if err != nil {
			t.Fatal(err)
		}
		defer dir.Close()
		if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			t.Fatal(err)
		}
		expectExit(t, 75)
	})
	if err := s.prepare(true); err != nil {
		t.Fatal(err)
	}
	checkVersions("2.0.0", "2.1.0")
	if data, err := os.ReadFile(guest + "/agent/settings.json"); err != nil || string(data) != updated {
		t.Fatalf("replacement: %q, %v", data, err)
	}
	setVersions("1.0.0", "1.2.3")
	if err := s.prepare(true); err != nil {
		t.Fatal(err)
	}
	checkVersions("1.0.0", "1.2.3")
	if err := os.Remove(guest + "/received"); err != nil {
		t.Fatal(err)
	}
	for _, status := range []string{"0", "2"} {
		t.Setenv("PGREP_STATUS", status)
		expectExit(t, 1)
	}
	t.Setenv("PGREP_STATUS", "1")
	if err := syscall.Mkfifo(host+"/extensions/unsupported", 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.prepare(true); err == nil || !strings.Contains(err.Error(), "archive Pi") {
		t.Fatalf("expected archive failure, got %v", err)
	}
	if _, err := os.Stat(guest + "/received"); !os.IsNotExist(err) {
		t.Fatal("sent failed archive to guest")
	}
}
