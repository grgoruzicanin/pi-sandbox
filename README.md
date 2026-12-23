# pi-sandbox

Run [Pi Coding Agent](https://pi.dev) in a persistent Linux microVM per project. Start with a clean Pi installation or import your host Pi setup. The launcher uses the [Microsandbox Go SDK](https://github.com/superradcompany/microsandbox) locally.

> [!WARNING]
> The selected directory is mounted **read-write** at `/workspace` by default. Guest edits, including changes to `.git` and executable files, affect the host. The guest has outbound network access. Only mount files and provide credentials you trust the agent and its tools to use.

## Install

Download the executable for your platform and `checksums.sha256` from [GitHub Releases](https://github.com/grgoruzicanin/pi-sandbox/releases). Until a release is published, use the [distribution build](#building-and-testing) from a source checkout or GitHub source archive.

| Host | Executable | Requirements |
| --- | --- | --- |
| Linux x86-64 / ARM64 | `pi-sandbox-linux-amd64` / `pi-sandbox-linux-arm64` | glibc, virtualization enabled, read/write access to `/dev/kvm` |
| macOS Apple Silicon | `pi-sandbox-darwin-arm64` | Hypervisor.framework |
| Windows 11 x86-64 / ARM64 | `pi-sandbox-windows-amd64.exe` / `pi-sandbox-windows-arm64.exe` | Windows Hypervisor Platform enabled; Windows support is in preview |

Verify the SHA-256 digest against the matching line in `checksums.sha256`. On Linux or macOS, for example:

```sh
file=pi-sandbox-linux-amd64  # change for your platform
shasum -a 256 "$file"        # or: sha256sum "$file"
mkdir -p "$HOME/.local/bin"
install -m 755 "$file" "$HOME/.local/bin/pi-sandbox"
```

In PowerShell:

```powershell
$file = "pi-sandbox-windows-amd64.exe"
Get-FileHash $file -Algorithm SHA256
New-Item -ItemType Directory -Force "$HOME\.local\bin"
Copy-Item $file "$HOME\.local\bin\pi-sandbox.exe"
```

Add that `bin` directory to your `PATH`. No separate runtime, container engine, host Node.js or configuration files are required. The executable extracts its verified runtime on first use. Creating a guest still needs network access to the OCI registry and guest package repositories. Installing Pi uses `pi.dev` and npm.

Optional host tools:

- **Git** imports your name and email if available. It's required only to resolve installed Git package commits when syncing Pi settings that reference them.
- **Pi** is needed only for `sync` or `--sync`.
- **GitHub CLI (`gh`)** is needed only to provision or refresh a saved GitHub login.
- **Go and a C compiler** are for building and testing, not running the distribution.

## Quick start

```sh
cd ~/Projects/my-project
pi-sandbox                         # Install the latest stable Pi and launch it
pi-sandbox shell                   # Open Bash with Pi available
pi-sandbox exec -- git status      # Run a command without checking or installing Pi
```

To start with your host setup instead, run `pi-sandbox --sync`. You can also import it later.

> [!WARNING]
> **Exit Pi before syncing.** `sync` and `--sync` replace the entire guest Pi installation, configuration, packages and saved Pi credentials, even if the versions match. Pi may be upgraded or downgraded. Sessions are preserved, but the [default sync configuration](#sync-configuration) excludes credentials, so expect to sign in again.

## Managing Pi

Manage Pi independently in each sandbox. Sync is a one-time copy: you can uninstall host Pi afterward unless you plan to sync again. Ordinary launches neither check host Pi nor upgrade guest Pi.

```sh
pi-sandbox -- install npm:some-extension
pi-sandbox -- install git:github.com/user/package
pi-sandbox -- --continue           # Continue the latest session
pi-sandbox sync                    # Import host Pi without launching it
```

To choose an earlier conversation, launch Pi and enter `/resume`.

## Commands

| Command | What it does |
| --- | --- |
| `run` (default) | Launch Pi, installing it if missing. Add `--sync` to import host Pi first. |
| `name` | Print the stable sandbox name without creating a VM. |
| `sync` | Replace guest Pi from the host without launching it. |
| `shell` | Prepare Pi and open Bash. |
| `exec` | Create or start the VM as needed and run a command without preparing Pi. |
| `stop` | Shut down the VM without deleting it. |
| `remove` | Delete the VM, keeping both volumes unless you specify `--volumes`. |
| `volumes` | List named volumes, including those retained after VM removal. |
| `volume rm` | Permanently delete one named volume. |
| `secret set github` | Provision or refresh GitHub access for this VM. |
| `secret remove github` | Remove GitHub access and cancel pending retries. |
| `help` | Show general or command-specific help. |
| `version` | Print the launcher version. |

<details>
<summary>Full command syntax</summary>

```text
pi-sandbox [run] [--sync] [DIRECTORY] [-- ARG...]
pi-sandbox name [DIRECTORY]
pi-sandbox sync [DIRECTORY]
pi-sandbox shell [DIRECTORY]
pi-sandbox exec [DIRECTORY] -- COMMAND [ARG...]
pi-sandbox stop [DIRECTORY]
pi-sandbox remove [--volumes] [-f | --force] [DIRECTORY]
pi-sandbox volumes
pi-sandbox volume rm [-f | --force] NAME
pi-sandbox secret set|remove github [DIRECTORY]
pi-sandbox help [COMMAND]
pi-sandbox version
```

</details>

`DIRECTORY` defaults to the current directory. Prefix command names and paths beginning with `-` with `./` (for example, `./stop` or `./-project`). Use the repository root if you need Git metadata: the launcher never widens the mount to reach an external Git directory. It rejects your home directory, its ancestors and private launcher state.

`run` passes everything after `--` to Pi. These commands are equivalent: both sync first, then continue the latest session in `./project`.

```sh
pi-sandbox --sync ./project -- -c
pi-sandbox run --sync ./project -- -c
```

Use `pi-sandbox -- --version` for the guest Pi version. Interactive terminals use native PTY attachment. Piped commands stream stdin, stdout and stderr separately and propagate the guest exit code.

## Idle shutdown and persistent state

The VM stays running after you exit Pi. Microsandbox stops it after **five minutes of inactivity** by default. Attached Pi, shell and exec sessions keep it active, even when silent or waiting for input. Background processes alone do not. Set `PI_SANDBOX_IDLE_TIMEOUT=30m` to change the timeout or `PI_SANDBOX_IDLE_TIMEOUT=0` to disable it. Durations must be nonnegative whole seconds, for example `90s` or `1h`. The policy is saved at creation.

`stop` shuts down the VM without deleting it. Launching again starts it. Each canonical project path and `PI_SANDBOX_SLOT` (default `main`) gets its own VM and two named volumes:

| Volume suffix | Guest path | Contents |
| --- | --- | --- |
| `-agent` | `/home/node/.pi` | Pi installation, configuration, credentials, packages and recovery files (4 GiB quota) |
| `-sessions` | `/home/node/.pi-sessions` | Conversations, outside the installation replaced by sync (2 GiB quota) |

From the same project directory and slot, stop the VM if it’s running:

```sh
pi-sandbox stop
```

Choose what the next `pi-sandbox` launch should do:

| Goal | Run before launching | Result |
| --- | --- | --- |
| Restart | Nothing else | Start the same VM with its existing configuration. |
| Recreate | `pi-sandbox remove` | Apply the new `sandbox.yaml`, image or idle timeout. Reattach both volumes, **keeping Pi, credentials, packages and sessions**. |
| Reset | `pi-sandbox remove --volumes` | Permanently delete both volumes and start fresh. |

Removing a VM discards guest files outside the volumes, including custom session directories elsewhere in the VM. It does not delete the host project. A different image or Node.js runtime may require rebuilding native extensions.

`remove --volumes` asks separately before deleting the volumes. Declining the second prompt leaves the VM removed but keeps its volumes. `--force` skips prompts and allows removal of a running VM; it does not imply `--volumes`. To delete retained volumes later, inspect `pi-sandbox volumes` and use `pi-sandbox volume rm NAME` for each one.

## Network access

The launcher uses [Microsandbox’s default public network policy](https://github.com/superradcompany/microsandbox/blob/v0.8.7/docs/security/network.mdx). The guest can reach public internet addresses and use gateway DNS. The policy blocks private LAN addresses, host services and cloud metadata endpoints. `localhost` refers to the guest. The launcher publishes no guest ports to the host.

Public access is not limited to Pi or package registries. Guest tools can send workspace contents and readable credentials to external services.

## Environment variables

Set these on the host before running `pi-sandbox`.

| Variable | Default | Effect |
| --- | --- | --- |
| `PI_SANDBOX_SLOT` | `main` | Select a separate VM and pair of volumes for the same project. |
| `PI_SANDBOX_ENVIRONMENT` | `${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/environments/default` | Path to the environment directory containing `sandbox.yaml` and `sync.yaml`. |
| `PI_SANDBOX_IMAGE` | `docker.io/library/node:24-bookworm-slim` (bundled) | Override `image` in `sandbox.yaml` at VM creation. The configured build still runs. |
| `PI_SANDBOX_WORKDIR` | `/workspace` | Override `workdir` in `sandbox.yaml` at VM creation. Sets both the guest mount point and starting directory. |
| `PI_SANDBOX_IDLE_TIMEOUT` | `5m` | Set the idle timeout at VM creation (e.g. `90s`, `1h`, or `0` to disable). |
| `PI_SANDBOX_SYNC_GIT` | On | Set to `0` to skip importing the host Git name and email at VM creation. |
| `PI_SANDBOX_SYNC_GH` | Off | Set to `1` for [GitHub setup](#github-authentication) on VM creation (including `exec`), first Pi install, pending retries and explicit sync. |
| `PI_CODING_AGENT_DIR` | `~/.pi/agent` | Choose the host Pi directory for sync unless `sync.yaml` specifies `agent_dir`. |
| `MSB_SECRET_STORE` | OS credential store | Set to `file` to store credentials in **unencrypted** host files. |

## Sandbox environments

When creating a VM or syncing Pi, `pi-sandbox` fills in missing environment files from the executable. The default environment is:

```text
~/.config/pi-sandbox/environments/default/
├── sandbox.yaml
└── sync.yaml
```

Edit these files in place. Existing files are never overwritten, even on upgrades. Delete either file to restore its bundled default the next time you create a VM or sync Pi.

- [sandbox.yaml](internal/sandbox/environments/default/sandbox.yaml) defines the VM image and build. [Recreate the VM](#idle-shutdown-and-persistent-state) to apply changes.
- [sync.yaml](internal/sandbox/environments/default/sync.yaml) selects host files to copy. Changes take effect on the next sync.

Both files reject unknown fields. Use only trusted environments: `sandbox.yaml` can run code. Set `PI_SANDBOX_ENVIRONMENT` to the path of another environment directory. Missing files there are also created automatically. Selecting another environment does not change the project’s slot or create a separate VM.

Set `workdir: /src` in `sandbox.yaml` to mount the selected host directory at `/src` and start guest sessions there. Use an absolute Linux path on every host, including Windows. The path cannot be `/` or overlap the Pi data volumes. On macOS or Linux, use `PI_SANDBOX_WORKDIR="$PWD" pi-sandbox` to match the current host path when creating a VM.

> [!WARNING]
> The host project is mounted **read-write** before the build runs as root. Choose a dedicated workdir outside guest system directories and paths modified by initialization scripts. For example, setting `workdir` or `PI_SANDBOX_WORKDIR` to `/var/lib/apt/lists` lets the default build’s cleanup command delete host project files.

The default image is `docker.io/library/node:24-bookworm-slim`. `PI_SANDBOX_IMAGE` overrides only `image`; the configured build still runs. For a custom environment, edit `sandbox.yaml` or use a prepared OCI image:

```yaml
image: ghcr.io/example/my-pi-image:1
cpus: 2
memory_mib: 4096
env:
  EDITOR: vim
build: |
  apt-get update
  apt-get install -y --no-install-recommends vim
scripts:
  check: |
    #!/bin/sh
    npm test
# Optional native PID 1 configuration, for images with an init system:
# init:
#   cmd: /sbin/init
#   args: []
#   env: {}
```

`scripts` are native Microsandbox scripts available at `/.msb/scripts/` and on `PATH`. `build` is a one-time shell script run as root inside a new guest (`/bin/sh`, `set -eu`, working directory `/`). It runs after boot, before Git identity and Pi setup. Omit it for an already provisioned image. `sandbox-build` is reserved for it. `init` selects the guest's PID 1 **at boot**, not a post-build command. The init executable must already exist in the image; `cmd: auto` selects native auto-detection.

Concurrent launches for the same project and slot wait for the build to finish. If an interruption leaves an incomplete VM, run `pi-sandbox remove --force` in that project with the same slot, then launch again. This keeps both Pi volumes but discards the VM's other files.

Provide a writable `/home/node` for UID/GID 1000, Node.js 24 and npm, Bash, CA certificates, curl, Git, GNU tar and coreutils, `flock` and `pgrep`. GitHub provisioning also needs guest `gh`. The default build provides these tools. Normal guest sessions run as UID 1000 in the configured workdir.

## Sync configuration

`sync` and `--sync` use the host's exact Pi version and, when `settings.json` is selected, pin installed user-level npm versions and Git commits. Git packages need network access to their remotes. Failed syncs do not fall back to a clean install.

```yaml
# agent_dir: ~/.pi/agent
paths:
  - settings.json
  - extensions
required_paths:
  - my-plugin/settings.json
```

- `agent_dir` defaults to `PI_CODING_AGENT_DIR` or `~/.pi/agent`. Use an absolute host path or `~/…`.
- `paths` selects optional files and directories. `required_paths` fails sync if an entry is missing or excluded from the archive.
- Use relative `/`-separated paths on every platform, without trailing slashes. `{version}` expands to the host Pi version. Top-level `bin`, `install`, `npm` and `git` are reserved. Symlinks are preserved; their targets must make sense in Linux.
- Sync excludes `node_modules`, `.git`, `*.node`, `*.so`, `*.dylib`, `*.dll` and `*.exe`.

**Local extensions.** Declare runtime dependencies in `extensions/package.json` (shared) or `extensions/<name>/package.json`. The guest runs `npm ci` with `package-lock.json` or `npm-shrinkwrap.json`, otherwise `npm install --no-package-lock`. It skips dev dependencies and lifecycle scripts. Packages requiring install scripts may need manual setup.

### Sensitive files

The [default selection](internal/sandbox/environments/default/sync.yaml) excludes:

- `auth.json` and `mcp-auth.json` — Pi and MCP credentials, respectively.
- `models.json` and `mcp.json` — custom model providers and user-level MCP servers. Check for inline secrets and host-specific commands before including them.
- `trust.json` — saved project trust decisions.

Sign in separately when using OAuth. If the host and guest share a refresh token, rotation in one environment can invalidate the other’s copy. Static API keys do not have this rotation issue, but copying them still gives guest tools access.

### Recovering a failed sync

Sync rejects overlapping installations and attempts to roll back a failed replacement. Ordinary launches refuse to overwrite a damaged or incomplete installation. If rollback fails:

1. Exit Pi and make sure no sync is running.
2. Run `pi-sandbox exec -- bash` to bypass Pi checks.
3. Inspect `~/.pi` with `ls -la ~/.pi` and look for a backup under `~/.pi/.pi-seed.*/previous`.
4. If you have identified a good backup, rename any existing `~/.pi/agent` to an unused name, then move the chosen `previous` directory to `~/.pi/agent`. Never overwrite your only copy.
5. Exit Bash and run `pi-sandbox` to verify the installation.

## Git identity

On creation, when Git is available, the launcher reads the host's effective `user.name` and `user.email` in the selected directory and sets the available values as guest Git defaults. If a guest write fails, the next launch retries Git setup without repeating the build. Set `PI_SANDBOX_SYNC_GIT=0` to opt out. Project-local settings take precedence. Sync does not refresh identity. To refresh manually from the project directory:

```sh
pi-sandbox exec -- git config --global user.name "$(git config --get user.name)"
pi-sandbox exec -- git config --global user.email "$(git config --get user.email)"
```

## GitHub authentication

Sign in with GitHub CLI **on the host** first. For an existing project, grant or refresh access explicitly:

```sh
gh auth login --hostname github.com
pi-sandbox secret set github
```

Alternatively, enable setup on first launch or before syncing private packages:

```sh
PI_SANDBOX_SYNC_GH=1 pi-sandbox           # First launch
PI_SANDBOX_SYNC_GH=1 pi-sandbox --sync    # Or import host Pi and launch
```

In PowerShell:

```powershell
$env:PI_SANDBOX_SYNC_GH = "1"
pi-sandbox                              # Or: pi-sandbox --sync
Remove-Item Env:PI_SANDBOX_SYNC_GH
```

Host `gh auth token --hostname github.com` reads your saved login, ignoring `GH_TOKEN` and `GITHUB_TOKEN` overrides. The launcher verifies API access in the guest and configures Git HTTPS via `gh auth setup-git`. SSH keys and remotes are unchanged. Adding a credential can restart the VM; finish active work first.

- **Provision:** With `PI_SANDBOX_SYNC_GH=1`, `run` and `shell` provision on VM creation or when Pi is missing. `exec` provisions only when it creates the VM, even though it skips Pi installation.
- **Retry:** If setup fails, fix the cause and rerun `run` or `shell` with the variable enabled. They retry pending setup even if Pi is already installed. You can also use `pi-sandbox secret set github` directly.
- **Refresh:** Ordinary launches do not rotate credentials. After changing your host login, run `pi-sandbox secret set github`. An explicit `sync` or `--sync` with the variable enabled also reads the login again.
- **Remove:** `pi-sandbox secret remove github` removes this VM’s credential and cancels retries without revoking the host login. Ordinary launches respect removal. Unsetting the variable alone does not remove access, but keeps sync or VM recreation from granting it again.

Microsandbox stores the credential on the host. The guest receives a `GH_TOKEN` **placeholder**, not the token. Substitution is limited to the Authorization header over verified TLS to `api.github.com` and `github.com`, including Git Basic authentication. **Guest tools can still act as your GitHub account.**

The SDK uses the OS credential store by default. On a headless host without a keyring service, use `MSB_SECRET_STORE=file` consistently to use owner-private **unencrypted** host files instead. Never put host tokens in guest environment configuration, project files or Pi sync paths.

## Building and testing

Use Go 1.22+ with CGO enabled and a native C compiler. The test suite also uses Git. From the repository root:

```sh
go build -o bin/pi-sandbox ./cmd/pi-sandbox     # Development
go test ./...
go vet ./...

go run ./cmd/bundle                            # Fetch and verify the native pair
go test -tags bundled ./...
go build -trimpath -tags bundled -o bin/pi-sandbox ./cmd/pi-sandbox
```

Use an `.exe` output name on Windows. The SDK and runtime are pinned to **v0.8.7**. Development builds use the SDK's `EnsureRuntime` for automatic provisioning. The distribution tool downloads the matching executable and firmware from the upstream GitHub release and checks both against [pinned SHA-256 digests](internal/release/assets.go). The `bundled` build embeds those files alongside the SDK's FFI library. It verifies and atomically extracts the pair on first use, repairs damaged cache files from embedded bytes and fails closed on verification errors. It never downloads a runtime.

Runtime files live in `~/.pi-sandbox/runtime/v<version>/<os>-<arch>/`. SDK state, sandboxes, images and volumes use the independent `~/.pi-sandbox/state/` directory. Updating the executable does not select a new sandbox database. To upgrade Microsandbox, update the Go SDK and matching core pin, review and replace the platform digests, then test both build modes.

### Test suites

**Portable** — `go test ./...` runs on Linux, macOS and Windows with the toolchain above and Git. No VM is required. Symlink tests skip without permission (Windows may need Developer Mode). Platform and filesystem-specific cases run only where applicable.

**Linux guest scripts** — `go test -tags integration ./...` also needs Bash, GNU tar, `flock` and GNU coreutils. Network installers are simulated; no VM or host Pi is required. npm pin verification skips without Node.js, and the extension dependency test skips without Node.js or npm. CI uses Node.js 24.

**Live Linux VM** — Requires read/write KVM access, OCI registry access and assets from `go run ./cmd/bundle`. The test exercises guest execution, idle shutdown, volume retention and credential placeholders. Missing VM prerequisites cause failures, not skips.

```sh
go test -timeout 8m -tags 'bundled live' ./internal/engine -run '^TestLive$'
```

## Releases

Pushing a semantic version tag triggers the [release workflow](.github/workflows/release.yml). It tests and builds native bundled executables, generates SHA-256 checksums and prepares a draft for manual review. It does not publish automatically.

## Uninstallation

Before removing the launcher, stop your VMs. Run `pi-sandbox remove --volumes` for each project and slot whose data you want to delete. Inspect `pi-sandbox volumes` for any retained sensitive data.

To undo the installation above, remove the launcher and, optionally, your YAML files. Check the environment directory first if you customized it.

**Linux and macOS**

```sh
rm "$HOME/.local/bin/pi-sandbox"
# Optional:
environment="${PI_SANDBOX_ENVIRONMENT:-${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/environments/default}"
rm -i "$environment/sandbox.yaml" "$environment/sync.yaml"
```

**Windows (PowerShell)**

```powershell
Remove-Item "$HOME\.local\bin\pi-sandbox.exe"
# Optional:
$environment = "$HOME\.config\pi-sandbox\environments\default"
if ($env:XDG_CONFIG_HOME) { $environment = "$env:XDG_CONFIG_HOME\pi-sandbox\environments\default" }
if ($env:PI_SANDBOX_ENVIRONMENT) { $environment = $env:PI_SANDBOX_ENVIRONMENT }
Remove-Item -LiteralPath "$environment\sandbox.yaml", "$environment\sync.yaml" -Confirm
```

You can delete `~/.pi-sandbox/runtime` after stopping all VMs. Do not delete `~/.pi-sandbox/state` unless you intend to lose all saved sandboxes and volumes.

## License

[MIT](LICENSE). Microsandbox is distributed under [Apache-2.0](https://github.com/superradcompany/microsandbox/blob/v0.8.7/LICENSE).
