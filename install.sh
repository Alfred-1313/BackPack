#!/usr/bin/env bash
#
# Install the fork from source on the VPS:
#
#   git clone --depth 1 --branch main https://github.com/Alfred-1313/BackPack.git backpack-source
#   cd backpack-source
#   BP_BUILD_FROM_SOURCE=1 bash install.sh  # run as root
#
# It downloads the prebuilt release tar.gz for this architecture into
# /root/BackPack and installs the binary, verifying it against the checksum
# published with the release. If run inside a source checkout and the download
# fails, it builds from source as a last resort.
# BP_BUILD_FROM_SOURCE=1 deliberately installs this checkout's build instead
# of the latest release, for features not present in a published release yet.
#
# A server that cannot reach GitHub at all installs offline instead: download
# the archive on a machine that can, copy it over, and follow the offline steps
# in the README. Third-party GitHub proxies are deliberately not used — the
# archive and its checksum would arrive through the same proxy, so verifying
# one against the other would prove nothing.
#
# When it finishes it opens the menu automatically (on an interactive terminal).
# Later, reopen it any time with:  sudo backpack
#
set -euo pipefail

RED='\033[0;31m'; WHITE='\033[1;37m'; GRAY='\033[0;90m'; NC='\033[0m'
if [[ ! -t 1 || -n "${NO_COLOR:-}" ]]; then RED= WHITE= GRAY= NC=; fi
info() { echo -e "${WHITE}[*]${NC} $*"; }
warn() { echo -e "${GRAY}[!]${NC} $*"; }
err()  { echo -e "${RED}[x]${NC} $*" >&2; }

REPO="Alfred-1313/BackPack"
BIN_PATH="/usr/local/bin/backpack"
INSTALL_DIR="/root/BackPack"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]:-/tmp}")" 2>/dev/null && pwd || echo /tmp)"

# Which Go the source build needs, and the oldest toolchain already on the
# machine that is usable for it.
#
# Read from go.mod whenever it is beside this script, because go.mod is what
# actually decides. The build runs with GOTOOLCHAIN=local on purpose — the
# networks this installer targets frequently cannot reach the toolchain
# downloader — and with that set, a local Go older than the `go` line does not
# fall back to anything, it refuses.
#
# Pinning both numbers by hand is what broke it: go.mod moved to 1.26.0 while
# these stayed at 1.24.5, so building from source could not succeed on any
# machine. That is the path taken only when the release download has already
# failed, which is to say on exactly the servers with the worst connectivity —
# the ones least able to do anything else. The values below are the fallback for
# a standalone `curl | bash`, where there is no go.mod to read and no source
# build to do either.
GO_VERSION="1.26.11"
GO_MIN_MINOR=26
if [[ -f "$SCRIPT_DIR/go.mod" ]]; then
  gomod_go="$(grep -m1 -E '^go[[:space:]]+[0-9]+\.[0-9]+' "$SCRIPT_DIR/go.mod" | awk '{print $2}' || true)"
  if [[ "$gomod_go" =~ ^[0-9]+\.([0-9]+)(\.[0-9]+)?$ ]]; then
    # A `go` line may read "1.26" or "1.26.0"; a download URL needs all three.
    if [[ -n "${BASH_REMATCH[2]}" ]]; then GO_VERSION="$gomod_go"; else GO_VERSION="${gomod_go}.0"; fi
    GO_MIN_MINOR="${BASH_REMATCH[1]}"
  fi
  unset gomod_go
fi

if [[ $EUID -ne 0 ]]; then err "Please run as root (sudo)."; exit 1; fi

report_order=(backpack backhaul waterwall daggerconnect dagger-free pengutunnel udp-padder omni gost gost-v2 xray sing-box naive matrix easytier)
declare -A report_names=(
  [backpack]=BackPack [backhaul]=Backhaul [waterwall]=WaterWall [daggerconnect]=DaggerConnect
  [dagger-free]='DaggerConnect Free' [pengutunnel]=PenguTunnel [udp-padder]='UDP Padder' [omni]=OmniTunnel [gost]='GOST 3' [gost-v2]='GOST 2' [xray]=Xray
  [sing-box]=sing-box [naive]=NaiveProxy [matrix]='Matrix (Tinc)' [easytier]='Easy-Mesh v2'
)
declare -A report_status=() report_detail=()
install_log=/var/log/backpack/install.log
log_temp=
release_is_local=0

start_install_log() {
  local dir="${install_log%/*}"
  if command -v tee >/dev/null && [[ ! -L "$dir" ]] && install -d -m 0700 -- "$dir" &&
    log_temp="$(mktemp "$dir/.install.XXXXXX")"; then
    exec {install_stdout}>&1 {install_stderr}>&2
    exec > >(tee --output-error=warn -- "$log_temp" >&"$install_stdout") 2>&1
    log_pid=$!
    printf 'BackPack installation (%s)\n' "$(date -u +'%Y-%m-%d %H:%M:%S UTC')"
  else
    warn "Could not open the installation log. The report will appear in this terminal."
  fi
}

finish_install() {
  local status="$1" tool
  trap - EXIT
  printf '\nBackPack installation report\n'
  printf '%-19s %-16s %s\n' 'COMPONENT' 'RESULT' 'DETAIL'
  for tool in "${report_order[@]}"; do
    printf '%-19s %-16s %s\n' "${report_names[$tool]}" \
      "${report_status[$tool]:-Not run}" "${report_detail[$tool]:-}"
  done
  if (( status != 0 )); then
    printf '\nInstallation finished with errors (exit %s).\n' "$status"
  fi
  if [[ -n "$log_temp" ]]; then
    printf '\nInstallation log: %s\n' "$install_log"
    exec >&"$install_stdout" 2>&"$install_stderr"
    exec {install_stdout}>&- {install_stderr}>&-
    if ! wait "$log_pid" || ! mv -fT -- "$log_temp" "$install_log"; then
      warn "Could not save the installation log to $install_log"
      rm -f -- "$log_temp"
    fi
  fi
}

start_install_log
trap 'finish_install "$?"' EXIT


case "${BP_BUILD_FROM_SOURCE:-0}" in
  0|1) ;;
  *) err 'BP_BUILD_FROM_SOURCE must be 0 or 1'; exit 2 ;;
esac
if [[ "${BP_BUILD_FROM_SOURCE:-0}" == 1 ]] && ! [[ -f "$SCRIPT_DIR/go.mod" && -f "$SCRIPT_DIR/main.go" ]]; then
  err 'BP_BUILD_FROM_SOURCE=1 requires a source checkout beside install.sh'
  exit 1
