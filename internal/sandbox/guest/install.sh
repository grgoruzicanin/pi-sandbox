#!/usr/bin/env bash
set -eu

check_idle() {
  if pgrep -x pi >/dev/null; then
    echo "Cannot sync: Pi is running in this sandbox. Exit Pi and retry." >&2
    exit 1
  elif [[ $? != 1 ]]; then
    echo "Cannot sync: failed to check for Pi in this sandbox." >&2
    exit 1
  fi
}

if [[ ${2:-} == --check-idle ]]; then
  check_idle
  exit 0
fi

pi_home=$1
agent_dir="$pi_home/agent"
mkdir -p -m 700 "$pi_home"
exec 9<"$pi_home"
flock -n -E 75 9 || {
  status=$?
  if [[ $status == 75 ]]; then
    echo "Another Pi installation or sync is in progress in this sandbox." >&2
  fi
  exit "$status"
}

# Only an explicit sync supplies a version and an archive. Recheck under
# the lock: another installer may have finished since the launcher probed.
shift
requested=${1:-}
if [[ -z $requested ]]; then
  if [[ -L $pi_home || -e $agent_dir || -L $agent_dir ]] || compgen -G "$pi_home/.pi-seed.*" >/dev/null; then
    echo "Refusing to overwrite existing Pi state. Inspect $pi_home and retry." >&2
    exit 1
  fi
fi

# Keep both renames on one filesystem. The paths record which renames
# finished if a signal arrives during replacement.
stage="$(mktemp -d "$pi_home/.pi-seed.XXXXXX")"
replacing=0
rollback() {
  if [[ ! -e "$stage/agent" ]]; then
    mv -T -- "$agent_dir" "$stage/agent" || return 1
  fi
  if [[ -e "$stage/previous" || -L "$stage/previous" ]]; then
    mv -T -- "$stage/previous" "$agent_dir" || return 1
  fi
}
cleanup() {
  trap "" HUP INT TERM
  if (( replacing )) && ! rollback; then
    echo "Pi rollback failed. Recovery files retained at $stage" >&2
    exit 1
  fi
  rm -rf -- "$stage"
}
trap cleanup EXIT
trap "exit 1" HUP INT TERM

releases=https://pi.dev/api/installer/releases
mkdir -m 700 "$stage/agent"
if [[ -z $requested ]]; then
  curl -fsSL --retry 3 "$releases/latest" -o "$stage/latest.json"
  version=$(node -p 'require(process.argv[1]).version' "$stage/latest.json")
  if [[ ! $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "Invalid latest stable Pi release metadata." >&2
    exit 1
  fi
else
  version=$requested
  shift
fi

# The interactive installer always selects latest. Use the same versioned
# release manifests and releases-v1 layout, even when syncing a downgrade.
(
  export PI_CODING_AGENT_DIR="$stage/agent"
  cd "$PI_CODING_AGENT_DIR"
  release="install/releases/$version"
  mkdir -p "$release" bin
  for file in package.json package-lock.json; do
    curl -fsSL --retry 3 "$releases/$version/$file" -o "$release/$file"
  done
  (cd "$release" && npm ci --ignore-scripts --min-release-age=0 --omit=dev --include=optional --no-fund --no-audit)
  printf '%s\n' "$version" > install/current-version
  printf '{"kind":"pi-managed-install","schemaVersion":1,"layout":"releases-v1","entrypoint":{"type":"script","path":"%s/bin/pi"}}\n' \
    "$agent_dir" > install/managed-install.json
  cat > bin/pi <<'EOF'
#!/bin/sh
set -eu
PI_MANAGED_INSTALL_ROOT=$(dirname "$(dirname "$(readlink -f "$0")")")/install
export PI_MANAGED_INSTALL_ROOT
read -r version < "$PI_MANAGED_INSTALL_ROOT/current-version"
exec "$PI_MANAGED_INSTALL_ROOT/releases/$version/node_modules/.bin/pi" "$@"
EOF
  chmod 755 bin/pi
  # Later installs must not loosen the pins of earlier npm packages.
  export npm_config_save_exact=true
  for source in "$@"; do
    bin/pi install "$source"
  done
  npm_sources=()
  for source in "$@"; do
    [[ $source != npm:* ]] || npm_sources+=("$source")
  done
  if (( ${#npm_sources[@]} )); then
    node -e '
      for (const source of process.argv.slice(1)) {
        const spec = source.slice(4);
        const separator = spec.lastIndexOf("@");
        const installed = require("./npm/node_modules/" + spec.slice(0, separator) + "/package.json").version;
        if (String(installed) !== spec.slice(separator + 1)) {
          console.error(`Expected ${source}, got ${installed}.`);
          process.exit(1);
        }
      }
    ' "${npm_sources[@]}"
  fi
  # Discard temporary declarations made by pi install, not the host filters.
  rm -f settings.json
) </dev/null 9<&-

# Only sync supplies an archive on stdin. Apply it after pi install so
# the host settings replace any temporary package declarations.
if [[ -n $requested ]]; then
  tar --no-same-owner -xf - -C "$stage/agent"
fi

# Rebuild shared and per-extension dependencies for the guest platform.
# Match Pi's one-level discovery; never run npm through a directory symlink.
extensions="$stage/agent/extensions"
if [[ -d $extensions && ! -L $extensions ]]; then
  for dir in "$extensions" "$extensions"/*; do
    [[ -d $dir && ! -L $dir && -f $dir/package.json && ! -L $dir/package.json ]] || continue
    (
      cd "$dir"
      needs_deps=$(node -p '
        const pkg = require("./package.json");
        [pkg.dependencies, pkg.optionalDependencies].some(deps => deps && Object.keys(deps).length > 0)
      ')
      [[ $needs_deps == true ]] || exit 0
      echo "Installing dependencies for ${dir#"$stage/agent/"}"
      if [[ -f package-lock.json || -f npm-shrinkwrap.json ]]; then
        args=(ci)
      else
        args=(install --no-package-lock)
      fi
      npm "${args[@]}" --omit=dev --include=optional --ignore-scripts --no-fund --no-audit
    ) </dev/null 9<&-
  done
fi

# Pi may have started while the new installation was being built.
check_idle
replacing=1
if [[ -e "$agent_dir" || -L "$agent_dir" ]]; then
  if [[ -z $requested ]]; then
    echo "Refusing to replace existing Pi state at $agent_dir." >&2
    exit 1
  fi
  mv -T -- "$agent_dir" "$stage/previous"
fi
mv -nT -- "$stage/agent" "$agent_dir"
[[ ! -e $stage/agent ]] || exit 1
actual=$("$agent_dir/bin/pi" --version </dev/null 9<&-)
if [[ $actual != "$version" ]]; then
  echo "Expected Pi $version, got $actual." >&2
  exit 1
fi
echo "Installed Pi $actual"
replacing=0
