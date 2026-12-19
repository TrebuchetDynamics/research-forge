#!/usr/bin/env bash
# ResearchForge unified installer.
#
# One entry point for the rforge engine, the public agent skills and the native
# Claude Code, Codex, Pi, Pi-Bolt and Hermes integrations. Components install at user
# scope (never system-wide, never with sudo), failures stay isolated per
# component, and --dry-run changes nothing.
#
#   curl -fsSL .../install.sh | bash          the full suite for available hosts
#   ./install.sh --menu                       interactive component selection
#   ./install.sh --only binary,skills,hermes  exactly these components
#   ./install.sh --list                       components and availability
#   ./install.sh update                       upgrade what is already installed
#   ./install.sh --dry-run ...                print commands, change nothing
#
# Written for bash 3.2 (macOS default): no associative arrays, no ${x,,}.
set -euo pipefail
# Host package managers and source builds may run Git from a hook.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE

REPO_SLUG="TrebuchetDynamics/research-forge"
PI_SOURCE="git:github.com/${REPO_SLUG}"
PLUGIN_URL="https://github.com/${REPO_SLUG}"
RAW_BASE="${RFORGE_RAW_BASE:-https://raw.githubusercontent.com/${REPO_SLUG}}"
RELEASE_BASE="${RFORGE_RELEASE_BASE:-https://github.com/${REPO_SLUG}/releases}"
MIN_RFORGE_VERSION="0.2.3"
REQUIRED_CAPABILITIES="search=1 paper=1 brief=1 compare=1 provenance=1 mcp=1"
# Public, user-facing skills. Developer *-tdd skills are never installed.
PUBLIC_SKILLS="research-forge lit paper brief compare replicate"
HOST_KEYS="claude codex pi hermes pi-bolt"
COMPONENT_KEYS="binary skills $HOST_KEYS"
HOST_LIST=${HOST_KEYS// /,}

# --- defaults -------------------------------------------------------------------

COMMAND="install"
VERSION="${RFORGE_VERSION:-latest}"
INSTALL_DIR="${RFORGE_INSTALL_DIR:-}"
FROM_SOURCE="${RFORGE_INSTALL_FROM_SOURCE:-0}"
DRY_RUN=0
MENU=0
SHOW_LIST=0
ONLY=""
ONLY_GIVEN=0
PROFILE=""
SKIP=""
VERBOSE=0
QUIET=0
COLOR="auto"
HERMES_PROFILES=""
HERMES_PROFILES_GIVEN=0

SELF_PATH="${BASH_SOURCE[0]:-}"
if [ -n "$SELF_PATH" ] && [ -f "$SELF_PATH" ]; then
  SELF_DIR=$(cd -- "$(dirname -- "$SELF_PATH")" && pwd -P)
else
  SELF_DIR=""
fi

USE_COLOR=0
BOLD=""; DIM=""; GREEN=""; YELLOW=""; RED=""; CYAN=""; RESET=""
HERMES_ARGV=()

setup_colors() {
  case "$COLOR" in
    always) USE_COLOR=1 ;;
    never) USE_COLOR=0 ;;
    auto)
      if [ -t 1 ] && [ -z "${NO_COLOR:-}" ] && [ "${TERM:-}" != "dumb" ]; then USE_COLOR=1; fi
      ;;
  esac
  if [ "$USE_COLOR" = 1 ]; then
    BOLD=$'\033[1m'; DIM=$'\033[2m'; GREEN=$'\033[0;32m'
    YELLOW=$'\033[0;33m'; RED=$'\033[0;31m'; CYAN=$'\033[0;36m'; RESET=$'\033[0m'
  fi
}

# --- output ---------------------------------------------------------------------

heading() { printf '\n%s%s%s\n\n' "$BOLD" "$*" "$RESET"; }
step() { [ "$QUIET" = 0 ] || return 0; printf '  %s->%s  %s\n' "$CYAN" "$RESET" "$*"; }
ok() { [ "$QUIET" = 0 ] || return 0; printf '  %s✓%s  %s\n' "$GREEN" "$RESET" "$*"; }
warn() { [ "$QUIET" = 0 ] || return 0; printf '  %s!%s  %s\n' "$YELLOW" "$RESET" "$*"; }
err() { printf '  %s✗%s  %s\n' "$RED" "$RESET" "$*" >&2; }
hint() { [ "$QUIET" = 0 ] || return 0; printf '  %s%s%s\n' "$DIM" "$*" "$RESET"; }
say() { printf '%s\n' "$*"; }

die() {
  err "$*"
  exit 2
}

usage() {
  cat <<'EOF'
Usage: install.sh [COMMAND] [OPTIONS]

Installs ResearchForge for the current user: the rforge engine, the public agent
skills, and the native Claude Code, Codex, Pi, Pi-Bolt and Hermes integrations. Nothing is
installed system-wide and no command needs sudo.

Commands:
  install             install missing components and keep working copies (default)
  update              upgrade the components that are already installed

Profiles (what you want to use):
  --for cli           just the rforge engine
  --for skills        the public skills, delivered through each installed host
  --for mcp           the engine plus typed MCP tool registration in each host
  --for all           everything below (default)

Components:
  binary              rforge engine in ~/.local/bin
  skills              public agent skills in ~/.agents/skills
  claude              Claude Code plugin (native, user scope)
  codex               Codex plugin (native, user scope)
  pi                  Pi package (native, user scope)
  hermes              Hermes native plugin (your current profile)
  pi-bolt             Pi-Bolt package (also accepts pibolt)

Selection:
  --all               every component available on this machine (default)
  --only LIST         comma-separated components, e.g. binary,skills,hermes
  --skip LIST         comma-separated components to leave out
  --menu              interactive checkbox selection (needs a terminal)
  --list              show the components and whether each is available

Engine options:
  --version TAG       release tag to install (default: latest, or RFORGE_VERSION)
  --dir DIR           binary directory (default: ~/.local/bin, or RFORGE_INSTALL_DIR)
  --from-source       build with Go instead of downloading a release (inside
                      a checkout, builds that checkout; piped, uses go install)

Hermes options:
  --hermes-profile NAME
                      install into this profile instead of the current one;
                      repeat the flag or use commas for several profiles

Output:
  --dry-run           print every command, change nothing
  -v, --verbose       show detection commands, actions and live host output
  -q, --quiet         show the summary and failures only
  --color auto|always|never
  -h, --help          this help

Environment: RFORGE_VERSION, RFORGE_INSTALL_DIR, RFORGE_INSTALL_FROM_SOURCE,
HERMES_PROFILE, NO_COLOR. Mirrors: RFORGE_RELEASE_BASE, RFORGE_RAW_BASE.
RFORGE_INSTALL_UI=text drives --menu from stdin (for scripts and tests).
EOF
}

