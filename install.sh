#!/usr/bin/env bash
#
# Install the fork from source on the VPS:
#
#   Enter the checkout prepared by the source install command in docs/install.md.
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
UPSTREAM_REPO="AminMGMT/BackPack"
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

report_order=(backpack backhaul waterwall dagger-free pengutunnel pahlavi paqet udp-padder omni gost gost-v2 xray sing-box naive matrix easytier ctunnel cptunnel wattunnel udp2raw eztunnel vortexl2 gretap)
declare -A report_names=(
  [backpack]=BackPack [backhaul]=Backhaul [waterwall]=WaterWall
  [dagger-free]=DaggerConnect [pahlavi]=Pahlavi [paqet]=Paqet [pengutunnel]=PenguTunnel [udp-padder]='UDP Padder' [omni]=OmniTunnel [gost]='GOST 3' [gost-v2]='GOST 2' [xray]=Xray
  [sing-box]=sing-box [naive]=NaiveProxy [matrix]='Matrix (Tinc)' [easytier]='Easy-Mesh v2'
  [ctunnel]='C-Tunnel' [cptunnel]='CP-Tunnel' [wattunnel]=WatTunnel [udp2raw]=udp2raw [eztunnel]=EZTunnel [vortexl2]=VortexL2 [gretap]=Gretap
)
declare -A report_repositories=(
  [backpack]=Alfred-1313/BackPack [backhaul]=Alfred-1313/Backhaul
  [waterwall]=Alfred-1313/WaterWall
  [dagger-free]=Alfred-1313/DaggerConnect [pengutunnel]=Alfred-1313/PenguTunnel
  [pahlavi]=Alfred-1313/Pahlavi-tunnel [paqet]=Alfred-1313/Paqet-Tunnel-Manager
  [udp-padder]=Alfred-1313/UDP-Padder [omni]=Alfred-1313/OmniTunnel
  [gost]=Alfred-1313/GOST-3 [gost-v2]=Alfred-1313/GOST-2
  [xray]=XTLS/Xray-core [sing-box]=SagerNet/sing-box [naive]=klzgrad/naiveproxy
  [matrix]=Alfred-1313/Matrix-Network [easytier]=Alfred-1313/Easy-Mesh
  [ctunnel]=Alfred-1313/C-Tunnel [cptunnel]=Alfred-1313/CP-Tunnel [wattunnel]=Alfred-1313/WatTunnel [udp2raw]=Alfred-1313/udp2raw [eztunnel]=Alfred-1313/EZTunnel [vortexl2]=Alfred-1313/VortexL2 [gretap]=Alfred-1313/Gretap
)
declare -A report_status=() report_detail=()
declare -A picker_installed=()
install_log=/var/log/backpack/install.log
log_temp=
release_is_local=0
install_live=0
install_gum=0
install_gum_screen=0
install_border=-
install_mark='*'
install_cursor='>'
install_frame=
install_selected=0
install_existing=0
install_picker_page=0
install_picker_pages=1
install_worker=
install_component=
install_step_file=
install_activity=
resume_dir=
resumed=0
install_started=$SECONDS
install_colors=0
if [[ -t 1 ]]; then
  exec {install_console}>&1
  if [[ "${TERM:-dumb}" != dumb ]]; then
    install_live=1
    [[ -n "${NO_COLOR:-}" ]] || install_colors=1
    if command -v gum >/dev/null; then install_gum=1; fi
  fi
fi
if [[ "${LC_ALL:-${LC_CTYPE:-${LANG:-}}}" =~ [Uu][Tt][Ff]-?8 ]]; then
  install_border='─'
  install_mark='◆'
  install_cursor='❯'
fi
# Keep the persistent transcript free of ANSI added by the installer.
RED= WHITE= GRAY= NC=

# Shared palette for the picker, progress board and installation results.
install_text=
install_muted='140;145;151'
install_accent='0;175;255'
install_title="$install_accent"
install_success='96;211;148'
install_error='244;105;112'
install_warning='214;164;60'

start_install_log() {
  local dir="${install_log%/*}"
  if command -v tee >/dev/null && [[ ! -L "$dir" ]] && install -d -m 0700 -- "$dir" &&
    log_temp="$(mktemp "$dir/.install.XXXXXX")"; then
    exec {install_stdout}>&1 {install_stderr}>&2
    if (( install_live )); then
      exec > >(tee -i --output-error=warn -- "$log_temp" >/dev/null) 2>&1
    else
      exec > >(tee -i --output-error=warn -- "$log_temp" >&"$install_stdout") 2>&1
    fi
    log_pid=$!
    printf 'BackPack installation (%s)\n' "$(date -u +'%Y-%m-%d %H:%M:%S UTC')"
  else
    install_live=0
    warn "Could not open the installation log. The report will appear in this terminal."
  fi
}

install_line() {
  local text="$1" tone="${2-$install_text}"
  if (( install_colors )) && [[ -n "$tone" ]]; then
    printf '\033[38;2;%sm%s\033[K\033[0m\n' "$tone" "$text"
  elif (( install_live )); then
    printf '%s\033[K\n' "$text"
  else
    printf '%s\n' "$text"
  fi
}

install_tone() {
  case "$1" in
    Installed|Ready|Present|'Built in') printf '%s' "$install_success" ;;
    Failed|Unusable) printf '%s' "$install_error" ;;
    Stopped|Queued|Pending) printf '%s' "$install_warning" ;;
    Downloading|Installing|Building|Dependencies|Toolchain|Verifying) printf '%s' "$install_accent" ;;
    *) printf '%s' "$install_muted" ;;
  esac
}

install_rule() {
  local line
  printf -v line '%*s' "$1" ''
  install_line "${line// /$install_border}" "${2:-$install_title}"
}

install_heading() {
  local title="$1" width="$2" columns
  read -r _ columns < <(stty size </dev/tty 2>/dev/null) || true
  if [[ "${columns:-}" =~ ^[0-9]+$ ]] && (( columns > 4 && width > columns - 2 )); then
    width=$((columns - 2))
  fi
  [[ "$title" == 'BackPack / '* ]] || title="BackPack / $title"
  install_line "  $install_mark  ${title:0:width-5}" "$install_title"
  install_rule "$width" "$install_muted"
}

install_prompt() {
  if (( install_colors )); then
    printf '  \033[1;36m%s\033[0m %s ' "$install_cursor" "$1"
  else
    printf '  %s %s ' "$install_cursor" "$1"
  fi
}

install_keys() {
  (( install_live )) || return 0
  local columns keys="  Type a number or use Up/Down  |  Enter select  |  Esc ${1:-back}"
  [[ "$install_border" == '-' ]] || keys="${keys/Up\/Down/↑ ↓}"
  (( ! install_gum )) || keys+='  |  G Gum'
  read -r _ columns < <(stty size </dev/tty 2>/dev/null) || true
  if [[ "${columns:-}" =~ ^[1-9][0-9]*$ ]] && (( columns <= ${#keys} )); then
    keys="  0-9  Up/Down  Enter  Esc"
    [[ "$install_border" == '-' ]] || keys="${keys/Up\/Down/↑ ↓}"
    (( ! install_gum )) || keys+='  G'
    keys="${keys:0:columns-1}"
  fi
  install_line "$keys" "$install_muted"
}

# Options are trusted "value|label" pairs. Numeric entry still uses the
# caller's validation, including comma-separated core selections.
read_install_choice() {
  local fd="$1" destination="$2" prompt="$3" back="$4"
  shift 4
  local next_page= prev_page=
  if [[ "${1:-}" == --pages ]]; then
    next_page="$2" prev_page="$3"
    shift 3
  fi
  if (( ! install_live )); then
    install_prompt "$prompt"
    IFS= read -r -u "$fd" "$destination"
    return $?
  fi
  local key part sequence typed= row shown option index=-1 columns result gum_status choice_count=$#
  local -a options=("$@") gum_options=()
  read -r _ columns < <(stty size <&"$fd" 2>/dev/null) || true
  [[ "${columns:-}" =~ ^[0-9]+$ ]] && (( columns > 8 )) || columns=80
  while true; do
    if (( index >= 0 )); then
      option="${options[index]}"
      row="[ ${option%%|*} ]  ${option#*|}"
    else
      row="$prompt${typed:+ }$typed"
      if [[ -n "$typed" ]] && (( ${#row} > columns - 6 )); then row="$typed"; fi
    fi
    shown="${row:0:columns-6}"
    printf '\r\033[2K'
    if (( index >= 0 && install_colors )); then
      printf '  \033[1;36m%s\033[0m \033[7m %s \033[0m ' "$install_cursor" "${shown:0:columns-8}"
    else
      install_prompt "$shown"
    fi
    if ! IFS= read -rsn 1 -u "$fd" key; then
      printf '\n'
      return 1
    fi
    case "$key" in
      '') printf '\n'; break ;;
      $'\e')
        if ! IFS= read -rsn 1 -t 0.15 -u "$fd" part; then
          typed="$back" index=-1
          printf '\n'
          break
        fi
        [[ "$part" == '[' || "$part" == O ]] || continue
        # Consume the complete CSI sequence, including modifiers.
        sequence=
        for (( result=0; result<16; result++ )); do
          IFS= read -rsn 1 -t 0.05 -u "$fd" part || break
          [[ "$part" != [@-~] ]] || break
          sequence+="$part"
        done
        case "$part" in
          A|Z) key=up ;;
          B) key=down ;;
          H) key=first ;;
          F) key=last ;;
          '~')
            [[ -n "$next_page" ]] || continue
            case "$sequence" in
              5) typed="$prev_page" ;;
              6) typed="$next_page" ;;
              *) continue ;;
            esac
            index=-1
            printf '\n'
            break ;;
          *) continue ;;
        esac ;;
      $'\t')
        if [[ -n "$typed" ]]; then typed+=' '; continue; fi
        key=down ;;
      $'\177'|$'\b') typed="${typed%?}" index=-1; continue ;;
      $'\025') typed= index=-1; continue ;;
      $'\004') printf '\n'; return 1 ;;
      g|G)
        if (( install_gum && choice_count > 1 )) && [[ -z "$typed" ]]; then
          if (( ${#gum_options[@]} == 0 )); then
            for option in "${options[@]}"; do gum_options+=("[ ${option%%|*} ]  ${option#*|}"); done
          fi
          install_gum_screen=1
          printf '\033[?1049h\033[H'
          gum_status=0
          result="$(gum choose --header="$prompt" --height=8 --cursor="$install_cursor " \
            --cursor.foreground=39 --header.foreground=39 --item.foreground='' -- "${gum_options[@]}" <&"$fd")" || gum_status=$?
          printf '\033[?1049l'
          install_gum_screen=0
          if (( gum_status == 0 )); then
            for index in "${!gum_options[@]}"; do
              if [[ "$result" == "${gum_options[index]}" ]]; then printf '\n'; break 2; fi
            done
          fi
          index=-1
          continue
        fi ;;
    esac
    case "$key" in
      up) (( index > 0 )) && index=$((index - 1)) || index=$((choice_count - 1)); typed= ;;
      down) index=$(((index + 1) % choice_count)); typed= ;;
      first) index=0; typed= ;;
      last) index=$((choice_count - 1)); typed= ;;
      [[:print:]]) typed+="$key"; index=-1 ;;
    esac
  done
  if (( index >= 0 )); then typed="${options[index]%%|*}"; fi
  printf -v "$destination" '%s' "$typed"
}

clear_install_screen() {
  if (( install_live )); then printf '\033[H\033[2J'; fi
}

install_counts() {
  local tool state missing="${1:-Pending}"
  local -a components=("${report_order[@]}")
  if (( $# > 1 )); then components=("${@:2}"); fi
  ready=0 failed=0 skipped=0
  for tool in "${components[@]}"; do
    state="${report_status[$tool]:-$missing}"
    case "$state" in
      Installed|Ready|Present|'Built in') ready=$((ready + 1)) ;;
      Failed|Unusable) failed=$((failed + 1)) ;;
      Skipped|Unsupported|'On demand'|'Not selected'|'Not run') skipped=$((skipped + 1)) ;;
    esac
  done
}

component_source() { printf 'https://github.com/%s' "${report_repositories[$1]}"; }

# Workers report named phases to the parent. Raw APT/compiler output stays in
# the full transcript instead of replacing the current core's source URL.
install_step() {
  local phase="$1" message="$2"
  info "$message"
  [[ -n "${install_step_file:-}" ]] || return 0
  printf '%s\n%s\n' "$phase" "$message" > "$install_step_file.next"
  mv -fT -- "$install_step_file.next" "$install_step_file"
}

