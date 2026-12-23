package sandbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Pin installed packages, not the ranges or moving refs in settings. The
// original settings (including resource filters) replace Pi's generated ones.
func packagePins(agent string, paths []string) ([]string, error) {
	if !slices.Contains(paths, "settings.json") {
		return nil, nil
	}
	file := filepath.Join(agent, "settings.json")
	if err := rejectLink(file); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var settings struct{ Packages []json.RawMessage }
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\uFEFF")), &settings); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	var pins []string
	for i, entry := range settings.Packages {
		var source string
		if err := json.Unmarshal(entry, &source); err != nil {
			var pkg struct{ Source string }
			if err := json.Unmarshal(entry, &pkg); err != nil {
				return nil, fmt.Errorf("%s: %w", file, err)
			}
			source = pkg.Source
		}
		var pin string
		switch {
		case strings.HasPrefix(source, "npm:"):
			pin, err = npmPin(agent, source[4:])
		case strings.HasPrefix(source, "git:"), strings.HasPrefix(source, "https://"),
			strings.HasPrefix(source, "http://"), strings.HasPrefix(source, "ssh://"):
			pin, err = gitPin(agent, source)
		default:
			// Local paths are not managed by Pi.
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s packages[%d]: %w", file, i, err)
		}
		pins = append(pins, pin)
	}
	return pins, nil
}

var npmSource = regexp.MustCompile(`^((?:@[\w.-]+/)?[\w.-]+)(?:@.*)?$`)

func npmPin(agent, source string) (string, error) {
	match := npmSource.FindStringSubmatch(source)
	if match == nil || !fs.ValidPath(match[1]) || match[1] == "." {
		return "", fmt.Errorf("invalid npm package name")
	}
	name := match[1]
	dir := filepath.Join(agent, "npm", "node_modules", name)
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return "", err
	}
	var pkg struct{ Name, Version string }
	if err := json.Unmarshal(data, &pkg); err != nil {
		return "", err
	}
	if pkg.Name != name || !validVersion.MatchString(pkg.Version) {
		return "", fmt.Errorf("invalid installed package metadata in %s", dir)
	}
	return "npm:" + name + "@" + pkg.Version, nil
}

var commitID = regexp.MustCompile(`^[a-f0-9]{40}([a-f0-9]{24})?$`)

func gitPin(agent, source string) (string, error) {
	repo, _, _ := strings.Cut(source, "#")
	raw := strings.TrimPrefix(repo, "git:")
	if strings.HasPrefix(raw, "git@") {
		raw = "ssh://" + strings.Replace(raw, ":", "/", 1)
	} else if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.RawQuery != "" {
		return "", fmt.Errorf("invalid Git URL")
	}
	// Pins are passed as process arguments. Never put URL credentials there.
	if _, password := u.User.Password(); password || (u.User != nil && u.Scheme != "ssh") {
		return "", fmt.Errorf("Git package URL must not contain credentials")
	}
	// Pi splits on the first literal @ in the path, not the SSH user
	// separator or a later @ in a tag such as plugin@1.2.3.
	_, authorityAndPath, _ := strings.Cut(raw, "://")
	_, rawPath, _ := strings.Cut(authorityAndPath, "/")
	if base, ref, ok := strings.Cut(rawPath, "@"); ok {
		repo = strings.TrimSuffix(repo, "@"+ref)
		u.Path, err = url.PathUnescape("/" + base)
		if err != nil {
			return "", err
		}
	}
	// Normalize the repository before stripping .git for the local checkout.
	if base, ok := strings.CutSuffix(repo, "/"); ok {
		repo = base
		u.Path = strings.TrimSuffix(u.Path, "/")
	}
	path := u.Hostname() + strings.TrimSuffix(u.Path, ".git")
	if !fs.ValidPath(path) || !filepath.IsLocal(path) || strings.ContainsAny(path, "\\:\x00") || u.Path == "" {
		return "", fmt.Errorf("invalid Git package path")
	}
	dir := filepath.Join(agent, "git", path)
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return "", err
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "HEAD").Output()
	if errors.Is(err, exec.ErrNotFound) {
		return "", fmt.Errorf("host Git is required to pin synced Git packages")
	}
	commit := strings.TrimSpace(string(out))
	if err != nil || !commitID.MatchString(commit) {
		return "", fmt.Errorf("cannot determine HEAD of %s", dir)
	}
	return repo + "@" + commit, nil
}