# --- argument parsing -----------------------------------------------------------

require_value() {
  [ "$#" -ge 2 ] && [ -n "${2:-}" ] || die "$1 needs a value"
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    install|update)
      COMMAND="$1"; shift ;;
    --all|--full)
      ONLY=""; shift ;;
    --only)
      require_value "$@"; ONLY="${2//pibolt/pi-bolt}"; ONLY_GIVEN=1; shift 2 ;;
    --for)
      require_value "$@"; PROFILE="$2"; shift 2 ;;
    --skip)
      require_value "$@"; SKIP="${2//pibolt/pi-bolt}"; shift 2 ;;
    --menu)
      MENU=1; shift ;;
    --list)
      SHOW_LIST=1; shift ;;
    --version)
      require_value "$@"; VERSION="$2"; shift 2 ;;
    --dir)
      require_value "$@"; INSTALL_DIR="$2"; shift 2 ;;
    --from-source)
      FROM_SOURCE=1; shift ;;
    --hermes-profile|--hermes-profiles)
      require_value "$@"
      if [ "$HERMES_PROFILES_GIVEN" = 1 ]; then HERMES_PROFILES="$HERMES_PROFILES,$2"; else HERMES_PROFILES="$2"; fi
      HERMES_PROFILES_GIVEN=1
      shift 2 ;;
    --dry-run)
      DRY_RUN=1; shift ;;
    -v|--verbose)
      VERBOSE=1; QUIET=0; shift ;;
    -q|--quiet)
      QUIET=1; VERBOSE=0; shift ;;
    --color)
      require_value "$@"; COLOR="$2"; shift 2 ;;
    -h|--help)
      usage; exit 0 ;;
    *)
      die "unknown option: $1 (see --help)" ;;
  esac
done

case "$COLOR" in
  auto|always|never) ;;
  *) die "--color must be auto, always or never" ;;
esac
setup_colors

[ -n "$VERSION" ] || die "--version needs a value"
if [ -z "$INSTALL_DIR" ]; then INSTALL_DIR="$HOME/.local/bin"; fi

validate_component_list() {
  local list="$1" flag="$2" key rest available="" candidate
  [ -n "$list" ] || return 0
  for candidate in $COMPONENT_KEYS; do
    if [ -n "$available" ]; then available="$available, $candidate"; else available="$candidate"; fi
  done
  rest=",$list,"
  while [ -n "$rest" ]; do
    rest="${rest#,}"
    [ -n "$rest" ] || break
    key="${rest%%,*}"
    rest="${rest#*,}"
    case " $COMPONENT_KEYS " in
      *" $key "*) ;;
      *) die "unknown component: $key (choose from: $available) for $flag" ;;
    esac
  done
}

if [ -n "$PROFILE" ]; then
  if [ "$ONLY_GIVEN" = 1 ]; then
    die "--for and --only select components in different ways; use one of them (--for still accepts --skip)"
  fi
  case "$PROFILE" in
    cli) ONLY="binary" ;;
    skills) ONLY="skills,$HOST_LIST" ;;
    mcp) ONLY="binary,$HOST_LIST" ;;
    all) ONLY="" ;;
    *) die "unknown profile: $PROFILE (choose from: cli, skills, mcp, all)" ;;
  esac
fi

validate_component_list "$ONLY" "--only"
validate_component_list "$SKIP" "--skip"

if [ "$MENU" = 1 ] && [ "${RFORGE_INSTALL_UI:-}" != "text" ] && { [ ! -t 0 ] || [ ! -t 1 ]; }; then
  die "no terminal for --menu; choose with --all, --only or --skip (see --list)"
fi

# --- command execution ----------------------------------------------------------

LOG_FILE=""
TMP_DIR=""
SKILL_TMP=""
cleanup() {
  if [ -n "$LOG_FILE" ]; then rm -f "$LOG_FILE"; fi
  if [ -n "$TMP_DIR" ]; then rm -rf "$TMP_DIR"; fi
  if [ -n "$SKILL_TMP" ]; then rm -rf "$SKILL_TMP"; fi
  return 0
}
trap cleanup EXIT

quote_args() {
  local out="" arg
  for arg in "$@"; do out="$out $(printf '%q' "$arg")"; done
  printf '%s' "${out# }"
}

# Probes still run in previews. Keep trace output out of captured results.
probe() {
  if [ "$VERBOSE" = 1 ]; then
    printf '  %s$ %s%s\n' "$DIM" "$(quote_args "$@")" "$RESET" >&2
  fi
  "$@"
}

run() {
  local status
  if [ "$DRY_RUN" = 1 ] || [ "$VERBOSE" = 1 ]; then
    printf '  %s$ %s%s\n' "$DIM" "$(quote_args "$@")" "$RESET"
  fi
  [ "$DRY_RUN" = 1 ] && return 0
  if [ "$VERBOSE" = 1 ]; then
    "$@"
  else
    if "$@" >"$LOG_FILE" 2>&1; then return 0; else status=$?; fi
    err "command failed: $(quote_args "$@")"
    tail -n 5 "$LOG_FILE" >&2 || true
    return "$status"
  fi
}

