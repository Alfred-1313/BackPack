#!/usr/bin/env bash
# Fetch main for the installer and an available source-build fallback.
set -euo pipefail

as_root=()
if (( EUID != 0 )); then
  as_root=(sudo)
fi

prepare_checkout() {
  local output status
  if output=$("$@" 2>&1); then return 0; else status=$?; fi
  printf 'BackPack setup could not complete this step.\n%s\n' "$output" >&2
  return "$status"
}

if ! command -v git >/dev/null 2>&1; then
  if ! command -v apt-get >/dev/null 2>&1; then
    printf '%s\n' 'Install Git with your system package manager and rerun this command.' >&2
    exit 1
  fi
  printf '%s\n' 'Preparing Git and CA certificates from the OS package repositories...'
  prepare_checkout "${as_root[@]}" apt-get update
  prepare_checkout "${as_root[@]}" apt-get install -y --no-install-recommends git ca-certificates
fi

repo=https://github.com/Alfred-1313/BackPack.git
checkout=backpack-source
if [[ -d "$checkout/.git" && ! -L "$checkout" && ! -L "$checkout/.git" ]] &&
   [[ "$(git -C "$checkout" remote get-url origin 2>/dev/null)" == "$repo" ]] &&
   [[ "$(git -C "$checkout" branch --show-current)" == main ]] &&
   status="$(git -C "$checkout" status --porcelain)" && [[ -z "$status" ]]; then
  prepare_checkout git -C "$checkout" pull --ff-only --quiet origin main
else
  if [[ -e "$checkout" || -L "$checkout" ]]; then
    checkout="$(mktemp -d ./backpack-source.XXXXXX)"
    printf 'Using a fresh checkout in %s.\n' "$checkout"
  fi
  prepare_checkout git clone --quiet --depth 1 --branch main "$repo" "$checkout"
fi

cd "$checkout"
install_env=("BP_BUILD_FROM_SOURCE=${BP_BUILD_FROM_SOURCE:-0}")
for name in BP_HELPERS BP_HELPERS_ONLY BP_INSTALL_RESUME NO_COLOR; do
  [[ ! -v "$name" ]] || install_env+=("$name=${!name}")
done
exec "${as_root[@]}" env "${install_env[@]}" bash ./install.sh "$@"
