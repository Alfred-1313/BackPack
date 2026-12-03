#!/usr/bin/env bash
# Fetch main for the installer and an available source-build fallback.
set -euo pipefail

as_root=()
if (( EUID != 0 )); then
  as_root=(sudo)
fi

bootstrap_interactive=0
bootstrap_accent= bootstrap_reset=
if [[ -t 2 && $# -eq 0 ]]; then
  bootstrap_interactive=1
  if [[ "${TERM:-dumb}" != dumb && -z "${NO_COLOR:-}" ]]; then
    bootstrap_accent=$'\e[1;36m'
    bootstrap_reset=$'\e[0m'
  fi
  printf '\n  %sBackPack / Preparing installer%s\n' "$bootstrap_accent" "$bootstrap_reset" >&2
fi

prepare_checkout() {
  local step="$1" output status
  shift
  if (( bootstrap_interactive )); then printf '  %s\n' "$step" >&2; fi
  if output=$("$@" 2>&1); then return 0; else status=$?; fi
  printf 'BackPack setup failed (exit %s)\n  %s\n' "$status" "$step" >&2
  if [[ -n "$output" ]]; then printf '%s\n' "$output" >&2; fi
  return "$status"
}

if ! command -v git >/dev/null 2>&1; then
  if ! command -v apt-get >/dev/null 2>&1; then
    printf '%s\n' 'Install Git with your system package manager and rerun this command.' >&2
    exit 1
  fi
  prepare_checkout 'Refreshing OS package sources' "${as_root[@]}" apt-get update
  prepare_checkout 'Installing Git and CA certificates' "${as_root[@]}" apt-get install -y --no-install-recommends git ca-certificates
fi

repo=https://github.com/Alfred-1313/BackPack.git
checkout=backpack-source
if (( bootstrap_interactive )); then printf '  Source   %s\n\n' "${repo%.git}" >&2; fi
if [[ -d "$checkout/.git" && ! -L "$checkout" && ! -L "$checkout/.git" ]] &&
   [[ "$(git -C "$checkout" remote get-url origin 2>/dev/null)" == "$repo" ]] &&
   [[ "$(git -C "$checkout" branch --show-current)" == main ]] &&
   status="$(git -C "$checkout" status --porcelain)" && [[ -z "$status" ]]; then
  prepare_checkout 'Updating the existing BackPack checkout' git -C "$checkout" pull --ff-only --quiet origin main
else
  if [[ -e "$checkout" || -L "$checkout" ]]; then
    checkout="$(mktemp -d ./backpack-source.XXXXXX)"
    printf 'Using a fresh checkout in %s.\n' "$checkout"
  fi
  prepare_checkout 'Downloading the BackPack installer from main' git clone --quiet --depth 1 --branch main "$repo" "$checkout"
fi

cd "$checkout"
install_env=("BP_BUILD_FROM_SOURCE=${BP_BUILD_FROM_SOURCE:-0}")
for name in BP_HELPERS BP_HELPERS_ONLY BP_INSTALL_RESUME NO_COLOR; do
  [[ ! -v "$name" ]] || install_env+=("$name=${!name}")
done
if (( bootstrap_interactive )); then printf '  %sInstaller ready%s\n' "$bootstrap_accent" "$bootstrap_reset" >&2; fi
exec "${as_root[@]}" env "${install_env[@]}" bash ./install.sh "$@"