# ensure_dir creates an install directory, reporting a clear cause instead of
# leaking mkdir output when the path is (say) an existing file.
ensure_dir() {
  local dir="$1"
  [ "$DRY_RUN" = 1 ] && return 0
  if ! mkdir -p "$dir" 2>/dev/null; then
    detail "cannot create directory: $dir"
    return 1
  fi
  return 0
}

# capture runs a read-only probe (safe under --dry-run) and never fails the run.
capture() { "$@" 2>/dev/null || true; }

have() { command -v "$1" >/dev/null 2>&1; }

# --- component metadata ---------------------------------------------------------

component_label() {
  case "$1" in
    binary) say "rforge engine binary" ;;
    skills) say "public agent skills (generic Agent Skills)" ;;
    claude) say "Claude Code plugin" ;;
    codex) say "Codex plugin" ;;
    pi) say "Pi package" ;;
    hermes) say "Hermes native plugin" ;;
    pi-bolt) say "Pi-Bolt package" ;;
  esac
}

component_need() {
  case "$1" in
    claude|codex|pi|hermes) say "$1" ;;
    pi-bolt)
      if have pi-bolt || ! have pibolt; then say pi-bolt; else say pibolt; fi ;;
    *) say "" ;;
  esac
}

# A shell wrapper can exist on PATH after its interpreter or target is gone.
# Other exit codes are handled by the normal plugin preflight.
hermes_runnable() {
  local status=0
  have hermes || return 1
  hermes --version >/dev/null 2>&1 || status=$?
  [ "$status" != 126 ] && [ "$status" != 127 ]
}

component_availability() {
  local key="$1" need
  need=$(component_need "$key")
  if [ -n "$need" ] && ! have "$need"; then
    say "$need not found"
    return 0
  fi
  if [ "$key" = hermes ] && ! hermes_runnable; then
    say "cannot run hermes"
    return 0
  fi
  if [ "$COMMAND" = "update" ]; then
    if component_installed "$key"; then say "available"; else say "not installed"; fi
    return 0
  fi
  say "available"
}

component_installed() {
  case "$1" in
    binary) [ -x "$INSTALL_DIR/rforge" ] || have rforge ;;
    skills) [ -f "$HOME/.agents/skills/research-forge/SKILL.md" ] ;;
    claude|codex) [[ "$(plugin_status "$1")" = installed* ]] ;;
    pi|pi-bolt) [ -n "$(pi_package_dir "$(component_need "$1")")" ] ;;
    hermes) hermes_any_profile_installed ;;
    *) return 1 ;;
  esac
}

# --- detection ------------------------------------------------------------------

# Codex reports available plugins alongside installed ones. Only an exact
# user installation counts. A failed probe must never trigger an install.
plugin_status() {
  local host="$1" listing
  have node || { err "Node.js is required to check $host plugins"; return 1; }
  if [ "$host" = codex ]; then
    listing=$(probe codex plugin list --json --marketplace research-forge) || return 1
  else
    listing=$(probe claude plugin list --json) || return 1
  fi
  printf '%s' "$listing" | node -e '
    const data = JSON.parse(require("node:fs").readFileSync(0, "utf8"));
    const id = "research-forge@research-forge";
    const match = process.argv[1] === "codex"
      ? data.installed.find(p => p.pluginId === id && p.installed !== false)
      : data.find(p => p.id === id && p.scope === "user");
    console.log(!match ? "absent" : match.enabled === false ? "disabled" :
      "installed" + (match.version ? " " + match.version : ""));
  ' "$host"
}

pi_package_dir() {
  local client="$1" listing
  have "$client" || return 0
  listing=$(probe "$client" list) || return 1
  # A project-local package must not stand in for a user registration.
  printf '%s\n' "$listing" | awk -v source="$PI_SOURCE" '
    /^User packages:/ { user=1; next }
    /^[^[:space:]]/ { user=0 }
    user && $1 == source {
      if ((getline) <= 0 || !sub(/^[[:space:]]+/, "")) exit 1
      print
      exit
    }'
}

hermes_profile_names() {
  have hermes || return 1
  capture hermes profile list | awk '
    NR > 1 {
      name = $1
      gsub(/^◆/, "", name)
      if (name != "Profile" && name != "Model" && name ~ /^[A-Za-z0-9._-]+$/) print name
    }'
}

# hermes_argv fills HERMES_ARGV for the current profile (empty name) or a named
# one. Callers pass the resolved argv to run/capture so the printed command is
# the command that actually runs.
hermes_argv() {
  local profile="$1"; shift
  HERMES_ARGV=(hermes)
  if [ -n "$profile" ]; then
    HERMES_ARGV=(hermes --profile "$profile")
  fi
  HERMES_ARGV+=("$@")
}

# Unlike capture, native Hermes probes must retain their exit status and errors.
# Plain rows are status, source (which may contain spaces), version, exact name.
hermes_plugin_status() {
  local profile="$1" listing
  hermes_argv "$profile" plugins list --plain --no-bundled
  listing=$(probe "${HERMES_ARGV[@]}") || return 1
  printf '%s\n' "$listing" | awk '
    NF >= 4 && $NF == "research-forge" {
      print ($1 == "enabled" ? "enabled" : "disabled")
      found = 1
      exit
    }
    END { if (!found) print "absent" }'
}

hermes_installed() {
  local status
  have hermes || return 1
  status=$(hermes_plugin_status "$1") || return 1
  [ "$status" != "absent" ]
}

hermes_any_profile_installed() {
  hermes_installed "" && return 0
  local profile
  for profile in $(hermes_profile_names); do
    hermes_installed "$profile" && return 0
  done
  return 1
}

