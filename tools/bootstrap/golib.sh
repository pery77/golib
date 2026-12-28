#!/bin/sh
# GoLib command-line tool: Linux and macOS implementation (POSIX sh).
#
# Do not run this file directly. Entry point: ./golib from the project root.
#
# tools/bootstrap/golib.ps1 is the Windows twin of this file. Both must expose the same
# commands, options, output format and exit codes: change one, change the other.
# Most commands live in tools/cli, a Go program that both scripts build and start (run_cli
# here): new, build, run, shot, listen, test, dist, web, android, android-sdk, steam-sdk and the end of setup. This file keeps what has to
# work before that program can be built: help, setup up to installing Go, doctor, go and clean.
# POSIX sh only, so it runs under dash: no bash arrays, no [[ ]], no "local". Functions
# share one variable namespace, so their variables carry a short prefix.
#
# Exit codes: 0 success, 1 failure, 2 usage error.
set -eu

# Pinned Go toolchain. golib.ps1 pins the same version for Windows: change both together.
# Checksums come from https://go.dev/dl/?mode=json
go_version=1.27.1
go_sha256_linux_amd64=63d339f0da5ab53635a56f2490a7984dfe12dfcff22ad749f63edaf590168445
go_sha256_linux_arm64=3450b45a3f9ee8568792736a5c5e70a1f2e9b36c35a8f74958c03e51d7d92bec
go_sha256_darwin_amd64=8f8f52c6649542cf027bbc9b9c68d1ec042f9f34808a40413f0b8b3f66f3caa4
go_sha256_darwin_arm64=ee215d57e0ec269c60cc9ceca68e6bda321ba9ee5afe24f4b0988703c2d87d12

# The raylib binding. Its version is pinned in framework/go.mod; the prebuilt raylib library
# for each platform ships inside the module, in its libs/ folder.
raylib_module=github.com/gen2brain/raylib-go/raylib

root=$(CDPATH='' cd -- "$(dirname -- "$0")/../.." && pwd)
tools_dir="$root/.tools"
build_dir="$root/build"
go_root="$tools_dir/go"
go_exe="$go_root/bin/go"
raylib_dir="$tools_dir/raylib"
framework_dir="$root/framework"
games_dir="$root/games"       # the user's games, which git ignores
examples_dir="$root/examples" # GoLib's examples
# The Go side of golib, and where run_cli builds it. build/golib/ can't clash with a game's build
# folder: new refuses golib as a game name.
cli_dir="$root/tools/cli"
cli_exe="$build_dir/golib/golib"

failures=0
warnings=0