fi

# One thing may follow the script: a setup link to apply once Backpack is in.
#
#   BP_BUILD_FROM_SOURCE=1 bash ./install.sh link apply 'backpack://…'
#
# That is the line the Iran server prints for a kharej that does not run
# Backpack yet: install, then build the tunnel the link describes, with nothing
# asked. A leading "backpack" is accepted too, since the line is often written
# as the command it runs. Anything else is refused, as before.
#
# It used to accept `node --panel <host:port> --key <setup-key>`, which
# installed Backpack and then enrolled the machine with a panel. A panel reaches
# a managed server over its own SSH now, so there is nothing to enrol: the
# operator adds the server from the panel and never touches this machine again.
BP_ARGS=("$@")
if [[ ${#BP_ARGS[@]} -gt 0 && "${BP_ARGS[0]}" == "backpack" ]]; then
  BP_ARGS=("${BP_ARGS[@]:1}")
fi
if [[ ${#BP_ARGS[@]} -gt 0 ]]; then
  if [[ "${BP_ARGS[0]}" != "link" || "${BP_ARGS[1]:-}" != "apply" || ${#BP_ARGS[@]} -lt 3 ]]; then
    err "Unrecognized installer arguments."
    err "This script takes no arguments, or a setup link to apply after installing:"
    err "  BP_BUILD_FROM_SOURCE=1 bash ./install.sh link apply 'backpack://…'"
    exit 2
  fi
fi

# Which release asset this machine can run.
#
# The three 32-bit ARM variants are not interchangeable — a v7 binary on a v5
# board is an illegal instruction, not a slow one — so uname alone is not
# enough: it says "armv7l" for the kernel's idea of the CPU, which is usually
# right, and /proc/cpuinfo's architecture line is the fallback when it is not.
# When neither is readable, v6 is the safe choice: it runs on v6 and v7 both.
arm_variant() {
  case "$(uname -m)" in
    armv7*) echo 7; return ;;
    armv6*) echo 6; return ;;
    armv5*|armv4*) echo 5; return ;;
  esac
  case "$(grep -m1 -i '^CPU architecture' /proc/cpuinfo 2>/dev/null)" in
    *7*) echo 7 ;;
    *6*) echo 6 ;;
    *5*) echo 5 ;;
    *)   echo 6 ;;
  esac
}

case "$(uname -m)" in
  x86_64|amd64)   ARCH="amd64" ;;
  aarch64|arm64)  ARCH="arm64" ;;
  i386|i486|i586|i686) ARCH="386" ;;
  s390x)          ARCH="s390x" ;;
  armv*|arm)      ARCH="armv$(arm_variant)" ;;
  *) err "Unsupported architecture: $(uname -m)"; exit 1 ;;
esac

# Optional protocol helpers: pinned, isolated and installed only on request.
OMNI_REVISION=acf4e6e5bacc4aa841320e39cff4b51e3f2a9eec

helpers_validate() {
  [[ -z "${BP_HELPERS:-}" ]] && return 0
  if ! [[ "$BP_HELPERS" =~ ^((naive|xray|gost|gost-v2|omni|anytls|dagger-free|backhaul|waterwall|pengutunnel|udp-padder|easytier|matrix),)*(naive|xray|gost|gost-v2|omni|anytls|dagger-free|backhaul|waterwall|pengutunnel|udp-padder|easytier|matrix)$ ]]; then
    err 'BP_HELPERS accepts a comma-separated list of naive, xray, gost, gost-v2, omni, anytls, dagger-free, backhaul, waterwall, pengutunnel, udp-padder, easytier and matrix'
    return 2
  fi
}

helper_platform_supported() {
  [[ "$(uname -s)" == Linux ]] || return 1
  case "$1" in
    dagger-free|pengutunnel|udp-padder) [[ "$ARCH" == amd64 ]] || return 1 ;;
  esac
  [[ "$1" == matrix || "$ARCH" == amd64 || "$ARCH" == arm64 ]]
}

# Exact immutable archive pins, obtained from each official release API digest.
helper_spec() {
  helper_tool="$1"; helper_arch="$2"; helper_extra=""
  case "$helper_tool/$helper_arch" in
    daggerconnect/amd64) helper_sha=0de6ce630b92f06cdb7046561bf328b99d621a4e25cccc014e0552a3139ae929 ;;
    daggerconnect/arm64) helper_sha=81d41e64a5979e13158bf2fa78229d181e1616f869c72d87bf318675dff21eea ;;
    naive/amd64) helper_sha=80214dfea1767f6ecf63a3a79dc9f48b203460f51abc609357fff48dd5844c7d; helper_arch=x64 ;;
    naive/arm64) helper_sha=8f4d917fa39a5d8cf1c17fc12ffd99ba84c015b62b43461d09cc074ca4114d8d ;;
    sing-box/amd64) helper_sha=a684484d7477d1437282ee411f4d131d0340aaad60a7868841ebd5d87dd8a0c6 ;;
    sing-box/arm64) helper_sha=b43a1fb1bda131c6653576741ce527eb2bdeab7c9308ca90ee8b972abb7e4a7f ;;
    xray/amd64) helper_sha=23cd9af937744d97776ee35ecad4972cf4b2109d1e0fe6be9930467608f7c8ae; helper_arch=64 ;;
    xray/arm64) helper_sha=4d30283ae614e3057f730f67cd088a42be6fdf91f8639d82cb69e48cde80413c; helper_arch=arm64-v8a ;;
    *) return 1 ;;
  esac
  case "$helper_tool" in
    daggerconnect)
      helper_version=v1.4.1; helper_repo=itsFLoKi/daggerConnect
      helper_asset=DaggerLauncher; helper_kind=raw
      [[ "$helper_arch" != arm64 ]] || helper_asset=DaggerLauncher-arm64 ;;
    naive)
      helper_version=v154.0.8037.49-5; helper_repo=klzgrad/naiveproxy
      helper_stem="naiveproxy-$helper_version-linux-$helper_arch"
      helper_asset="$helper_stem.tar.xz"; helper_member="$helper_stem/naive"; helper_kind=xz ;;
    sing-box)
      helper_version=v1.14.2; helper_repo=SagerNet/sing-box
      helper_stem="sing-box-${helper_version#v}-linux-$helper_arch"
      helper_asset="$helper_stem.tar.gz"; helper_member="$helper_stem/sing-box"; helper_extra="$helper_stem/libcronet.so"; helper_kind=gz ;;
    xray)
      helper_version=v26.3.27; helper_repo=XTLS/Xray-core
      helper_asset="Xray-linux-$helper_arch.zip"; helper_member=xray; helper_kind=zip ;;
  esac
}