selected_hermes_profiles() {
  if [ "$HERMES_PROFILES_GIVEN" = 1 ]; then
    printf '%s\n' "$HERMES_PROFILES" | tr ',' '\n'
  else
    printf '\n'
  fi
}

# --- platform and release helpers -----------------------------------------------

platform() {
  local os arch
  os=$(uname -s | tr '[:upper:]' '[:lower:]')
  arch=$(uname -m)
  case "$os" in
    linux) os=linux ;;
    darwin) os=darwin ;;
    msys*|mingw*|cygwin*) os=windows ;;
    *) die "unsupported OS: $os" ;;
  esac
  case "$arch" in
    x86_64|amd64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    *) die "unsupported architecture: $arch" ;;
  esac
  printf '%s-%s' "$os" "$arch"
}

asset_name() {
  local p
  p=$(platform)
  if [ "${p%%-*}" = windows ]; then printf 'rforge-%s.exe' "$p"; else printf 'rforge-%s' "$p"; fi
}

install_name() {
  case "$(platform)" in windows-*) printf 'rforge.exe' ;; *) printf 'rforge' ;; esac
}

release_url() {
  local asset
  asset=$(asset_name)
  if [ "$VERSION" = latest ]; then
    printf '%s/latest/download/%s' "$RELEASE_BASE" "$asset"
  else
    printf '%s/download/%s/%s' "$RELEASE_BASE" "$VERSION" "$asset"
  fi
}

checksums_url() {
  if [ "$VERSION" = latest ]; then
    printf '%s/latest/download/checksums.txt' "$RELEASE_BASE"
  else
    printf '%s/download/%s/checksums.txt' "$RELEASE_BASE" "$VERSION"
  fi
}

download() {
  local url="$1" dest="$2"
  if have curl; then
    curl -fsSL "$url" -o "$dest"
  elif have wget; then
    wget -q -O "$dest" "$url"
  else
    return 1
  fi
}

sha256_of() {
  local file="$1"
  if have sha256sum; then sha256sum "$file" | awk '{print $1}'
  elif have shasum; then shasum -a 256 "$file" | awk '{print $1}'
  elif have openssl; then openssl dgst -sha256 "$file" | awk '{print $NF}'
  else return 1
  fi
}

# --- results --------------------------------------------------------------------

RESULTS=""
DETAIL=""
COMPONENT_STATUS="installed"

detail() {
  if [ -n "$DETAIL" ]; then DETAIL="$DETAIL; $*"; else DETAIL="$*"; fi
}

record() { RESULTS="${RESULTS}$1"$'\t'"$2"$'\t'"$3"$'\n'; }

selected_explicitly() {
  [ "$ONLY_GIVEN" = 1 ] || return 1
  case ",$ONLY," in *",$1,"*) return 0 ;; esac
  return 1
}

selected_keys() {
  local key out=""
  for key in $COMPONENT_KEYS; do
    if [ -n "$ONLY" ]; then
      case ",$ONLY," in *",$key,"*) ;; *) continue ;; esac
    fi
    if [ -n "$SKIP" ]; then
      case ",$SKIP," in *",$key,"*) continue ;; esac
    fi
    out="$out $key"
  done
  printf '%s' "${out# }"
}

# --- binary ---------------------------------------------------------------------

# build_checkout compiles this checkout into <dir>/<name>, stamping the same
# metadata the Makefile does so provenance records a real engine identity.
build_checkout() {
  local dir="$1" name="$2" source_version source_commit source_date source_ldflags exact_tag
  ensure_dir "$dir" || return 1
  source_version="dev"; source_commit="unknown"
  if have git; then
    # Only an exact tag is that release. A describe version such as
    # v0.1.21-162-gabc would fail the capability gate's version compare even
    # when the build has every capability, so anything else stays "dev".
    exact_tag=$(cd "$SELF_DIR" && git describe --tags --exact-match 2>/dev/null || true)
    if [ -n "$exact_tag" ]; then source_version="$exact_tag"; fi
    source_commit=$(cd "$SELF_DIR" && git rev-parse --short HEAD 2>/dev/null || printf 'unknown')
  fi
  # A stable commit date keeps identical checkout builds byte-for-byte equal.
  source_date=$(cd "$SELF_DIR" && git log -1 --format=%cI 2>/dev/null || printf 'unknown')
  source_ldflags="-X main.version=$source_version -X main.commit=$source_commit -X main.date=$source_date"
  (cd "$SELF_DIR" && run go build -ldflags "$source_ldflags" -o "$dir/$name" ./cmd/rforge)
}

verify_checksum() {
  local file="$1" asset="$2" expected actual
  if ! run download "$(checksums_url)" "$TMP_DIR/checksums.txt"; then
    detail "release checksums unavailable for $VERSION"
    return 1
  fi
  # Released checksums.list build paths ("dist/rforge-linux-amd64"), and some
  # sha256sum formats mark binary files with a leading "*". Match the basename.
  expected=$(awk -v asset="$asset" '
    {
      name = $2
      sub(/^\*/, "", name)
      sub(/^.*\//, "", name)
      if (name == asset) { print $1; exit }
    }' "$TMP_DIR/checksums.txt")
  if [ -z "$expected" ]; then
    detail "checksums.txt has no entry for $asset"
    return 1
  fi
  if ! actual=$(sha256_of "$file"); then
    detail "cannot verify checksum without sha256sum, shasum or openssl"
    return 1
  fi
  if [ "$actual" != "$expected" ]; then
    detail "checksum mismatch for $asset (want $expected, got $actual)"
    return 1
  fi
  ok "checksum verified"
}

verify_binary() {
  local bin="$1" caps="" cap
  [ "$DRY_RUN" = 1 ] && return 0
  if ! probe "$bin" version >/dev/null; then
    detail "installed binary does not run: $bin version"
    return 1
  fi
  for cap in $REQUIRED_CAPABILITIES; do caps="$caps --require $cap"; done
  # shellcheck disable=SC2086
  if ! probe "$bin" capabilities --json --min-rforge-version "$MIN_RFORGE_VERSION" $caps >/dev/null; then
    detail "installed engine $("$bin" version 2>/dev/null | head -n1) does not meet the required rforge $MIN_RFORGE_VERSION with these capabilities: $(printf '%s' "$REQUIRED_CAPABILITIES" | sed 's/=[0-9]*//g' | tr ' ' ',')"
    return 1
  fi
  ok "$("$bin" version 2>/dev/null | head -n1)"
}

path_check() {
  local dir="$1" found
  case ":$PATH:" in
    *":$dir:"*) ;;
    *)
      warn "$dir is not on your PATH. Add this to your shell profile:"
      hint "export PATH=\"\$PATH:$dir\""
      ;;
  esac
  found=$(command -v rforge 2>/dev/null || true)
  if [ -n "$found" ] && [ "$found" != "$dir/rforge" ]; then
    warn "another rforge appears earlier on PATH: $found"
  fi
}

