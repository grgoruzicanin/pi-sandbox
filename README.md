# pi-sandbox

Run Pi in a reusable Docker sandbox for each project directory on Linux.

> [!WARNING]
> The sandbox mounts your project directory read-write, so edits affect your host files.
> By default, the sandbox receives copies of your saved Pi and MCP credentials,
> and the bundled kit allows outbound TCP connections to any host and port.
> Only use this setup with projects and extensions you trust. Before launching,
> review [Sync configuration](#sync-configuration) and [Network access](#network-access).

## Install

Build the launcher with **Go 1.22 or later**. The binary embeds the guest scripts. Go is not required at runtime.

- `--help`, `--version`, and `--name` need only the binary. All other actions require [Docker Sandboxes (`sbx`)](https://docs.docker.com/sandboxes-cli/install/) with retained local kit volumes.
- Launching Pi, opening a shell, or syncing also requires Git and a managed Pi installation under `~/.pi/agent`. Use the [official Pi installer](https://docs.pi.dev/latest/quickstart) rather than a global npm install.
- Syncs, including the first launch, require host `tar` and enough temporary space for the uncompressed archive. The sandbox runs the copied host installation, so the Pi executable and native plugins must be compatible with the Linux guest.

Tested with Docker Sandboxes (`sbx`) v0.56.0. Check your installed version with `sbx version`.

Clone the repository, then build and install the launcher:

```bash
git clone https://github.com/grgoruzicanin/pi-sandbox.git
cd pi-sandbox
go build -o bin/pi-sandbox ./cmd/pi-sandbox
install -Dm755 bin/pi-sandbox ~/.local/bin/pi-sandbox
```

Install the default kit from the same directory.

> [!WARNING]
> **Upgrading?** These commands overwrite the installed `kit.yaml` and `sync-paths.txt`.
> Back up your changes first, then reapply them before launching or syncing.
> The default `sync-paths.txt` **re-enables copying saved Pi and MCP credentials** if you previously excluded them.

```bash
install -Dm644 pi-sandbox-kit/pi-sandbox-kit.yaml "${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/kit/kit.yaml"
install -Dm644 pi-sandbox-kit/sync-paths.txt "${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/kit/sync-paths.txt"
```

Ensure `~/.local/bin` is on your `PATH`.

## Quick start

From your project root, choose one of these commands:

```bash
cd ~/Projects/my-project

pi-sandbox                 # Launch Pi
pi-sandbox -- --continue   # Continue the latest sandbox session
pi-sandbox --shell         # Open Bash in the sandbox
pi-sandbox --sync-only     # Refresh the sandbox’s Pi setup without launching Pi
```

## Commands

```text
pi-sandbox [--sync] [DIRECTORY] [-- PI_ARGUMENTS...]
pi-sandbox {--name|--sync-only|--shell|--stop} [DIRECTORY]
pi-sandbox --rm [--volumes] [DIRECTORY]
```

`DIRECTORY` defaults to the current directory. For Git projects, use a repository root that contains its Git metadata. The launcher rejects your home directory and its ancestors.

| Command | Action |
| --- | --- |
| `pi-sandbox` | Create or reuse the sandbox and launch Pi. |
| `pi-sandbox --name` | Print the sandbox name without creating it. |
| `pi-sandbox --sync` | Replace the sandbox’s Pi setup from the host, preserve sandbox sessions, and launch Pi. |
| `pi-sandbox --sync-only` | Do the same sync without launching Pi. Create the sandbox if needed. |
| `pi-sandbox --shell` | Create or reuse the sandbox and open Bash. |
| `pi-sandbox --stop` | Stop the sandbox without removing it. |
| `pi-sandbox --rm` | Remove the sandbox and keep its volumes, including Pi sessions. |
| `pi-sandbox --rm --volumes` | Remove the sandbox and permanently delete all its volumes, including Pi sessions. |
| `pi-sandbox -h`, `pi-sandbox --help` | Show help. |
| `pi-sandbox --version` | Print the launcher version. Use `pi-sandbox -- --version` for Pi itself. |

Only the default launch and `--sync` accept Pi arguments. Put `--` before them, with or without a directory: `pi-sandbox -- --continue` or `pi-sandbox --sync ./project -- --help`. For a directory whose name starts with `-`, use `./-name`.

## Sync configuration

On first launch and each sync, the launcher replaces the sandbox’s Pi setup using `sync-paths.txt` beside the selected kit’s `kit.yaml`. The [default list](pi-sandbox-kit/sync-paths.txt) includes Pi, settings, plugins, and **saved Pi and MCP credentials**. Host sessions and project trust decisions stay on the host.

Edit the installed `sync-paths.txt` to add files or comment out entries:

```text
my-plugin/settings.json
# mcp-auth.json
```

Use one path relative to `~/.pi/agent` per line, without a trailing slash. Directories copy in full. Missing paths are skipped unless prefixed with `!`. `{version}` expands to the active Pi version.

Review `mcp.json` for inline secrets even if you exclude `mcp-auth.json`. Close Pi on the host and in the sandbox, then run `pi-sandbox --sync-only` to apply changes.

The launcher unlinks the temporary file before writing credentials and sends the archive only after host `tar` succeeds. Sync uses `flock` inside the sandbox to reject overlapping Pi replacements. It keeps the previous installation until the new `pi --version` succeeds. If replacement or verification fails, sync restores the previous installation. If rollback itself fails, sync prints the recovery directory and leaves it intact. Optional GitHub setup runs separately after verification.

**To restore Pi after an interrupted sync (e.g., a forced shutdown or `SIGKILL`):**

1. Stop Pi and any active sync. Open the sandbox with `sbx exec -it "$(pi-sandbox --name)" bash`.
2. Look for `~/.pi/.pi-seed.*/previous`. If there’s no backup, stop here.
3. Rename `~/.pi/agent` if it exists, then move the backup to `~/.pi/agent`.

## Network access

The bundled kit allows outbound TCP connections to any host and port. This can expose services on your local network. Host and organization policies still apply. UDP requires [separate host configuration](https://docs.docker.com/ai-governance/local/network-rules/#allow-outbound-udp).

## Sessions

The bundled kit stores Pi sessions in a private `sbx` volume at `/home/agent/.pi-sessions`, outside the installation replaced by sync. To rebuild the sandbox without losing history:

```bash
pi-sandbox --stop
pi-sandbox --rm
pi-sandbox
```

On the same machine, launching from the same project path with the same `PI_SANDBOX_SLOT` automatically reattaches the volume. Use `/resume` in Pi to choose a conversation, or `pi-sandbox -- --continue` to continue the latest one. A custom `--session-dir` outside the volume is not preserved.

## Git identity

`sbx` sets the sandbox's Git name and email at creation when both are available on the host. Neither `--sync` nor `--sync-only` changes them. To update the defaults without losing sessions, open `pi-sandbox --shell` and run:

```bash
git config --global user.name "Your Name"
git config --global user.email "you@example.com"
```

Repository-local Git settings take precedence over these defaults.

## GitHub authentication

After running `gh auth login` on the host, run this from the project root:

```bash
PI_SANDBOX_SYNC_GH=1 pi-sandbox --sync-only
```

This requires `gh` on both sides and an `sbx` version supporting `secret set --command --sandbox`. Sync replaces this sandbox’s GitHub secret with a [dynamic host credential](https://docs.docker.com/ai/sandboxes/workflows/authentication/), verifies GitHub API access, and configures Git HTTPS authentication. The host command reads the saved `github.com` login, ignoring `GH_TOKEN` and `GITHUB_TOKEN`. Docker’s proxy uses the real token on the host; the sandbox sees a placeholder. SSH keys and existing remotes are unchanged.

Only enable this for trusted sandboxes: they can act as your GitHub account. The secret persists between launches and Docker caches the token. To remove the sandbox-specific secret, run `sbx secret rm github --sandbox "$(pi-sandbox --name)"` on the host from the project root.

## Environment variables

| Variable | Purpose |
| --- | --- |
| `PI_SANDBOX_SLOT` | Select a separate sandbox for the same directory (default: `main`). |
| `PI_SANDBOX_SYNC_GH` | Set to `1` to configure GitHub proxy authentication on first launch, `--sync`, and `--sync-only` (off by default). |
| `PI_SANDBOX_IMAGE` | Override the kit's base image (default: `docker.io/sbx/shell-image:latest`). The kit builder must be able to access the image. |
| `PI_SANDBOX_KIT` | Override the kit directory (default: `${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/kit`). |

Custom images must provide the `agent` account, Bash, GNU coreutils (including `mktemp` and `mv -T`) or compatible tools, `tar`, `flock`, and `pgrep`. GitHub authentication additionally requires `gh`.

## Tests

Run `go test ./...` and `go vet ./...` from the repository root. The tests use a stand-in for `sbx` and run the embedded guest scripts in temporary directories. They require Git, Bash, `tar`, `flock`, and GNU coreutils, but no Docker sandbox or Pi installation.

## Releases

Build releases with Go 1.24 or later from a clean checkout of a semantic version tag (e.g. `v0.1.0`). Go embeds the version automatically.

## Uninstallation

Removing the launcher leaves the kit, sandboxes, and sessions intact. If you also want to remove sandboxes, do that **before** removing the launcher.

### Sandboxes and volumes (optional)

From each project root, use the same `PI_SANDBOX_SLOT` you used to launch Pi. Stop the sandbox with `pi-sandbox --stop`, then choose **one**:

- `pi-sandbox --rm` removes the sandbox but keeps its volumes and saved sessions.
- `pi-sandbox --rm --volumes` **permanently deletes the sandbox and all its volumes, including saved sessions**. Back up anything you want to keep first.

If you already removed the sandbox but kept its volumes, use `sbx volume ls` to identify them. Only run `sbx volume rm VOLUME_NAME` after confirming which volume you want to delete.

### Installed kit (optional)

Review `kit.yaml` and `sync-paths.txt` in `${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/kit`. Back up any customizations, then delete just those two files if you no longer need them. Leave any separate `PI_SANDBOX_KIT` directory untouched.

### Launcher

```bash
rm ~/.local/bin/pi-sandbox
```

## License

[MIT](LICENSE)
