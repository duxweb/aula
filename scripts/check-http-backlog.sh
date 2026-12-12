#!/usr/bin/env bash
# Read the ceiling in the listener's network namespace without changing it.
set -eu

target=${1-1024}
if [[ $# -gt 1 || ! $target =~ ^[1-9][0-9]{0,8}$ ]]; then
  echo "Usage: $0 [positive-burst-size]" >&2
  exit 2
fi

case "$(uname -s)" in
  Darwin) key=kern.ipc.somaxconn ;;
  Linux) key=net.core.somaxconn ;;
  *) echo "Inspect the TCP listen queue limit manually on this platform." >&2; exit 2 ;;
esac

if ! limit=$(sysctl -n "$key") || [[ ! $limit =~ ^[0-9]+$ ]]; then
  echo "Could not read $key. Check the listener host or container." >&2
  exit 2
fi
echo "$key=$limit, target burst=$target, open file limit=$(ulimit -n)"
if (( limit < target )); then
  echo "The listen queue ceiling is below the burst size. Review $key and restart listeners after tuning." >&2
  exit 1
fi
