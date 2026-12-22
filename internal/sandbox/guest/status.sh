#!/usr/bin/env bash
set -eu
# GitHub credentials belong to this sandbox, not the retained Pi volume.
pending="$HOME/.pi-sandbox-github-pending"
case ${2:-} in
  --begin-github) mkdir -p -- "$pending"; exit ;;
  --finish-github) rmdir -- "$pending"; exit ;;
esac

home=$1
agent="$home/agent"
pi="$agent/bin/pi"
install="$agent/install"
valid_pi() {
  [[ -f $pi && -x $pi ]] || return 1
  # A managed wrapper can still be executable after its release was lost.
  local version target
  [[ -f $install/current-version ]] || return 1
  version=$(<"$install/current-version") || return 1
  [[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+[-+.a-zA-Z0-9]*$ ]] || return 1
  target="$install/releases/$version/node_modules/.bin/pi"
  [[ -f $target && -x $target ]]
}

shopt -s nullglob
recovery=("$home"/.pi-seed.*)
if [[ -L $home || -L $agent || ( -e $home && ( ! -d $home || ! -r $home || ! -x $home ) ) ]]; then
  echo damaged
elif valid_pi; then
  if [[ -d $pending ]]; then
    echo installed-github-pending
  else
    echo installed
  fi
elif [[ -e $agent || ${#recovery[@]} != 0 ]]; then
  echo damaged
else
  echo missing
fi