show_help() {
  cat <<'EOF'
GoLib - make games in Go, powered by raylib.

Usage: golib <command> [options]

Commands:
  setup                   Check the environment, then install Go, Go modules and raylib into .tools/
  doctor                  Diagnose the environment without changing anything
  new <name>              Create games/<name>/, a small game ready to run, from tools/template/game/.
                          --example creates examples/<name>/, one of GoLib's examples, instead
  build [game]            Debug build of games/<game> into build/<game>/
  dist [game] [--web|--android]
                          Build games/<game> to share: a folder and its zip in build/<game>/dist/.
                          --web builds it for the browser instead, zipped for itch.io;
                          --android builds an APK for phones, signed with the game's key
  run [game] [--dist]     Build games/<game>, then run it from its folder. --dist builds and
                          runs the build players get, from build/<game>/dist/<game>/
  shot [game] [frame...]  Run games/<game> in a hidden window and save screenshots of the given
                          frames into build/<game>/shots/ (default: frame 60, one second in).
                          --input "Enter@1 Right@30-90 Mouse@100:640,360 MouseLeft@101" plays keyboard,
                          mouse and gamepad input in those updates; Touch@40-90:200,600 puts a
                          finger on the touch screen, for a game's on-screen controls.
                          --save <file.json> starts the game with that data saved, such as a
                          finished level; --scale <1-8> enlarges the pictures (see docs/tooling.md)
                          --crop x,y,w,h also saves that part of each, enlarged, to read it;
                          --compare compares them with the web's, or the web's with them;
                          --input @file reads the script from a file;
                          --out <folder> saves elsewhere; --timeout <s> lets it run longer;
                          --sheet also joins them, shrunk, into sheet.png, to look over
                          many frames in one picture
                          --web takes the same shots of the web build, in a browser with no
                          window, into build/<game>/shots-web/
  listen [game]           Save every sound and tune games/<game> makes as a WAV file in
                          build/<game>/listen/, with a picture of its spectrum, and say how
                          loud, how long and how bright each is and what is wrong with it,
                          for whoever can't hear them. --only <names> saves only those,
                          separated by commas; --out <folder> saves elsewhere
  test [game]             Vet and test the framework, every example and game and GoLib's Go tools,
                          or only games/<game>. --run <pattern> runs only the tests whose
                          names match, and shows what they log
  web [game] [--port n]   Build games/<game> for the browser into build/<game>/web/ and serve it
                          on this machine. --no-open keeps the browser closed; --lan also
                          serves it to this network, to play on a phone or a tablet
  android [game]          Build games/<game> into an Android APK, build/<game>/android/<game>.apk,
                          and with a phone connected over USB, install it, start it and show
                          its log until it ends (see docs/tooling.md#android)
  android-sdk             Download Google's Android NDK and platform tools into .tools/android/,
                          which golib android needs, once you accept Google's license with
                          --accept-license. Without it, says what it downloads and where the
                          license is, and downloads nothing
  steam-sdk <path>        Copy the Steamworks API's libraries from the Steamworks SDK, its zip or
                          its sdk folder, into .tools/steamworks/, for games built with
                          --tags steam. Run it again with a newer SDK to update it
  go <args>               Run the project's Go toolchain, with GoLib's settings
  clean                   Delete build outputs (build/)
  clean --all             Also delete downloaded tools (.tools/); run setup again afterwards
  help                    Show this help

[game] is a folder name in games/ or examples/. Leave it out when games/ holds one game.
games/ holds your games, and git ignores it: give each one a repository of its own.
examples/ holds GoLib's examples, such as platformer: golib run platformer.

build, run, shot, listen, test, dist, web and android also take --tags <tags>: Go build
tags, separated by commas, for the game's files that say //go:build <tag>, such as
a demo's. A zip made with them carries them in its name (see docs/tooling.md).
The tag steam puts Steam in a game: it needs "steamAppID" in game.json and
golib steam-sdk first (see docs/tooling.md#steamworks).

Invoke from the project root:
  Windows (PowerShell, cmd)    .\golib <command>
  Linux, macOS, Git Bash       ./golib <command>
EOF
}

# Prints one check result: check <ok|info|warn|fail> <message>
check() {
  case "$1" in
    warn) warnings=$((warnings + 1)) ;;
    fail) failures=$((failures + 1)) ;;
  esac
  printf '%-6s %s\n' "[$1]" "$2"
}

summary() {
  printf '\n%s: %d failed, %d warning(s)\n' "$1" "$failures" "$warnings"
}

usage_error() {
  printf 'golib: %s\nRun "golib help" for usage.\n' "$1" >&2
  exit 2
}

have() {
  command -v "$1" >/dev/null 2>&1
}

# Joins space-separated words with commas: "a b" becomes "a, b".
comma_list() {
  printf '%s' "$1" | sed 's/ /, /g'
}

# Sets goos and goarch to Go's names for this machine, or to '' when unsupported.
detect_platform() {
  case "$(uname -s)" in
    Linux) goos=linux ;;
    Darwin) goos=darwin ;;
    *) goos='' ;;
  esac
  case "$(uname -m)" in
    x86_64 | amd64) goarch=amd64 ;;
    aarch64 | arm64) goarch=arm64 ;;
    *) goarch='' ;;
  esac
}

# Deletes a folder. Go toolchains and Go's module cache contain read-only files and folders.
remove_tree() {
  if [ -e "$1" ]; then
    chmod -R u+w "$1" 2>/dev/null || true
    rm -rf "$1"
  fi
}

# On macOS, /usr/bin/git is a stub that opens an installer dialog when the
# Command Line Tools are missing. Treat that case as "git not installed".
git_installed() {
  have git || return 1
  if [ "$goos" = darwin ] && [ "$(command -v git)" = /usr/bin/git ]; then
    xcode-select -p >/dev/null 2>&1 || return 1
  fi
  return 0
}

