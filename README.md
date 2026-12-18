# pi-sandbox

Run Pi in a reusable Docker sandbox for each project directory. Edits to the mounted project affect your host files.

## Install

Requires Bash, Git, `tar`, GNU coreutils, Docker Sandboxes (`sbx`), and a managed Pi installation under `~/.pi/agent`.

From this repository, run:

```bash
install -Dm755 pi-sandbox ~/.local/bin/pi-sandbox
install -Dm644 pi-sandbox-kit/spec.yaml "${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/kit/spec.yaml"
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

The bundled kit allows outbound traffic on ports 80 and 443 and SSH to GitHub.

## Environment variables

| Variable | Purpose |
| --- | --- |
| `PI_SANDBOX_SLOT` | Select a separate sandbox for the same directory (default: `main`). |
| `PI_SANDBOX_IMAGE` | Use a local image when creating a sandbox instead of pulling `docker.io/sbx/shell-image:latest`. |
| `PI_SANDBOX_KIT` | Override the kit directory (default: `${XDG_CONFIG_HOME:-$HOME/.config}/pi-sandbox/kit`). |
