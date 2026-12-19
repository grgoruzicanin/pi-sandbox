#!/usr/bin/env bash
pi="$1/agent/bin/pi"
if [[ -f "$pi" && -x "$pi" ]]; then
  echo installed
elif [[ -e "$pi" || -L "$pi" ]]; then
  echo "Cannot execute $pi in the sandbox." >&2
  exit 1
else
  echo missing
fi