install_binary() {
  local dir="$INSTALL_DIR" asset name url target stage version=""
  name=$(install_name)
  target="$dir/$name"
  if [ "$COMMAND" = update ] && ! component_installed binary; then
    COMPONENT_STATUS="skipped"; detail "not installed"; return 0
  fi

  # Ordinary installs keep a compatible engine. Explicit upgrades, version
  # requests and source builds still resolve their requested artifact.
  if [ "$COMMAND" = install ] && [ "$FROM_SOURCE" = 0 ] && [ -x "$target" ] && [ -f "$target" ]; then
    version=$("$target" version 2>/dev/null | head -n1) || version=""
    if { [ "$VERSION" = latest ] || [ "$(printf '%s' "$version" | awk '{print $2}')" = "$VERSION" ]; } &&
       verify_binary "$target" >/dev/null; then
      COMPONENT_STATUS=current
      detail "$version at $target"
      path_check "$dir"
      return 0
    fi
    DETAIL=""
  fi

  # Stage on the destination filesystem. Publish only a verified candidate.
  ensure_dir "$dir" || return 1
  if [ -d "$target" ]; then detail "expected a file at $target"; return 1; fi
  stage="$dir"
  if [ "$DRY_RUN" = 0 ]; then
    TMP_DIR=$(mktemp -d "$dir/.rforge-install.XXXXXX") || { detail "cannot stage engine in $dir"; return 1; }
    stage="$TMP_DIR"
  fi
  if [ "$FROM_SOURCE" = 1 ]; then
    have go || { detail "Go not found; install Go or drop --from-source"; return 1; }
    if [ -n "$SELF_DIR" ] && [ -d "$SELF_DIR/cmd/rforge" ] && [ "$VERSION" = latest ]; then
      step "Building this checkout with Go"
      build_checkout "$stage" "$name" || return 1
    else
      step "Building rforge@${VERSION} with Go"
      run env GOBIN="$stage" go install "github.com/${REPO_SLUG}/cmd/rforge@${VERSION}" || return 1
    fi
  else
    url=$(release_url)
    asset=$(asset_name)
    step "Downloading $asset ($VERSION)"
    run download "$url" "$stage/$name" || { detail "release binary unavailable: $url"; return 1; }
    if [ "$DRY_RUN" = 0 ]; then verify_checksum "$stage/$name" "$asset" || return 1; fi
    run chmod +x "$stage/$name" || return 1
  fi

  if ! verify_binary "$stage/$name"; then
    if [ "$FROM_SOURCE" = 0 ] && [ -n "$SELF_DIR" ] && [ -d "$SELF_DIR/cmd/rforge" ] && have go; then
      warn "release binary does not satisfy the capability gate; building this checkout instead"
      DETAIL=""
      build_checkout "$stage" "$name" || return 1
      verify_binary "$stage/$name" || return 1
    else
      return 1
    fi
  fi
  if [ "$DRY_RUN" = 0 ]; then
    if [ -x "$target" ] && cmp -s "$stage/$name" "$target"; then
      COMPONENT_STATUS=current
    else
      mv "$stage/$name" "$target" || { detail "cannot install into $dir"; return 1; }
    fi
    detail "$("$target" version 2>/dev/null | head -n1) at $target"
  else
    detail "$VERSION at $target"
  fi
  path_check "$dir"
}

# --- skills ---------------------------------------------------------------------

fetch_ref() {
  if [ "$VERSION" = latest ]; then printf 'main'; else printf '%s' "$VERSION"; fi
}

skill_source_dir() {
  local name="$1"
  if [ -n "$SELF_DIR" ] && [ -f "$SELF_DIR/adapters/skills/$name/SKILL.md" ]; then
    printf '%s' "$SELF_DIR/adapters/skills/$name"
  fi
}

install_one_skill() {
  local name="$1" root="$2" src dst
  src=$(skill_source_dir "$name")
  dst="$root/$name"

  if [ -z "$src" ]; then
    if [ "$DRY_RUN" = 1 ]; then
      COMPONENT_STATUS=installed
      run download "$RAW_BASE/$(fetch_ref)/adapters/skills/$name/SKILL.md" "$dst/SKILL.md"
      return
    fi
    if [ -z "$SKILL_TMP" ]; then
      SKILL_TMP=$(mktemp -d "${TMPDIR:-/tmp}/rforge-skills.XXXXXX") || return 1
    fi
    src="$SKILL_TMP/$name"
    mkdir -p "$src" || return 1
    run download "$RAW_BASE/$(fetch_ref)/adapters/skills/$name/SKILL.md" "$src/SKILL.md" ||
      { detail "could not download the $name skill"; return 1; }
    if [ -f "$dst/SKILL.md" ] && cmp -s "$src/SKILL.md" "$dst/SKILL.md"; then return 0; fi
  elif [ -d "$dst" ] && diff -r -q "$src" "$dst" >/dev/null 2>&1; then
    return 0
  fi

  COMPONENT_STATUS=installed
  backup_skill "$root" "$name" || return 1
  ensure_dir "$dst" && run cp -R "$src/." "$dst/"
}