# Resolve the pinned entry used by both the installer and the report.
helper_location() {
  helper_spec "$1" "$ARCH" || return 1
  root="/usr/local/lib/backpack/helpers/$helper_tool"
  final="$root/$helper_version-$ARCH"
  helper_exec="$helper_tool"
  case "$helper_tool" in
    daggerconnect) final="$root/$helper_version"; helper_exec=DaggerLauncher ;;
  esac
}

executable_file() { [[ -f "$1" && ! -L "$1" && -x "$1" && -s "$1" ]]; }

helper_present() (
  case "$1" in
    gost) "$BIN_PATH" gost-3 installed >/dev/null 2>&1 ;;
    gost-v2) "$BIN_PATH" gost-2 installed >/dev/null 2>&1 ;;
    matrix)
      "$BIN_PATH" matrix installed >/dev/null 2>&1
      ;;
    easytier)
      "$BIN_PATH" easy-mesh installed >/dev/null 2>&1
      ;;
    backhaul|waterwall|pengutunnel|udp-padder) "$BIN_PATH" "$1" installed >/dev/null 2>&1 ;;
    dagger-free) "$BIN_PATH" daggerconnect installed >/dev/null 2>&1 ;;
    omni)
      if "$BIN_PATH" omni installed >/dev/null 2>&1; then return 0; fi
      if "$BIN_PATH" omni bundled >/dev/null 2>&1; then return 0; fi
      local dir="/usr/local/lib/backpack/helpers/omnitunnel/$OMNI_REVISION-$ARCH" binary
      executable_file "$dir/manager" || return 1
      for binary in omnitun omnistripe omniackless hysteria chisel; do
        executable_file "$dir/bin/$binary" || return 1
      done
      ;;
    *)
      helper_location "$1" || return 1
      [[ ! -L "$final" ]] && executable_file "$final/$helper_exec" || return 1
      case "$1" in
        daggerconnect) [[ "$(helper_sha256 "$final/$helper_exec")" == "$helper_sha" ]] ;;
        sing-box) [[ -f "$final/libcronet.so" && ! -L "$final/libcronet.so" ]] ;;
        *) return 0 ;;
      esac
      ;;
  esac
)

# Subshell owns its staging cleanup and never overwrites an existing directory.
install_helper() (
  set -euo pipefail
  helper_location "$1" || exit 1
  if [[ -e "$final" || -L "$final" ]]; then
    if ! helper_present "$1"; then
      err "The existing helper failed validation: $final/$helper_exec"
      exit 1
    fi
    info "Helper already installed: $final/$helper_exec"
    exit 0
  fi
  case "$helper_tool" in
    naive)
      getconf GNU_LIBC_VERSION >/dev/null 2>&1 || { err 'NaiveProxy requires glibc'; exit 1; }
      command -v xz >/dev/null || { err 'xz is required for the NaiveProxy archive'; exit 1; }
      ;;
    xray)
      command -v unzip >/dev/null || { err 'unzip is required for the Xray archive'; exit 1; }
      ;;
  esac
  mkdir -p "$root" || exit 1
  stage="$(mktemp -d "$root/.stage.XXXXXX")" || exit 1
  trap 'rm -rf -- "$stage"' EXIT
  archive="$stage/archive"
  fetch "https://github.com/$helper_repo/releases/download/$helper_version/$helper_asset" "$archive" || exit 1
  actual="$(helper_sha256 "$archive")"
  [[ "$actual" == "$helper_sha" ]] || { err "CHECKSUM MISMATCH for $helper_asset"; exit 1; }
  mkdir "$stage/payload" || exit 1
  case "$helper_kind" in
    raw) mv -- "$archive" "$stage/payload/$helper_exec" || exit 1 ;;
    zip) unzip -p "$archive" "$helper_member" > "$stage/payload/$helper_tool" || exit 1 ;;
    xz) tar -xJf "$archive" -C "$stage/payload" --strip-components=1 "$helper_member" || exit 1 ;;
    gz) tar -xzf "$archive" -C "$stage/payload" --strip-components=1 "$helper_member" "$helper_extra" || exit 1 ;;
  esac
  [[ -f "$stage/payload/$helper_exec" && ! -L "$stage/payload/$helper_exec" && -s "$stage/payload/$helper_exec" ]] || exit 1
  chmod 0755 "$stage/payload" "$stage/payload/$helper_exec" || exit 1
  if [[ -f "$stage/payload/libcronet.so" ]]; then chmod 0644 "$stage/payload/libcronet.so" || exit 1; fi
  # GNU mv's no-clobber protects simultaneous installers too. Confirm that the
  # directory really moved: mv -n itself reports success when it skipped it.
  mv -Tn -- "$stage/payload" "$final" || exit 1
  [[ ! -d "$stage/payload" ]] || helper_present "$1" || {
    err "An unusable helper directory appeared concurrently: $final"
    exit 1
  }
  info "Verified helper installed: $final/$helper_exec"
)

helper_sha256() {
  if command -v sha256sum >/dev/null; then
    sha256sum "$1" | awk '{print $1}'
  else
    shasum -a 256 "$1" | awk '{print $1}'
  fi
}

helper_requested() {
  local list=",${BP_HELPERS:-},"
  case "$1" in
    daggerconnect)
      [[ "${BP_HELPERS_ONLY:-0}" != 1 && "$release_is_local" == 0 ]] &&
        helper_platform_supported "$1" ;;
    backhaul|waterwall|pengutunnel|udp-padder)
      [[ "$list" == *,"$1",* ]] ||
        { [[ "${BP_HELPERS_ONLY:-0}" != 1 && "$release_is_local" == 0 && "$ARCH" == amd64 ]] &&
          "$BIN_PATH" "$1" supported >/dev/null 2>&1; }
      ;;
    dagger-free)
      [[ "$list" == *,dagger-free,* ]] ||
        { [[ "${BP_HELPERS_ONLY:-0}" != 1 && "$release_is_local" == 0 ]] &&
          helper_platform_supported "$1" && "$BIN_PATH" daggerconnect supported >/dev/null 2>&1; }
      ;;
    sing-box) [[ "$list" == *,naive,* || "$list" == *,anytls,* ]] ;;
    omni)
      [[ "$list" == *,omni,* ]] ||
        { [[ "${BP_HELPERS_ONLY:-0}" != 1 && "$ARCH" == amd64 ]] && "$BIN_PATH" omni installed >/dev/null 2>&1; }
      ;;
    easytier)
      [[ "$list" == *,easytier,* ]] ||
        { [[ "${BP_HELPERS_ONLY:-0}" != 1 && "$release_is_local" == 0 ]] &&
          "$BIN_PATH" easy-mesh supported >/dev/null 2>&1; }
      ;;
    gost|gost-v2)
      local command=gost-3
      [[ "$1" != gost-v2 ]] || command=gost-2
      [[ "$list" == *,"$1",* ]] ||
        { [[ "${BP_HELPERS_ONLY:-0}" != 1 && "$release_is_local" == 0 ]] &&
          "$BIN_PATH" "$command" supported >/dev/null 2>&1; }
      ;;
    matrix)
      [[ "$list" == *,matrix,* ]] ||
        { [[ "${BP_HELPERS_ONLY:-0}" != 1 && "$release_is_local" == 0 ]] &&
          "$BIN_PATH" matrix supported >/dev/null 2>&1; }
      ;;
    *) [[ "$list" == *,"$1",* ]] ;;
  esac
}

