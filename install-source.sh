#!/usr/bin/env bash
# Fetch the fork's main branch, then hand the terminal to the installer.
set -euo pipefail

as_root=()
if (( EUID != 0 )); then
  as_root=(sudo)
fi

if ! command -v git >/dev/null 2>&1; then
  if ! command -v apt-get >/dev/null 2>&1; then
    printf '%s\n' 'Install Git with your system package manager and rerun this command.' >&2
    exit 1
  fi
  printf '%s\n' 'Preparing Git and CA certificates from the OS package repositories...'
  "${as_root[@]}" apt-get update
  "${as_root[@]}" apt-get install -y --no-install-recommends git ca-certificates
fi

repo=https://github.com/Alfred-1313/BackPack.git
checkout=backpack-source
if [[ -d "$checkout/.git" && ! -L "$checkout" && ! -L "$checkout/.git" ]] &&
   [[ "$(git -C "$checkout" remote get-url origin 2>/dev/null)" == "$repo" ]] &&
   [[ "$(git -C "$checkout" branch --show-current)" == main ]] &&
   status="$(git -C "$checkout" status --porcelain)" && [[ -z "$status" ]]; then
  git -C "$checkout" pull --ff-only origin main
else
  if [[ -e "$checkout" || -L "$checkout" ]]; then
    checkout="$(mktemp -d ./backpack-source.XXXXXX)"
    printf 'Using a fresh checkout in %s.\n' "$checkout"
  fi
  git clone --depth 1 --branch main "$repo" "$checkout"
fi

cd "$checkout"
exec "${as_root[@]}" env BP_BUILD_FROM_SOURCE=1 bash ./install.sh "$@"