read_install_step() {
  [[ -n "$install_component" && -n "$install_step_file" && -f "$install_step_file" ]] || return 0
  local phase message
  { IFS= read -r phase && IFS= read -r message; } < "$install_step_file" || return 0
  case "$phase" in
    Failed)
      report_detail[$install_component]="$message" ;;
    Downloading|Installing|Building|Dependencies|Toolchain|Verifying|Present)
      report_status[$install_component]="$phase"
      install_activity="$message" ;;
  esac
}

clear_install_step() {
  if [[ -n "$install_step_file" ]]; then
    rm -f -- "$install_step_file" "$install_step_file.next" "$install_step_file.download" \
      "$install_step_file.download.next" "$install_step_file.download.headers"
  fi
  install_step_file=
}

draw_download_progress() {
  local width="$1" progress="$install_step_file.download" total path bytes percent row ring='( )'
  local filled empty fill_glyph='#' empty_glyph='-'
  local -a rings=('○' '◔' '◑' '◕' '●')
  if [[ "$install_border" != '-' ]]; then
    ring="${rings[SECONDS % 4]}" fill_glyph='━' empty_glyph='─'
  fi
  row="  $ring  Waiting for download data"
  if { IFS= read -r total && IFS= read -r path; } 2>/dev/null < "$progress"; then
    if [[ "$total" == http ]]; then
      # Curl writes one header block per redirect. Count only the last response
      # and use the full file size from Content-Range when resuming a transfer.
      total="$(awk '
        /^HTTP\// { status=$2; lengthValue=rangeValue="" }
        tolower($1)=="content-length:" { sub(/\r$/, "", $2); lengthValue=$2 }
        tolower($1)=="content-range:" { sub(/\r$/, "", $3); split($3, range, "/"); rangeValue=range[2] }
        END { if (status==206) print rangeValue; else if (status==200) print lengthValue }
      ' "$progress.headers" 2>/dev/null)" || total=
    fi
    bytes="$(stat -c '%s' -- "$path" 2>/dev/null)" || bytes=0
    if [[ "$total" =~ ^[1-9][0-9]{0,13}$ ]]; then
      (( bytes <= total )) || bytes="$total"
      percent=$((bytes * 100 / total))
      if [[ "$ring" != '( )' ]]; then ring="${rings[percent / 25]}"; fi
      if (( width >= 48 )); then
        row="  $ring  $percent%  $(format_download_sizes "$bytes" "$total")"
      else
        row="  $ring  $percent%  $(format_download_sizes "$((total - bytes))" 0) left"
      fi
      if (( width - ${#row} >= 18 )); then
        printf -v filled '%*s' "$((percent / 10))" ''
        printf -v empty '%*s' "$((10 - percent / 10))" ''
        row+="   [${filled// /$fill_glyph}${empty// /$empty_glyph}]"
      fi
    else
      row="  $ring  $(format_download_sizes "$bytes" 0) received"
    fi
  fi
  install_line "${row:0:width-1}" "$install_accent"
}

format_download_sizes() {
  LC_ALL=C awk -v received="$1" -v total="$2" '
    function size(n) {
      if (n < 1024) return sprintf("%d B", n)
      if (n < 1048576) return sprintf("%.1f KiB", n / 1024)
      if (n < 1073741824) return sprintf("%.1f MiB", n / 1048576)
      return sprintf("%.1f GiB", n / 1073741824)
    }
    BEGIN {
      printf "%s", size(received)
      if (total > 0) printf " / %s  |  %s left", size(total), size(total - received)
    }
  '
}

draw_install() {
  (( install_live )) || return 0
  read_install_step
  local height width tool row status elapsed=$((SECONDS - install_started))
  local ready failed skipped shown=0 first=0 index=0 marker capacity rows frame name_width=19 repository
  local -a components=("${report_order[@]}")
  if [[ -v BP_HELPERS ]]; then
    components=(backpack)
    for tool in "${report_order[@]:1}"; do
      if helper_requested "$tool"; then components+=("$tool"); fi
    done
  fi
  read -r height width < <(stty size </dev/tty 2>/dev/null || printf '24 80\n') || true
  if [[ ! "${width:-}" =~ ^[0-9]+$ || ! "${height:-}" =~ ^[0-9]+$ ]] ||
      (( width < 28 || height < 12 )); then
    return 0
  fi
  (( width <= 104 )) || width=104
  capacity=$((height - 11))
  if (( capacity < ${#components[@]} )); then
    for tool in "${components[@]}"; do
      [[ "$tool" != "$install_component" ]] || break
      index=$((index + 1))
    done
    first=$((index > capacity / 2 ? index - capacity / 2 : 0))
    if (( first + capacity > ${#components[@]} )); then
      first=$((${#components[@]} - capacity))
    fi
  fi
  rows=$((10 + (${#components[@]} < capacity ? ${#components[@]} : capacity)))
  frame="$height:$width:$rows"
  install_counts Pending "${components[@]}"
  {
    if [[ "$frame" != "$install_frame" ]]; then
      clear_install_screen
    else
      printf '\033[%dA\r' "$rows"
    fi
    row="  $install_mark  BackPack / Installation"
    install_line "${row:0:width-1}" "$install_accent"
    printf -v row '  Linux / %s  |  Elapsed %02d:%02d' "$ARCH" "$((elapsed / 60))" "$((elapsed % 60))"
    install_line "${row:0:width-1}"
    row="  Sequential  |  Selected ${#components[@]}  |  Ready $ready  |  Failed $failed  |  Skipped $skipped"
    if (( width < ${#row} + 1 )); then row="  Ready $ready/${#components[@]} · Failed $failed · Skipped $skipped"; fi
    install_line "${row:0:width-1}"
    install_rule "$((width - 1))"
    (( width >= 38 )) || name_width=$((width - 17))
    repository=REPOSITORY
    (( width >= 64 )) || repository=
    printf -v row '  %-*s %-14s %s' "$name_width" 'COMPONENT' 'STATUS' "$repository"
    install_line "${row:0:width-1}"
    for tool in "${components[@]:first}"; do
      status="${report_status[$tool]:-Pending}"
      marker=' '
      [[ "$tool" != "$install_component" ]] || marker="$install_cursor"
      repository=
      (( width < 64 )) || repository="${report_repositories[$tool]}"
      printf -v row '%s %-*.*s %-14s %s' "$marker" "$name_width" "$name_width" "${report_names[$tool]}" "[$status]" "$repository"
      install_line "${row:0:width-1}" "$(install_tone "$status")"
      shown=$((shown + 1))
      (( shown < capacity )) || break
    done
    install_rule "$((width - 1))"
    if [[ "$install_component" == backpack ]] && (( release_is_local )); then
      row="  Source: Local archive $ASSET"
    elif [[ -n "$install_component" ]]; then
      row="  Source: $(component_source "$install_component")"
      if (( ${#row} >= width )); then row="  Source: ${report_repositories[$install_component]}"; fi
    else
      row=''
    fi
    install_line "${row:0:width-1}"
    if [[ -n "$install_component" && ( "${report_status[$install_component]}" == Downloading || -f "$install_step_file.download" ) ]]; then
      draw_download_progress "$width"
    else
      install_line ''
    fi
    row="  ${install_activity:-Preparing installation}"
    install_line "${row:0:width-1}"
    row='  Ctrl+C to stop. Full output is saved in the installation log.'
    install_line "${row:0:width-1}" "$install_muted"
  } >&"$install_console"
  install_frame="$frame"
}

print_install_report() {
  local status="$1" color="$2" tool row result
  local ready failed skipped
  install_counts 'Not run'
  if [[ "$color" == install_line ]]; then
    install_heading 'BackPack / Installation results' 52
  else
    printf '\n'
    "$color" 'BackPack / Installation results'
  fi
  "$color" "Ready $ready  |  Failed $failed  |  Skipped $skipped"
  if [[ "$color" == install_line ]]; then
    install_rule 32 "$install_muted"
  else
    printf '%-19s %-15s %s\n' 'COMPONENT' 'STATUS' 'SOURCE / DETAIL'
  fi
  for tool in "${report_order[@]}"; do
    result="${report_status[$tool]:-Not run}"
    if [[ "$color" == install_line ]]; then
      case "$result" in Skipped|Unsupported|'On demand'|'Not selected'|'Not run') continue ;; esac
      printf -v row '  %-19s [%s]' "${report_names[$tool]}" "$result"
    else
      printf -v row '%-19s %-15s %s%s' "${report_names[$tool]}" "$result" "$(component_source "$tool")" "${report_detail[$tool]:+ · ${report_detail[$tool]}}"
    fi
    "$color" "$row" "$(install_tone "$result")"
    if [[ "$color" == install_line && ( "$result" == Failed || "$result" == Unusable ) && -n "${report_detail[$tool]:-}" ]]; then
      install_line "    ${report_detail[$tool]}" "$install_error"
    fi
  done
  case "$status" in
    0) "$color" 'Installation complete.' ;;
    130|143) "$color" 'Installation stopped.' "$install_warning" ;;
    *) "$color" "Installation finished with errors (exit $status)." "$install_error" ;;
  esac
  if (( status != 0 )) && [[ -n "$resume_dir" && -f "$resume_dir/plan" ]]; then
    "$color" 'Rerun the installer and choose Continue saved setup.'
  fi
  [[ -z "$log_temp" ]] || printf '\nInstallation log: %s\n' "$install_log"
}

plain_install_line() { printf '%s\n' "$1"; }

finish_install() {
  local status="$1"
  trap - EXIT
  if [[ -n "$install_worker" ]]; then
    stop_install_worker
    report_status[$install_component]=Failed
    report_detail[$install_component]='See the installation log'
  fi
  print_install_report "$status" plain_install_line
  if [[ -n "$log_temp" ]]; then
    exec >&"$install_stdout" 2>&"$install_stderr"
    exec {install_stdout}>&- {install_stderr}>&-
    if ! wait "$log_pid" || ! mv -fT -- "$log_temp" "$install_log"; then
      warn "Could not save the installation log to $install_log"
      rm -f -- "$log_temp"
    fi
  fi
  if (( install_live )); then
    print_install_report "$status" install_line >&"$install_console"
  fi
}

stop_install_worker() {
  local tries
  if [[ -n "$install_worker" ]]; then
    kill -TERM -- "-$install_worker" 2>/dev/null || true
    for (( tries=0; tries<20; tries++ )); do
      kill -0 -- "-$install_worker" 2>/dev/null || break
      sleep 0.1
    done
    kill -KILL -- "-$install_worker" 2>/dev/null || true
    wait "$install_worker" 2>/dev/null || true
    install_worker=
  fi
  clear_install_step
}

install_interrupt() {
  local status="$1"
  trap '' HUP INT TERM
  if (( install_gum_screen )); then printf '\033[?1049l' >&"$install_console"; fi
  stop_install_worker
  if [[ -n "$install_component" ]]; then
    report_status[$install_component]=Stopped
    report_detail[$install_component]='Installation interrupted'
  fi
  exit "$status"
}

run_install_job() {
  local progress_file=
  install_component="$1"
  report_status[$1]="$2"
  shift 2
  install_step_file="$(mktemp "$INSTALL_DIR/.install-step.XXXXXX")"
  if (( install_live )); then progress_file="$install_step_file.download"; fi
  install_activity="Preparing ${report_names[$install_component]}"
  info "${report_names[$install_component]} source: $(component_source "$install_component")"
  draw_install
  # A separate process group lets Ctrl+C stop the installer and every
  # downloader it owns without signalling the caller's terminal.
  set -m
  BP_INSTALL_PROGRESS_FILE="$progress_file" "$@" </dev/null &
  install_worker=$!
  set +m
  if (( install_live )); then
    while kill -0 "$install_worker" 2>/dev/null; do
      sleep 0.5
      draw_install
    done
  fi
  install_job_status=0
  wait "$install_worker" || install_job_status=$?
  read_install_step
  clear_install_step
  if (( install_job_status == 0 )); then
    install_activity="Finished ${report_names[$install_component]}"
  else
    install_activity="${report_names[$install_component]} failed; see the installation log"
  fi
  install_worker=
  install_component=
}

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
    err "  bash ./install.sh link apply 'backpack://…'"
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

INSTALL_OS="$(uname -s)"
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
  local helper known list="${BP_HELPERS:-}"
  [[ -n "$list" ]] || return 0
  if [[ "$list" =~ ^[a-z0-9-]+(,[a-z0-9-]+)*$ ]]; then
    known=",$(IFS=,; printf '%s' "${report_order[*]:1}"),anytls,"
    local -a helpers normalized=()
    IFS=, read -r -a helpers <<< "$list"
    for helper in "${helpers[@]}"; do
      # Existing automation may still use the former launcher ID.
      [[ "$helper" != daggerconnect ]] || helper=dagger-free
      [[ "$known" == *,"$helper",* ]] || break
      normalized+=("$helper")
    done
    if [[ "$known" == *,"$helper",* ]]; then
      local IFS=,
      BP_HELPERS="${normalized[*]}"
      return 0
    fi
  fi
  err 'BP_HELPERS accepts a comma-separated list of optional core IDs (and anytls for sing-box).'
  return 2
}

helper_platform_supported() {
  [[ "$INSTALL_OS" == Linux ]] || return 1
  case "$1" in
    backhaul|waterwall|dagger-free|pengutunnel|pahlavi|paqet|udp-padder|ctunnel|wattunnel|udp2raw|eztunnel) [[ "$ARCH" == amd64 ]] || return 1 ;;
    cptunnel) [[ "$ARCH" == amd64 || "$ARCH" == arm64 ]] || return 1 ;;
    naive) getconf GNU_LIBC_VERSION >/dev/null 2>&1 || return 1 ;;
  esac
  [[ "$1" == matrix || "$ARCH" == amd64 || "$ARCH" == arm64 ]]
}

default_panel_core() {
  [[ "$1" == sing-box || "$1" == naive ]] &&
    (( ! release_is_local && ${#BP_ARGS[@]} == 0 )) &&
    [[ "${BP_HELPERS_ONLY:-0}" != 1 ]] && helper_platform_supported "$1"
}

base_core_label() {
  if default_panel_core sing-box; then
    printf 'BackPack + defaults'
  else
    printf 'BackPack only'
  fi
}

core_picker_row() {
  local width="$1" index="$2" label="$3" status="$4" tone="$5"
  local row prefix='          ' label_width status_width=14 gap='  '
  if [[ -n "$index" ]]; then printf -v prefix '  %-6s  ' "[ $index ]"; fi
  if (( width < 43 )); then
    status_width=9
    gap=' '
    case "$status" in 'Will install') status=Pending ;; Installed) status=Ready ;; esac
  fi
  status="[$status]"
  label_width=$((width - ${#prefix} - status_width - ${#gap}))
  if (( label_width < 1 )); then
    row="$prefix$label $status"
    install_line "${row:0:width}"
    return
  fi
  printf -v row '%s%-*.*s%s' "$prefix" "$label_width" "$label_width" "$label" "$gap"
  if (( install_colors )); then
    printf '%s\033[38;2;%sm%s\033[K\033[0m\n' "$row" "$tone" "$status"
  else
    install_line "$row$status"
  fi
}

core_picker_option() {
  local index="$1" width="$2" tool label tone="$install_muted" status=Missing
  tool="${report_order[$index]}"
  label="${report_names[$tool]}"
  if [[ -v "picker_installed[$tool]" ]]; then
    tone="$install_success"
    status=Installed
  elif ! helper_platform_supported "$tool"; then
    status='N/A'
  fi
  if [[ "$status" != 'N/A' ]]; then picker_choices+=("$index|$label"); fi
  core_picker_row "$width" "$index" "$label" "$status" "$tone"
}

draw_core_picker() {
  local height width capacity first last index row right tool status tone label check='*' keys
  local optional_count=${#picker_optional[@]} reserved=$((6 + ${#picker_included[@]})) compact=0
  local all=${#report_order[@]}
  read -r height width < <(stty size </dev/tty 2>/dev/null || printf '24 80\n') || true
  [[ "${width:-}" =~ ^[0-9]+$ ]] && (( width > 1 )) || width=80
  [[ "${height:-}" =~ ^[0-9]+$ ]] && (( height > 0 )) || height=24
  (( width <= 64 )) || width=64
  capacity=$optional_count
  if (( height < 24 || width < 52 )); then
    compact=1
    reserved=10 # Fixed rows including the prompt. Pagination takes one more row.
  fi
  if (( install_live )); then
    if (( capacity + reserved > height )); then
      capacity=$((height - reserved - 1)) # One more line for page controls.
      (( capacity > 0 )) || capacity=1
    fi
  fi
  install_picker_pages=1
  if (( capacity > 0 )); then install_picker_pages=$(( (optional_count + capacity - 1) / capacity )); fi
  (( install_picker_page < install_picker_pages )) || install_picker_page=$((install_picker_pages - 1))
  first=$((install_picker_page * capacity))
  last=$((first + capacity))
  (( last <= optional_count )) || last=$optional_count

  clear_install_screen
  local installed="${#picker_installed[@]}/${#report_order[@]} installed"
  right="$installed"
  if (( compact )); then right="Linux $ARCH"; fi
  label="$install_mark  BackPack / Choose cores"
  if (( width >= 44 )); then
    printf -v row '  %-*s%s' "$((width - 3 - ${#right}))" "$label" "$right"
  else
    row="  $label"
  fi
  install_line "${row:0:width-1}" "$install_title"
  if (( compact )); then
    row="     $installed"
    install_line "${row:0:width-1}" "$install_muted"
    install_rule "$((width - 1))" "$install_muted"
  fi
  picker_choices=('0|Install included cores')
  row='  [ 0 ]   Install included cores'
  install_line "${row:0:width-1}" "$install_accent"
  if (( compact )); then
    [[ "$install_border" == '-' ]] || check='✓'
    row=' '
    for tool in "${picker_included[@]}"; do
      status='+'
      if [[ -v "picker_installed[$tool]" ]]; then status="$check"; fi
      row+=" $status${report_names[$tool]}"
    done
    if (( width >= ${#row} + 26 )); then row+="   $check ready  + will install"; fi
    install_line "${row:0:width-1}" "$install_muted"
  else
    for tool in "${picker_included[@]}"; do
      status='Will install'; tone="$install_warning"
      if [[ -v "picker_installed[$tool]" ]]; then status=Installed; tone="$install_success"; fi
      core_picker_row "$((width - 1))" '' "${report_names[$tool]}" "$status" "$tone"
    done
  fi
  install_line '  Optional cores' "$install_title"
  for (( index=first; index<last; index++ )); do
    core_picker_option "${picker_optional[$index]}" "$((width - 1))"
  done
  if (( compact )); then install_rule "$((width - 1))" "$install_muted"; fi
  picker_choices+=("$all|All optional cores" "$((all + 1))|Back")
  row="  [ $all ]  All optional cores    [ $((all + 1)) ]  Back"
  if (( width < 49 )); then row="  [$all] All optional  [$((all + 1))] Back"; fi
  install_line "${row:0:width-1}" "$install_accent"
  if (( install_picker_pages > 1 )); then
    row="  Page $((install_picker_page + 1))/$install_picker_pages"
    if (( width >= 48 )); then
      row+="   [ $((all + 2)) ] Next    [ $((all + 3)) ] Prev    PgUp/PgDn"
    else
      row+="  $((all + 2)) Next  $((all + 3)) Prev"
    fi
    install_line "${row:0:width-1}" "$install_muted"
    picker_choices+=("$((all + 2))|Next page" "$((all + 3))|Previous page")
  fi
  keys='  1,3,5 selects several   Up/Down browse   Esc back'
  if (( width < 52 )); then keys='  1,3,5  Up/Down  Esc back'; fi
  [[ "$install_border" == '-' ]] || keys="${keys/Up\/Down/↑ ↓}"
  if (( install_gum )); then keys+='   G Gum'; fi
  if (( install_live )); then
    install_line "${keys:0:width-1}" "$install_muted"
  else
    row='  Enter one or more numbers, e.g. 1,3,5.'
    install_line "${row:0:width-1}" "$install_muted"
  fi
}

draw_install_resume() {
  local selection="$1" explicit="$2" width tool row
  local summary= label='  Saved cores   '
  local -a helpers=()
  read -r _ width < <(stty size </dev/tty 2>/dev/null || printf '24 80\n') || true
  [[ "${width:-}" =~ ^[0-9]+$ ]] && (( width > 1 )) || width=80
  (( width <= 68 )) || width=68
  if [[ "$explicit" != 1 ]]; then
    summary='Automatic'
  elif [[ -z "$selection" ]]; then
    summary="$(base_core_label)"
  else
    IFS=, read -r -a helpers <<< "$selection"
    for tool in "${helpers[@]}"; do summary+="${summary:+, }${report_names[$tool]:-$tool}"; done
    if (( ${#label} + ${#summary} >= width && ${#helpers[@]} > 1 )); then summary="${#helpers[@]} optional cores"; fi
  fi
  clear_install_screen
  install_heading 'BackPack / Resume setup' "$((width - 1))"
  row="$label$summary"
  install_line "${row:0:width-1}"
  if (( working_backpack )); then
    row='  BackPack      Installed'
    install_line "${row:0:width-1}" "$install_success"
  else
    row='  BackPack      Pending'
    install_line "${row:0:width-1}" "$install_muted"
  fi
  install_line ''
  row='  [ 1 ]  Continue saved setup'
  install_line "${row:0:width-1}" "$install_accent"
  row='  [ 2 ]  Choose cores again'
  install_line "${row:0:width-1}"
  row='  [ 0 ]  Back to main menu'
  install_line "${row:0:width-1}" "$install_muted"
  install_line ''
  install_rule "$((width - 1))" "$install_muted"
  install_keys
}

parse_core_selection() {
  local input="$1" count=${#report_order[@]} token index tool all=0
  local -a numbers selection=()
  local -A selected=()
  # Limit each number before arithmetic, and require a number between commas.
  [[ "$input" =~ ^[[:blank:]]*[0-9]{1,2}(([[:blank:]]+|[[:blank:]]*,[[:blank:]]*)[0-9]{1,2})*[[:blank:]]*$ ]] ||
    return 1
  input="${input//,/ }"
  IFS=$' \t' read -r -a numbers <<< "$input"
  for token in "${numbers[@]}"; do
    index=$((10#$token))
    if (( index == 0 )); then continue; fi
    if (( index == count )); then all=1; continue; fi
    (( index < count )) || return 1
    tool="${report_order[$index]}"
    if default_panel_core "$tool" || ! helper_platform_supported "$tool"; then return 1; fi
    selected[$tool]=1
  done
  for index in "${picker_optional[@]}"; do
    tool="${report_order[$index]}"
    if [[ -n "${selected[$tool]:-}" ]] || { (( all )) && helper_platform_supported "$tool"; }; then
      selection+=("$tool")
    fi
  done
  local IFS=,
  BP_HELPERS="${selection[*]}"
}

pick_install_cores() {
  local input menu_input tool index all="${#report_order[@]}"
  local -a picker_choices=() picker_included=(backpack) picker_optional=() page_keys=()
  [[ -n "${install_console:-}" && -z "${BP_HELPERS+x}" &&
      "${BP_HELPERS_ONLY:-0}" != 1 && ${#BP_ARGS[@]} == 0 ]] || return 0
  if ! { exec {menu_input}</dev/tty; } 2>/dev/null; then return 0; fi
  for (( index=1; index<all; index++ )); do
    tool="${report_order[$index]}"
    if default_panel_core "$tool"; then
      picker_included+=("$tool")
    else
      picker_optional+=("$index")
    fi
  done
  if (( install_existing )); then
    picker_installed[backpack]=1
    for tool in "${report_order[@]:1}"; do
      if helper_platform_supported "$tool" && helper_present "$tool"; then picker_installed[$tool]=1; fi
    done
  fi
  install_picker_page=0
  draw_core_picker >&"$install_console"
  while true; do
    page_keys=()
    if (( install_picker_pages > 1 )); then page_keys=(--pages "$((all + 2))" "$((all + 3))"); fi
    if ! read_install_choice "$menu_input" input 'Select cores:' "$((all + 1))" "${page_keys[@]}" "${picker_choices[@]}" >&"$install_console"; then
      install_interrupt 130
    fi
    if [[ "$input" == "$((all + 1))" ]]; then
      exec {menu_input}<&-
      return 1
    fi
    if (( install_picker_pages > 1 )) && [[ "$input" == "$((all + 2))" || "$input" == "$((all + 3))" ]]; then
      if [[ "$input" == "$((all + 2))" ]]; then
        install_picker_page=$(((install_picker_page + 1) % install_picker_pages))
      else
        install_picker_page=$(((install_picker_page + install_picker_pages - 1) % install_picker_pages))
      fi
      draw_core_picker >&"$install_console"
      continue
    fi
    if parse_core_selection "$input"; then break; fi
    install_line '  Invalid selection. Use the listed numbers.' "$install_error" >&"$install_console"
  done
  exec {menu_input}<&-
  install_selected=1
}

# Exact immutable archive pins, obtained from each official release API digest.
helper_spec() {
  helper_tool="$1"; helper_arch="$2"
  case "$helper_tool/$helper_arch" in
    naive/amd64) helper_sha=80214dfea1767f6ecf63a3a79dc9f48b203460f51abc609357fff48dd5844c7d; helper_arch=x64 ;;
    naive/arm64) helper_sha=8f4d917fa39a5d8cf1c17fc12ffd99ba84c015b62b43461d09cc074ca4114d8d ;;
    *) return 1 ;;
  esac
  case "$helper_tool" in
    naive)
      helper_version=v154.0.8037.49-5; helper_repo=klzgrad/naiveproxy
      helper_stem="naiveproxy-$helper_version-linux-$helper_arch"
      helper_asset="$helper_stem.tar.xz"; helper_member="$helper_stem/naive"; helper_kind=xz ;;
  esac
}

# Resolve the pinned entry used by both the installer and the report.
helper_location() {
  helper_spec "$1" "$ARCH" || return 1
  root="/usr/local/lib/backpack/helpers/$helper_tool"
  final="$root/$helper_version-$ARCH"
  helper_exec="$helper_tool"
}

executable_file() { [[ -f "$1" && ! -L "$1" && -x "$1" && -s "$1" ]]; }

helper_present() (
  case "$1" in
    xray)
      root="/usr/local/lib/backpack/helpers/xray"
      "$BIN_PATH" xray installed >/dev/null 2>&1 ||
        { executable_file "$root/current-$ARCH" && timeout 5 "$root/current-$ARCH" version >/dev/null 2>&1; } ||
        { executable_file "$root/v26.3.27-$ARCH/xray" && timeout 5 "$root/v26.3.27-$ARCH/xray" version >/dev/null 2>&1; }
      ;;
    sing-box) "$BIN_PATH" sing-box installed >/dev/null 2>&1 ;;
    gost) "$BIN_PATH" gost-3 installed >/dev/null 2>&1 ;;
    gost-v2) "$BIN_PATH" gost-2 installed >/dev/null 2>&1 ;;
    matrix)
      "$BIN_PATH" matrix installed >/dev/null 2>&1
      ;;
    easytier)
      "$BIN_PATH" easy-mesh installed >/dev/null 2>&1
      ;;
    backhaul|waterwall|pengutunnel|pahlavi|paqet|udp-padder|ctunnel|cptunnel|wattunnel|udp2raw|eztunnel|vortexl2|gretap) "$BIN_PATH" "$1" installed >/dev/null 2>&1 ;;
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
      [[ ! -L "$final" ]] && executable_file "$final/$helper_exec" &&
        timeout 5 "$final/$helper_exec" --version >/dev/null 2>&1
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
      ensure_naive_dependencies || exit 1
      ;;
  esac
  mkdir -p "$root" || exit 1
  stage="$(mktemp -d "$root/.stage.XXXXXX")" || exit 1
  trap 'rm -rf -- "$stage"' EXIT
  archive="$stage/archive"
  fetch_verified "https://github.com/$helper_repo/releases/download/$helper_version/$helper_asset" "$archive" "$helper_sha" || exit 1
  install_step Verifying "Verifying ${report_names[$helper_tool]} checksum"
  actual="$(helper_sha256 "$archive")"
  [[ "$actual" == "$helper_sha" ]] || { err "CHECKSUM MISMATCH for $helper_asset"; exit 1; }
  install_step Installing "Installing ${report_names[$helper_tool]}"
  mkdir "$stage/payload" || exit 1
  case "$helper_kind" in
    raw) mv -- "$archive" "$stage/payload/$helper_exec" || exit 1 ;;
    xz) tar -xJf "$archive" -C "$stage/payload" --strip-components=1 "$helper_member" || exit 1 ;;
  esac
  [[ -f "$stage/payload/$helper_exec" && ! -L "$stage/payload/$helper_exec" && -s "$stage/payload/$helper_exec" ]] || exit 1
  chmod 0755 "$stage/payload" "$stage/payload/$helper_exec" || exit 1
  "$stage/payload/$helper_exec" --version || {
    err "The extracted ${report_names[$helper_tool]} core could not start."
    exit 1
  }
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
  if default_panel_core "$1"; then return 0; fi
  if (( install_existing )) || [[ -n "${BP_HELPERS+x}" ]]; then
    [[ "$list" == *,"$1",* ||
       ( "$1" == sing-box && ( "$list" == *,naive,* || "$list" == *,anytls,* ) ) ]]
    return
  fi
  case "$1" in
    backhaul|waterwall|pengutunnel|pahlavi|paqet|udp-padder)
      [[ "$list" == *,"$1",* ]] ||
        { [[ "${BP_HELPERS_ONLY:-0}" != 1 && "$release_is_local" == 0 && "$ARCH" == amd64 ]] &&
          "$BIN_PATH" "$1" supported >/dev/null 2>&1; }
      ;;
    dagger-free)
      [[ "$list" == *,dagger-free,* ]] ||
        { [[ "${BP_HELPERS_ONLY:-0}" != 1 && "$release_is_local" == 0 ]] &&
          helper_platform_supported "$1" && "$BIN_PATH" daggerconnect supported >/dev/null 2>&1; }
      ;;
    xray|sing-box)
      [[ "$list" == *,"$1",* ]] ||
        { [[ "$1" == sing-box && ( "$list" == *,naive,* || "$list" == *,anytls,* ) ]]; } ||
        { [[ "${BP_HELPERS_ONLY:-0}" != 1 && "$release_is_local" == 0 ]] &&
          "$BIN_PATH" "$1" supported </dev/null >/dev/null 2>&1; }
      ;;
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

ensure_naive_dependencies() {
  command -v xz >/dev/null && return 0
  install_step Dependencies 'Preparing xz-utils from the OS repositories for NaiveProxy'
  if command -v apt-get >/dev/null; then
    apt-get update || return 1
    NEEDRESTART_MODE=l DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends xz-utils || return 1
  elif command -v dnf >/dev/null; then
    dnf install -y xz || return 1
  elif command -v yum >/dev/null; then
    yum install -y xz || return 1
  fi
  command -v xz >/dev/null || { err 'xz is required for the NaiveProxy archive'; return 1; }
  install_step Downloading 'Downloading and installing NaiveProxy'
}

install_easymesh() {
  local attempt output status
  for attempt in 1 2 3; do
    if output=$("$BIN_PATH" easy-mesh install 2>&1); then
      printf '%s\n' "$output"
      return 0
    else
      status=$?
    fi
    printf '%s\n' "$output" >&2
    case "$output" in
      *'context deadline exceeded'*|*'unexpected EOF'*|*'connection reset by peer'*|*'returned HTTP 502'*|*'returned HTTP 503'*|*'returned HTTP 504'*)
        if (( attempt == 3 )); then
          install_step Failed 'GitHub download interrupted after 3 attempts.'
          return "$status"
        fi
        install_step Downloading "GitHub connection interrupted. Retrying Easy-Mesh ($((attempt + 1))/3)"
        sleep "$attempt"
        ;;
      *) return "$status" ;;
    esac
  done
}

install_requested_helper() {
  local tool="$1"
  if [[ -n "$resume_dir" ]]; then
    export BP_INSTALL_DOWNLOAD_DIR="$resume_dir/$tool"
    mkdir -m 0700 -p -- "$BP_INSTALL_DOWNLOAD_DIR" || return 1
  fi
  helper_platform_supported "$tool" || { err "${report_names[$tool]} is unsupported on $(uname -s)/$ARCH"; return 1; }
  install_step Downloading "Downloading and installing ${report_names[$tool]}"
  if [[ "$tool" == udp-padder ]]; then
    install_step Dependencies 'Preparing UDP Padder system packages from the OS repositories'
    ensure_udp_padder_dependencies || return 1
    install_step Downloading 'Downloading and installing UDP Padder'
    "$BIN_PATH" udp-padder install
    return
  fi
  if [[ "$tool" == backhaul || "$tool" == waterwall || "$tool" == pengutunnel || "$tool" == pahlavi || "$tool" == paqet || "$tool" == ctunnel || "$tool" == cptunnel || "$tool" == wattunnel || "$tool" == udp2raw || "$tool" == eztunnel || "$tool" == vortexl2 || "$tool" == gretap ]]; then
    "$BIN_PATH" "$tool" install
    return
  fi
  if [[ "$tool" == xray || "$tool" == sing-box ]]; then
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
    install_easymesh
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
  local tool omni_version dagger_version backhaul_version waterwall_version pengu_version padder_version easy_mesh_version matrix_version gost_version core_version failed=0
  for tool in "${report_order[@]:1}"; do
    if ! helper_platform_supported "$tool"; then
      report_status[$tool]=Unsupported
      if helper_requested "$tool"; then
        err "${report_names[$tool]} is unsupported on $(uname -s)/$ARCH"
        failed=1
      fi
    elif [[ "$tool" == omni ]] && "$BIN_PATH" omni bundled >/dev/null 2>&1 &&
        ! "$BIN_PATH" omni installed >/dev/null 2>&1; then
      report_status[$tool]='Built in'
    elif helper_present "$tool"; then
      report_status[$tool]=Present
      if helper_requested "$tool"; then info "${report_names[$tool]} is already installed. Skipping download."; fi
    elif helper_requested "$tool"; then
      info "Preparing ${report_names[$tool]}..."
      run_install_job "$tool" Downloading install_requested_helper "$tool"
      if (( install_job_status == 0 )); then
        report_status[$tool]=Installed
        if [[ -n "$resume_dir" ]]; then rm -rf -- "$resume_dir/$tool"; fi
        info "${report_names[$tool]} is ready."
      else
        # Discard finished archives from a failed install so a rejected asset
        # cannot keep failing verification on every retry. Keep partial files.
        if [[ -n "$resume_dir" && -d "$resume_dir/$tool" ]]; then
          find "$resume_dir/$tool" -maxdepth 1 -type f -name '*.complete' -delete
        fi
        report_status[$tool]=Failed
        report_detail[$tool]="${report_detail[$tool]:-See the installation log}"
        err "${report_names[$tool]} installation failed (exit $install_job_status)."
        failed=1
      fi
    elif (( install_selected )); then
      report_status[$tool]=Skipped
      report_detail[$tool]='Not selected'
    else
      case "$tool" in
        xray|sing-box|gost|gost-v2|matrix|easytier|dagger-free|backhaul|waterwall|pengutunnel|pahlavi|paqet|udp-padder|ctunnel|cptunnel|wattunnel|udp2raw|eztunnel|vortexl2|gretap) report_status[$tool]='On demand' ;;
        *) report_status[$tool]='Not selected' ;;
      esac
    fi
    draw_install
  done
  if [[ "${report_status[backhaul]}" == Installed || "${report_status[backhaul]}" == Present ]] &&
     backhaul_version="$("$BIN_PATH" backhaul installed 2>/dev/null)"; then
    report_detail[backhaul]="$backhaul_version"
  elif [[ "${report_status[backhaul]}" == 'On demand' && "$ARCH" == amd64 ]]; then
    report_detail[backhaul]='Signed releases from Alfred-1313/Backhaul.'
  fi
  if [[ "${report_status[waterwall]}" == Installed || "${report_status[waterwall]}" == Present ]] &&
     waterwall_version="$("$BIN_PATH" waterwall installed 2>/dev/null)"; then
    report_detail[waterwall]="$waterwall_version"
  elif [[ "${report_status[waterwall]}" == 'On demand' && "$ARCH" == amd64 ]]; then
    report_detail[waterwall]='Signed releases from Alfred-1313/WaterWall.'
  fi
  if [[ "${report_status[pengutunnel]}" == Installed || "${report_status[pengutunnel]}" == Present ]] &&
     pengu_version="$("$BIN_PATH" pengutunnel installed 2>/dev/null)"; then
    report_detail[pengutunnel]="$pengu_version"
  elif [[ "${report_status[pengutunnel]}" == 'On demand' && "$ARCH" == amd64 ]]; then
    report_detail[pengutunnel]='Signed releases from Alfred-1313/PenguTunnel.'
  fi
  for tool in xray sing-box ctunnel cptunnel wattunnel udp2raw eztunnel vortexl2 gretap; do
    if [[ "${report_status[$tool]}" == Installed || "${report_status[$tool]}" == Present ]] &&
       core_version="$("$BIN_PATH" "$tool" installed </dev/null 2>/dev/null)" &&
       [[ "$core_version" == v[0-9]* && "$core_version" != *$'\n'* ]]; then
      report_detail[$tool]="$core_version"
    fi
  done
  if [[ "${report_status[gost]}" == Installed || "${report_status[gost]}" == Present ]] &&
     gost_version="$("$BIN_PATH" gost-3 installed 2>/dev/null)"; then
    report_detail[gost]="$gost_version"
  fi
  if [[ "${report_status[gost-v2]}" == Installed || "${report_status[gost-v2]}" == Present ]] &&
     gost_version="$("$BIN_PATH" gost-2 installed 2>/dev/null)"; then
    report_detail[gost-v2]="$gost_version"
  fi
  if [[ "${report_status[matrix]}" == Installed || "${report_status[matrix]}" == Present ]] &&
     matrix_version="$("$BIN_PATH" matrix installed 2>/dev/null)"; then
    report_detail[matrix]="$matrix_version"
  elif [[ "${report_status[matrix]}" == 'On demand' && "$ARCH" == amd64 ]]; then
    report_detail[matrix]='Signed releases from Alfred-1313/Matrix-Network.'
  fi
  if [[ "${report_status[easytier]}" == Installed || "${report_status[easytier]}" == Present ]] &&
     easy_mesh_version="$("$BIN_PATH" easy-mesh installed 2>/dev/null)"; then
    report_detail[easytier]="$easy_mesh_version"
  elif [[ "${report_status[easytier]}" == 'On demand' ]]; then
    report_detail[easytier]='Signed releases from Alfred-1313/Easy-Mesh.'
  fi
  if [[ "${report_status[udp-padder]}" == Installed || "${report_status[udp-padder]}" == Present ]] &&
     padder_version="$("$BIN_PATH" udp-padder installed 2>/dev/null)"; then
    report_detail[udp-padder]="$padder_version"
  elif [[ "${report_status[udp-padder]}" == 'On demand' && "$ARCH" == amd64 ]]; then
    report_detail[udp-padder]='Signed releases from Alfred-1313/UDP-Padder.'
  fi
  if [[ "${report_status[dagger-free]}" == Installed || "${report_status[dagger-free]}" == Present ]] &&
     dagger_version="$("$BIN_PATH" daggerconnect installed 2>/dev/null)"; then
    report_detail[dagger-free]="$dagger_version"
  elif [[ "${report_status[dagger-free]}" == 'On demand' && "$ARCH" == amd64 ]]; then
    report_detail[dagger-free]='Signed releases from Alfred-1313/DaggerConnect.'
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

# Network setup uses the installer lock and runs before its install log opens.
network_heading() {
  clear_install_screen
  install_heading "$1" 52
}

network_probe_list() {
  local probe="$1" stage="$2" candidate index=0 pid
  shift 2
  local -a workers=()
  for candidate in "$@"; do
    index=$((index + 1))
    "$probe" "$candidate" "$stage" "$index" > "$stage/$index.result" &
    workers+=("$!")
    if (( ${#workers[@]} == 8 || index == $# )); then
      for pid in "${workers[@]}"; do wait "$pid" || true; done
      workers=()
      if (( install_live )); then printf '\r  Checked %d / %d' "$index" "$#"; fi
    fi
  done
  if (( install_live )); then printf '\n'; fi
}

replace_network_config() {
  local target="$1" candidate="$2" staged
  staged="$(mktemp -- "${target}.backpack.XXXXXX")" || return 1
  if { [[ ! -e "$target" ]] || cp -p -- "$target" "$staged"; } &&
     { [[ -e "$target" ]] || chmod 0644 -- "$staged"; } &&
     cat -- "$candidate" > "$staged" && mv -fT -- "$staged" "$target"; then
    return 0
  fi
  rm -f -- "$staged"
  return 1
}

backup_network_config() {
  local target="$1" backup
  mkdir -p -m 0700 -- "$INSTALL_DIR/backups/network" || return 1
  backup="$(mktemp -- "$INSTALL_DIR/backups/network/${target##*/}.XXXXXX")" || return 1
  cp -- "$target" "$backup" || return 1
  printf '%s\n' "$backup"
}

probe_ubuntu_mirror() {
  local mirror="$1" stage="$2" index="$3" speed
  speed="$(LC_ALL=C curl -fsSL --connect-timeout 4 --max-time 12 --max-filesize 4000000 \
    -o "$stage/$index.release" -w '%{speed_download}' -- "${mirror%/}/dists/$VERSION_CODENAME/InRelease")" || return 1
  [[ "$speed" =~ ^[0-9]+([.][0-9]+)?$ ]] || return 1
  grep -qFx -- '-----BEGIN PGP SIGNED MESSAGE-----' "$stage/$index.release" || return 1
  printf '%s\n' "$speed"
}

rewrite_ubuntu_mirror() {
  local file="$1" new_url="$2" known="$3"
  awk -v selected="$new_url" -v known="$known" '
    BEGIN { n = split(known, candidates, " "); for (i = 1; i <= n; i++) { sub(/\/$/, "", candidates[i]); allowed[candidates[i]] = 1 } }
    function replace_urls(line,    out, url, base) {
      out = ""
      while (match(line, /https?:\/\/[^[:blank:]#]+/)) {
        out = out substr(line, 1, RSTART - 1)
        url = substr(line, RSTART, RLENGTH); base = url; sub(/\/$/, "", base)
        line = substr(line, RSTART + RLENGTH)
        if (base in allowed || base ~ /^https?:\/\/(([a-zA-Z0-9-]+\.)?archive|security)\.ubuntu\.com\/ubuntu$/) {
          url = selected; found = 1
        }
        out = out url
      }
      return out line
    }
    {
      continuation = uri && $0 ~ /^[[:blank:]]+[^[:blank:]#]/ && $0 !~ /^[[:blank:]]+[[:alnum:]-]+:/
      uri = ($0 ~ /^URIs:[[:blank:]]*/ || continuation)
      if (uri || $0 ~ /^[[:blank:]]*deb(-src)?[[:blank:]]+/) {
        comment = index($0, "#")
        if (comment) print replace_urls(substr($0, 1, comment - 1)) substr($0, comment)
        else print replace_urls($0)
      } else print
    }
    END { if (!found) exit 1 }
  ' "$file"
}

run_mirror_setup() (
  local ID= VERSION_CODENAME= stage candidate sources selection speed display_speed url backup index
  local red= green= accent= reset= divider='=======================================' ok='+' failed='x' arrow='->'
  local -a working=() ranked=() choices=() mirrors=(
    https://ubuntu.pishgaman.net/ubuntu http://mirror.aminidc.com/ubuntu https://ubuntu.pars.host
    https://ir.ubuntu.sindad.cloud/ubuntu https://ubuntu.shatel.ir/ubuntu https://ubuntu.mobinhost.com/ubuntu
    https://mirror.iranserver.com/ubuntu https://mirror.arvancloud.ir/ubuntu http://ir.archive.ubuntu.com/ubuntu
    https://ubuntu.parsvds.com/ubuntu/
  )
  if [[ "$install_border" != '-' ]]; then ok='✓' failed='✗' arrow='→'; fi
  if (( install_colors )); then
    printf -v red '\033[38;2;%sm' "$install_error"
    printf -v green '\033[38;2;%sm' "$install_success"
    printf -v accent '\033[38;2;%sm' "$install_accent"
    reset=$'\033[0m'
  fi
  clear_install_screen
  printf '\n%s%s%s\n    Ubuntu Mirror Speed Tester\n%s%s%s\n\n' \
    "$accent" "$divider" "$reset" "$accent" "$divider" "$reset"
  if [[ -r /etc/os-release ]]; then . /etc/os-release; fi
  if [[ "$ID" != ubuntu || ! "$VERSION_CODENAME" =~ ^[a-z]+$ || ( "$ARCH" != amd64 && "$ARCH" != 386 ) ]]; then
    install_line '  These mirrors serve Ubuntu x86 packages.' "$install_warning"
    return 1
  fi
  sources=/etc/apt/sources.list.d/ubuntu.sources
  [[ -f "$sources" ]] || sources=/etc/apt/sources.list
  if [[ ! -f "$sources" || -L "$sources" ]] || ! command -v curl >/dev/null; then
    install_line '  Mirror setup requires curl and a standard Ubuntu sources file.' "$install_error"
    return 1
  fi
  stage="$(mktemp -d)" || return 1
  trap 'rm -rf -- "$stage"' EXIT
  printf 'Testing mirrors... (this may take a moment)\n\n'
  for index in "${!mirrors[@]}"; do
    url="${mirrors[$index]}"
    if speed="$(probe_ubuntu_mirror "$url" "$stage" "$index" 2>/dev/null)"; then
      display_speed="$(LC_ALL=C awk -v bytes="$speed" 'BEGIN {
        if (bytes >= 1048576) printf "%.2f MiB/s", bytes / 1048576
        else printf "%.1f KiB/s", bytes / 1024
      }')"
      working+=("$speed $url $display_speed")
      printf '  %s%s%s [%d] %s%s%s\n      %s Speed: %s%s%s\n\n' \
        "$green" "$ok" "$reset" "$((index + 1))" "$accent" "$url" "$reset" "$arrow" "$green" "$display_speed" "$reset"
    else
      printf '  %s%s%s [%d] %s%s%s\n      %s %sFailed to connect%s\n\n' \
        "$red" "$failed" "$reset" "$((index + 1))" "$accent" "$url" "$reset" "$arrow" "$red" "$reset"
    fi
  done
  printf '%s%s%s\n    Ranking by Speed (Working Mirrors)\n%s%s%s\n\n' \
    "$accent" "$divider" "$reset" "$accent" "$divider" "$reset"
  if (( ${#working[@]} == 0 )); then
    printf '%sNo working mirrors found.%s\n' "$red" "$reset"
    return 1
  fi
  mapfile -t ranked < <(printf '%s\n' "${working[@]}" | LC_ALL=C sort -k1,1nr -k2,2)
  for index in "${!ranked[@]}"; do
    read -r _ url display_speed <<< "${ranked[$index]}"
    choices+=("$((index + 1))|$url")
    printf '[%d] %s%s%s\n    Speed: %s%s%s\n\n' \
      "$((index + 1))" "$accent" "$url" "$reset" "$green" "$display_speed" "$reset"
  done
  printf '%s%s%s\n[0] Back to main menu\n' "$accent" "$divider" "$reset"
  choices+=('0|Back to main menu')
  install_keys
  while true; do
    read_install_choice "$menu_input" selection "Select a mirror number to use (1-${#ranked[@]}):" 0 "${choices[@]}" || return 2
    [[ "$selection" != 0 ]] || return 2
    if [[ "$selection" =~ ^[1-9][0-9]?$ ]] && (( selection <= ${#ranked[@]} )); then break; fi
    printf '%sInvalid selection. Enter a mirror number or 0 to go back.%s\n' "$red" "$reset"
  done
  read -r _ url _ <<< "${ranked[selection - 1]}"
  clear_install_screen
  printf '%s %s%s%s\n\n%sSetting mirror to:%s %s%s%s\n' \
    "$arrow" "$green" "$selection" "$reset" "$green" "$reset" "$accent" "$url" "$reset"
  candidate="$stage/${sources##*/}"
  if ! rewrite_ubuntu_mirror "$sources" "$url" "${mirrors[*]}" > "$candidate"; then
    install_line '  No Ubuntu archive entry could be updated in this file.' "$install_error"
    return 1
  fi
  printf '%sRunning apt-get update...%s\n' "$accent" "$reset"
  if ! apt-get -o "Dir::Etc::sourcelist=$candidate" -o 'Dir::Etc::sourceparts=-' \
    -o 'APT::Get::List-Cleanup=0' -o 'APT::Update::Error-Mode=any' update; then
    install_line '  APT could not validate the selected mirror.' "$install_error"
    return 1
  fi
  backup="$(backup_network_config "$sources")" || return 1
  replace_network_config "$sources" "$candidate" || return 1
  printf '%sDone! Mirror updated successfully.%s\n' "$green" "$reset"
  install_line "  Backup           $backup" "$install_muted"
)

dns_query_time() {
  local server="$1" name="$2"
  LC_ALL=C dig -r ${server:+"@$server"} "$name" A +time=1 +tries=1 +noall +comments +answer +stats 2>/dev/null |
    awk '/status: NOERROR,/ { ok = 1 } $4 == "A" && $5 ~ /^[0-9.]+$/ { answer = 1 }
         /^;; Query time:/ && $4 ~ /^[0-9]+$/ { time = $4 }
         END { if (ok && answer && time != "") print time; else exit 1 }'
}

probe_dns_resolver() {
  local server="$1" first second
  first="$(dns_query_time "$server" google.com.)" && second="$(dns_query_time "$server" github.com.)" || return 1
  printf '%d %s\n' "$(( (first + second + 1) / 2 ))" "$server"
}

install_dns_selection() {
  local mode="$1" target="$2" candidate="$3" backup= server
  shift 3
  if [[ "$mode" == resolved ]]; then
    mkdir -p -- "${target%/*}" || return 1
    { printf '[Resolve]\nDNS=\nDNS='; printf '%s ' "$@"; printf '\nDomains=~.\n'; } > "$candidate"
  else
    { for server in "$@"; do printf 'nameserver %s\n' "$server"; done
      awk '$1 != "nameserver"' "$target"; } > "$candidate"
  fi
  [[ ! -L "$target" ]] || return 1
  if [[ -f "$target" ]]; then backup="$(backup_network_config "$target")" || return 1; fi
  replace_network_config "$target" "$candidate" || return 1
  if { [[ "$mode" != resolved ]] || systemctl restart systemd-resolved; } && dns_query_time '' github.com. >/dev/null; then
    install_line "  DNS applied    $*" "$install_success"
    [[ -z "$backup" ]] || install_line "  Backup         $backup" "$install_muted"
    return 0
  fi
  install_line '  Resolution failed after applying DNS. Restoring the previous settings.' "$install_error"
  if [[ -n "$backup" ]]; then replace_network_config "$target" "$backup" || return 1
  else rm -f -- "$target" || return 1
  fi
  if [[ "$mode" == resolved ]]; then systemctl restart systemd-resolved || return 1; fi
  return 1
}

run_dns_setup() (
  local resolv=/etc/resolv.conf target=/etc/resolv.conf mode=file stage count limit=3 choice server time index
  local -a current=() servers=() ranked=() selected=() choices=()
  network_heading 'DNS / Resolver selection'
  if [[ -L "$resolv" && "$(readlink -f -- "$resolv")" == /run/systemd/resolve/* ]] &&
      command -v resolvectl >/dev/null && systemctl is-active --quiet systemd-resolved; then
    mode=resolved
    target=/etc/systemd/resolved.conf.d/90-backpack-dns.conf
    limit=5
    mapfile -t current < <(resolvectl dns | awk -F ': ' 'NF>1 { n=split($2, entries, " "); for(i=1;i<=n;i++) if(entries[i] && !seen[entries[i]]++) print entries[i] }')
  elif [[ -f "$resolv" && ! -L "$resolv" ]]; then
    mapfile -t current < <(awk '$1 == "nameserver" && !seen[$2]++ { print $2 }' "$resolv")
  else
    install_line '  The system resolver uses an unsupported configuration manager.' "$install_error"
    return 1
  fi
  # Unique resolver addresses supplied with dns.sh.
  servers=(
    217.218.155.155 185.20.163.4 78.157.42.101 31.24.234.37 2.189.44.44 185.20.163.2
    194.60.210.66 217.218.127.127 2.188.21.130 31.24.200.4 2.185.239.138 5.145.112.39
    85.185.85.6 217.219.132.88 178.22.122.100 194.36.174.1 185.53.143.3 80.191.209.105
    78.157.42.100 213.176.123.5 185.55.226.26 185.161.112.38 194.225.152.10 2.188.21.131
    2.188.21.132 10.202.10.10 37.156.145.21 37.156.145.229 46.224.1.42 80.191.40.41
    81.91.144.116 91.245.229.1 91.99.101.12 92.119.56.162 185.47.48.26 185.51.200.2
    185.51.200.10 185.51.200.50 185.55.225.25 185.97.117.187 185.113.59.253 185.161.112.33
    185.161.112.34 185.187.84.15 185.231.182.126 194.225.62.80 194.225.73.141 194.225.152.12
    185.105.239.2 185.105.239.3 185.118.144.130 185.128.240.10 185.208.174.4 185.208.174.5
    194.36.174.161 185.187.54.24 185.213.10.174 185.192.112.15 185.192.112.16 185.234.28.25
    193.151.136.5 193.151.136.6 185.47.49.34 185.210.240.10 185.210.240.11 8.8.8.8
    8.8.4.4 1.1.1.1 1.0.0.1 9.9.9.9 149.112.112.112 208.67.222.222
    208.67.220.220 185.228.168.9 185.228.169.9 76.76.2.0 76.76.10.0 94.140.14.14
    94.140.15.15 45.90.28.0 45.90.30.0 64.6.64.6 64.6.65.6 8.26.56.26
    8.20.247.20 77.88.8.8 77.88.8.1 1.1.1.2 1.0.0.2 9.9.9.11
    149.112.112.11 185.228.168.168 185.228.169.168 94.140.14.15 94.140.15.16 45.90.28.10
    45.90.30.10 76.76.2.1 76.76.10.1 74.82.42.42 192.71.245.208 89.233.43.71
    193.138.218.74 91.239.100.100 89.233.43.90 37.235.1.174 37.235.1.177 156.154.70.1
    156.154.71.1 176.103.130.130 176.103.130.131 94.130.180.225 94.130.180.226 94.130.180.227
  )
  for (( index=1; index<=limit; index++ )); do choices+=("$index|$index DNS server(s)"); done
  choices+=('0|Back to main menu')
  while true; do
    install_line "  Configured resolvers   ${#current[@]}" "$install_title"
    for server in "${current[@]}"; do install_line "    $server" "$install_muted"; done
    install_keys
    while true; do
      read_install_choice "$menu_input" count "DNS servers to apply [1-$limit, default 2, 0 to go back]:" 0 "${choices[@]}" || return 2
      count=${count:-2}
      [[ "$count" != 0 ]] || return 2
      if [[ "$count" =~ ^[1-5]$ ]] && (( count <= limit )); then break; fi
      install_line "  Enter a number from 1 to $limit." "$install_error"
    done
    network_heading 'DNS / Resolver results'
    if (( ${#ranked[@]} == 0 )); then
      if ! command -v dig >/dev/null; then
        install_line '  Installing the DNS query tool (dnsutils).' "$install_accent"
        if ! command -v apt-get >/dev/null || ! apt-get update || ! apt-get install -y --no-install-recommends dnsutils; then
          install_line '  Install dig with your package manager to run the DNS test.' "$install_error"
          return 1
        fi
      fi
      stage="$(mktemp -d)" || return 1
      trap 'rm -rf -- "$stage"' EXIT
      install_line '  Testing real DNS replies for google.com and github.com.' "$install_muted"
      network_probe_list probe_dns_resolver "$stage" "${servers[@]}"
      mapfile -t ranked < <(LC_ALL=C sort -k1,1n -k2,2 "$stage"/*.result)
      if (( ${#ranked[@]} == 0 )); then
        install_line '  No resolver returned valid answers for both names.' "$install_error"
        return 1
      fi
    fi
    if (( count > ${#ranked[@]} )); then
      install_line "  Only ${#ranked[@]} resolvers passed. Showing the available selection." "$install_warning"
      count=${#ranked[@]}
    fi
    install_line ''
    install_line '  Fastest working resolvers' "$install_title"
    install_line '    RESOLVER            LATENCY' "$install_muted"
    selected=()
    for ((index = 0; index < count; index++)); do
      read -r time server <<< "${ranked[$index]}"
      selected+=("$server")
      printf '    %-18s  %4d ms\n' "$server" "$time"
    done
    install_keys
    while true; do
      read_install_choice "$menu_input" choice 'Apply this selection? [y/N, 0 to go back]:' 0 \
        'y|Apply resolvers' 'n|Cancel' '0|Choose the number again' || return 2
      case "$choice" in
        0) break ;;
        y|Y) install_dns_selection "$mode" "$target" "$stage/resolvers" "${selected[@]}"; return $? ;;
        ''|n|N) return 0 ;;
        *) install_line '  Enter y, n, or 0.' "$install_error" ;;
      esac
    done
    network_heading 'DNS / Resolver selection'
  done
)

choose_installer_action() {
  local input menu_input result
  [[ -n "${install_console:-}" && ! -v BP_HELPERS &&
     "${BP_HELPERS_ONLY:-0}" != 1 && ${#BP_ARGS[@]} == 0 ]] || return 0
  if ! { exec {menu_input}</dev/tty; } 2>/dev/null; then return 0; fi
  while true; do
    network_heading 'Server setup'
    install_line '  [ 1 ]  Install   BackPack and optional cores' "$install_accent"
    install_line '  [ 2 ]  Mirror    Ubuntu package sources'
    install_line '  [ 3 ]  DNS       Fastest working resolvers'
    install_line '  [ 0 ]  Exit' "$install_muted"
    install_line ''
    install_keys exit
    while true; do
      read_install_choice "$menu_input" input 'Select an option:' 0 \
        '1|Install' '2|Mirror' '3|DNS' '0|Exit' || exit 0
      if [[ "$input" =~ ^[0-3]$ ]]; then break; fi
      install_line '  Enter 0, 1, 2, or 3.' "$install_error"
    done
    result=0
    case "$input" in
      0) exit 0 ;;
      1) exec {menu_input}<&-; return 0 ;;
      2) run_mirror_setup || result=$? ;;
      3) run_dns_setup || result=$? ;;
    esac
    if (( result == 2 )); then continue; fi  # Back from the selection screen
    if (( result != 0 )); then install_line '  Setup did not complete.' "$install_error"; fi
    while true; do
      read_install_choice "$menu_input" input '[ 0 ]  Back to main menu (or press Enter):' 0 \
        '0|Back to main menu' || exit 0
      if [[ -z "$input" || "$input" == 0 ]]; then break; fi
      install_line '  Enter 0 to go back.' "$install_error"
    done
  done
}

helpers_validate || exit $?

ASSET="backpack_linux_${ARCH}.tar.gz"

if command -v flock >/dev/null; then
  # Hold the lock while workers run, including after an SSH session hangs up.
  mkdir -m 0700 -p -- "$INSTALL_DIR/.installer"
  if [[ -L "$INSTALL_DIR/.installer" || "$(stat -c '%u:%a' -- "$INSTALL_DIR/.installer")" != "$EUID:700" ]]; then
    err 'The installer state directory must be private and owned by the installer user.'
    exit 1
  fi
  exec {install_lock}>"$INSTALL_DIR/.installer/lock"
  flock -n "$install_lock" || { err 'Another BackPack installation is still running. Retry once it finishes.'; exit 1; }
  # Setup links are one-shot commands. Never retain their arguments on disk.
  if (( ${#BP_ARGS[@]} == 0 )); then resume_dir="$INSTALL_DIR/.installer/pending"; fi
fi

trap 'install_interrupt 130' HUP INT
trap 'install_interrupt 143' TERM
if [[ ! -v BP_INSTALL_RESUME ]]; then choose_installer_action >&"${install_console:-1}"; fi

prepare_install_plan() {
  local mode="$ARCH:${BP_BUILD_FROM_SOURCE:-0}:${BP_HELPERS_ONLY:-0}:$release_is_local"
  local decision="${BP_INSTALL_RESUME:-}" input menu_input can_resume=0
  local -a saved=()
  case "$decision" in ''|0|1) ;; *) err 'BP_INSTALL_RESUME must be 0 or 1.'; return 2 ;; esac
  if [[ -n "$resume_dir" && -f "$resume_dir/plan" ]]; then
    mapfile -t saved < "$resume_dir/plan"
    if [[ "${saved[0]:-}" == "$mode" && "${saved[1]:-}" =~ ^[01]$ && "${saved[2]:-}" =~ ^[01]$ && ${#saved[@]} == 4 ]]; then
      can_resume=1
    elif [[ "$decision" == 1 ]]; then
      err 'The previous installation used a different mode. Rerun it with the original settings.'
      return 2
    fi
  elif [[ -n "$resume_dir" && "$decision" == 1 ]]; then
    err 'No previous installation is available to resume.'
    return 2
  fi
  while true; do
    if (( can_resume )); then
      if [[ -z "$decision" && -n "${install_console:-}" && -z "${BP_HELPERS+x}" ]] &&
         { exec {menu_input}</dev/tty; } 2>/dev/null; then
        draw_install_resume "${saved[3]}" "${saved[2]}" >&"$install_console"
        while [[ -z "$decision" ]]; do
          if ! read_install_choice "$menu_input" input 'Select an option:' 0 \
            '1|Continue saved setup' '2|Choose cores again' '0|Back to main menu' >&"$install_console"; then
            install_interrupt 130
          fi
          case "$input" in
            0)
              choose_installer_action >&"$install_console"
              draw_install_resume "${saved[3]}" "${saved[2]}" >&"$install_console"
              ;;
            1) decision=1 ;;
            2) decision=0 ;;
            *) install_line '  Invalid choice. Enter 0, 1, or 2.' "$install_error" >&"$install_console" ;;
          esac
        done
        exec {menu_input}<&-
      fi
      if [[ -z "$decision" ]]; then
        decision=1
        if [[ -n "${BP_HELPERS+x}" && ( "${saved[2]}" != 1 || "$BP_HELPERS" != "${saved[3]}" ) ]]; then
          decision=0
        fi
      fi
      if [[ "$decision" == 1 ]]; then
        install_existing="${saved[1]}"
        if [[ "${saved[2]}" == 1 ]]; then BP_HELPERS="${saved[3]}"; else unset BP_HELPERS; fi
        helpers_validate || return 2
        install_selected="${saved[2]}"
        resumed=1
        break
      fi
    fi
    if pick_install_cores; then break; fi
    decision=
    if (( ! can_resume )); then choose_installer_action >&"$install_console"; fi
  done
  mkdir -p /etc/backpack "$INSTALL_DIR/backups"
  start_install_log
  trap 'finish_install "$?"' EXIT
  if (( resumed )); then
    info 'Resuming the previous installation. Verified installed components will be kept.'
    return
  fi
  if (( install_selected )); then info "Optional cores selected: ${BP_HELPERS:-none}"; fi
  if [[ -n "$resume_dir" ]]; then
    local explicit=0
    [[ ! -v BP_HELPERS ]] || explicit=1
    mkdir -m 0700 -p -- "$resume_dir"
    rm -f -- "$resume_dir/backpack.sha256"
    printf '%s\n' "$mode" "$install_existing" "$explicit" "${BP_HELPERS:-}" > "$resume_dir/plan.new"
    mv -T -- "$resume_dir/plan.new" "$resume_dir/plan"
  fi
}

complete_install_plan() {
  if [[ -n "$resume_dir" ]]; then rm -rf -- "$resume_dir"; fi
  if [[ -n "${install_lock:-}" ]]; then exec {install_lock}>&-; fi
}

ensure_curl() {
  command -v curl >/dev/null 2>&1 && return 0
  if command -v apt-get >/dev/null 2>&1; then
    apt-get update >/dev/null 2>&1 &&
      NEEDRESTART_MODE=l DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends curl ca-certificates >/dev/null 2>&1 || true
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y curl ca-certificates >/dev/null 2>&1 || true
  elif command -v yum >/dev/null 2>&1; then
    yum install -y curl ca-certificates >/dev/null 2>&1 || true
  elif command -v apk >/dev/null 2>&1; then
    apk add --no-cache curl ca-certificates >/dev/null 2>&1 || true
  fi
  command -v curl >/dev/null 2>&1
}

# fetch <url> <out> — straight to GitHub, so TLS terminates there.
fetch() {
  local url="$1" out="$2"
  shift 2
  info "Downloading: ${url}"
  if command -v curl >/dev/null 2>&1 || ensure_curl; then
    curl -fsSL --connect-timeout 15 --max-time 300 --speed-limit 1024 --speed-time 30 "$@" "$url" -o "$out"
    return
  fi
  if command -v wget >/dev/null 2>&1; then
    wget -q --timeout=30 -O "$out" "$url"
    return
  fi
  err "curl or wget is required to download BackPack."
  return 1
}

fetch_asset() {
  local url="$1" out="$2" progress="${BP_INSTALL_PROGRESS_FILE:-}" status=0
  shift 2
  if [[ -z "$progress" ]]; then
    fetch "$url" "$out" "$@"
    return
  fi
  : > "$progress.headers"
  printf 'http\n%s\n' "$out" > "$progress.next"
  mv -fT -- "$progress.next" "$progress"
  fetch "$url" "$out" -D "$progress.headers" "$@" || status=$?
  rm -f -- "$progress" "$progress.headers"
  return "$status"
}

# A checksum ties a saved partial file to one asset, even when latest keeps
# pointing at the same release tag while its archive changes.
fetch_verified() {
  local url="$1" out="$2" expected="$3" file status=0 digest
  [[ "$expected" =~ ^[a-fA-F0-9]{64}$ ]] || return 1
  file="$out"
  if [[ -n "$resume_dir" ]]; then file="${BP_INSTALL_DOWNLOAD_DIR:-$resume_dir}/$expected.part"; fi
  if [[ -s "$file" && "$file" != "$out" ]]; then
    digest="$(helper_sha256 "$file")"
    if [[ "$digest" == "$expected" ]]; then
      install_step Verifying "Reusing downloaded ${url##*/}."
    else
      info "Resuming download at $(stat -c '%s' "$file") bytes: $url"
      fetch_asset "$url" "$file" -C - || status=$?
      case "$status" in
        0) ;;
        33|36) rm -f -- "$file" ;;
        *) return "$status" ;;
      esac
      if [[ -f "$file" && "$(helper_sha256 "$file")" != "$expected" ]]; then rm -f -- "$file"; fi
    fi
  fi
  if [[ ! -s "$file" || "$file" == "$out" ]]; then fetch_asset "$url" "$file" || return $?; fi
  if [[ "$(helper_sha256 "$file")" != "$expected" ]]; then
    err "CHECKSUM MISMATCH for ${url##*/}"
    rm -f -- "$file"
    return 2
  fi
  if [[ "$file" != "$out" ]]; then
    # Keep the verified archive available until installation succeeds.
    (ln -- "$file" "$out.reuse" 2>/dev/null || cp -- "$file" "$out.reuse") && mv -fT -- "$out.reuse" "$out"
  fi
}

# verify_asset <file> <sumsfile>
# Confirms the downloaded archive matches the checksum published with the
# release. This matters most on restricted networks: the archive usually
# arrives through a third-party mirror, and without this there is nothing
# stopping that mirror from substituting a different binary.
verify_asset() {
  local file="$1" sums="$2"
  local expected actual
  install_step Verifying 'Verifying the BackPack release checksum'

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

find_local_release() {
  local candidate
  for candidate in "$SCRIPT_DIR/release/$ASSET" "$SCRIPT_DIR/dist/$ASSET" "$SCRIPT_DIR/$ASSET"; do
    [[ -f "$candidate" ]] || continue
    if trusted_dir "${candidate%/*}"; then
      local_release_asset="$candidate"
      release_is_local=1
      return
    fi
    warn "Ignoring $candidate because its directory is world-writable."
  done
}

install_release() {
  local archive="$1/$ASSET" sums="$1/SHA256SUMS"
  if (( release_is_local )); then
    local localsums="${local_release_asset%/*}/SHA256SUMS"
    info "Using local release asset: ${local_release_asset}"
    cp -- "$local_release_asset" "$archive" || return 1
    if [[ -f "$localsums" ]]; then
      verify_asset "$archive" "$localsums" || exit 1
    else
      warn "No SHA256SUMS beside the local asset — installing it unverified."
    fi
    return 0
  fi

  # 2) The latest GitHub release.
  # 3) Verify against the checksums published with the same release. An archive
  #    that cannot be verified is not installed: this binary runs as root, and
  #    the offline install in the README is always available as a way out.
  if ! fetch "https://github.com/${REPO}/releases/latest/download/SHA256SUMS" "$sums"; then
    if (( working_backpack && ! upgrading_upstream )); then
      install_step Present 'Could not check the latest release. Using the installed BackPack for core installation.'
      return 0
    fi
    if (( upgrading_upstream )); then
      err 'Could not check the fork release. The original BackPack is still installed.'
      return 1
    fi
    err "Could not fetch SHA256SUMS, so the download cannot be verified."
    err "Refusing to install it. Install offline instead — see the README."
    exit 1
  fi
  local expected installed_digest status=0
  expected="$(awk -v asset="$ASSET" '$2 == asset || $2 == "*" asset {print $1; exit}' "$sums")"
  installed_digest="$(awk -v asset="$ASSET" '$1 == "#" && $2 == "binary-sha256" && $3 == asset {print $4; exit}' "$sums")"
  if (( working_backpack )) && [[ "$installed_digest" =~ ^[a-fA-F0-9]{64}$ ]] &&
     [[ "$(helper_sha256 "$BIN_PATH")" == "$installed_digest" ]]; then
    install_step Present 'BackPack is already current. Skipping download.'
    return 0
  fi
  install_step Downloading 'Preparing the BackPack release archive'
  fetch_verified "https://github.com/${REPO}/releases/latest/download/${ASSET}" "$archive" "$expected" || status=$?
  if (( status == 2 )); then exit 1; fi
  if (( status != 0 )) && [[ -n "$resume_dir" && -s "$resume_dir/$expected.part" ]]; then
    err 'BackPack download interrupted. The partial file was saved.'
    exit 1
  fi
  if (( status != 0 )); then return 1; fi
  if ! verify_asset "$archive" "$sums"; then
    err "Refusing to install an archive that could not be verified."
    err "Install offline instead — see the README."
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
  local stage="$1"
  tar -xzf "$stage/$ASSET" -C "$stage" backpack || return 1
  if ! check_release_binary "$stage/backpack"; then
    err 'The extracted BackPack binary could not start.'
    return 1
  fi
  install_backpack_binary "$stage/backpack"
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
  local garch file out want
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
    if fetch_verified "$u" "$out" "$want"; then
      info "Go toolchain checksum verified: ${want:0:16}..."
      return 0
    fi
    warn "Toolchain download failed or stalled, trying next source..."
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
  local candidate archive
  candidate="$(command -v go || true)"
  if [[ -n "$candidate" ]] && go_new_enough "$candidate"; then
    GO_BIN="$candidate"
  elif [[ -x /usr/local/go/bin/go ]] && go_new_enough /usr/local/go/bin/go; then
    GO_BIN=/usr/local/go/bin/go
  else
    warn "Installing Go ${GO_VERSION}..."
    archive="$(mktemp "$INSTALL_DIR/.go.XXXXXX")"
    if ! download_go "$archive"; then
      rm -f -- "$archive"
      err "Could not obtain Go."
      exit 1
    fi
    rm -rf /usr/local/go && tar -C /usr/local -xzf "$archive"
    rm -f -- "$archive"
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

backup_upstream_installation() (
  local candidate="$1" version config backup unit
  version="$("$candidate" -v)" || return 1
  if ! grep -Fqx "https://github.com/$REPO" <<<"$version"; then
    err "The replacement binary does not identify itself as $REPO."
    return 1
  fi

  install_step Verifying 'Checking existing tunnel configurations with the fork'
  for config in /etc/backpack/*.toml; do
    [[ -f "$config" ]] || continue
    if ! "$candidate" check -c "$config" >/dev/null 2>&1; then
      err "The fork could not validate ${config##*/}. The original BackPack is still installed."
      return 1
    fi
  done

  umask 077
  backup="$(mktemp -d "$INSTALL_DIR/backups/pre-fork.XXXXXX")" || return 1
  if ! cp -p -- "$BIN_PATH" "$backup/backpack" ||
     ! cp -a -- /etc/backpack "$backup/config" ||
     ! mkdir -- "$backup/units"; then
    err "Could not back up the original BackPack in $backup."
    return 1
  fi
  for unit in /etc/systemd/system/backpack-*.service /etc/systemd/system/backpack-*.service.d; do
    [[ -e "$unit" || -L "$unit" ]] || continue
    cp -a -- "$unit" "$backup/units/" || return 1
  done
  install_step Installing "Original BackPack backed up in $backup"
)

install_backpack_binary() (
  local stage update_lock panel_active=0 pending_restart=0 interrupted=0
  install_step Installing 'Installing BackPack and updating the active web panel'
  stage="$(mktemp -d "${BIN_PATH%/*}/.backpack-install.XXXXXX")" || return 1
  finish_binary_install() {
    if (( pending_restart )) && [[ ! -e "$stage/backpack" ]]; then
      err 'The web panel did not finish restarting. Restoring the previous BackPack binary.'
      mv -fT -- "$stage/previous" "$BIN_PATH" || return 1
      if (( interrupted )); then
        systemctl --no-block restart backpack-webui.service
      else
        systemctl restart backpack-webui.service
      fi || warn 'The previous panel could not be restarted. Check its service log.'
    fi
    rm -f -- "$stage/backpack" "$stage/previous"
    rmdir -- "$stage"
  }
  trap finish_binary_install EXIT
  trap 'interrupted=1; exit 130' HUP INT
  trap 'interrupted=1; exit 143' TERM
  install -m 0755 "$1" "$stage/backpack" || return 1
  if (( upgrading_upstream )); then
    if command -v flock >/dev/null; then
      exec {update_lock}>>/etc/backpack/.update.lock || return 1
      flock -n "$update_lock" || { err 'Another BackPack update is in progress.'; return 1; }
    fi
    backup_upstream_installation "$stage/backpack" || return 1
  else
    printf '%s\n' "$INSTALL_DIR" > /etc/backpack/install_path || return 1
  fi
  if [[ -x "$BIN_PATH" ]] && command -v systemctl >/dev/null &&
     systemctl is-active --quiet backpack-webui.service; then
    panel_active=1
    cp -a -- "$BIN_PATH" "$stage/previous" || return 1
    pending_restart=1
  fi
  # Publish only the checked binary and leave the old inode available to
  # tunnel processes. Staging beside the target keeps the rename atomic.
  mv -fT -- "$stage/backpack" "$BIN_PATH" || return 1
  if (( panel_active )); then
    info 'Restarting the web panel on the installed build...'
    if ! systemctl restart backpack-webui.service; then
      return 1
    fi
    if (( upgrading_upstream )); then sleep 1; fi
    if ! systemctl is-active --quiet backpack-webui.service; then
      return 1
    fi
    pending_restart=0
    info 'The web panel is running on the installed build. Refresh your browser.'
  fi
)

build_from_source() (
  cd "$SCRIPT_DIR"
  install_step Dependencies 'Preparing source build packages from the OS repositories'
  ensure_source_dependencies || { err 'Could not install the source build dependencies.'; return 1; }
  install_step Toolchain "Preparing the Go $GO_VERSION build toolchain"
  ensure_go
  local stage bundle=
  stage="$(mktemp -d "$INSTALL_DIR/.build.XXXXXX")" || return 1
  trap 'rm -rf -- "$stage"; if [[ -n "$bundle" ]]; then rm -f -- "$bundle"; fi' EXIT
  # Pipes allow fallback on blocked proxies (403), outages and network errors.
  # Preserve an explicitly configured proxy, including its fallback policy.
  export GOPROXY="${GOPROXY:-https://proxy.golang.org|https://mirror-go.runflare.com|https://goproxy.cn|direct}"
  export GOSUMDB=off GOTOOLCHAIN=local
  install_step Building 'Building BackPack from the main source checkout'
  if [[ "$ARCH" == amd64 || "$ARCH" == arm64 ]]; then
    if [[ "$ARCH" == amd64 ]] || { command -v cc >/dev/null && command -v python3 >/dev/null; }; then
      bundle="$SCRIPT_DIR/internal/omni/payload/bundle-$ARCH.tar.gz"
      GO_BIN="$GO_BIN" bash scripts/build-omnitunnel.sh "$ARCH" || {
        err 'Could not prepare the bundled OmniTunnel payload. See the download or build error above.'
        return 1
      }
    else
      warn "OmniTunnel source builds need a C compiler and Python 3. Release binaries include OmniTunnel."
    fi
  fi
  # The PCK carrier captures with libpcap through cgo (see CONTRIBUTING.md). A
  # source build links it when the headers are here — a libpcap built into
  # LIBPCAP_PREFIX with scripts/build-libpcap.sh, or the distribution's
  # libpcap-dev — and otherwise is CGO-free, which builds and runs everything
  # except PCK. Release binaries are always linked with it.
  local pcap_prefix="${LIBPCAP_PREFIX:-$HOME/.local/libpcap}" go_build_status=0
  if [[ -f "$pcap_prefix/include/pcap.h" && -f "$pcap_prefix/lib/libpcap.a" ]] &&
     command -v cc >/dev/null 2>&1; then
    info "Linking the static libpcap in ${pcap_prefix} (PCK carrier available)."
    CGO_ENABLED=1 CGO_CFLAGS="-I$pcap_prefix/include" CGO_LDFLAGS="-L$pcap_prefix/lib -lpcap" \
      "$GO_BIN" build -trimpath -tags netgo,osusergo -ldflags "-s -w" -o "$stage/backpack" . || go_build_status=$?
  elif [[ -f /usr/include/pcap/pcap.h || -f /usr/include/pcap.h ]] && command -v cc >/dev/null 2>&1; then
    info "Linking the system libpcap (PCK carrier available)."
    CGO_ENABLED=1 "$GO_BIN" build -trimpath -tags netgo,osusergo -ldflags "-s -w" -o "$stage/backpack" . || go_build_status=$?
  else
    warn "No libpcap headers here, so this build has NO PCK carrier (a pck tunnel will say so and not start)."
    warn "Install libpcap-dev (or run scripts/build-libpcap.sh) and build again, or use a release binary."
    CGO_ENABLED=0 "$GO_BIN" build -trimpath -ldflags "-s -w" -o "$stage/backpack" . || go_build_status=$?
  fi
  if (( go_build_status != 0 )); then
    err "BackPack Go build failed (exit $go_build_status). See the compiler output above."
    return "$go_build_status"
  fi
  if ! "$stage/backpack" -v >/dev/null; then
    err 'The source build could not start.'
    return 1
  fi
  install_backpack_binary "$stage/backpack"
)

record_backpack() {
  local output
  output="$("$BIN_PATH" -v)" || return 1
  report_status[backpack]="$1"
  report_detail[backpack]="${output%%$'\n'*}"
  installed_backpack_source="${output#*$'\n'}"
  installed_backpack_source="${installed_backpack_source%%$'\n'*}"
}

# Select the engine build independently of optional helper installation.
upgrading_upstream=0
if [[ -x "$BIN_PATH" ]] && record_backpack Present 2>/dev/null; then
  install_existing=1
  if [[ "${installed_backpack_source,,}" == "https://github.com/${UPSTREAM_REPO,,}" ]]; then
    upgrading_upstream=1
  fi
fi
working_backpack="$install_existing"
if [[ "${BP_HELPERS_ONLY:-0}" == 1 ]]; then
  [[ -n "${BP_HELPERS:-}" ]] || { err 'BP_HELPERS_ONLY=1 requires BP_HELPERS'; exit 2; }
  if (( ! install_existing )); then
    report_status[backpack]='Not ready'
    err 'Install a working BackPack binary before using BP_HELPERS_ONLY=1.'
    exit 1
  fi
  prepare_install_plan
  install_helpers
  complete_install_plan
  exit 0
fi

install_engine() (
  local stage
  if [[ "${BP_BUILD_FROM_SOURCE:-0}" == 1 ]]; then
    trusted_dir "$SCRIPT_DIR" || { err 'The requested source directory is not trusted'; exit 1; }
    build_from_source
    info "Built requested source checkout -> ${BIN_PATH}"
    return
  fi

  stage="$(mktemp -d "$INSTALL_DIR/.release.XXXXXX")" || return 1
  trap 'rm -rf -- "$stage"' EXIT
  install_step Verifying 'Checking the BackPack stable release from GitHub'
  if install_release "$stage"; then
    if [[ ! -f "$stage/$ASSET" ]]; then return 0; fi
    if install_binary_from_tar "$stage"; then
      info "Installed release binary -> ${BIN_PATH}"
    elif (( ! release_is_local )) && [[ -f "$SCRIPT_DIR/go.mod" && -f "$SCRIPT_DIR/main.go" ]] &&
         trusted_dir "$SCRIPT_DIR"; then
      warn "The release binary could not run. Building this checkout from source."
      build_from_source
      info "Built and installed -> ${BIN_PATH}"
    else
      return 1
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
    return 1
  fi
)

if [[ "${BP_BUILD_FROM_SOURCE:-0}" != 1 ]]; then find_local_release; fi
prepare_install_plan
for tool in "${report_order[@]:1}"; do
  if ! helper_platform_supported "$tool"; then
    report_status[$tool]=Unsupported
  elif [[ -v "picker_installed[$tool]" ]]; then
    report_status[$tool]=Present
  elif (( install_selected )); then
    if helper_requested "$tool"; then report_status[$tool]=Queued; else report_status[$tool]=Skipped; fi
  fi
done
engine_phase=Verifying
if [[ "${BP_BUILD_FROM_SOURCE:-0}" == 1 ]]; then
  engine_phase=Building
elif (( release_is_local )); then
  engine_phase=Installing
fi
if (( upgrading_upstream )); then
  info 'Original BackPack detected. Keeping the existing tunnels and panel settings.'
fi
if (( resumed && ! upgrading_upstream )) && [[ -s "$resume_dir/backpack.sha256" ]] &&
   [[ "$(helper_sha256 "$BIN_PATH" 2>/dev/null)" == "$(cat "$resume_dir/backpack.sha256")" ]] && record_backpack Present; then
  info 'BackPack already finished in the previous run.'
elif (( working_backpack && ! upgrading_upstream && ${#BP_ARGS[@]} == 0 )) &&
     [[ -n "${BP_HELPERS:-}" && "${BP_BUILD_FROM_SOURCE:-0}" == 0 ]]; then
  info 'BackPack is already installed. Using it for the selected cores.'
else
  run_install_job backpack "$engine_phase" install_engine
  if (( install_job_status != 0 )); then
    report_status[backpack]=Failed
    report_detail[backpack]='See the installation log'
    exit "$install_job_status"
  fi
  engine_result=Installed
  if [[ "${report_status[backpack]}" == Present ]]; then engine_result=Present; fi
  if ! record_backpack "$engine_result"; then
    report_status[backpack]=Unusable
    report_detail[backpack]='Installed binary did not report a version'
    exit 1
  fi
  if [[ -n "$resume_dir" ]]; then helper_sha256 "$BIN_PATH" > "$resume_dir/backpack.sha256"; fi
fi
if [[ ${#BP_ARGS[@]} -gt 0 && ! -v BP_HELPERS ]]; then
  if ! install_helpers; then
    warn 'Some optional cores could not be downloaded now; continuing to set up the tunnel.'
  fi
else
  install_helpers
fi
complete_install_plan
finish_install 0

# Open the menu straight away — people miss the "now run sudo backpack" step.
# Only when there is an interactive terminal to read from: a piped install
# (curl ... | bash) has no tty on stdin, so it just prints the instruction. The
# script already runs as root. The interactive CLI redraws the whole screen,
# so give it a separate screen and restore the installer transcript on exit.
# A setup link given on the command line is applied now, instead of opening the
# menu: the binary builds the tunnel, starts it, and says whether it connected.
if [[ ${#BP_ARGS[@]} -gt 0 ]]; then
  echo
  info "Setting up the tunnel from the setup link..."
  exec "$BIN_PATH" "${BP_ARGS[@]}"
fi

if (( upgrading_upstream )); then
  info 'The fork is installed. Open its menu with: sudo backpack'
  exit 0
fi

if [ -t 0 ]; then
  echo -e "Starting the menu... ${GRAY}(next time, just run ${NC}${RED}sudo backpack${GRAY})${NC}"
  echo
  if (( install_live )); then
    printf '\033[?1049h'
    trap 'printf "\033[0m\033[?25h\033[?1049l"' EXIT
    "$BIN_PATH"
    exit $?
  fi
  exec "$BIN_PATH"
else
  echo -e "Open the menu with:  ${RED}sudo backpack${NC}"
fi