udp_padder_dependencies_present() {
  local libs
  command -v nft >/dev/null && command -v ip >/dev/null &&
    command -v ss >/dev/null && command -v stdbuf >/dev/null || return 1
  libs="$(ldconfig -p 2>/dev/null)" || return 1
  [[ "$libs" == *libnetfilter_queue.so.1* && "$libs" == *libnfnetlink.so.0* ]]
}

ensure_udp_padder_dependencies() {
  if udp_padder_dependencies_present; then return 0; fi
  info 'Installing UDP Padder prerequisites.'
  if command -v apt-get >/dev/null; then
    apt-get update || return 1
    NEEDRESTART_MODE=l DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      nftables iproute2 coreutils libnetfilter-queue1 libnfnetlink0 || return 1
  elif command -v dnf >/dev/null; then
    dnf install -y nftables iproute coreutils libnetfilter_queue libnfnetlink || return 1
  elif command -v yum >/dev/null; then
    yum install -y nftables iproute coreutils libnetfilter_queue libnfnetlink || return 1
  fi
  udp_padder_dependencies_present || {
    err 'UDP Padder needs nftables, iproute2, coreutils, libnetfilter_queue and libnfnetlink.'
    return 1
  }
}

install_requested_helper() {
  local tool="$1"
  helper_platform_supported "$tool" || { err "${report_names[$tool]} is unsupported on $(uname -s)/$ARCH"; return 1; }
  if [[ "$tool" == udp-padder ]]; then
    ensure_udp_padder_dependencies || return 1
    "$BIN_PATH" udp-padder install
    return
  fi
  if [[ "$tool" == backhaul || "$tool" == waterwall || "$tool" == pengutunnel ]]; then
    "$BIN_PATH" "$tool" install
    return
  fi
  if [[ "$tool" == gost || "$tool" == gost-v2 ]]; then
    local command=gost-3
    [[ "$tool" != gost-v2 ]] || command=gost-2
    "$BIN_PATH" "$command" install
    return
  fi
  if [[ "$tool" == matrix ]]; then
    "$BIN_PATH" matrix install
    return
  fi
  if [[ "$tool" == easytier ]]; then
    "$BIN_PATH" easy-mesh install
    return
  fi
  if [[ "$tool" == dagger-free ]]; then
    "$BIN_PATH" daggerconnect install
    return
  fi
  if [[ "$tool" == omni && "$ARCH" == amd64 ]] && "$BIN_PATH" omni installed >/dev/null 2>&1; then
    "$BIN_PATH" omni install
    return
  fi
  if [[ "$tool" == omni ]] && "$BIN_PATH" omni bundled >/dev/null 2>&1; then
    return 0
  fi
  command -v sha256sum >/dev/null || command -v shasum >/dev/null || {
    err 'A SHA256 utility is required'
    return 1
  }
  if [[ "$tool" != omni ]]; then
    install_helper "$tool"
    return
  fi
  [[ "${BP_BUILD_FROM_SOURCE:-0}" == 1 && -f "$SCRIPT_DIR/scripts/install-omnitunnel.sh" &&
     -f "$SCRIPT_DIR/scripts/adapt-omnitunnel.py" ]] || {
    err 'OmniTunnel needs BP_BUILD_FROM_SOURCE=1 in a fork checkout'
    return 1
  }
  command -v cc >/dev/null && command -v python3 >/dev/null && command -v flock >/dev/null || {
    err 'OmniTunnel requires cc, python3, and flock'
    return 1
  }
  ensure_go
  source "$SCRIPT_DIR/scripts/install-omnitunnel.sh"
  install_omnitunnel
}