# Hosts scan SKILL.md even in directories named *.bak. Keep all generations
# next to the discovery root, including copies left by older installers.
PLANNED_BACKUPS=$'\n'
backup_skill() {
  local root="$1" name="$2" path dir backup n=1
  path="$root/$name"
  [ -e "$path" ] || [ -L "$path" ] || return 0
  dir="${root%/*}/research-forge-backups"
  ensure_dir "$dir" || return 1
  case "$name" in
    *.bak|*.bak.*) backup="$dir/$name" ;;
    *) backup="$dir/$name.bak" ;;
  esac
  while [ -e "$backup" ] || [ -L "$backup" ] ||
        [[ "$PLANNED_BACKUPS" = *$'\n'"$backup"$'\n'* ]]; do
    backup="$dir/${name%%.bak*}.bak.$n"
    n=$((n + 1))
  done
  run mv "$path" "$backup" || return 1
  if [ "$DRY_RUN" = 1 ]; then PLANNED_BACKUPS+="$backup"$'\n'; fi
  COMPONENT_STATUS=installed
  detail "saved $name at $backup"
}

# Short workflow names such as "brief" can also belong to other tools.
quarantine_legacy_skills() {
  local root="$1" mode="${2:-native}" skill path
  [ -d "$root" ] || return 0
  for skill in $PUBLIC_SKILLS; do
    for path in "$root/$skill" "$root/$skill.bak" "$root/$skill.bak."[0-9]*; do
      [ -f "$path/SKILL.md" ] || continue
      if [ "$path" = "$root/$skill" ]; then
        [ "$mode" = native ] || continue
      elif [ "$path" != "$root/$skill.bak" ]; then
        [[ "${path#"$root/$skill.bak."}" =~ ^[0-9]+$ ]] || continue
      fi
      if [ "$skill" != research-forge ]; then
        grep -Eiqw 'research[- ]?forge|rforge' "$path/SKILL.md" || continue
      fi
      backup_skill "$root" "${path##*/}" || return 1
    done
  done
}

install_skills() {
  local root="$HOME/.agents/skills" skill failed=0

  # Pi discovers ~/.agents/skills as well as its own package, so a generic copy
  # next to the Pi package registers every skill twice.
  if ! component_installed skills && { component_installed pi || component_installed pi-bolt; }; then
    COMPONENT_STATUS="skipped"
    detail "the Pi package already provides the public skills at user scope"
    quarantine_legacy_skills "$root" generic
    return
  fi

  if [ "$COMMAND" = "update" ] && ! component_installed skills; then
    COMPONENT_STATUS="skipped"; detail "not installed"; return 0
  fi

  COMPONENT_STATUS=current
  ensure_dir "$root" || return 1
  quarantine_legacy_skills "$root" generic || return 1
  for skill in $PUBLIC_SKILLS; do
    install_one_skill "$skill" "$root" || failed=1
  done
  if [ "$failed" = 1 ]; then
    detail "one or more public skills could not be installed"
    return 1
  fi
  detail "$(printf '%s' "$PUBLIC_SKILLS" | wc -w | tr -d ' ') public skills at $root"
  return 0
}

# --- Claude Code and Codex ------------------------------------------------------

install_plugin() {
  local host="$1" status marketplaces id=research-forge@research-forge root
  if [ "$host" = codex ]; then root="${CODEX_HOME:-$HOME/.codex}"; else root="${CLAUDE_CONFIG_DIR:-$HOME/.claude}"; fi
  status=$(plugin_status "$host") || { detail "could not list $host plugins"; return 1; }
  if [ "$status" = disabled ]; then
    COMPONENT_STATUS=skipped; detail "$id disabled by user"; return 0
  elif [ "$COMMAND" = install ] && [[ "$status" = installed* ]]; then
    COMPONENT_STATUS=current
  elif [ "$COMMAND" = update ] && [ "$status" = absent ]; then
    COMPONENT_STATUS=skipped; detail "not installed"; return 0
  else
    marketplaces=$(probe "$host" plugin marketplace list) || { detail "could not list $host marketplaces"; return 1; }
    if ! printf '%s\n' "$marketplaces" | grep -E '(^|[[:space:]])research-forge([[:space:]]|$)' >/dev/null; then
      if [ "$host" = codex ]; then
        run codex plugin marketplace add "$REPO_SLUG" --ref main || return 1
      else
        run claude plugin marketplace add "$REPO_SLUG" || return 1
      fi
    elif [ "$COMMAND" = update ]; then
      if [ "$host" = codex ]; then
        run codex plugin marketplace upgrade research-forge || return 1
      else
        run claude plugin marketplace update research-forge || return 1
      fi
    fi
    if [ "$host" = codex ]; then
      # Explicit upgrades refresh Codex's versioned plugin cache.
      if [ "$COMMAND" = update ]; then run codex plugin remove "$id" || return 1; fi
      run codex plugin add "$id" || return 1
    else
      run claude plugin "$COMMAND" "$id" || return 1
    fi
    if [ "$DRY_RUN" = 0 ]; then
      if ! status=$(plugin_status "$host") || [[ "$status" != installed* ]]; then
        detail "$host does not list $id as enabled after $COMMAND"; return 1
      fi
    fi
  fi
  if [[ "$status" = installed* ]]; then detail "$id${status#installed}"; else detail "$id"; fi
  quarantine_legacy_skills "$root/skills"
}

# --- Pi and Pi-Bolt -------------------------------------------------------------

PI_MANAGED_BY=""
PI_MANAGED_DIR=""