# Sets library_state to found, missing or unknown for a Linux shared library such as libX11.so.6.
find_linux_library() {
  library_state=unknown
  for fl_ldconfig in ldconfig /sbin/ldconfig /usr/sbin/ldconfig; do
    if have "$fl_ldconfig"; then
      if "$fl_ldconfig" -p 2>/dev/null | grep -q "$1"; then library_state=found; else library_state=missing; fi
      return 0
    fi
  done
}

# Checks shared by setup and doctor. Only reports; never changes anything.
check_environment() {
  if [ -z "$goos" ]; then
    check fail "$(uname -s) is not supported (Linux or macOS required; on Windows use golib.cmd)"
  elif [ -z "$goarch" ]; then
    check fail "$(uname -m) processors are not supported (64-bit x86 or ARM required)"
  elif [ "$goos" = darwin ]; then
    check ok "platform $goos/$goarch (macOS $(sw_vers -productVersion 2>/dev/null || uname -r))"
  else
    check ok "platform $goos/$goarch (Linux $(uname -r))"
  fi

  check info "project root $root"

  probe="$root/.golib-write-test-$$"
  if (: >"$probe") 2>/dev/null; then
    rm -f "$probe"
    check ok "project folder is writable"
  else
    check fail "cannot write to the project folder"
  fi

  if git_installed; then
    check ok "git $(git --version | sed 's/^git version *//')"
  else
    check info "git not found (optional: only needed to clone or update the repository)"
  fi

  if have curl; then
    check ok "curl found (used to download Go)"
  elif have wget; then
    check ok "wget found (used to download Go)"
  else
    check warn "neither curl nor wget found: setup can't download Go. Install curl (Debian/Ubuntu: sudo apt install curl; Fedora: sudo dnf install curl)"
  fi

  # raylib's prebuilt Linux library links against X11 and loads OpenGL when a window opens.
  # raylib-go calls it through the system's libffi.
  if [ "$goos" = linux ]; then
    for ce_library in libX11.so.6 libGL.so.1 libffi.so.8; do
      find_linux_library "$ce_library"
      case "$library_state" in
        found) check ok "system library $ce_library found" ;;
        missing) check warn "system library $ce_library not found: games can't start. Install it (Debian/Ubuntu: sudo apt install libx11-6 libgl1 libffi8; Fedora: sudo dnf install libX11 mesa-libGL libffi)" ;;
        *) check info "could not check for $ce_library (ldconfig not found)" ;;
      esac
    done
  fi
}

# --- Go toolchain -------------------------------------------------------------------------

# Prints the version of the Go toolchain in .tools/go/ (such as 1.27.1), or nothing.
installed_go_version() {
  if [ -f "$go_root/VERSION" ]; then
    sed -n '1s/^go//p' "$go_root/VERSION"
  fi
}

download() {
  if have curl; then
    curl -fsSL --retry 2 -o "$2" "$1"
  elif have wget; then
    wget -q -O "$2" "$1"
  else
    return 1
  fi
}

sha256_of() {
  if have sha256sum; then
    sha256sum "$1" | cut -d ' ' -f 1
  elif have shasum; then
    shasum -a 256 "$1" | cut -d ' ' -f 1
  else
    openssl dgst -sha256 "$1" | sed 's/^.*= *//'
  fi
}