install_helpers() {
  local tool pid omni_version dagger_version backhaul_version waterwall_version pengu_version padder_version easy_mesh_version matrix_version gost_version failed=0
  for tool in "${report_order[@]:1}"; do
    if helper_requested "$tool"; then
      info "Checking ${report_names[$tool]}..."
      # A separate job preserves errexit in the helper installer while wait
      # lets this report record failures and continue with independent helpers.
      install_requested_helper "$tool" &
      pid=$!
      if wait "$pid"; then
        report_status[$tool]=Ready
      else
        report_status[$tool]=Failed
        report_detail[$tool]='See the installation output above'
        err "${report_names[$tool]} installation failed."
        failed=1
      fi
    elif ! helper_platform_supported "$tool"; then
      report_status[$tool]=Unsupported
    elif helper_present "$tool"; then
      report_status[$tool]=Present
    else
      case "$tool" in
        gost|gost-v2|matrix|easytier|daggerconnect|dagger-free|backhaul|waterwall|pengutunnel|udp-padder) report_status[$tool]='On demand' ;;
        *) report_status[$tool]='Not selected' ;;
      esac
    fi
  done
  if [[ "${report_status[backhaul]}" == Ready || "${report_status[backhaul]}" == Present ]] &&
     backhaul_version="$("$BIN_PATH" backhaul installed 2>/dev/null)"; then
    report_detail[backhaul]="$backhaul_version"
  elif [[ "${report_status[backhaul]}" == 'On demand' && "$ARCH" == amd64 ]]; then
    report_detail[backhaul]='Signed releases from Alfred-1313/Backhaul.'
  fi
  if [[ "${report_status[waterwall]}" == Ready || "${report_status[waterwall]}" == Present ]] &&
     waterwall_version="$("$BIN_PATH" waterwall installed 2>/dev/null)"; then
    report_detail[waterwall]="$waterwall_version"
  elif [[ "${report_status[waterwall]}" == 'On demand' && "$ARCH" == amd64 ]]; then
    report_detail[waterwall]='Signed releases from Alfred-1313/WaterWall.'
  fi
  if [[ "${report_status[pengutunnel]}" == Ready || "${report_status[pengutunnel]}" == Present ]] &&
     pengu_version="$("$BIN_PATH" pengutunnel installed 2>/dev/null)"; then
    report_detail[pengutunnel]="$pengu_version"
  elif [[ "${report_status[pengutunnel]}" == 'On demand' && "$ARCH" == amd64 ]]; then
    report_detail[pengutunnel]='Signed releases from Alfred-1313/PenguTunnel.'
  fi
  if [[ "${report_status[gost]}" == Ready || "${report_status[gost]}" == Present ]] &&
     gost_version="$("$BIN_PATH" gost-3 installed 2>/dev/null)"; then
    report_detail[gost]="$gost_version"
  fi
  if [[ "${report_status[gost-v2]}" == Ready || "${report_status[gost-v2]}" == Present ]] &&
     gost_version="$("$BIN_PATH" gost-2 installed 2>/dev/null)"; then
    report_detail[gost-v2]="$gost_version"
  fi
  if [[ "${report_status[matrix]}" == Ready || "${report_status[matrix]}" == Present ]] &&
     matrix_version="$("$BIN_PATH" matrix installed 2>/dev/null)"; then
    report_detail[matrix]="$matrix_version"
  elif [[ "${report_status[matrix]}" == 'On demand' && "$ARCH" == amd64 ]]; then
    report_detail[matrix]='Signed releases from Alfred-1313/Matrix-Network.'
  fi
  if [[ "${report_status[easytier]}" == Ready || "${report_status[easytier]}" == Present ]] &&
     easy_mesh_version="$("$BIN_PATH" easy-mesh installed 2>/dev/null)"; then
    report_detail[easytier]="$easy_mesh_version"
  elif [[ "${report_status[easytier]}" == 'On demand' ]]; then
    report_detail[easytier]='Signed releases from Alfred-1313/Easy-Mesh.'
  fi
  if [[ "${report_status[udp-padder]}" == Ready || "${report_status[udp-padder]}" == Present ]] &&
     padder_version="$("$BIN_PATH" udp-padder installed 2>/dev/null)"; then
    report_detail[udp-padder]="$padder_version"
  elif [[ "${report_status[udp-padder]}" == 'On demand' && "$ARCH" == amd64 ]]; then
    report_detail[udp-padder]='Signed releases from Alfred-1313/UDP-Padder.'
  fi
  if [[ "${report_status[daggerconnect]}" == Ready || "${report_status[daggerconnect]}" == Present ]]; then
    report_detail[daggerconnect]='Official launcher ready. Licensed core loads on first use.'
  fi
  if [[ "$ARCH" == amd64 && "${report_status[dagger-free]}" != Failed ]]; then
    if dagger_version="$("$BIN_PATH" daggerconnect installed 2>/dev/null)"; then
      report_detail[dagger-free]="$dagger_version"
    else
      report_detail[dagger-free]='Signed releases from Alfred-1313/DaggerConnect.'
    fi
  fi
  if [[ "$ARCH" == amd64 && "${report_status[omni]}" != Failed ]] && omni_version="$("$BIN_PATH" omni installed 2>/dev/null)"; then
    report_detail[omni]="$omni_version"
  elif "$BIN_PATH" omni bundled >/dev/null 2>&1; then
    report_status[omni]='Built in'
    report_detail[omni]='Included in the BackPack binary'
  fi
  return "$failed"
}

# End optional protocol helpers.
helpers_validate || exit $?

ASSET="backpack_linux_${ARCH}.tar.gz"
mkdir -p /etc/backpack "$INSTALL_DIR/backups"

# fetch <url> <out> — straight to GitHub, so TLS terminates there.
fetch() {
  local url="$1" out="$2"
  info "Downloading: ${url}"
  curl -fsSL --connect-timeout 15 --max-time 300 "$url" -o "$out"
}

# verify_asset <file> <sumsfile>
# Confirms the downloaded archive matches the checksum published with the
# release. This matters most on restricted networks: the archive usually
# arrives through a third-party mirror, and without this there is nothing
# stopping that mirror from substituting a different binary.
verify_asset() {
  local file="$1" sums="$2"
  local expected actual

  expected="$(grep -E "[[:space:]]\\*?${ASSET}\$" "$sums" 2>/dev/null | awk '{print $1}' | head -1)"
  if [[ -z "$expected" ]]; then
    warn "No checksum published for ${ASSET} — cannot verify this download."
    return 1
  fi

  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$file" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$file" | awk '{print $1}')"
  else
    warn "Neither sha256sum nor shasum is available — cannot verify this download."
    return 1
  fi

  if [[ "$expected" != "$actual" ]]; then
    err "CHECKSUM MISMATCH for ${ASSET}"
    err "  expected: ${expected}"
    err "  actual:   ${actual}"
    err "The file does not match what the release publishes. It may have been"
    err "altered in transit. Refusing to install it."
    return 2
  fi
  info "Checksum verified: ${actual:0:16}..."
  return 0
}

# trusted_dir <dir> — true when an arbitrary local account cannot put a file in it.
#
# This gates the two places the installer trusts a file it found rather than one
# it fetched: the local release asset below, and the source-build fallback. Both
# install or compile something that then runs as root, and both take whatever
# happens to be sitting in the script's own directory.
#
# Which directory that is depends on how the script was started. The documented
# forms are all fine — `bash <(curl ...)` resolves to /dev/fd and a plain pipe
# to /, neither of which holds an asset; the documented offline path puts all
# three files in /root; a clone in a home directory is writable only by the
# person running sudo. What is not fine is the natural variation on the offline
# path: scp install.sh to /tmp and run it there.
#
# /tmp is world-writable, and its sticky bit does not help with this. Sticky
# stops one account deleting or replacing another's file, so the scp'd
# install.sh is safe — but it does nothing about CREATING a file that is not
# there yet. An account on the box pre-creates backpack_linux_<arch>.tar.gz and
# waits, and the branch below prefers a local asset over the download.
#
# The test is therefore the other-write bit, not ownership: a directory only the
# invoking operator can write is not a problem, and requiring root ownership
# would refuse an ordinary `git clone` in a home directory.
trusted_dir() {
  local dir="$1" perms
  perms="$(stat -c '%a' "$dir" 2>/dev/null)" || return 1
  perms="${perms: -3}"   # drop setuid/sticky if stat printed four digits
  (( (${perms:2:1} & 2) == 0 ))
}