install_pi() {
  local client="$1" package_dir=""
  if ! package_dir=$(pi_package_dir "$client"); then
    detail "$client does not list user packages"; return 1
  fi
  if [ "$COMMAND" = update ] && [ -z "$package_dir" ]; then
    COMPONENT_STATUS=skipped; detail "not installed"; return 0
  fi
  if [ -n "$PI_MANAGED_BY" ] && [ "$package_dir" = "$PI_MANAGED_DIR" ]; then
    COMPONENT_STATUS=skipped; detail "shared package managed by $PI_MANAGED_BY"; return 0
  fi
  if [ "$COMMAND" = install ] && [ -n "$package_dir" ]; then
    COMPONENT_STATUS=current
  else
    run "$client" "$COMMAND" "$PI_SOURCE" || return 1
    if [ "$DRY_RUN" = 0 ] && { ! package_dir=$(pi_package_dir "$client") || [ -z "$package_dir" ]; }; then
      detail "$client does not list $PI_SOURCE after $COMMAND"
      return 1
    fi
  fi
  # Pi and Pi-Bolt share the skill directory even with separate package stores.
  if [ -z "$PI_MANAGED_BY" ]; then
    quarantine_legacy_skills "${PI_CODING_AGENT_DIR:-$HOME/.pi/agent}/skills" || return 1
  fi
  PI_MANAGED_BY="$client"
  PI_MANAGED_DIR="$package_dir"
  detail "$PI_SOURCE"
  return 0
}

# --- Hermes ---------------------------------------------------------------------

validate_hermes_profiles() {
  local profile
  while IFS= read -r profile; do
    [ "$HERMES_PROFILES_GIVEN" = 0 ] && continue
    if ! hermes profile show "$profile" >/dev/null; then
      detail "could not validate Hermes profile: $profile (detected: $(hermes_profile_names | tr '\n' ' ' | sed 's/ $//'))"
      return 1
    fi
  done < <(selected_hermes_profiles)
  return 0
}

install_hermes() {
  local profile status any=0 i=0
  local states=()
  COMPONENT_STATUS="installed"
  local changed=0
  if ! validate_hermes_profiles; then return 1; fi

  # Probe every target before changing any of them. A failed list is not absence.
  while IFS= read -r profile; do
    if ! status=$(hermes_plugin_status "$profile"); then
      detail "could not list Hermes plugins in profile $(hermes_profile_label "$profile")"
      return 1
    fi
    states+=("$status")
  done < <(selected_hermes_profiles)

  while IFS= read -r profile; do
    status="${states[$i]}"
    i=$((i + 1))
    if [ "$COMMAND" = "update" ] && [ "$status" = "absent" ]; then
      detail "not installed in profile $(hermes_profile_label "$profile")"
      continue
    fi
    any=1
    if [ "$COMMAND" = "update" ]; then
      # Native update owns pin policy; never unpin or reinstall on refusal.
      hermes_argv "$profile" plugins update research-forge
      run "${HERMES_ARGV[@]}" || return 1
    elif [ "$status" = "enabled" ]; then
      detail "already enabled in profile $(hermes_profile_label "$profile"); keeping existing source/revision"
      continue
    else
      if [ "$status" = "absent" ]; then
        # Scan only the passive plugin subdirectory, without dependency installs.
        hermes_argv "$profile" plugins install "$PLUGIN_URL/tree/main/hermes-plugin" --no-deps
        run "${HERMES_ARGV[@]}" || return 1
      fi
      hermes_argv "$profile" plugins enable research-forge
      run "${HERMES_ARGV[@]}" || return 1
    fi
    changed=1
    if [ "$DRY_RUN" = 0 ]; then
      if ! status=$(hermes_plugin_status "$profile"); then
        detail "could not verify Hermes plugins in profile $(hermes_profile_label "$profile")"
        return 1
      fi
      if [ "$status" != "enabled" ]; then
        detail "research-forge is not enabled in profile $(hermes_profile_label "$profile")"
        return 1
      fi
    fi
  done < <(selected_hermes_profiles)

  if [ "$any" = 0 ]; then COMPONENT_STATUS=skipped; return 0; fi
  if [ "$changed" = 0 ]; then COMPONENT_STATUS=current; return 0; fi
  detail "research-forge in profile(s): $(selected_hermes_profiles | while read -r p; do hermes_profile_label "$p"; done | tr '\n' ' ' | sed 's/ $//')"
  return 0
}

hermes_profile_label() {
  if [ -z "$1" ]; then printf 'current'; else printf '%s' "$1"; fi
}

# --- component runner -----------------------------------------------------------

run_component() {
  local key="$1" need
  DETAIL=""
  COMPONENT_STATUS="installed"
  need=$(component_need "$key")

  if [ -n "$need" ] && ! have "$need"; then
    if selected_explicitly "$key"; then
      record "$key" failed "$need not found"
      err "$key: $need not found"
      return 1
    fi
    record "$key" skipped "$need not found"
    return 0
  fi

  local installer="install_$key"
  case "$key" in
    pi-bolt) installer=install_pi ;;
    claude|codex) installer=install_plugin ;;
    hermes)
      if ! hermes_runnable && ! selected_explicitly hermes && [ "$HERMES_PROFILES_GIVEN" = 0 ]; then
        record hermes skipped "cannot run $(command -v hermes) (check the launcher)"
        return 0
      fi ;;
  esac
  if "$installer" "$need"; then
    if [ "$DRY_RUN" = 1 ] && [ "$COMPONENT_STATUS" = installed ]; then
      record "$key" planned "${DETAIL:-$COMMAND}"
    else
      record "$key" "$COMPONENT_STATUS" "$DETAIL"
    fi
    return 0
  fi
  record "$key" failed "${DETAIL:-failed}"
  err "$key: ${DETAIL:-failed}"
  return 1
}

# --- menu -----------------------------------------------------------------------

MENU_CHOSEN=""

menu_key_for_number() {
  local want="$1" i=0 key
  for key in $COMPONENT_KEYS; do
    i=$((i + 1))
    if [ "$i" = "$want" ]; then printf '%s' "$key"; return 0; fi
  done
  return 1
}

