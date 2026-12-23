// Package engine owns local Microsandbox resources. It knows nothing about
// agent installation, package formats, or credential providers.
package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/grgoruzicanin/pi-sandbox/internal/config"
	msb "github.com/superradcompany/microsandbox/sdk/go"
	"go.yaml.in/yaml/v3"
)

type Volume struct {
	Name, Path string
	QuotaMiB   uint32
}

type Machine struct {
	Name, Project, ConfigFile string
	DefaultConfig             []byte
	InitConfig                func() error
	Volumes                   []Volume
	Env                       map[string]string
	vm                        *msb.Sandbox
}

type environment struct {
	Image   string            `yaml:"image"`
	Workdir string            `yaml:"workdir"`
	Build   string            `yaml:"build"`
	Scripts map[string]string `yaml:"scripts"`
	Init    msb.InitConfig    `yaml:"init"`
	Env     map[string]string `yaml:"env"`
	CPUs    uint8             `yaml:"cpus"`
	Memory  uint32            `yaml:"memory_mib"`
}

func (m *Machine) config() (environment, error) {
	cfg := environment{Workdir: "/workspace"}
	if m.InitConfig != nil {
		if err := m.InitConfig(); err != nil {
			return cfg, err
		}
	}
	data, err := config.ReadOverride(m.ConfigFile, m.DefaultConfig)
	if err != nil {
		return cfg, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("%s: %w", m.ConfigFile, err)
	}
	if dec.Decode(new(yaml.Node)) != io.EOF {
		return cfg, errors.New("expected one sandbox YAML document")
	}
	if image := os.Getenv("PI_SANDBOX_IMAGE"); image != "" {
		cfg.Image = image
	}
	if cfg.Image == "" {
		return cfg, errors.New("sandbox image is required")
	}
	if dir := os.Getenv("PI_SANDBOX_WORKDIR"); dir != "" {
		cfg.Workdir = dir
	}
	// Guest paths use Linux semantics regardless of the host OS.
	cfg.Workdir = path.Clean(cfg.Workdir)
	if !path.IsAbs(cfg.Workdir) || cfg.Workdir == "/" || strings.ContainsRune(cfg.Workdir, 0) {
		return cfg, errors.New("workdir must be an absolute guest path other than /")
	}
	for _, v := range m.Volumes {
		if strings.HasPrefix(cfg.Workdir+"/", v.Path+"/") || strings.HasPrefix(v.Path+"/", cfg.Workdir+"/") {
			return cfg, fmt.Errorf("workdir %q overlaps sandbox volume %q", cfg.Workdir, v.Path)
		}
	}
	if _, ok := cfg.Scripts["sandbox-build"]; ok {
		return cfg, errors.New("sandbox-build is reserved for the creation script")
	}
	if cfg.Init.Cmd == "" && (len(cfg.Init.Args) > 0 || len(cfg.Init.Env) > 0) {
		return cfg, errors.New("init.cmd is required with init.args or init.env")
	}
	return cfg, nil
}