install_release() {
  # 1) A local release asset next to the script (e.g. ./release/ or ./dist/).
  for cand in "$SCRIPT_DIR/release/$ASSET" "$SCRIPT_DIR/dist/$ASSET" "$SCRIPT_DIR/$ASSET"; do
    if [[ -f "$cand" ]]; then
      local canddir; canddir="$(dirname "$cand")"
      local localsums="$canddir/SHA256SUMS"
      # A world-writable directory is skipped whether or not SHA256SUMS is
      # there, and the SHA256SUMS is why: it would have been picked up from the
      # same directory as the archive, so anyone who could plant one could plant
      # the other and they would agree. That is the argument this script already
      # makes about third-party proxies, and it holds here for the same reason.
      if ! trusted_dir "$canddir"; then
        warn "Ignoring ${cand}: ${canddir} is world-writable, so neither it nor a checksum beside it can be trusted."
        warn "Work from a directory only you can write — /root is what docs/install.md uses."
        continue
      fi
      info "Using local release asset: ${cand}"
      cp "$cand" "$INSTALL_DIR/$ASSET" || return 1
      # An offline install can carry SHA256SUMS beside the archive; verify it
      # when it is there, and say plainly when it is not.
      if [[ -f "$localsums" ]]; then
        # `|| rc=$?` rather than a bare call: `set -e` is currently suppressed
        # here because install_release runs inside `if`, so a bare call happens
        # to work — but only for that reason. Moving the call site would make a
        # failed verification kill the script instead of reaching the warning.
        local rc=0
        verify_asset "$INSTALL_DIR/$ASSET" "$localsums" || rc=$?
        if (( rc != 0 )); then
          rm -f "$INSTALL_DIR/$ASSET"
          exit 1
        fi
      else
        warn "No SHA256SUMS beside the local asset — installing it unverified."
      fi
      release_is_local=1
      return 0
    fi
  done

  # 2) The latest GitHub release.
  fetch "https://github.com/${REPO}/releases/latest/download/${ASSET}" "$INSTALL_DIR/$ASSET" || return 1

  # 3) Verify against the checksums published with the same release. An archive
  #    that cannot be verified is not installed: this binary runs as root, and
  #    the offline install in the README is always available as a way out.
  if ! fetch "https://github.com/${REPO}/releases/latest/download/SHA256SUMS" "$INSTALL_DIR/SHA256SUMS"; then
    err "Could not fetch SHA256SUMS, so the download cannot be verified."
    err "Refusing to install it. Install offline instead — see the README."
    rm -f "$INSTALL_DIR/$ASSET"
    exit 1
  fi
  if ! verify_asset "$INSTALL_DIR/$ASSET" "$INSTALL_DIR/SHA256SUMS"; then
    err "Refusing to install an archive that could not be verified."
    err "Install offline instead — see the README."
    rm -f "$INSTALL_DIR/$ASSET"
    exit 1
  fi
  return 0
}

install_pcap_runtime() {
  if command -v apt-get >/dev/null && command -v apt-cache >/dev/null; then
    local package
    apt-get update || return 1
    # Recent Debian and Ubuntu use the time64 package for the same SONAME.
    for package in libpcap0.8t64 libpcap0.8; do
      if apt-cache show "$package" 2>/dev/null | grep -Fx "Package: $package" >/dev/null; then
        DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "$package"
        return $?
      fi
    done
  elif command -v dnf >/dev/null; then
    dnf install -y libpcap
    return $?
  elif command -v yum >/dev/null; then
    yum install -y libpcap
    return $?
  fi
  err "Install your distribution's libpcap runtime package and rerun install.sh."
  return 1
}

check_release_binary() {
  local binary="$1" output
  if output="$(LC_ALL=C "$binary" -v 2>&1)"; then
    return 0
  fi
  if [[ "$output" == *'libpcap.so.0.8: cannot open shared object file'* ]]; then
    if (( release_is_local )); then
      err "This archive needs libpcap.so.0.8. Install the distribution's libpcap runtime package from your offline media and rerun install.sh."
      return 1
    fi
    info "Installing the libpcap runtime required by this release..."
    install_pcap_runtime || return 1
    if output="$(LC_ALL=C "$binary" -v 2>&1)"; then
      return 0
    fi
  fi
  printf '%s\n' "$output" >&2
  return 1
}

install_binary_from_tar() {
  tar -xzf "$INSTALL_DIR/$ASSET" -C "$INSTALL_DIR" backpack || return 1
  if ! check_release_binary "$INSTALL_DIR/backpack"; then
    err 'The extracted BackPack binary could not start.'
    rm -f -- "$INSTALL_DIR/backpack"
    return 1
  fi
  install -m 0755 "$INSTALL_DIR/backpack" "$BIN_PATH" || return 1
  rm -f "$INSTALL_DIR/backpack"
  echo "$INSTALL_DIR" > /etc/backpack/install_path
}

# ---------------------------------------------------------------------------
# Build-from-source fallback (only used when the release download fails and
# this script sits inside a source checkout).
# ---------------------------------------------------------------------------
# The checksums Go publishes for the toolchain this build needs.
#
# Verified before the archive is unpacked, and the reason is the same one the
# header gives for refusing third-party GitHub proxies: two of the three sources
# below are mirrors, and a mirror that hands over a modified toolchain compromises
# everything that toolchain then compiles — with no artefact left to compare
# afterwards. TLS does not help, because the mirror is the party being trusted.
#
# Keyed by Go's own architecture names, which are not the release-asset names
# used elsewhere in this script.
#
# GO_SHA_VERSION is the version these belong to, and it is checked against
# GO_VERSION before anything is downloaded. That check exists because
# GO_VERSION is read from go.mod and moves on its own: bumping the `go` line
# would otherwise leave this table describing a toolchain nobody is fetching,
# and the installer would verify a new archive against an old checksum — or,
# worse, be quietly changed to skip the check. It fails loudly and says exactly
# what to update instead. Values come from
# https://go.dev/dl/?mode=json&include=all.
GO_SHA_VERSION="1.26.11"
GO_SHA256_amd64="9849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec"
GO_SHA256_arm64="6c2f29b458b5add0835f18b776f69c8881a6d88428f1484a6da55755e620757e"
GO_SHA256_386="e1d145019e9fef787d1e1aaa089bfd0f211fcc75a47b83253b30355c4e30d64b"
GO_SHA256_s390x="7d991c350ab49393c4c66e2ddb33c60e5c32bb1446d270afc810efcd275563ac"
GO_SHA256_armv6l="257f2826168ae0eb763eff74d83227dcef0ab9ed16fbf32e21c2678c7e436db5"

