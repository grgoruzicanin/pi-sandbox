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
mkdir -p "$pi_home"
exec 9<"$pi_home"
flock -n -E 75 9 || {
  status=$?
  if [[ $status == 75 ]]; then
    echo "Cannot sync: another sync is in progress in this sandbox." >&2
  fi
  exit "$status"
}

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

tar --no-same-owner -xf - -C "$stage"
test -f "$stage/agent/bin/pi"
test -x "$stage/agent/bin/pi"
chmod 700 "$stage/agent"

# Pi may have started while the host copy was streaming.
check_idle
replacing=1
if [[ -e "$agent_dir" || -L "$agent_dir" ]]; then
  mv -T -- "$agent_dir" "$stage/previous"
fi
mv -T -- "$stage/agent" "$agent_dir"
"$agent_dir/bin/pi" --version </dev/null 9<&-
replacing=0