menu_choose() {
  local chosen="$1" answer part key i mark
  local parts=()
  while :; do
    say ""
    say "ResearchForge installer — choose components:"
    i=0
    for key in $COMPONENT_KEYS; do
      i=$((i + 1))
      case " $chosen " in
        *" $key "*) mark="x" ;;
        *) mark=" " ;;
      esac
      printf '  [%s] %d %-8s %-42s %s\n' "$mark" "$i" "$key" "$(component_label "$key")" "$(component_availability "$key")"
    done
    printf 'Toggle numbers (e.g. 1 3), a = all, n = none, Enter = install, q = quit: '
    if [ "${RFORGE_INSTALL_UI:-}" = "text" ]; then
      if ! read -r answer; then return 1; fi
    else
      if ! read -r answer < /dev/tty; then return 1; fi
    fi
    case "$answer" in
      "") MENU_CHOSEN="$chosen"; return 0 ;;
      q|Q) return 1 ;;
      a|A) chosen="$COMPONENT_KEYS"; continue ;;
      n|N) chosen=""; continue ;;
    esac
    read -r -a parts <<< "${answer//,/ }"
    for part in "${parts[@]}"; do
      case "$part" in
        ''|*[!0-9]*) continue ;;
      esac
      key=$(menu_key_for_number "$part") || continue
      # An unavailable component stays inert instead of failing the run later.
      if [ "$(component_availability "$key")" != "available" ]; then continue; fi
      case " $chosen " in
        *" $key "*) chosen=$(printf '%s' "$chosen" | sed "s/\(^\| \)$key\( \|\$\)/\1\2/g" | sed 's/  */ /g; s/^ //; s/ $//') ;;
        *) chosen="$chosen $key" ;;
      esac
    done
  done
}

# --- list -----------------------------------------------------------------------

print_list() {
  local key
  heading "ResearchForge components"
  for key in $COMPONENT_KEYS; do
    printf '  %-8s %-22s %s\n' "$key" "$(component_availability "$key")" "$(component_label "$key")"
  done
  if hermes_runnable; then
    printf '\n  Hermes profiles: %s\n' "$(hermes_profile_names | tr '\n' ' ' | sed 's/ $//')"
  fi
  printf '\n  Profiles: cli=binary | skills=skills,%s | mcp=binary,%s | all=everything\n' "$HOST_LIST" "$HOST_LIST"
  printf '  Binary directory: %s\n' "$INSTALL_DIR"
  printf '  Public skills:    %s\n' "$PUBLIC_SKILLS"
}

# --- summary --------------------------------------------------------------------

print_summary() {
  local key status text installed=0 planned=0 skipped=0 failed=0 current=0 suffix=""
  heading "Summary"
  while IFS=$'\t' read -r key status text; do
    [ -n "$key" ] || continue
    printf '  %-8s %-9s %s\n' "$key" "$status" "$text"
    case "$status" in
      installed)
        installed=$((installed + 1))
        if [ "$key" != binary ]; then RESTART=1; fi ;;
      current) current=$((current + 1)) ;;
      planned) planned=$((planned + 1)) ;;
      skipped) skipped=$((skipped + 1)) ;;
      failed) failed=$((failed + 1)) ;;
    esac
  done <<EOF
$RESULTS
EOF
  printf '\n'
  if [ "$current" -gt 0 ]; then suffix=", $current current"; fi
  CHANGES=$installed
  if [ "$DRY_RUN" = 1 ]; then
    say "$planned planned$suffix, $skipped skipped, $failed failed — nothing was changed"
  else
    say "$installed installed$suffix, $skipped skipped, $failed failed"
  fi
  [ "$failed" = 0 ] || return 1
  return 0
}

# --- main -----------------------------------------------------------------------

if [ "$SHOW_LIST" = 1 ]; then
  print_list
  exit 0
fi

if [ "$QUIET" = 0 ]; then
  if [ "$DRY_RUN" = 1 ]; then
    heading "ResearchForge $COMMAND (dry-run)"
  else
    heading "ResearchForge $COMMAND"
  fi
fi

KEYS=$(selected_keys)

if [ "$MENU" = 1 ]; then
  default_chosen=""
  for key in $KEYS; do
    if [ "$(component_availability "$key")" = "available" ]; then default_chosen="$default_chosen $key"; fi
  done
  default_chosen="${default_chosen# }"
  if ! menu_choose "$default_chosen"; then
    say "Nothing installed."
    exit 0
  fi
  KEYS="$MENU_CHOSEN"
fi

if [ -z "$KEYS" ]; then
  die "no components selected (see --list)"
fi

if [ "$VERBOSE" = 0 ] && [ "$DRY_RUN" = 0 ]; then
  LOG_FILE=$(mktemp "${TMPDIR:-/tmp}/rforge-install.XXXXXX")
fi

TOTAL=0
for key in $KEYS; do TOTAL=$((TOTAL + 1)); done
if [ "$VERBOSE" = 1 ]; then say "Selected: $KEYS"; fi

INDEX=0
FAILED=0
for key in $KEYS; do
  INDEX=$((INDEX + 1))
  if [ "$QUIET" = 0 ]; then say "[$INDEX/$TOTAL] Checking $(component_label "$key")"; fi
  if ! run_component "$key"; then FAILED=1; fi
done

CHANGES=0
RESTART=0
if ! print_summary; then exit 1; fi
if [ "$FAILED" = 1 ]; then exit 1; fi

if [ "$QUIET" = 0 ] && [ "$DRY_RUN" = 0 ]; then
  if [ "$RESTART" = 1 ]; then say "Open a new host session to discover the installed skills."; fi
  if [ "$CHANGES" = 0 ] && [ "$COMMAND" = install ]; then
    say "No changes. Use ./install.sh update to refresh installed components."
  fi
fi
