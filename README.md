# pi-sandbox

Run Pi in a reusable Docker sandbox for each project directory. Edits to the mounted project affect your host files.

## Install

Requires Bash, Git, `tar`, GNU coreutils, Docker Sandboxes (`sbx`) with v3 workload kit support, and a managed Pi installation under `~/.pi/agent`.

From this repository, run:

```bash
install -Dm755 pi-sandbox ~/.local/bin/pi-sandbox
install -Dm644 pi-sandbox-kit/pi-sandbox-kit.yaml "${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/kit/kit.yaml"
```

Ensure `~/.local/bin` is on your `PATH`. Then run `pi-sandbox` from your project root.

## Commands

```text
pi-sandbox [ACTION] [DIRECTORY] [-- PI_ARGUMENTS...]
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
| `pi-sandbox --rm` | Remove the sandbox, including its local sessions. |
| `pi-sandbox -h`, `pi-sandbox --help` | Show help. |

To pass arguments to Pi, specify the directory before `--`, for example `pi-sandbox . -- --help`.

**First launch, `--sync`, and `--sync-only`** copy the host Pi installation, settings, and credentials, but not host sessions. Close host Pi before copying. Both sync commands exit with an error if Pi is running in the target sandbox or if the sandbox cannot check for it using `pgrep`.

The bundled kit allows outbound TCP connections to any host and port. This can expose services on your local network. Host and organization policies still apply. UDP requires [separate host configuration](https://docs.docker.com/ai-governance/local/network-rules/#allow-outbound-udp).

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
