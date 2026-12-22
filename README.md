# pi-sandbox

Run Pi Coding Agent in an isolated Docker sandbox for each project directory. No host Pi installation is required. Manage Pi entirely inside the sandbox, or explicitly import your host Pi version, packages and configuration.

> [!WARNING]
> The sandbox mounts your project directory read-write, so edits affect your host files.
> The bundled kit allows outbound TCP connections to any host and port.
> Only use this setup with projects and extensions you trust. Before launching,
> review [Sync configuration](#sync-configuration) and [Network access](#network-access).

## Install

The launcher runs on Linux, macOS, and Windows. The sandbox is always Linux and requires a [supported host and virtualization setup](https://docs.docker.com/sandboxes-cli/install/).

| Host dependency | Required? | Needed for |
| --- | --- | --- |
| Docker Sandboxes (`sbx`) | Required | All commands except help, `version`, and `name`. Must support retained local kit volumes. |
| Git | Required | Launching Pi, opening a shell, and syncing. |
| Pi (managed or on `PATH`) | Optional | Only for `sync` and `--sync`. |
| Go 1.22+ | Build and test only | Building the launcher and running tests. |
| GitHub CLI (`gh`) | Optional | [GitHub authentication](#github-authentication). Also needed in the sandbox if enabled. |

The launcher embeds the guest scripts. Building the launcher and running the default tests do not require a sandbox.

Installation and sync require sandbox access to `pi.dev` and npm. Syncing Git packages also requires access to their remotes.

Tested with Docker Sandboxes (`sbx`) v0.56.0. Check your installed version with `sbx version`.

On Linux or macOS, clone the repository, then build and install the launcher:

```bash
git clone https://github.com/grgoruzicanin/pi-sandbox.git
cd pi-sandbox
go build -o bin/pi-sandbox ./cmd/pi-sandbox
mkdir -p ~/.local/bin
install -m755 bin/pi-sandbox ~/.local/bin/pi-sandbox
```

Install the default kit from the same directory.

```bash
kit="${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/kit"
mkdir -p "$kit"
install -m644 pi-sandbox-kit/pi-sandbox-kit.yaml "$kit/kit.yaml"
install -m644 pi-sandbox-kit/sync-paths.txt pi-sandbox-kit/pi-agent-dir.txt "$kit/"
```

Ensure `~/.local/bin` is on your `PATH`.

On Windows, use PowerShell:

```powershell
git clone https://github.com/grgoruzicanin/pi-sandbox.git
Set-Location pi-sandbox
go build -o bin/pi-sandbox.exe ./cmd/pi-sandbox
$bin = Join-Path $HOME ".local\bin"
New-Item -ItemType Directory -Force $bin | Out-Null
Copy-Item bin/pi-sandbox.exe $bin
$config = if ($env:XDG_CONFIG_HOME) { $env:XDG_CONFIG_HOME } else { Join-Path $HOME ".config" }
$kit = Join-Path $config "pi-sandbox\kit"
New-Item -ItemType Directory -Force $kit | Out-Null
Copy-Item pi-sandbox-kit/pi-sandbox-kit.yaml (Join-Path $kit "kit.yaml")
Copy-Item pi-sandbox-kit/sync-paths.txt, pi-sandbox-kit/pi-agent-dir.txt $kit
```

Add `$HOME\.local\bin` to your user `PATH`. The default kit location is `$HOME\.config\pi-sandbox\kit` on all hosts, unless `XDG_CONFIG_HOME` or `PI_SANDBOX_KIT` overrides it. On Windows, `HOME` here means your user profile directory.

## Quick start

From your project root, choose how to start:

```bash
cd ~/Projects/my-project

pi-sandbox                         # Start with a clean Pi installation
# Or, instead:
pi-sandbox --sync                  # Import the host setup and launch Pi
```

The first `pi-sandbox` or `pi-sandbox shell` installs the latest stable Pi release inside the sandbox. Sign in, configure providers and customize settings there. Ordinary launches reuse the installation without checking host Pi, importing files or upgrading Pi.

## Managing Pi

```bash
pi-sandbox                         # Launch the existing installation
pi-sandbox -- --continue           # Continue the latest sandbox session
pi-sandbox -- install npm:some-extension
pi-sandbox -- install git:github.com/user/package
pi-sandbox shell                   # Open Bash in the sandbox
pi-sandbox sync                    # Replace the setup from the host without launching Pi
```

Sync is a one-time import, not a link. You can import later, continue managing Pi independently, or uninstall host Pi after syncing.

> [!WARNING]
> `sync` and `--sync` replace the sandbox's Pi installation, configuration, packages and saved credentials, **not** just the files selected for import. The default [sync configuration](#sync-configuration) excludes credentials, so expect to sign in again. Pi may be upgraded or downgraded. Sessions are preserved.

## Commands

```text
pi-sandbox [run] [--sync] [DIRECTORY] [-- ARG...]
pi-sandbox name [DIRECTORY]
pi-sandbox sync [DIRECTORY]
pi-sandbox shell [DIRECTORY]
pi-sandbox stop [DIRECTORY]
pi-sandbox rm [--volumes] [-f | --force] [DIRECTORY]
pi-sandbox sbx [ARG...]
pi-sandbox help [COMMAND]
pi-sandbox version
```

`DIRECTORY` defaults to the current directory. For Git projects, use a repository root that contains its Git metadata. The launcher rejects your home directory and its ancestors.

| Command | Action |
| --- | --- |
| `pi-sandbox`, `pi-sandbox run` | Create or reuse the sandbox and launch Pi. |
| `pi-sandbox name` | Print the sandbox name without creating it. |
| `pi-sandbox --sync` | Replace the sandbox’s Pi setup from the host, preserve sandbox sessions, and launch Pi. |
| `pi-sandbox sync` | Do the same sync without launching Pi. Create the sandbox if needed. |
| `pi-sandbox shell` | Create or reuse the sandbox and open Bash. |
| `pi-sandbox stop` | Stop the sandbox without removing it. |
| `pi-sandbox rm` | Remove the sandbox but retain Pi, packages, configuration, credentials and sessions. |
| `pi-sandbox rm --volumes` | Remove the sandbox and permanently delete all saved sandbox state. |
| `pi-sandbox sbx` | Run `sbx` directly, passing all remaining arguments unchanged. |
| `pi-sandbox help`, `pi-sandbox -h`, `pi-sandbox --help` | Show help. Use `pi-sandbox help rm` or `pi-sandbox rm -h` for command help. |
| `pi-sandbox version`, `pi-sandbox --version` | Print the launcher version. Use `pi-sandbox sbx version` for Docker Sandboxes or `pi-sandbox -- --version` for Pi. |

`rm --volumes` asks for separate confirmation before deleting retained volumes. If you decline that prompt, the sandbox has already been removed but the volumes remain. Add `-f` or `--force` to skip all removal prompts and allow removal of a sandbox in use. **Force alone does not delete retained volumes.**

When launching Pi, put `--` after any launcher options and directory. Everything that follows goes directly to Pi. For example, `pi-sandbox --sync ./project -- -c` and `pi-sandbox run --sync ./project -- -c` are equivalent.

If a directory name matches a subcommand or starts with `-`, prefix it with `./`. For example, `pi-sandbox stop` stops the current sandbox, while `pi-sandbox ./stop` launches Pi in the `stop` directory.

## Sync configuration

Only `sync` and `--sync` read host Pi. They install the host's exact Pi version, including downgrades, and replace rather than merge the sandbox setup even if versions match. With `settings.json` enabled, sync also matches user-level npm package versions and Git commits. Failed syncs never fall back to a clean install.

Standalone creation needs only `kit.yaml`. Both files below are ignored outside explicit sync:

- `pi-agent-dir.txt` (optional) — host Pi directory (default: `PI_CODING_AGENT_DIR` or `~/.pi/agent`). Use an absolute host path (including a drive or UNC path on Windows) or `~/…`.
- [`sync-paths.txt`](pi-sandbox-kit/sync-paths.txt) (required for sync) — files to copy. Host sessions and project trust decisions stay on the host by default.

Add or comment out paths relative to the Pi directory:

```text
my-plugin/settings.json
#auth.json
#models.json
#mcp.json
#mcp-auth.json
#trust.json
```

The bundled kit excludes `auth.json` (Pi credentials), `models.json` (custom model providers), `mcp.json` (user-level MCP server configuration), `mcp-auth.json` (MCP credentials), and `trust.json` (saved project trust decisions) by default. To sync a file, remove its leading `#`. Review `models.json` and `mcp.json` for inline secrets and host-specific commands before enabling them.

**OAuth credentials:** Leave `auth.json` and `mcp-auth.json` excluded and sign in separately in the sandbox. If you sync these files, the host and sandbox can share the same OAuth refresh token. When a provider rotates that token during a refresh, the other environment’s copy can become invalid, requiring you to sign in again. This risk does not apply to static API keys.

Use one path per line without a trailing slash. Prefix required paths with `!`. `{version}` expands to the host Pi version. The top-level `bin`, `install`, `npm`, and `git` directories are reserved for the sandbox.

Sync manifest paths use `/` separators on every platform, including Windows. Host symlinks are preserved, not converted to guest paths; absolute links must make sense inside the Linux sandbox.

Sync excludes `node_modules`, `.git`, `*.node`, `*.so`, `*.dylib`, `*.dll`, and `*.exe` from all synced resources, not just extensions. If an exclusion matches a path marked as required (`!`), sync fails.

For local extensions, declare runtime dependencies in `extensions/package.json` (shared) or `extensions/<name>/package.json`. The sandbox runs `npm ci` with a `package-lock.json` or `npm-shrinkwrap.json`, otherwise `npm install` without creating a lockfile. It skips dev dependencies and lifecycle scripts, so dependencies that require install scripts may need additional setup.

Close Pi on the host and in the sandbox, then run `pi-sandbox sync` to apply changes.

Sync replaces the sandbox’s Pi agent directory, including any credentials you saved there. With the default kit, you may need to sign in again after each sync.

Sync rejects overlapping runs and restores the previous installation if replacement fails. If rollback fails, sync prints the recovery directory. If Pi is missing but configuration or recovery files remain, normal launch stops instead of overwriting them. Use `sbx exec` below to investigate, even after recreating the sandbox.

**To restore Pi after an interrupted sync (e.g., a forced shutdown or `SIGKILL`):**

1. Stop Pi and any active sync. Open the sandbox with `sbx exec -it "$(pi-sandbox name)" bash`.
2. Look for `~/.pi/.pi-seed.*/previous`. If there’s no backup, stop here.
3. Rename `~/.pi/agent` if it exists, then move the backup to `~/.pi/agent`.

## Network access

The bundled kit allows outbound TCP connections to any host and port. This can expose services on your local network. Host and organization policies still apply. UDP requires [separate host configuration](https://docs.docker.com/ai-governance/local/network-rules/#allow-outbound-udp).

## Persistent state

The bundled kit uses two private `sbx` volumes (mode `0700`). `/home/agent/.pi` holds the managed installation, configuration, credentials, packages and recovery files. `/home/agent/.pi-sessions` keeps sessions outside the directory replaced by sync. Stopping or removing the sandbox **retains sensitive data** in these volumes.

```bash
pi-sandbox stop                    # Stop without removing anything
pi-sandbox rm                      # Remove the sandbox, retain Pi and sessions
pi-sandbox                         # Recreate with retained state

# To reset instead:
pi-sandbox rm --volumes            # Permanently delete all sandbox state
pi-sandbox                         # Install a fresh Pi
```

On the same machine, launching from the same project path with the same `PI_SANDBOX_SLOT` automatically reattaches both volumes. Use `/resume` in Pi to choose a conversation, or `pi-sandbox -- --continue` to continue the latest one. Files outside the volumes, including custom session directories elsewhere in the guest filesystem, do not survive removal. Changing the base image or Node.js runtime can break native dependencies; use a compatible image or rebuild affected packages inside the sandbox.

## Git identity

`sbx` sets the sandbox's Git name and email at creation when both are available on the host. Syncing does not change them. To update the defaults without losing sessions, open `pi-sandbox shell` and run:

```bash
git config --global user.name "Your Name"
git config --global user.email "you@example.com"
```

Repository-local Git settings take precedence over these defaults.

## GitHub authentication

After running `gh auth login` on the host, enable GitHub access when creating or recreating a sandbox, even without host Pi:

```bash
PI_SANDBOX_SYNC_GH=1 pi-sandbox
```

The same option works during explicit Pi sync. If GitHub setup fails, launch again with `PI_SANDBOX_SYNC_GH=1` to retry it. After setup succeeds, ordinary launches do not refresh GitHub access. In PowerShell, set `$env:PI_SANDBOX_SYNC_GH = "1"` before running `pi-sandbox`. Use `$env:NAME = "value"` for the other environment variables below as well.

This requires `gh` on both sides and an `sbx` version supporting `secret set --command --sandbox`. Provisioning replaces this sandbox’s GitHub secret with a [dynamic host credential](https://docs.docker.com/ai/sandboxes/workflows/authentication/), verifies GitHub API access, and configures Git HTTPS authentication. The host command reads the saved `github.com` login, ignoring `GH_TOKEN` and `GITHUB_TOKEN`. Docker’s proxy uses the real token on the host; the sandbox sees a placeholder. SSH keys and existing remotes are unchanged.

Only enable this for trusted sandboxes: they can act as your GitHub account. The secret persists between launches and Docker caches the token. To remove the sandbox-specific secret, run `sbx secret rm github --sandbox "$(pi-sandbox name)"` on the host from the project root.

## Environment variables

| Variable | Purpose |
| --- | --- |
| `PI_SANDBOX_SLOT` | Select a separate sandbox for the same directory (default: `main`). |
| `PI_SANDBOX_SYNC_GH` | Set to `1` to configure GitHub proxy authentication on initialization, recreation and explicit sync (off by default). |
| `PI_SANDBOX_IMAGE` | Override the kit's base image (default: `docker.io/sbx/shell-image:latest`). The kit builder must be able to access the image. |
| `PI_SANDBOX_KIT` | Override the kit directory (default: `${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/kit`). |

The kit adds Node.js 24 and npm. Custom base images must be compatible with the Debian Node.js binaries and provide the `agent` account, Bash, GNU coreutils (including `mktemp` and `mv -T`) or compatible tools, `curl`, Git, `tar`, `flock`, and `pgrep`. GitHub authentication additionally requires `gh`.

## Tests

Run the portable tests and static checks from the repository root:

```text
go test ./...
go vet ./...
```

These require **Go 1.22+ and Git** on Linux, macOS, or Windows. Command stand-ins are native Go executables. Symlink-specific tests skip when the host does not permit creating symlinks; enable Windows Developer Mode or use an account with the appropriate privilege to exercise them.

The Linux guest-script integration tests are separate:

```text
go test -tags=integration ./...
```

Run this suite on Linux with Git, Bash, `tar`, `flock`, and GNU coreutils. Node.js and npm are needed for the local-extension dependency test, which otherwise skips. Network installers and `sbx` are simulated; no Docker sandbox or Pi installation is needed.

GitHub Actions runs the portable tests and vet on Linux, macOS, and Windows with Go 1.22 and the current stable Go release. A separate Linux job runs the integration suite with Node.js 24.

## Releases

Build releases with Go 1.24 or later from a clean checkout of a semantic version tag (e.g. `v0.1.0`). Go embeds the version automatically.

## Uninstallation

Removing the launcher leaves the kit, sandboxes, credentials and other persistent state intact. If you also want to remove sandboxes, do that **before** removing the launcher.

### Sandboxes and volumes (optional)

From each project root, use the same `PI_SANDBOX_SLOT` you used to launch Pi. Stop the sandbox with `pi-sandbox stop`, then choose **one**:

- `pi-sandbox rm` removes the sandbox but keeps its volumes, including credentials and sessions.
- `pi-sandbox rm --volumes` **permanently deletes the sandbox and all its volumes, including credentials, configuration, packages and sessions**. Back up anything you want to keep first.

If you already removed the sandbox but kept its volumes, use `sbx volume ls` to identify them. Only run `sbx volume rm VOLUME_NAME` after confirming which volume you want to delete.

### Installed kit (optional)

Review `kit.yaml`, `sync-paths.txt`, and `pi-agent-dir.txt` in `${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/kit`. Back up any customizations, then delete just those files if you no longer need them. Leave any separate `PI_SANDBOX_KIT` directory untouched.

### Launcher

```bash
rm ~/.local/bin/pi-sandbox
```

In PowerShell:

```powershell
Remove-Item "$HOME\.local\bin\pi-sandbox.exe"
```

## License

[MIT](LICENSE)