# Installs the pinned Go toolchain into .tools/go/. Prints a failure and returns 1 if it can't.
install_go() {
  ig_installed=$(installed_go_version)
  if [ "$ig_installed" = "$go_version" ]; then
    check ok "Go $go_version already installed in .tools/go/"
    return 0
  fi
  ig_file="go$go_version.$goos-$goarch.tar.gz"
  ig_url="https://go.dev/dl/$ig_file"
  eval "ig_expected=\$go_sha256_${goos}_${goarch}"
  mkdir -p "$tools_dir/downloads"
  ig_archive="$tools_dir/downloads/$ig_file"

  check info "downloading $ig_url"
  if ! download "$ig_url" "$ig_archive.partial"; then
    remove_tree "$tools_dir/downloads"
    check fail "download failed: $ig_url"
    return 1
  fi
  mv -f "$ig_archive.partial" "$ig_archive"
  ig_hash=$(sha256_of "$ig_archive") || ig_hash=''
  if [ "$ig_hash" != "$ig_expected" ]; then
    remove_tree "$tools_dir/downloads"
    check fail "checksum mismatch for $ig_file (expected $ig_expected, got $ig_hash). The download was deleted; run setup again"
    return 1
  fi

  # Extract next to the final location, then swap, so an interrupted setup never leaves a broken .tools/go/.
  ig_staging="$tools_dir/go.partial"
  remove_tree "$ig_staging"
  mkdir -p "$ig_staging"
  if ! tar -xzf "$ig_archive" -C "$ig_staging"; then
    remove_tree "$ig_staging"
    check fail "could not extract $ig_file"
    return 1
  fi
  remove_tree "$go_root"
  mv "$ig_staging/go" "$go_root"
  remove_tree "$ig_staging"
  remove_tree "$tools_dir/downloads"
  if [ -n "$ig_installed" ]; then
    check ok "Go $go_version installed in .tools/go/ (replaced $ig_installed)"
  else
    check ok "Go $go_version installed in .tools/go/"
  fi
}

# Points Go at the toolchain and caches in .tools/, for this process and the programs it starts.
# Nothing outside the project changes, and nothing persists after golib exits.
set_go_environment() {
  GOROOT="$go_root"
  GOPATH="$tools_dir/gopath"
  GOMODCACHE="$tools_dir/gopath/pkg/mod"
  GOCACHE="$tools_dir/gocache"
  GOENV=off                        # ignore any global "go env -w" settings
  GOTOOLCHAIN=local                # never download a different Go version
  CGO_ENABLED=0                    # raylib-go without a C compiler
  # Debug builds load raylib and libffi from build/ or .tools/ instead of extracting them into a
  # user folder. golib dist replaces these tags, so dist builds embed them.
  GOFLAGS=-tags=raylib_no_embed,ffi_no_embed
  PATH="$go_root/bin:$PATH"
  export GOROOT GOPATH GOMODCACHE GOCACHE GOENV GOTOOLCHAIN CGO_ENABLED GOFLAGS PATH
  # Go writes telemetry counters to the user's config folder ($XDG_CONFIG_HOME or ~/.config on
  # Linux, ~/Library/Application Support on macOS). Redirect that folder into .tools/.
  # run_cli sets all this in a subshell, so tools/cli, and the games it starts, get the user's
  # own values.
  if [ "$goos" = darwin ]; then
    mkdir -p "$tools_dir/home"
    HOME="$tools_dir/home"
    export HOME
  else
    XDG_CONFIG_HOME="$tools_dir/config"
    export XDG_CONFIG_HOME
  fi
}

# Prints a failure and exits unless the pinned Go toolchain is installed.
require_go() {
  rg_installed=$(installed_go_version)
  if [ "$rg_installed" != "$go_version" ]; then
    if [ -n "$rg_installed" ]; then
      check fail "Go $rg_installed is in .tools/go/, but GoLib needs $go_version (run: golib setup)"
    else
      check fail "the Go toolchain is not installed (run: golib setup)"
    fi
    summary "$1"
    exit 1
  fi
}

# Prints a failure and exits unless the pinned Go toolchain is installed; then sets up its environment.
assert_toolchain() {
  require_go "$1"
  set_go_environment
}

# run_cli <command> [options]: builds tools/cli into build/golib/ when its code has changed, then
# replaces this shell with it. The CLI gives the go commands it runs GoLib's environment itself,
# so it starts with the user's: the build gets the Go environment in a subshell.
run_cli() {
  require_go "$1"
  # go build leaves an up-to-date executable alone, so this costs about a tenth of a second.
  if ! (set_go_environment && "$go_exe" -C "$cli_dir" build -o "$cli_exe" .); then
    check fail "could not build tools/cli, the part of golib written in Go (see the Go errors above)"
    summary "$1"
    exit 1
  fi
  exec "$cli_exe" "$@"
}

# --- Modules, games and raylib --------------------------------------------------------------