# go_arch maps this script's asset architecture onto the one Go names its
# toolchain with.
#
# They are not the same set, and the difference was a plain bug: ARCH is armv5,
# armv6 or armv7 for the three 32-bit ARM release assets, and Go publishes one
# 32-bit ARM toolchain called armv6l. The download URL therefore asked for
# go<version>.linux-armv7.tar.gz, which has never existed — so the
# build-from-source fallback could not work on any ARM machine, which is the
# hardware most likely to need it.
go_arch() {
  case "$1" in
    armv*) echo "armv6l" ;;   # one 32-bit ARM toolchain, usable on v6 and v7
    *)     echo "$1" ;;
  esac
}

# go_sha256 is the expected checksum for an architecture, or "" when this script
# carries none for it.
go_sha256() {
  local var="GO_SHA256_$1"
  echo "${!var-}"
}

download_go() {
  local garch file out want got
  garch="$(go_arch "$ARCH")"
  file="go${GO_VERSION}.linux-${garch}.tar.gz"
  out="$1"
  want="$(go_sha256 "$garch")"

  # No pinned checksum means no download. The alternative — fetching it anyway
  # and trusting whichever mirror answered — is the thing this exists to stop,
  # and a gap in the table above is a gap in this script rather than a reason to
  # lower the bar.
  if [[ "$GO_VERSION" != "$GO_SHA_VERSION" ]]; then
    err "This installer carries Go checksums for ${GO_SHA_VERSION}, but go.mod asks"
    err "for ${GO_VERSION}. The toolchain cannot be verified, so it will not be"
    err "downloaded."
    err "Fix: update GO_SHA_VERSION and the GO_SHA256_* values in install.sh from"
    err "     https://go.dev/dl/?mode=json&include=all"
    err "Or install Go ${GO_VERSION} or newer yourself and run this again."
    return 1
  fi
  if [[ -z "$want" ]]; then
    err "No pinned Go checksum for ${garch} in this installer, so the toolchain"
    err "cannot be verified and will not be downloaded."
    err "Install Go ${GO_VERSION} or newer yourself and run this again, or use"
    err "the offline install — see the README."
    return 1
  fi

  for u in "https://go.dev/dl/${file}" \
           "https://golang.google.cn/dl/${file}" \
           "https://mirrors.aliyun.com/golang/${file}"; do
    info "Trying ${u}"
    curl -fsSL --connect-timeout 15 "$u" -o "$out" || { warn "source failed, trying next..."; continue; }

    if command -v sha256sum >/dev/null 2>&1; then
      got="$(sha256sum "$out" | awk '{print $1}')"
    elif command -v shasum >/dev/null 2>&1; then
      got="$(shasum -a 256 "$out" | awk '{print $1}')"
    else
      err "Neither sha256sum nor shasum is available, so the Go toolchain cannot"
      err "be verified. Refusing to unpack it."
      rm -f "$out"
      return 1
    fi

    if [[ "$got" == "$want" ]]; then
      info "Go toolchain checksum verified: ${got:0:16}..."
      return 0
    fi

    err "CHECKSUM MISMATCH for ${file} from ${u}"
    err "  expected: ${want}"
    err "  actual:   ${got}"
    err "That source served something other than the published toolchain."
    rm -f "$out"
    warn "trying next source..."
  done
  return 1
}
go_new_enough() {
  local v got_major got_minor got_patch want_major want_minor want_patch
  # Inspect the bundled compiler, not an automatically selected toolchain.
  v="$(GOTOOLCHAIN=local "$1" version 2>/dev/null | awk '{print $3}')"
  [[ "$v" =~ ^go([0-9]+)\.([0-9]+)(\.([0-9]+))?$ ]] || return 1
  got_major="${BASH_REMATCH[1]}"; got_minor="${BASH_REMATCH[2]}"; got_patch="${BASH_REMATCH[4]:-0}"
  IFS=. read -r want_major want_minor want_patch <<< "$GO_VERSION"
  want_patch="${want_patch:-0}"
  (( got_major > want_major ||
     (got_major == want_major && got_minor > want_minor) ||
     (got_major == want_major && got_minor == want_minor && got_patch >= want_patch) ))
}
ensure_go() {
  local candidate
  candidate="$(command -v go || true)"
  if [[ -n "$candidate" ]] && go_new_enough "$candidate"; then
    GO_BIN="$candidate"
  elif [[ -x /usr/local/go/bin/go ]] && go_new_enough /usr/local/go/bin/go; then
    GO_BIN=/usr/local/go/bin/go
  else
    warn "Installing Go ${GO_VERSION}..."
    download_go /tmp/go-bp.tgz || { err "Could not obtain Go."; exit 1; }
    rm -rf /usr/local/go && tar -C /usr/local -xzf /tmp/go-bp.tgz
    GO_BIN=/usr/local/go/bin/go
    go_new_enough "$GO_BIN" || { err "Installed Go does not satisfy ${GO_VERSION}."; exit 1; }
  fi
  info "Go: $(GOTOOLCHAIN=local "$GO_BIN" version) (${GO_BIN})"
}
ensure_source_dependencies() {
  local pcap_prefix="${LIBPCAP_PREFIX:-$HOME/.local/libpcap}"
  local -a missing=()
  command -v curl >/dev/null || missing+=(curl ca-certificates)
  command -v cc >/dev/null || missing+=(build-essential)
  if [[ "$ARCH" == amd64 || "$ARCH" == arm64 ]]; then
    command -v python3 >/dev/null || missing+=(python3)
  fi
  if ! [[ -f "$pcap_prefix/include/pcap.h" && -f "$pcap_prefix/lib/libpcap.a" ]] &&
     ! [[ -f /usr/include/pcap/pcap.h || -f /usr/include/pcap.h ]]; then
    missing+=(libpcap-dev)
  fi
  (( ${#missing[@]} > 0 )) || return 0
  if command -v apt-get >/dev/null; then
    info "Installing source build dependencies: ${missing[*]}"
    apt-get update || return 1
    DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends "${missing[@]}"
    return $?
  fi
  command -v curl >/dev/null || { err "curl is required to build BackPack."; return 1; }
}

build_from_source() (
  cd "$SCRIPT_DIR"
  ensure_source_dependencies || { err 'Could not install the source build dependencies.'; return 1; }
  ensure_go
  local stage bundle=
  stage="$(mktemp -d "$INSTALL_DIR/.build.XXXXXX")" || return 1
  trap 'rm -rf -- "$stage"; if [[ -n "$bundle" ]]; then rm -f -- "$bundle"; fi' EXIT
  # Pipes allow fallback on blocked proxies (403), outages and network errors.
  # Preserve an explicitly configured proxy, including its fallback policy.
  export GOPROXY="${GOPROXY:-https://proxy.golang.org|https://mirror-go.runflare.com|https://goproxy.cn|direct}"
  export GOSUMDB=off GOTOOLCHAIN=local
  info "Building from source."
  if [[ "$ARCH" == amd64 || "$ARCH" == arm64 ]]; then
    if [[ "$ARCH" == amd64 ]] || { command -v cc >/dev/null && command -v python3 >/dev/null; }; then
      bundle="$SCRIPT_DIR/internal/omni/payload/bundle-$ARCH.tar.gz"
      GO_BIN="$GO_BIN" bash scripts/build-omnitunnel.sh "$ARCH"
    else
      warn "OmniTunnel source builds need a C compiler and Python 3. Release binaries include OmniTunnel."
    fi
  fi
  # The PCK carrier captures with libpcap through cgo (see CONTRIBUTING.md). A
  # source build links it when the headers are here — a libpcap built into
  # LIBPCAP_PREFIX with scripts/build-libpcap.sh, or the distribution's
  # libpcap-dev — and otherwise is CGO-free, which builds and runs everything
  # except PCK. Release binaries are always linked with it.
  local pcap_prefix="${LIBPCAP_PREFIX:-$HOME/.local/libpcap}"
  if [[ -f "$pcap_prefix/include/pcap.h" && -f "$pcap_prefix/lib/libpcap.a" ]] &&
     command -v cc >/dev/null 2>&1; then
    info "Linking the static libpcap in ${pcap_prefix} (PCK carrier available)."
    CGO_ENABLED=1 CGO_CFLAGS="-I$pcap_prefix/include" CGO_LDFLAGS="-L$pcap_prefix/lib -lpcap" \
      "$GO_BIN" build -trimpath -tags netgo,osusergo -ldflags "-s -w" -o "$stage/backpack" .
  elif [[ -f /usr/include/pcap/pcap.h || -f /usr/include/pcap.h ]] && command -v cc >/dev/null 2>&1; then
    info "Linking the system libpcap (PCK carrier available)."
    CGO_ENABLED=1 "$GO_BIN" build -trimpath -tags netgo,osusergo -ldflags "-s -w" -o "$stage/backpack" .
  else
    warn "No libpcap headers here, so this build has NO PCK carrier (a pck tunnel will say so and not start)."
    warn "Install libpcap-dev (or run scripts/build-libpcap.sh) and build again, or use a release binary."
    CGO_ENABLED=0 "$GO_BIN" build -trimpath -ldflags "-s -w" -o "$stage/backpack" .
  fi
  if ! "$stage/backpack" -v >/dev/null; then
    err 'The source build could not start.'
    return 1
  fi
  install -m 0755 "$stage/backpack" "$BIN_PATH"
  echo "$INSTALL_DIR" > /etc/backpack/install_path
)

record_backpack() {
  local output
  output="$("$BIN_PATH" -v)" || return 1
  report_status[backpack]="$1"
  report_detail[backpack]="${output%%$'\n'*}"
  report_status[backhaul]='On demand'
  report_detail[backhaul]='Backhaul Premium core used by its transports'
}

# Select the engine build independently of optional helper installation.
if [[ "${BP_HELPERS_ONLY:-0}" == 1 ]]; then
  [[ -n "${BP_HELPERS:-}" ]] || { err 'BP_HELPERS_ONLY=1 requires BP_HELPERS'; exit 2; }
  if [[ ! -x "$BIN_PATH" ]]; then
    report_status[backpack]='Not installed'
    report_status[backhaul]='Not installed'
  elif ! record_backpack Present; then
    report_status[backpack]=Unusable
    report_status[backhaul]=Unverified
  fi
  install_helpers
  exit 0
fi

report_status[backpack]=Failed
report_detail[backpack]='See the installation output above'
if [[ "${BP_BUILD_FROM_SOURCE:-0}" == 1 ]]; then
  trusted_dir "$SCRIPT_DIR" || { err 'The requested source directory is not trusted'; exit 1; }
  build_from_source
  info "Built requested source checkout -> ${BIN_PATH}"
elif install_release; then
  if install_binary_from_tar; then
    info "Installed release binary -> ${BIN_PATH}"
  elif (( ! release_is_local )) && [[ -f "$SCRIPT_DIR/go.mod" && -f "$SCRIPT_DIR/main.go" ]] &&
       trusted_dir "$SCRIPT_DIR"; then
    warn "The release binary could not run. Building this checkout from source."
    build_from_source
    info "Built and installed -> ${BIN_PATH}"
  else
    exit 1
  fi
elif [[ -f "$SCRIPT_DIR/go.mod" && -f "$SCRIPT_DIR/main.go" ]] && trusted_dir "$SCRIPT_DIR"; then
  warn "Release download failed — building from source instead."
  build_from_source
  info "Built and installed -> ${BIN_PATH}"
else
  err "Could not download the release, and no usable source checkout was found here."
  err "(A checkout in a world-writable directory is not built from: it would"
  err " compile whatever is there into a binary that then runs as root.)"
  err "This server may not be able to reach GitHub. Install offline instead:"
  err "download the archive on a machine that can, copy it over, and follow the"
  err "offline steps in the README. Or clone the repo and run install.sh inside it."
  exit 1
fi
# End engine build selection.

chmod +x "$BIN_PATH"
record_backpack Installed
install_helpers
finish_install 0

# Open the menu straight away — people miss the "now run sudo backpack" step.
# Only when there is an interactive terminal to read from: a piped install
# (curl ... | bash) has no tty on stdin, so it just prints the instruction. The
# script already runs as root, so the binary is launched directly. `exec`
# replaces this shell so the menu owns the terminal cleanly.
# A setup link given on the command line is applied now, instead of opening the
# menu: the binary builds the tunnel, starts it, and says whether it connected.
if [[ ${#BP_ARGS[@]} -gt 0 ]]; then
  echo
  info "Setting up the tunnel from the setup link..."
  exec "$BIN_PATH" "${BP_ARGS[@]}"
fi

if [ -t 0 ]; then
  echo -e "Starting the menu... ${GRAY}(next time, just run ${NC}${RED}sudo backpack${GRAY})${NC}"
  echo
  exec "$BIN_PATH"
else
  echo -e "Open the menu with:  ${RED}sudo backpack${NC}"
fi