func idleTimeout() (time.Duration, error) {
	s := os.Getenv("PI_SANDBOX_IDLE_TIMEOUT")
	if s == "" {
		return 5 * time.Minute, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d < 0 || d%time.Second != 0 {
		return 0, fmt.Errorf("PI_SANDBOX_IDLE_TIMEOUT must be a nonnegative whole-second duration (e.g. 5m or 0)")
	}
	return d, nil
}

func (m *Machine) options(cfg environment) ([]msb.SandboxOption, error) {
	idle, err := idleTimeout()
	if err != nil {
		return nil, err
	}
	owner := &msb.MountOwner{UID: 1000, GID: 1000}
	mounts := map[string]msb.MountConfig{
		cfg.Workdir: msb.Mount.Bind(m.Project, msb.MountOptions{Owner: owner, HostPermissions: msb.HostPermissionsMirror}),
	}
	for _, v := range m.Volumes {
		mounts[v.Path] = msb.Mount.NamedWith(v.Name, msb.MountOptions{Owner: owner}, msb.NamedVolumeOptions{Mode: msb.NamedVolumeEnsureExists, QuotaMiB: v.QuotaMiB})
	}
	opts := []msb.SandboxOption{
		msb.WithImage(cfg.Image), msb.WithDetached(), msb.WithIdleTimeout(idle),
		msb.WithMounts(mounts), msb.WithWorkdir(cfg.Workdir), msb.WithUser("1000"),
		msb.WithEnv(m.Env), msb.WithEnv(cfg.Env), msb.WithScripts(cfg.Scripts),
	}
	if cfg.Build != "" {
		opts = append(opts, msb.WithScripts(map[string]string{"sandbox-build": "#!/bin/sh\nset -eu\n" + cfg.Build}))
	}
	if cfg.CPUs != 0 {
		opts = append(opts, msb.WithCPUs(cfg.CPUs))
	}
	if cfg.Memory != 0 {
		opts = append(opts, msb.WithMemory(cfg.Memory))
	}
	if cfg.Init.Cmd != "" {
		opts = append(opts, msb.WithInit(cfg.Init))
	}
	return opts, nil
}

// The OS releases this lock even when the launcher is killed. Keep the file
// in place so waiters and new arrivals always lock the same inode.
func (m *Machine) lock() (*flock.Flock, error) {
	root, err := StorageRoot()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	lock := flock.New(filepath.Join(root, m.Name+".lock"))
	if err := lock.Lock(); err != nil {
		return nil, err
	}
	return lock, nil
}

const (
	initLabel = "pi-sandbox-initialization"
	built     = "built"
	ready     = "ready"
)

func checkBuilt(labels map[string]string) error {
	if labels[initLabel] != built && labels[initLabel] != ready {
		return errors.New("sandbox initialization incomplete; run 'pi-sandbox remove --force' for this project and slot, then launch again (volumes are retained)")
	}
	return nil
}

// Open returns true to the launcher that completes initialization. Unlike the
// build, initialize must be safe to retry after partial success.
func (m *Machine) Open(initialize func() error) (bool, error) {
	lock, err := m.lock()
	if err != nil {
		return false, err
	}
	defer lock.Unlock()
	c, err := local()
	if err != nil {
		return false, err
	}
	ctx := context.Background()
	vm, err := c.Sandboxes().Get(ctx, m.Name)
	if err == nil {
		m.vm = vm
		cfg, err := vm.Config(ctx)
		if err != nil {
			return false, err
		}
		if err := checkBuilt(cfg.Spec.Labels); err != nil {
			return false, err
		}
		if err := vm.EnsureRunning(ctx); err != nil {
			return false, err
		}
		if err := vm.Detach(ctx); err != nil {
			return false, err
		}
		if cfg.Spec.Labels[initLabel] == ready {
			return false, nil
		}
		return m.finishInit(ctx, initialize)
	}
	if !msb.IsKind(err, msb.ErrSandboxNotFound) {
		return false, err
	}
	cfg, err := m.config()
	if err != nil {
		return false, err
	}
	opts, err := m.options(cfg)
	if err != nil {
		return false, err
	}
	vm, err = c.Sandboxes().Create(ctx, m.Name, opts...)
	if err != nil {
		return false, err
	}
	m.vm = vm
	if cfg.Build != "" {
		err = m.stream(nil, os.Stderr, []string{"/bin/sh", "/.msb/scripts/sandbox-build"}, false,
			msb.WithExecUser("0"), msb.WithExecCwd("/"),
			msb.WithExecEnv(map[string]string{"HOME": "/root", "PATH": "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}))
		if err != nil {
			return false, errors.Join(fmt.Errorf("guest build: %w", err), vm.Destroy(ctx, msb.WithDestroyForce()))
		}
	}
	// Checkpoint the non-repeatable build on the VM, not a retained volume.
	if _, err := vm.Modify(ctx, msb.ModifyOptions{Labels: map[string]string{initLabel: built}}); err != nil {
		return false, errors.Join(fmt.Errorf("record sandbox build: %w", err), vm.Destroy(ctx, msb.WithDestroyForce()))
	}
	return m.finishInit(ctx, initialize)
}

func (m *Machine) finishInit(ctx context.Context, initialize func() error) (bool, error) {
	if err := initialize(); err != nil {
		return false, err
	}
	if _, err := m.vm.Modify(ctx, msb.ModifyOptions{Labels: map[string]string{initLabel: ready}}); err != nil {
		return false, fmt.Errorf("record sandbox initialization: %w", err)
	}
	return true, nil
}

func (m *Machine) Close() {
	if m.vm != nil {
		m.vm.Close()
		m.vm = nil
	}
}

func (m *Machine) Stop() error {
	c, err := local()
	if err != nil {
		return err
	}
	vm, err := c.Sandboxes().Get(context.Background(), m.Name)
	if err != nil {
		return err
	}
	defer vm.Close()
	return vm.Stop(context.Background())
}

func (m *Machine) Remove(force bool) error {
	lock, err := m.lock()
	if err != nil {
		return err
	}
	defer lock.Unlock()
	c, err := local()
	if err != nil {
		return err
	}
	ctx := context.Background()
	vm, err := c.Sandboxes().Get(ctx, m.Name)
	if err != nil {
		return err
	}
	defer vm.Close()
	if force {
		return vm.Destroy(ctx, msb.WithDestroyForce())
	}
	return vm.Destroy(ctx)
}

func RemoveVolume(name string) error {
	c, err := local()
	if err != nil {
		return err
	}
	return c.Volumes().Remove(context.Background(), name)
}

func ListVolumes(out io.Writer) error {
	c, err := local()
	if err != nil {
		return err
	}
	ctx := context.Background()
	list, err := c.Volumes().List(ctx)
	if err != nil {
		return err
	}
	for _, v := range list {
		if !v.IsDefault() {
			fmt.Fprintln(out, v.Name())
		}
	}
	return nil
}

type Credential struct {
	Variable string
	Hosts    []string
	Value    string
}

// Provisioning state is host-controlled and scoped to the VM, not its
// retained volumes. Never store credential values in labels.
type SecretState string

const (
	SecretPending SecretState = "pending"
	SecretRemoved SecretState = "removed"
)

func secretLabel(variable string) string { return "pi-sandbox-secret-" + variable }

// WithSecretLock serializes the entire credential operation with other
// launchers and VM replacement. Open must be called outside this lock.
func (m *Machine) WithSecretLock(fn func() error) error {
	lock, err := m.lock()
	if err != nil {
		return err
	}
	defer lock.Unlock()
	return fn()
}

func (m *Machine) SecretState(variable string) (SecretState, error) {
	cfg, err := m.vm.Config(context.Background())
	if err != nil {
		return "", err
	}
	return SecretState(cfg.Spec.Labels[secretLabel(variable)]), nil
}

func (m *Machine) SetSecretPending(variable string, pending bool) error {
	key := secretLabel(variable)
	opts := msb.ModifyOptions{LabelsRemove: []string{key}}
	if pending {
		opts = msb.ModifyOptions{Labels: map[string]string{key: string(SecretPending)}}
	}
	_, err := m.vm.Modify(context.Background(), opts)
	return err
}

func (m *Machine) RemoveSecret(variable string) error {
	c, err := local()
	if err != nil {
		return err
	}
	ctx := context.Background()
	vm, err := c.Sandboxes().Get(ctx, m.Name)
	if err != nil {
		return err
	}
	defer vm.Close()
	_, err = vm.Modify(ctx, msb.ModifyOptions{
		SecretsRemove: []string{variable},
		Labels:        map[string]string{secretLabel(variable): string(SecretRemoved)},
	})
	return err
}

// Secret uses the local SDK's managed secret store. The runtime injects
// placeholders, including for Git's Basic authentication, never the value.
func (m *Machine) Secret(secret Credential) error {
	ctx := context.Background()
	requireTLS := true
	_, err := m.vm.Modify(ctx, msb.ModifyOptions{
		Policy: msb.ModificationPolicyRestart,
		Secrets: map[string]msb.SecretModifySpec{
			secret.Variable: {Value: secret.Value, AllowedHosts: secret.Hosts, RequireTLSIdentity: &requireTLS,
				Substitution: &msb.SecretSubstitution{HeaderFields: []string{"authorization"}}},
		},
	})
	if err != nil {
		return err
	}
	if err := m.vm.EnsureRunning(ctx); err != nil {
		return err
	}
	return m.vm.Detach(ctx)
}