# Sets games to the space-separated game names: folders in $1, games/ unless it says examples/,
# that contain a go.mod.
list_games() {
  games=''
  lg_root="${1:-$games_dir}"
  if [ -d "$lg_root" ]; then
    for lg_dir in "$lg_root"/*/; do
      if [ -f "${lg_dir}go.mod" ]; then
        games="${games:+$games }$(basename "$lg_dir")"
      fi
    done
  fi
}

# Sets modules to the project's Go modules, relative to the root: framework first, then each
# example and each game. Leaves examples and games set to their names.
list_modules() {
  modules=''
  if [ -f "$framework_dir/go.mod" ]; then modules=framework; fi
  list_games "$examples_dir"
  examples="$games"
  for lm_example in $examples; do
    modules="${modules:+$modules }examples/$lm_example"
  done
  list_games
  for lm_game in $games; do
    modules="${modules:+$modules }games/$lm_game"
  done
}

# Prints the raylib-go version whose library is in .tools/raylib/, or nothing. It is the first line
# of .tools/raylib/VERSION.
raylib_version() {
  if [ -f "$raylib_dir/VERSION" ]; then
    sed -n '1p' "$raylib_dir/VERSION"
  fi
}

# --- Commands -------------------------------------------------------------------------------

cmd_setup() {
  if [ $# -gt 0 ]; then usage_error "setup takes no options (got: $*)"; fi
  check_environment
  if [ "$failures" -gt 0 ]; then
    summary setup
    echo 'Setup stopped. Fix the [fail] items above, then run setup again.'
    exit 1
  fi
  mkdir -p "$tools_dir"
  check ok "local tools folder ready: .tools/"

  if ! install_go; then
    summary setup
    exit 1
  fi
  # tools/cli downloads the Go modules, fills .tools/raylib/ and prints the summary, which counts
  # the warnings printed so far.
  run_cli setup "--warnings=$warnings"
}

cmd_doctor() {
  if [ $# -gt 0 ]; then usage_error "doctor takes no options (got: $*)"; fi
  check_environment
  if [ -d "$tools_dir" ]; then
    check ok ".tools/ exists"
  else
    check info ".tools/ not created yet (run: golib setup)"
  fi

  cd_installed=$(installed_go_version)
  if [ "$cd_installed" = "$go_version" ]; then
    check ok "Go $go_version in .tools/go/"
  elif [ -n "$cd_installed" ]; then
    check warn "Go $cd_installed is in .tools/go/, but GoLib needs $go_version (run: golib setup)"
  else
    check warn "Go toolchain not installed (run: golib setup)"
  fi

  if [ -f "$framework_dir/go.mod" ]; then
    check ok "framework module in framework/"
  else
    check fail "framework/go.mod is missing: the framework is not in this project"
  fi
  list_modules
  if [ -n "$games" ]; then
    check info "games in games/: $(comma_list "$games")"
  else
    check info "no games in games/ yet"
  fi
  if [ -n "$examples" ]; then
    check info "examples in examples/: $(comma_list "$examples")"
  fi

  # Read go.mod as text instead of asking Go, so doctor starts nothing and changes nothing.
  for cd_module in $modules; do
    cd_version=$(sed -n 's#^[[:space:]]*\(require[[:space:]][[:space:]]*\)\{0,1\}github\.com/gen2brain/raylib-go/raylib[[:space:]][[:space:]]*\(v[^[:space:]]*\).*#\2#p' "$root/$cd_module/go.mod" | head -n 1)
    if [ -z "$cd_version" ]; then
      check warn "$cd_module: go.mod does not require $raylib_module"
    elif [ "$(raylib_version)" = "$cd_version" ] && ls "$raylib_dir"/libraylib.* >/dev/null 2>&1 &&
      { [ "$goos" != darwin ] || [ -f "$raylib_dir/libffi.8.dylib" ]; }; then
      check ok "$cd_module: raylib library for raylib-go $cd_version ready"
    else
      check warn "$cd_module: raylib library for raylib-go $cd_version not ready (run: golib setup)"
    fi
  done

  # Rigid bodies: GoLib's native library and JoltPhysics.js, which setup downloads. Only games
  # with rigid bodies need them, so a missing one is information, not a warning.
  if [ "$goos" = darwin ]; then cd_native=golibnative.dylib; else cd_native=golibnative.so; fi
  if [ -f "$tools_dir/native/$cd_native" ]; then
    check ok "GoLib's native library, for rigid bodies, in .tools/native/"
  else
    check info "GoLib's native library, for rigid bodies, not in .tools/native/ (run: golib setup; only games with rigid bodies need it)"
  fi
  if [ -f "$tools_dir/jolt/jolt-physics.wasm.js" ] && [ -f "$tools_dir/jolt/jolt-physics.wasm.wasm" ]; then
    check ok "JoltPhysics.js, for rigid bodies in web builds, in .tools/jolt/"
  else
    check info "JoltPhysics.js, for rigid bodies in web builds, not in .tools/jolt/ (run: golib setup; only games with rigid bodies need it)"
  fi

  # Steam: the Steamworks API, which golib steam-sdk copies from the SDK, which stays out of the
  # project. Only games built with --tags steam need it, so a missing one is information.
  case "$goos/$goarch" in
    darwin/*) cd_steam=osx/libsteam_api.dylib ;;
    linux/amd64) cd_steam=linux64/libsteam_api.so ;;
    linux/arm64) cd_steam=linuxarm64/libsteam_api.so ;;
    *) cd_steam='' ;;
  esac
  if [ -n "$cd_steam" ] && [ -f "$tools_dir/steamworks/$cd_steam" ]; then
    cd_steam_version=$(head -n 1 "$tools_dir/steamworks/VERSION" 2>/dev/null || true)
    check ok "Steamworks API ${cd_steam_version:-of unknown version}, for games built with --tags steam, in .tools/steamworks/"
  elif [ -n "$cd_steam" ]; then
    check info "Steamworks API, for games built with --tags steam, not in .tools/steamworks/ (only they need it: download the Steamworks SDK from partner.steamgames.com, then run: golib steam-sdk <path to steamworks_sdk_XXX.zip>)"
  else
    check info "Steam has no Steamworks API library for $goos/$goarch, so games can't be built with --tags steam here"
  fi

  summary doctor
  if [ "$failures" -gt 0 ]; then exit 1; fi
  exit 0
}

cmd_go() {
  if [ $# -eq 0 ]; then usage_error "go needs arguments, for example: golib go version"; fi
  assert_toolchain go
  # go run and go test start programs that load raylib when they do, as games do. build, run,
  # shot and test put the libraries next to the executable; here they come from .tools/raylib/,
  # so that "golib go test ./..." and generators written against raylib work. GoLib's native
  # library, for rigid bodies, comes from .tools/native/ after them.
  if [ -d "$raylib_dir" ]; then
    if [ "$goos" = darwin ]; then
      DYLD_LIBRARY_PATH="$raylib_dir:$tools_dir/native${DYLD_LIBRARY_PATH:+:$DYLD_LIBRARY_PATH}"
      export DYLD_LIBRARY_PATH
    else
      LD_LIBRARY_PATH="$raylib_dir:$tools_dir/native${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
      export LD_LIBRARY_PATH
    fi
  fi
  exec "$go_exe" "$@"
}

removed=0

remove_dir() {
  if [ -e "$1" ]; then
    if ! remove_tree "$1"; then
      printf 'golib: cannot delete %s/ completely (see the error above)\n' "$(basename "$1")" >&2
      echo 'Close the games that golib started, and any program running from that folder, then run clean again.' >&2
      exit 1
    fi
    printf 'removed %s/\n' "$(basename "$1")"
    removed=$((removed + 1))
  fi
}

cmd_clean() {
  all=false
  for option in "$@"; do
    case "$option" in
      --all) all=true ;;
      *) usage_error "unknown option for clean: $option" ;;
    esac
  done
  remove_dir "$build_dir"
  if [ "$all" = true ]; then remove_dir "$tools_dir"; fi
  if [ "$removed" -eq 0 ]; then echo 'Nothing to clean.'; fi
  exit 0
}

detect_platform

command=${1:-help}
if [ $# -gt 0 ]; then shift; fi

case "$command" in
  setup) cmd_setup "$@" ;;
  doctor) cmd_doctor "$@" ;;
  new | build | run | shot | listen | test | dist | web | android | android-sdk | steam-sdk) run_cli "$command" "$@" ;;
  go) cmd_go "$@" ;;
  clean) cmd_clean "$@" ;;
  help | -h | --help) show_help ;;
  *) usage_error "unknown command \"$command\"" ;;
esac
