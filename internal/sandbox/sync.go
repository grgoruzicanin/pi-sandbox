package sandbox

import (
	"archive/tar"
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/grgoruzicanin/pi-sandbox/internal/config"
	"go.yaml.in/yaml/v3"
)

var validVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?(\+[a-zA-Z0-9.-]+)?$`)

type syncConfig struct {
	AgentDir      string   `yaml:"agent_dir"`
	Paths         []string `yaml:"paths"`
	RequiredPaths []string `yaml:"required_paths"`
}

func readableFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("Not a regular file: %s", path)
	}
	return nil
}

func readSyncConfig(file string) (*syncConfig, error) {
	data, err := config.ReadOverride(file, defaultSync)
	if err != nil {
		return nil, err
	}
	// Decoding into strings loses explicit nulls, including entire list entries.
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := rejectSyncNulls(&doc); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var cfg *syncConfig
	if err := dec.Decode(&cfg); err != nil && err != io.EOF {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if cfg == nil || dec.Decode(new(yaml.Node)) != io.EOF {
		return nil, fmt.Errorf("%s: expected one YAML mapping", file)
	}
	return cfg, nil
}

func rejectSyncNulls(node *yaml.Node) error {
	if node.ShortTag() == "!!null" {
		return fmt.Errorf("line %d: null is not allowed in sync configuration", node.Line)
	}
	for _, child := range node.Content {
		if err := rejectSyncNulls(child); err != nil {
			return err
		}
	}
	return nil
}

func (s *Sandbox) agentDir(dir string) (string, error) {
	if dir == "" {
		dir = env("PI_CODING_AGENT_DIR", "~/.pi/agent")
	}
	if strings.HasPrefix(dir, "~/") {
		dir = s.home + dir[1:]
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("Expected an absolute Pi agent directory or ~/ path: %s", dir)
	}
	resolved, err := resolve(dir)
	// A global Pi may not have created its agent directory yet. Never let
	// filepath.Join collapse an unresolved ".." into a different sync root.
	if os.IsNotExist(err) && !strings.Contains(filepath.ToSlash(dir)+"/", "/../") {
		return filepath.Clean(dir), nil
	}
	return resolved, err
}

func hostVersion(agent string) (string, error) {
	install := filepath.Join(agent, "install")
	file := filepath.Join(install, "current-version")
	for _, path := range []string{install, file} {
		if err := rejectLink(path); err != nil {
			return "", err
		}
	}
	err := readableFile(file)
	var data []byte
	if os.IsNotExist(err) {
		// Global npm installations have no managed version file.
		cmd := piVersionCommand()
		if errors.Is(cmd.Err, exec.ErrNotFound) {
			return "", errors.New("Host Pi installation not found.\nSynchronization requires Pi to be installed on the host.\nRun 'pi-sandbox' to use a standalone Pi installation instead.")
		}
		cmd.Dir = agent
		if _, statErr := os.Stat(agent); os.IsNotExist(statErr) {
			// Stay outside the project even on a first launch.
			cmd.Dir = filepath.VolumeName(agent) + string(filepath.Separator)
		}
		data, err = cmd.Output()
	} else if err == nil {
		data, err = os.ReadFile(file)
	}
	if err != nil {
		return "", fmt.Errorf("determine host Pi version: %w", err)
	}
	version := strings.TrimSpace(string(data))
	if !validVersion.MatchString(version) {
		return "", errors.New("Invalid host Pi version.")
	}
	return version, nil
}

func missingPath(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

func rejectLink(path string) error {
	info, err := os.Lstat(path)
	if missingPath(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("Refusing to sync through symlink: %s", path)
	}
	return nil
}

type syncPlan struct {
	paths    []string
	required []string
}

func (cfg *syncConfig) plan(agent, version string) (*syncPlan, error) {
	plan := &syncPlan{}
	if err := plan.addPaths(agent, version, cfg.Paths, false); err != nil {
		return nil, err
	}
	if err := plan.addPaths(agent, version, cfg.RequiredPaths, true); err != nil {
		return nil, err
	}
	return plan, nil
}

func (plan *syncPlan) addPaths(agent, version string, entries []string, required bool) error {
	for _, entry := range entries {
		path := strings.ReplaceAll(entry, "{version}", version)
		if path == "." || !fs.ValidPath(path) || !filepath.IsLocal(path) || strings.ContainsAny(path, "\\:\x00") {
			return fmt.Errorf("Invalid sync path: %s", entry)
		}
		parts := strings.Split(path, "/")
		switch parts[0] {
		case "bin", "install", "npm", "git":
			return fmt.Errorf("Sync path conflicts with the sandbox Pi installation: %s", path)
		}
		// Preserve leaf links, but never follow intermediate ones.
		parent := agent
		for _, part := range parts[:len(parts)-1] {
			parent = filepath.Join(parent, part)
			if err := rejectLink(parent); err != nil {
				return err
			}
		}
		full := filepath.Join(agent, path)
		if _, err := os.Stat(full); missingPath(err) {
			if required {
				return fmt.Errorf("Missing required sync path: %s", full)
			}
			continue
		} else if err != nil {
			return err
		}
		plan.paths = append(plan.paths, path)
		if required {
			plan.required = append(plan.required, path)
		}
	}
	return nil
}

// Check required paths against the actual archive, including exclusions.
func (p *syncPlan) verifyArchive(r io.Reader) error {
	missing := make(map[string]bool, len(p.required))
	for _, path := range p.required {
		missing[path] = true
	}
	tr := tar.NewReader(r)
	for len(missing) > 0 {
		h, err := tr.Next()
		if err == io.EOF {
			var paths []string
			for _, path := range p.required {
				if missing[path] {
					paths = append(paths, path)
					delete(missing, path)
				}
			}
			return fmt.Errorf("Missing required sync path in archive: %s", strings.Join(paths, ", "))
		}
		if err != nil {
			return fmt.Errorf("verify Pi archive: %w", err)
		}
		delete(missing, strings.TrimSuffix(h.Name, "/"))
	}
	return nil
}

func excludedSyncPath(path string) bool {
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if excludedSyncComponent(part) {
			return true
		}
	}
	return false
}

func excludedSyncComponent(name string) bool {
	if name == "node_modules" || name == ".git" {
		return true
	}
	for _, suffix := range []string{".node", ".so", ".dylib", ".dll", ".exe"} {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}

func (p *syncPlan) writeArchive(w io.Writer, agent string) error {
	buffer := bufio.NewWriterSize(w, 64*1024)
	tw := tar.NewWriter(buffer)
	for _, path := range p.paths {
		if excludedSyncPath(path) {
			continue
		}
		err := filepath.WalkDir(filepath.Join(agent, path), func(full string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			// The root's ancestors were checked above, and excluded
			// directories are pruned before their children are visited.
			if excludedSyncComponent(entry.Name()) {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			name, err := filepath.Rel(agent, full)
			if err != nil {
				return err
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			var link string
			if info.Mode()&os.ModeSymlink != 0 {
				link, err = os.Readlink(full)
				if err != nil {
					return err
				}
			} else if !info.IsDir() && !info.Mode().IsRegular() {
				return fmt.Errorf("Unsupported sync file: %s", full)
			}
			header, err := tar.FileInfoHeader(info, link)
			if err != nil {
				return err
			}
			header.Name = filepath.ToSlash(name)
			if info.IsDir() {
				header.Name += "/"
			}
			if err := tw.WriteHeader(header); err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return nil
			}
			file, err := os.Open(full)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(tw, file)
			closeErr := file.Close()
			return errors.Join(copyErr, closeErr)
		})
		if err != nil {
			return fmt.Errorf("archive Pi: %w", err)
		}
	}
	if err := errors.Join(tw.Close(), buffer.Flush()); err != nil {
		return fmt.Errorf("archive Pi: %w", err)
	}
	return nil
}

func (s *Sandbox) syncPi() error {
	if err := s.initEnvironment(); err != nil {
		return err
	}
	cfg, err := readSyncConfig(s.environmentDir + filepath.FromSlash("/sync.yaml"))
	if err != nil {
		return err
	}
	agent, err := s.agentDir(cfg.AgentDir)
	if err != nil {
		return err
	}
	version, err := hostVersion(agent)
	if err != nil {
		return err
	}
	plan, err := cfg.plan(agent, version)
	if err != nil {
		return err
	}
	packages, err := packagePins(agent, plan.paths)
	if err != nil {
		return err
	}

	// Complete and verify the archive before sending any credentials to the guest.
	archive, cleanup, err := temporaryArchive()
	if err != nil {
		return err
	}
	defer cleanup()
	if err := plan.writeArchive(archive, agent); err != nil {
		return err
	}
	if err := plan.verifyArchive(io.NewSectionReader(archive, 0, math.MaxInt64)); err != nil {
		return err
	}
	if _, err := archive.Seek(0, 0); err != nil {
		return err
	}
	if _, err := s.open(); err != nil {
		return err
	}
	if err := s.run("bash", "-c", installScript, "bash", guestHome, "--check-idle"); err != nil {
		return err
	}
	// The guest may need GitHub HTTPS credentials to fetch private packages.
	if s.syncGH {
		if err := s.provision("github", provisionExplicit); err != nil {
			return err
		}
	}
	args := []string{"bash", "-c", installScript, "bash", guestHome, version}
	return s.guest.Run(archive, os.Stderr, append(args, packages...)...)
}
