# Tooling

How the `golib` command works, where its files live, and how to change it.

## Entry points

| File | Started from | What it does |
| --- | --- | --- |
| `golib.cmd` | cmd, PowerShell | Runs `tools/bootstrap/golib.ps1`. `-ExecutionPolicy Bypass` applies to that single run; no system setting changes. |
| `golib` | sh, bash, zsh on Linux and macOS; Git Bash and MSYS2 on Windows | Runs `tools/bootstrap/golib.sh`. On Windows POSIX shells it delegates to `golib.ps1`, so Windows always uses one implementation. |
| `golib-ui.cmd` | Double-click in Explorer, or `.\golib-ui` | Starts the [GoLib window](#golib-window), `tools/ui/golib-ui.ps1`, in a hidden Windows PowerShell, and returns at once. |

PowerShell and cmd both resolve `.\golib` to `golib.cmd`, so the same word works in every shell; only the prefix changes (`.\` on Windows, `./` elsewhere). Gradle's `gradlew` and `gradlew.bat` use the same pattern.

Always write the explicit prefix, in docs, tasks and scripts. Windows can be configured not to run programs from the current folder by bare name (the `NoDefaultCurrentDirectoryInExePath` environment variable, which some agent environments set). An explicit relative path always works.

Both shims find the project root from their own location, so they also work when called with a full path from another folder.

## Implementations

The command logic lives in one Go program, and two twin scripts start it (see [roadmap.md](roadmap.md#decisions)):

| Part | Commands |
| --- | --- |
| `tools/bootstrap/golib.ps1` (Windows PowerShell 5.1 and PowerShell 7) and `tools/bootstrap/golib.sh` (POSIX sh), twins with the same commands, options, output and exit codes | `help`, `setup` up to installing Go, `doctor`, `go`, `clean`; they also build and start the Go program for everything else |
| `tools/cli/`, the Go program | `new`, `build`, `run`, `shot`, `listen`, `test`, `dist`, and the rest of `setup`: downloading the Go modules and filling `.tools/raylib/` |

The scripts keep what has to work without Go, or while the Go program isn't running or doesn't build: checking the machine and downloading Go in `setup`, building and starting the Go program, `clean` (on Windows a running program can't delete its own folder), `doctor`, which never starts Go, and `go`, which stays usable to fix `tools/cli` when it doesn't compile. After installing Go, `setup` hands over to the Go program's `setup`, passing `--warnings=N`, the number of warnings it printed, so the summary line counts them; the scripts refuse options to `setup`, so people never pass it.

Rules for everything golib prints, in the scripts and the Go program:

- Check output: one fact per line, prefixed `[ok]`, `[info]`, `[warn]` or `[fail]`, then a summary line such as `doctor: 0 failed, 1 warning(s)`. Plain ASCII, no colors: the reader is often an agent parsing logs. Text quoted from the user's files, such as a game's title, is printed as it is.
- Exit codes: `0` success, `1` failure, `2` usage error. Usage errors go to stderr, followed by `Run "golib help" for usage.`
- Never read or write anything outside the project folder, except downloading from pinned URLs. Every `go` command runs with the project environment described below.
- `setup` must be idempotent: running it twice is safe and fast.
- `doctor` only reads: it inspects files and never starts `go`.

### The Go program

`tools/cli` is a Go module of its own, `cli`, that uses only the standard library. For each command it implements, both scripts:

1. check that the pinned Go is installed, and stop with `[fail] ... (run: golib setup)` if it isn't;
2. build it with the project environment into `build/golib/golib.exe` (`build/golib/golib` on Linux and macOS). `go build` leaves an up-to-date executable alone, so this adds about 0.1 seconds; after a change to `tools/cli`, or after `golib clean`, it takes a few seconds. A build error stops with a `[fail]` line;
3. start it with the command and its options, and with the user's own environment, and exit with its exit code: `Invoke-Cli` in `golib.ps1`, `run_cli` in `golib.sh`.

The program finds the project from its own location, two folders above `build/golib/`, and sets the project environment for each `go` command it runs (`goEnv` in `tools/cli/project.go`), so the games it starts get the user's environment. `golib test` vets and tests it; its tests replace the `go` command and the games with fakes that record how they were started (`runGo` and `runGame` in `project.go`).

While a game started by `run` or `shot` is open, the program is running too, and so is the game. On Windows, a running program's file can't be replaced or deleted, so golib works around both:

- When `build/golib/golib.exe` is running, `golib.ps1` builds and starts `golib-2.exe` instead, or `golib-3.exe` and so on, the first one that isn't running (`Get-CliExe`), so other commands work, and a change to `tools/cli` still takes effect.
- A debug build copies `raylib.dll` and `libffi-8.dll` next to the game only when they differ from the ones there, and `go build` moves a running executable aside (as `<game>.exe~`) to write the new one. So `build` and `shot` work while `run` has the game open; the build fails only if the game was built again and both older copies are still open.
- `golib clean` can't delete a running program's files: it stops with `cannot delete build/ completely` and exit code 1. Close the games golib started, then run it again.

Linux and macOS delete a running program's file without complaint, but linking onto it is refused ("text file busy"), so on those systems `buildGame` links the new executable to a sibling (`.<game>.new`) and renames it over the old one, which a running game survives; the libraries' `syncFile` skips the ones the running game already holds. So `build` and `shot` also work while `run` has the game open. `golib.sh` needs only the `clean` message, which it prints when `rm` fails for any other reason.

To move a command into it:

1. Write the command in `tools/cli`, add it to `commands` in `main.go`, and test it.
2. In both scripts, send the command to the Go program in the dispatcher, and delete the code that only that command used.
3. Check that it prints what the scripts printed, on Windows and on Linux or macOS, then update the table above and [roadmap.md](roadmap.md).

### Rules for the scripts

Change both in the same commit, and test both.

Rules for `golib.ps1`:

- ASCII only. Windows PowerShell 5.1 reads files without a BOM as ANSI.
- No PowerShell 7-only syntax: no `&&`, `||`, `??` or ternary operators.
- Keep `$ErrorActionPreference = 'Stop'` and `Set-StrictMode -Version 3.0`.
- Inside functions that return a value, pipe native commands to `Out-Host`, or their output becomes part of the return value.

Rules for `golib.sh`:

- POSIX sh only, so it runs under dash: no arrays, no `[[ ]]`, no `local`, no `function` keyword. Functions share one variable namespace, so prefix their variables.
- Keep `set -eu`. Remember that a failing redirection on a special built-in such as `:` exits the shell; wrap probes in a subshell.

## Go toolchain and environment

`golib setup` downloads the pinned Go release from `https://go.dev/dl/`, checks its SHA-256 and unpacks it into `.tools/go/`. To move to another Go version, change the version and all checksums in both scripts together (`$GoVersion` and `$GoSha256` in `golib.ps1`, `go_version` and `go_sha256_*` in `golib.sh`). The checksums are listed at `https://go.dev/dl/?mode=json`.

Every `go` command that golib starts gets this environment, and so do the programs those commands run:

| Variable | Value | Why |
| --- | --- | --- |
| `GOROOT` | `.tools/go` | The pinned toolchain |
| `GOPATH`, `GOMODCACHE` | `.tools/gopath`, `.tools/gopath/pkg/mod` | Downloaded modules stay in the project |
| `GOCACHE` | `.tools/gocache` | The build cache stays in the project |
| `GOENV` | `off` | Ignore settings saved globally with `go env -w` |
| `GOTOOLCHAIN` | `local` | Never switch to another Go version |
| `CGO_ENABLED` | `0` | raylib-go in purego mode: no C compiler |
| `GOFLAGS` | `-tags=raylib_no_embed,ffi_no_embed` | Debug builds load raylib and libffi from files golib provides, instead of extracting embedded copies into the user's cache folder when a game starts. `golib dist` replaces these tags, and `--tags` names them again with its own: see [Dist builds](#dist-builds) and [Build tags](#build-tags) |
| `APPDATA` (Windows), `XDG_CONFIG_HOME` (Linux), `HOME` (macOS) | `.tools/config` (`.tools/home` on macOS) | Go writes telemetry counters to the user's config folder; this keeps them in the project. `golib run` restores the real value before starting the game. |

The scripts set these variables for themselves and the programs they start, except the Go program, which starts with the user's environment and sets them for each `go` command it runs. The three lists must stay the same: `Set-GoEnvironment` in `golib.ps1`, `set_go_environment` in `golib.sh` and `goEnv` in `tools/cli/project.go`.

The variables exist only while golib runs; nothing is saved. Running `.tools/go/bin/go` or `gofmt` directly skips them, and Go then writes caches and telemetry into your user folders. Use `golib go <args>` instead.

## raylib libraries

raylib-go loads the raylib shared library when a program starts, and calls it through libffi, using the [ffi](https://github.com/jupiterrider/ffi) module. Both modules can embed their library in the executable and extract it into the user's cache folder at startup. Debug builds turn that off with the `raylib_no_embed` and `ffi_no_embed` tags and load the libraries from files golib provides, and so do [dist builds](#dist-builds), except on macOS.

raylib-go's module ships prebuilt raylib libraries for Windows, Linux and macOS, on amd64 and arm64, in its `libs/` folder. The ffi module ships libffi for Windows amd64 and macOS in its `assets/libffi/` folder. golib copies the ones for this machine into `.tools/raylib/` during `setup`, `build` and `test`, writes the versions they came from to `.tools/raylib/VERSION` (the raylib-go version on the first line, then `ffi <version>`), and makes sure debug builds find them:

| Platform | Libraries | `build`, `run` and `shot` | `test` |
| --- | --- | --- | --- |
| Windows | `raylib.dll`, `libffi-8.dll` | Copied next to the `.exe` | `.tools/raylib/` added to `PATH` |
| Linux | `libraylib.so.6.0.0`; `libffi.so.8` comes from the system | Copied next to the executable; `run` and `shot` set `LD_LIBRARY_PATH` | `LD_LIBRARY_PATH` |
| macOS | `libraylib.6.0.0.dylib`, `libffi.8.dylib` | Copied next to the executable; `run` and `shot` set `DYLD_LIBRARY_PATH` | `DYLD_LIBRARY_PATH`, set for each test binary by `/usr/bin/env` (see below) |

A debug program that can't find a library stops as soon as it starts. On Windows it prints `cannot load library <name>: <reason>` for each library, says where they go, and exits with code 1 (see [Libraries that don't load](#libraries-that-dont-load)); on Linux and macOS raylib-go or ffi panic, with `cannot load library ...` for raylib or `error loading library` for libffi. That includes test binaries started with `golib go test`: use `golib test`.

On macOS the go command is signed with the hardened runtime, so the system takes every `DYLD_` variable out of its environment when it starts, and the programs it starts, test binaries included, never see `DYLD_LIBRARY_PATH`: they stop at once, unable to load libffi. So `golib test` runs `go test -exec "/usr/bin/env DYLD_LIBRARY_PATH=..."` there: `/usr/bin/env` sets the variable again for each test binary, which the go command linked without hardening, so it keeps it (`testExec` in `tools/cli/gotest.go`; a project path with spaces gets quotes). go test caches no results run through `-exec`, so on macOS every `golib test` runs every test again. To read what a test prints there, which `golib go test -v` can't show, `golib test [game] --run <pattern>` passes `-v -run <pattern>` to `go test`: only the matching tests run, and their logs show even when they pass. `golib go test` and `golib go run` call the go command as it is, so on macOS a program they start that loads raylib stops at once: use `golib test`, or give `golib go test` the same `-exec`.

A test that opens a window meets one more rule on macOS: a program opens, draws in and closes windows only on its main thread, and go test runs every test on another one, so such a test stopped the whole test program. The framework's tests have a `TestMain` that keeps the main goroutine, which raylib-go locks to the main thread, for that work, and `onMainThread` hands it over (`framework/mainthread_test.go`). `openTestWindow` uses it to open and close the window and to run `capture`, so a window test keeps everything that draws, measures text in a font file or changes the window inside `capture` or `onMainThread`, and its checks, `t.Fatal` above all, outside: those only work from the test's own goroutine. Windows and Linux run the tests the same way.

The prebuilt Linux library links against `libX11.so.6` and loads `libGL.so.1` when a window opens, and raylib-go needs the system's `libffi.so.8`. Desktop Linux systems usually have all three; `golib doctor` checks for them and prints the install command when they are missing.

To update raylib-go, run `golib go -C framework get github.com/gen2brain/raylib-go/raylib@<version>`, then `golib go -C <module folder> mod tidy` for the framework and every game, then `golib setup` and `golib test`. If the new version brings a new raylib version, `golib test` asks for its [third-party notices](#third-party-licenses).

## GoLib's native library and JoltPhysics.js

Rigid bodies (`golib.PhysicsWorld.AddRigidBody`) are simulated by Jolt Physics: on the desktop in GoLib's native library, `golibnative`, built from `native/` (see [native/README.md](../native/README.md)), and in a browser by JoltPhysics.js. `golib setup` downloads both, after the raylib libraries, in `tools/cli/native.go`:

| What | From | Into | Checked against |
| --- | --- | --- | --- |
| `golibnative.dll`, `.so` or `.dylib` for this machine | The GitHub release `nativeRelease` of `nativeRepository`, made by `.github/workflows/native.yml` | `.tools/native/` | `nativeChecksums`, one SHA-256 per platform |
| `jolt-physics.wasm.js` and `jolt-physics.wasm.wasm` | The npm package `jolt-physics` `joltJSVersion`, through jsDelivr | `.tools/jolt/` | `joltJSFiles` |

A file already there with the right checksum isn't downloaded again; a download with the wrong one is thrown away with a `[fail]` line. A platform with no checksum in `nativeChecksums` has no release yet: setup prints an `[info]` line, and keeps a library built by hand with `native/build.sh`. The release, native-4, is built with Jolt's cross-platform determinism, so the same calls give the same bits on every machine (see [native/README.md](../native/README.md#the-same-simulation-on-every-machine)), and covers Windows x86-64, Linux x86-64 and ARM64, macOS on Intel and Apple silicon, and Android on ARM64, which `golib android` downloads instead of setup (see [Android](#android)).

A game needs them only if it makes rigid bodies. `framework/internal/device` keeps the text `PhysicsMarker` in a variable the first time a world of rigid bodies is made, so the linker leaves the text in that game's builds and in no other, and golib looks for it in the executable or the `.wasm` (`usesRigidBodies`):

| Command | With the marker |
| --- | --- |
| `build`, `run`, `shot` | `golibnative` copied next to the executable; `[fail]` without it in `.tools/native/` |
| `dist` | `golibnative` next to the executable, or in the app's `Contents/Frameworks/` on macOS, signed before the app; Jolt's license in `THIRD-PARTY-LICENSES.txt` |
| `web`, `dist --web`, `shot --web` | `jolt-physics.wasm.js` and `.wasm` next to the game's `.wasm`, which `web.js` imports the first time the game makes a world; for `dist --web`, JoltPhysics.js's and Jolt's licenses |
| `test` | `.tools/native/` goes on the library search path after `.tools/raylib/`, as it does for `golib go`; the framework's rigid body tests skip without it |

The game finds `golibnative` next to its executable, then in `../Frameworks/`, then on the library search path, and checks `golib_version()` against the interface it knows (`framework/internal/device/raylib_physics.go`). Without it, `AddRigidBody` reports why and the bodies stay where they were added.

### When rigid bodies don't work

Run `golib doctor` first: it says whether `.tools/native/` and `.tools/jolt/` hold what setup downloads. Then find the message:

| Message | Cause | Fix |
| --- | --- | --- |
| `setup`: `[fail] cannot download GoLib's native library native-4: ...` or `cannot download JoltPhysics.js 1.1.0: ...` | No connection to github.com or cdn.jsdelivr.net, a proxy in the way, or a download that isn't the file GoLib expects (`isn't the file GoLib expects: its SHA-256 is ...`) | Run `golib setup` again with a connection. A checksum that keeps failing means the release changed: compare `SHA256SUMS` in the release with `nativeChecksums` in `tools/cli/native.go`, and never replace the checksum without knowing why |
| `setup`: `[info] GoLib's native library has no release for <os>/<arch> yet` | A platform the release doesn't cover, such as Windows on ARM | Build it with `native/build.sh`, or CMake on Windows (see [native/README.md](../native/README.md)), or add the platform to the workflow |
| `build`, `run` or `shot`: `[fail] ... games/<game> uses rigid bodies, which need GoLib's native library, and .tools/native/ has no golibnative...` | Setup hasn't run since rigid bodies came, or `.tools/` was cleaned | `golib setup`, then the command again |
| `web` or `dist --web`: `[fail] games/<game> uses rigid bodies, which need JoltPhysics.js in a browser...` | The same, for `.tools/jolt/` | `golib setup` |
| The game stops with `rigid bodies need GoLib's native library, golibnative..., which isn't next to the game` | The executable was started from somewhere golib didn't put the library: copied out of `build/<game>/`, or built with `golib go build` | Start it with `golib run`, or share it with `golib dist`, which puts the library next to it |
| The game stops with `golibnative... is version N, and this GoLib needs version M` or `has no golib_...` | An old library left in `.tools/native/` or next to the game, after GoLib changed the library's interface | `golib setup`, which downloads the release this GoLib names, then build the game again |
| A page with rigid bodies says `the page could not load jolt-physics.wasm.js` | The page was opened from the disk (`file://`), which can't load modules, or the two JoltPhysics.js files weren't uploaded with it | Open it with `golib web`; upload the whole folder `golib dist --web` makes, or its zip |
| macOS says the app is damaged | A file changed inside the app after `dist` signed it | Make it again with `golib dist`, and don't add files to the `.app` |
| The framework's rigid body tests are skipped: `no golibnative here: run golib setup` | `golib test` didn't find the library | `golib setup` |

On Windows the library carries the C++ runtime inside it and imports only `KERNEL32.dll`, so it needs nothing installed; Linux's carries libstdc++ and needs only the system's C library, glibc 2.34 or later (Ubuntu 22.04 and newer, Debian 12, Fedora 35). These two builds come from the workflow and have been built, not yet run in a game: a message other than those above on Windows or Linux is new, and worth writing into this table once it is understood.

## GoLib's library for language models

Language models (`golib.NewLanguageModel`) run on [llama.cpp](https://github.com/ggml-org/llama.cpp) b11972, in `golibllm`, a native library of GoLib's own apart from `golibnative`, built from `native/llm/` (see [native/README.md](../native/README.md)). `golib setup` downloads it, in `tools/cli/llm.go`:

| What | From | Into | Checked against |
| --- | --- | --- | --- |
| `golibllm-<os>-<arch>.zip`, unpacked: `golibllm` and, on Windows and Linux, llama.cpp's libraries and its backends (`ggml-cpu-*` for each processor generation, `ggml-vulkan` on Windows), and on Windows the C++ runtime they all share (`msvcp140*.dll`, `vcruntime140*.dll`, Visual Studio's redistributable files) | The GitHub release `llmRelease` of `nativeRepository`, made by `.github/workflows/llm.yml` | `.tools/llm/`, with `release.sha256` saying which zip it holds | `llmChecksums`, one SHA-256 per platform |

A platform with no checksum in `llmChecksums` has no release yet: setup prints an `[info]` line and keeps a library built by hand with `native/llm/build.sh`. The game finds `golibllm` next to its executable, then in `../Frameworks/`, then on the library search path, checks `golib_llm_version()` against `llmVersion` (`framework/internal/device/raylib_llm.go`), and has it load its backends from its own folder.

`framework/internal/device` keeps the text `LanguageModelMarker` in a variable when a game loads a model, and golib looks for it in the executable (`usesLanguageModels`):

| Command | With the marker |
| --- | --- |
| `build`, `run`, `shot` | Every library in `.tools/llm/` copied next to the executable; the models `game.json`'s `models` lists and `models/` hasn't got downloaded into the game's `models/` folder, which debug builds read; `[fail]` without `golibllm` in `.tools/llm/` |
| `dist` | The libraries next to the executable and the game's `models/*.gguf` in `models/` beside it, or, on macOS, the libraries in the app's `Contents/Frameworks/`, signed, and the models in `Contents/Resources/models/`; llama.cpp's license in `THIRD-PARTY-LICENSES.txt` |
| `test` | `.tools/llm/` on the library search path after `.tools/native/`; the framework's `TestLanguageModel` runs only with `GOLIB_TEST_MODEL` naming a GGUF file |

`game.json`'s `models` maps a GGUF file's name to its `url` (https) and `sha256`: `{"model.gguf": {"url": "https://huggingface.co/...", "sha256": "..."}}`. A build downloads a model only when the game's folder hasn't got it, a piece at a time, and keeps it only when the checksum matches. A mistake in the field stops the build with a `[fail]` line, as the other fields do.

When something fails: a game that says `language models need GoLib's library for them, golibllm..., which isn't next to the game` was started from somewhere golib didn't put it (use `golib run` or `golib dist`); `golibllm... is version N` means an old library in `.tools/llm/`: run `golib setup`; `there is no .../models/<name>` means the model isn't in the game's `models/` folder and `game.json` doesn't list it; `llama.cpp could not make a context` means too little memory for `LanguageModelOptions.Context`. On Windows, a game that ends without a word with exit code `-1073740791` (`0xC0000409`) as its model loads, with `llama.dll` as the faulting module in the Event Viewer, has the libraries of release llm-2, each with a C++ runtime of its own inside, so `llama.dll` can't read the file `ggml-base.dll` opened for it: run `golib setup` for llm-3 or later, whose libraries share one runtime, then build the game again.

## Steamworks

A game sold on Steam calls Valve's Steamworks API (`golib.SteamUnlockAchievement` and the rest of [Steam in the API guide](../framework/README.md#steam)), a library of Valve's: `steam_api64.dll` on Windows, `libsteam_api.so` on Linux, `libsteam_api.dylib` on macOS. Valve's Steamworks SDK Access Agreement lets a game carry that library and nothing else of the SDK, so neither GoLib's repository nor `golib setup` holds it: each developer downloads the SDK from [partner.steamgames.com](https://partner.steamgames.com) with their Steamworks account, and copies its libraries into the project once:

```sh
./golib steam-sdk ~/Downloads/steamworks_sdk_164.zip   # or the zip's sdk folder, unzipped
```

`steam-sdk` (`tools/cli/steam.go`) takes the SDK's zip, its `sdk` folder or the folder that holds it, and copies `redistributable_bin/`'s libraries for the platforms GoLib builds for into `.tools/steamworks/`, in the SDK's own folders: `win64/steam_api64.dll`, `linux64/libsteam_api.so`, `linuxarm64/libsteam_api.so` and `osx/libsteam_api.dylib`, the last for Intel and Apple silicon both. It writes the SDK's version into `.tools/steamworks/VERSION`, from the first line of the SDK's `Readme.txt` that starts a version's notes, such as `v1.64 11th March 2026`, or else from the zip's name, `steamworks_sdk_164.zip` for 1.64. The rest of the SDK, its headers and examples, stays where it is. `golib doctor` says which version `.tools/steamworks/` holds, or, with an `[info]` line, that it holds none: only games built for Steam need it.

A game gets Steam with the build tag `steam` (see [Build tags](#build-tags)) and its app ID on Steam in `game.json`, `"steamAppID": 480` (480 is Spacewar, Valve's app for trying the API):

| Command, with `--tags steam` | What golib does |
| --- | --- |
| `build`, `run`, `shot` | Copies this platform's library from `.tools/steamworks/` next to the executable, in `build/<game>/`, and writes `steam_appid.txt` there with the app ID, which tells Steam the game when Steam didn't start it. `golib.Run` also sets `SteamAppId` for a debug build, since Steam reads `steam_appid.txt` from the working directory, and `run`'s is the game's folder. `shot` leaves Steam off, so shots repeat and unlock nothing |
| `dist`, `run --dist` | Copies the library next to the executable, or into the app's `Contents/Frameworks/` on macOS, signed with the app, and adds a note to `THIRD-PARTY-LICENSES.txt` that it is Valve's, redistributed under the Steamworks SDK Access Agreement. Never `steam_appid.txt`: a dist build that Steam didn't start asks Steam to start it (`SteamAPI_RestartAppIfNecessary`) and ends at once, so on a machine without Steam, `run --dist` ends without a window. To try a dist build outside Steam, put a `steam_appid.txt` with the app ID in the folder it runs from, and never ship it. A dist build with Spacewar's app ID, 480, never asks: Steam would start Spacewar instead, so it starts Steam itself, as a debug build does, and its zip can go to a friend to try playing online together (see [framework/README.md](../framework/README.md#steam)) |
| `test` | `.tools/steamworks/<platform>/` on the library search path after `.tools/llm/`; the framework's `TestSteamStarts` (`framework/internal/device/steam_desktop_test.go`) loads the library and starts Steam for app 480, and is skipped without the library |
| `web`, `dist --web` | Nothing: a browser has no Steam, and the framework's functions do nothing there |

Every build, with the tag or without, passes the app ID with `-ldflags=-X golib.steamAppID=<id>`, as it passes the version. The tag `steam` without `steamAppID` in `game.json`, or without the library in `.tools/steamworks/`, stops the build with a `[fail]` line that says what to do; Steam has no library for Windows on ARM, where the tag stops the build too. Without the tag, a game neither carries nor loads the library: the framework's `steam_off.go` replaces the calls.

The framework calls Steam's flat C API through purego, with no C compiler, in `framework/internal/device/steam_desktop.go`, built only with the tag. It loads the library from beside the executable, then from `../Frameworks/`, then from the library search path; starts Steam with `SteamAPI_InitFlat` before the window opens; takes Steam's callbacks each frame through its manual dispatch (`SteamAPI_ManualDispatch_*`, in `steam_browser_desktop.go`), which hands them over as plain structures, where `SteamAPI_RunCallbacks` hands them to C++ objects purego can't make, and sends unlocked achievements, on the main thread; and calls `SteamAPI_Shutdown` when `golib.Run` returns. When Steam doesn't start, the game plays without it, and `golib.SteamError` says why: `Steam isn't running, or isn't logged in`, the Steam client being older than the library, or Steam's own message. Since SDK 1.65, which removed `IsSteamRunningOnSteamDeck` and moved `ISteamUtils` to v011, `golib.SteamOnDeck` asks `IsRunningOnSteamHardware` for a Steam Deck; a library from SDK 1.64 or older no longer loads.

To move GoLib to a newer SDK:

1. Download it from partner.steamgames.com and run `golib steam-sdk` with it: it replaces what `.tools/steamworks/` holds. Each developer does the same, since the libraries never enter git.
2. Compare the interfaces in the new SDK's `public/steam/steam_api_flat.h`, such as `SteamAPI_SteamUserStats_v013`, `SteamAPI_SteamApps_v009`, `SteamAPI_SteamUtils_v011` and `SteamAPI_SteamHTMLSurface_v005`, with the constants in `framework/internal/device/steam.go`, and the signatures of the functions `steam_desktop.go` calls. A newer library keeps the old interfaces working, so this is only needed for something new; when a version changes, change the constant and check the functions of that interface.
3. Run `golib test --tags steam` and a game built with `--tags steam`, with the Steam client running and logged in, and see `golib.SteamRunning` true.

## Screenshots

`golib shot [game] [frame...] [--input "<script>"] [--save <file>] [--scale <n>] [--crop x,y,w,h] [--sheet] [--compare] [--out <folder>] [--timeout <seconds>]` builds a game and runs it with these environment variables set:

| Variable | Value |
| --- | --- |
| `GOLIB_SHOT_DIR` | `build/<game>/shots/`, emptied first |
| `GOLIB_SHOT_FRAMES` | The requested frames, ascending, separated by commas. Default: `60`, one second of game time. |
| `GOLIB_SHOT_INPUT` | The `--input` value, or unset |
| `GOLIB_SHOT_SAVE` | The whole path of the `--save` file, or unset |
| `GOLIB_SHOT_SCALE` | The `--scale` value, or unset for pictures at the screen's size |

`golib.Run` reads them, so games need no code for screenshots. It opens a hidden window, runs exactly one update per frame without waiting, draws each frame into an off-screen texture, runs the post-processing shaders over the requested frames and saves them as `frame-NNNNNN.png` (RGB, no alpha channel; RGBA for a game with `Config.Transparent`, whose pictures keep the opacity it drew with, so the parts it leaves clear are clear in the file). Screenshots are always the screen's size, `Config.Width` by `Config.Height`, and ignore fullscreen. Then `Run` returns and the game exits. Frame N always shows the game after N updates, so the same code gives the same pictures on any machine, as long as the game bases its timing on `dt`. A game whose world follows the wall clock instead reads it with `golib.Now`, which under `golib shot` is the time the program started plus 1/60 of a second for every update run, so its world moves in the pictures as it does when played, and they repeat too; with `time.Now` it would move by however long the pictures took to make.

The CLI stops a game that is still running after 120 seconds, or after `--timeout <seconds>`, up to 3600, for a long run. `--out <folder>` saves the pictures, and everything made from them, in that folder instead of `build/<game>/shots/`; it isn't emptied, only rid of the `frame-*` and `sheet*.png` files an earlier shot left, so it can be a report's evidence folder, and two shots of one game, by two agents, don't clear each other's. It then prints an `[ok]` line for each saved file and a `[fail]` line for each missing one.

`--save <file.json>` gives the game data to start from, so a shot can open on level 8, with the music off, instead of playing all the way there. The file holds one saved value per name, exactly what `golib.SaveData` stores:

    {
      "progress": { "best": { "maps/level01.tmx": 14, "maps/level08.tmx": 88 }, "musicOff": true },
      "settings": { "Volume": 0.5 }
    }

The framework puts those values in memory before `main` runs, so a scene built in a package variable already finds them through `golib.LoadData`. The game still writes nothing to disk, and `golib.SaveData` replaces the seeded values in memory as usual. The path is relative to where you run `golib`, the project root, and names are the same lowercase letters, digits, `-` and `_` that `SaveData` takes. A file that isn't there, isn't a JSON object, or holds a name `SaveData` wouldn't take, stops the command. Write one by hand, or copy `build/<game>/save/<name>.json` from a debug build after playing to the state you want to see.

`--scale <n>`, from 1 to 8, enlarges every picture by whole numbers with nearest-neighbour sampling, the way the window enlarges pixel art, so a 320 by 180 game with `--scale 3` saves 960 by 540 pictures of exactly the pixels the game drew. Use it when a pixel art game is too small to judge: the game still runs at the screen's size, so the shots show the same thing, only bigger. A game with `Config.PixelArt` draws each enlarged picture at its size, as a window that size would: its pixels enlarged whole all the same, and what it draws at the window's resolution, frames with `DrawOptions.FullResolution` and text with `TextOptions.FullResolution`, as sharp as there; other games' pictures are enlarged after they are drawn.

A game that calls `golib.SetShotState` also gets its state beside each picture, `frame-NNNNNN.json`, whatever its function returns after that update, and the frame's `[ok]` line says so: the score, the level or which window is open, read instead of guessed from pixels (see "The game's state beside its screenshots" in [framework/README.md](../framework/README.md)). Web shots write no state.

`--crop x,y,width,height` also saves, beside each picture, `frame-NNNNNN-crop.png`: that part of the screen, in the screen's pixels whatever `--scale` says, enlarged by a whole number, up to 4 and to about 960 pixels wide, with nearest-neighbour sampling, so small text and pixel art can be read and every pixel is the game's. A part outside the picture is a `[fail]` line. The CLI makes it from the saved files, so it works with `--web` too.

`--sheet` also joins the screenshots into a contact sheet, `sheet.png` in the same folder: each one shrunk to at most 640 pixels wide, averaged so that text stays readable, with its frame number in yellow on a strip under it, where it covers nothing the game drew, three to a row and twelve to a file (`sheet-1.png`, `sheet-2.png` and so on when there are more). It is for looking over many frames at once, a whole run or every screen of a game, in one picture instead of twelve; open a frame's own file for its details. The CLI makes it, in `tools/cli/sheet.go`, from the files the game saved, so it works with `--web` too.

`--compare` compares each screenshot with the one of the same frame taken the other way: the desktop's in `shots/` with the web's in `shots-web/`, or, with `--web`, the other way round. Take the other ones first, with the same frames, input and `--scale`. A frame with the same pixels is an `[ok]` line; one that differs is a `[warn]` line with how many pixels, and `frame-NNNNNN-diff.png` beside it shows them in red over the picture, dimmed. A frame with nothing to compare with is a `[fail]` line.

`--input` plays keyboard and mouse input, so shots can reach every scene. `--input @file` reads the script from a file instead, items separated by spaces or lines, for scripts too long for a command line, such as a bot's whole run. It takes items separated by spaces:

| Item | Effect |
| --- | --- |
| `Name@N` | Holds a key or mouse button down in update N only: one press or click |
| `Name@A-B` | Holds it down from update A to update B, both included |
| `Mouse@N:X,Y` | Moves the mouse pointer to pixel X, Y of the screen, `Config.Width` by `Config.Height` and not the window, in update N; it stays there until the next move. Before the first move it is at 0, 0. |
| `MouseWheel@N:A` | Turns the mouse wheel by A notches in update N: up when positive, down when negative |
| `GamepadLeftStick@N:X,Y`, `GamepadRightStick@N:X,Y` | Tilts a stick of gamepad 0 to X, Y, each from -1 to 1, in update N; it stays there until the next tilt |
| `Tilt@N:X,Y` | Tilts the phone from update N on, as `Input.Tilt` reads it: X to the right and Y down, each from -1 to 1. A script with `Tilt` items has an accelerometer from its start; one without has none |
| `Touch@N:X,Y`, `Touch@A-B:X,Y` | Puts a finger on the touch screen at pixel X, Y, for update N or from update A to update B. Each item is a finger of its own, so two whose updates overlap are two fingers at once. The mouse pointer stays where the last one lifted until a later `Mouse@` moves it |
| `GamepadName@N:NAME` | Names gamepad 0 NAME from update N on, with `\s` for a space, and connects it even before a button is pressed: `GamepadName@1:DualSense\sWireless\sController` makes `Input.GamepadType` say PlayStation, to see a game's PlayStation or Nintendo prompts, or how a long name fits. Without it the gamepad is named `golib shot` |
| `Type@N:TEXT` | Types TEXT in update N, which `Input.TypedText` gives it. A space ends the item, so `\s` is a space and `\\` a backslash: `Type@30:LDA\s#1` types `LDA #1`. It presses no keys: add `Enter@N` and the like for those |

Two items of one key that touch, `Space@10 Space@11`, are one hold, one press: leave an update between presses, `Space@10 Space@12`. Whoever turns a bot's actions into a script must keep that gap.

Names are the `golib.Key` constants without `Key` (`Enter`, `Escape`, `Space`, `Left`, `A`, `Zero`), the `golib.MouseButton` constants (`MouseLeft`, `MouseRight`, `MouseMiddle`) and the `golib.GamepadButton` constants (`GamepadA`, `GamepadStart`, `GamepadUp`), in any letter case. The game sees a press in the first update of each hold, exactly as `Input.KeyPressed`, `Input.MousePressed` and `Input.GamepadPressed` report real ones. Gamepad items act on gamepad 0, which is connected, with the name `golib shot`, whenever the script has a gamepad item; real devices are ignored. A script with a gamepad item in it is played with the gamepad, so `golib.PlayingWithGamepad` is true in every frame of those shots and a game's prompts show gamepad buttons; the gamepad's name, `golib shot`, is of no known type, so `Input.GamepadType` says `GamepadTypeXbox`. A script with a `Touch` item in it is played with fingers, so `golib.PlayingWithTouch` is true in every frame of those shots, not only in the ones a finger is down in, and a game draws its on-screen controls in them; the oldest finger moves the mouse pointer and holds its left button, as it does in a browser. Frame N is drawn right after update N, so `golib shot 90 --input "Enter@1 Escape@60"` shows the game 30 updates after Escape went down, and `--input "Mouse@10:640,500 MouseLeft@11"` clicks at 640, 500. An invalid item makes the game exit with an error that lists the names. Quote the script in every shell.

Random numbers from `golib.RandomInt` and `golib.RandomFloat` start from the same seed in every shot, so the same command gives the same pictures. The framework picks that seed when the program starts, before `main`, by checking `GOLIB_SHOT_FRAMES`.

## Listening

`golib listen [game] [--only <names>] [--out <folder>]` is to sound what `golib shot` is to the picture: a way to check it for someone who can't hear it, such as an agent. It builds a game, has it write every sound it makes, measures each and draws it.

```text
[ok]   theme (tune): 34.1 s, -17.9 LUFS, peak -12.1 dB, low 46% mid 51% high 3%
[ok]   stepSound (sound): 0.05 s, -22.3 LUFS, peak -15.9 dB, low 73% mid 27% high 0%
[warn] menuMusic (tune): 32.0 s, -12.7 LUFS, peak -1.3 dB, low 50% mid 49% high 0%: its end jumps to its start, which clicks every time it loops
```

The files go in `build/<game>/listen/`, emptied first, or in the `--out` folder, where only what an earlier `listen` saved is taken out:

| File | What it holds |
| --- | --- |
| `<name>.wav` | The sound, at its own volume, to be played by a person in any player |
| `<name>.png` | Its wave on top, red where it reaches full scale, and its spectrum below: time from left to right, with the seconds under it, and pitch from 40 Hz at the bottom to 20,000 Hz at the top, each octave as tall as the next. Black is silence, then blue, red, yellow and white, the loudest. A melody shows as steps, a chord as lines side by side, a drum as a column, hiss as a haze |
| `sounds.json` | All that was measured, and the line of the game each sound was made at |

A sound is named as its file, without the extension, or as the variable, field or key it goes in, in the game's code: `theme` for `var theme = golib.NewTune(...)`, even through functions of the game's own, and `sound-7`, the seventh made, when the code gives it no name. `--only theme,stepSound` saves only those.

What each line says:

- **LUFS** is how loud it sounds, measured as broadcasters and streaming services do (ITU-R BS.1770): 0 is the loudest there is, and 10 less sounds about half as loud. The sound's own `SetVolume` counts, if the game called it before `golib.Run`; one it calls later, such as when the player's settings load, doesn't, and neither does `golib.SetVolume`. A sound shorter than 0.4 seconds is measured whole, so a very short one is heard quieter than its number says. Two lines at the end compare the pieces of music with each other and the sound effects with each other: pieces of music that take turns should be within a few LUFS.
- **Peak** is its highest sample. At 0 dB there is no room left.
- **Low, mid and high** are the shares of its energy below 250 Hz, up to 4,000 Hz, and above. A tune with nothing low sounds thin, one with a lot high shrill, and a sound all low, such as a rumble, can't be heard on a phone's speaker.

`[warn]` lines are what is likely wrong: a sound that is silent, that has its top cut off at full scale (a tune or a file only: a square wave made at full volume is flat there and sounds as it should), that starts with silence and so is heard late, that stops before it has faded out, or whose end doesn't meet its start when it loops. A sound the game plays with `Sound.Loop` is only known to loop when its recipe has no fades (`Attack` and `Release` negative), so one from a file or from jfxr can be warned about its end for no reason. A sound with a mistake, such as wrong notes or a missing file, is a `[fail]`.

No measure says whether a tune is good. They catch what is broken, and the picture shows whether the notes are where they should be; how it feels is for a person to say, who can play the `.wav` files.

How it works: the CLI sets `GOLIB_LISTEN_DIR` to a folder. With it, `framework/listen.go` remembers every `Sound` and `Music` as it is made, with the lines of the game that led there, and `golib.Run`, instead of opening the window, writes them there as WAV files with a list, and returns. Random numbers start from the same seed as in `golib shot`, and saved data stays in memory. `tools/cli/listen.go` then finds the names in the game's code, `soundmeter.go` measures and `soundpicture.go` draws. What it doesn't hear:

- Sounds made after `golib.Run` starts, such as in a scene's first update. Make sounds in package variables, or in `main`.
- `.xm` and `.mod` music, which raylib plays note by note as the game runs. An `[info]` line says so.
- The game's mix: several sounds at once, `PlayWith`, `PlayAt` and `SetLowPass`.

## Dist builds

`golib dist [game]` builds a game for players: a folder with the executable and the files it needs, and a zip of that folder to share. Every other command makes a debug build, except `golib run [game] --dist`, which makes this build and then runs it from its own folder, with the player's environment, so that what players get can be played before it is shared.

```text
build/<game>/dist/                  emptied first
  <game>/                           the folder players get
    <game>.exe                      the game, with its assets inside (no .exe on Linux)
    <title>.app/                    on macOS, instead: the app players open, universal, with the executable inside (see below)
    raylib.dll, libffi-8.dll        the libraries it loads when it starts (Windows; see below)
    THIRD-PARTY-LICENSES.txt        the licenses of the software and files in the game made by others
    locale/, ...                    what game.json's "besideExecutable" lists, copied from the game's folder (see below)
  <game>-<version>-<os>-<arch>.zip  the folder, zipped: the file to share
```

`<version>` comes from the game's `game.json`, and is `0.0.0` without one; `<os>` is `windows`, `linux` or `macos`, and `<arch>` is `amd64` or `arm64`, or `universal` on macOS, whose app runs on both. For example, `rocks-1.2.0-windows-amd64.zip` holds the `rocks/` folder, so unzipping it gives players one folder with everything in it. A build with `--tags` carries them in the zip's name, after the version: `rocks-1.2.0-demo-windows-amd64.zip` (see [Build tags](#build-tags)). What players get is named after the game's folder, unless `game.json`'s `fileName` gives another name: with `"fileName": "RocksInSpace"`, the folder is `RocksInSpace/`, the executable `RocksInSpace.exe` (inside the app on macOS, whose identifier takes it too), the zip `RocksInSpace-1.2.0-windows-amd64.zip`, a web build's zip `RocksInSpace-1.2.0-web.zip`, and the game saves in `GoLib games/RocksInSpace`, while `build/<game>/` and debug builds keep the folder's name. A game whose folder name isn't the one players should see ships under a name of its own so. Choose it before the game goes out: a new name is a new save folder, and players' saved games stay behind in the old one. `dist` builds for the machine it runs on, except on macOS, where it builds for both kinds of Mac (see [Universal apps](#universal-apps)); there is no cross-compiling to another system yet.

| | Debug build: `build`, `run`, `shot`, `test`, F5 | Dist build: `dist`, `run --dist` |
| --- | --- | --- |
| Output | `build/<game>/<game>.exe`, next to the libraries | `build/<game>/dist/<game>/<game>.exe`, next to the libraries and `THIRD-PARTY-LICENSES.txt`, and a zip of that folder. On macOS, `build/<game>/dist/<game>/<title>.app` instead of the executable |
| Console window (Windows) | Yes: raylib's warnings and Go's errors appear there, and nothing else, so it stays empty while all is well. Started from Explorer, the window closes when the game ends, so `golib.Run` also shows its error, or a panic in the game, in a message box | No. `golib.Run` shows its error, or a panic in the game, in a message box |
| Debug symbols and paths from this machine | Kept, for Delve and readable stack traces | Removed |
| raylib and libffi | Loaded from next to the executable | Loaded from next to the executable, except on macOS (below) |
| The game's `assets/` folder | Read from disk, in the working directory, which `run`, `shot`, `test` and F5 set to the game's folder, `games/<game>/` or `examples/<game>/`. When the working directory has no `assets/` folder, as when the executable is started from Explorer in `build/<game>/`, from `games/<game>/assets/` or `examples/<game>/assets/` instead | Embedded, through the game's `assets.go` |
| `golib.SaveData` | Saves in `build/<game>/save/`, next to the executable; in memory under `shot` and `test` | Saves in the player's settings folder, in `GoLib games/<game>`, or `game.json`'s `fileName` in place of `<game>`: `%AppData%GoLib games<game>` on Windows, `~/.config/GoLib games/<game>` on Linux, `~/Library/Application Support/GoLib games/<game>` on macOS |
| A panic in the game | Kept in `crash.txt` in `build/<game>/save/`, with its whole stack trace, the game's version and the system; not under `shot` and `test` | Kept in `crash.txt` in the same folder as the saved data, and the message box says where it is, so a player can send it to the game's author. Each crash replaces the one before |

It runs `go build -trimpath` with these build tags and linker flags:

| Platform | Next to the executable | `-tags` | `-ldflags` |
| --- | --- | --- | --- |
| Windows | `raylib.dll`, and `libffi-8.dll` on amd64 | `golib_dist,raylib_no_embed,ffi_no_embed` | `-s -w -X golib.saveName=<game> -H=windowsgui -X golib.gameVersion=<version>` |
| Linux | `libraylib.so.6.0.0`. Players' systems provide `libffi.so.8`, `libX11.so.6` and `libGL.so.1` | `golib_dist,raylib_no_embed,ffi_no_embed` | `-s -w -X golib.saveName=<game> -r $ORIGIN -X golib.gameVersion=<version>` |
| macOS | Nothing: the executable carries raylib, and the app carries `libffi.8.dylib` in `Contents/Frameworks/`. Built twice, with `GOARCH=amd64` and `GOARCH=arm64`, and joined (see [Universal apps](#universal-apps)) | `golib_dist,ffi_no_embed` | `-s -w -X golib.saveName=<game> -X golib.gameVersion=<version> -X github.com/jupiterrider/ffi.filename=@executable_path/../Frameworks/libffi.8.dylib` |

`-X golib.saveName=<game>` names the folder `golib.SaveData` saves in after the game's folder, so it stays the same when a player renames the executable.

`-X golib.gameVersion=<version>` gives `golib.GameVersion` the `version` of the game's `game.json`, so a game can show which build it is, such as in a corner of its title screen, and a player's bug report says so. Every build golib makes passes it, not only dist builds: `build`, `run`, `shot` and `test` (to `go test` of a game, as `-ldflags=-X golib.gameVersion=<version>`), and the web builds of `web`, `dist --web` and `shot --web`. Without a `version` in `game.json` none is passed, and `GameVersion` returns `""`, as it does in a program golib didn't build, such as one from `golib go run` or `golib go test`. A debug build on Linux or macOS that finds a mistake in `game.json` passes none either, and `dist` reports the mistake. The version is checked to be major.minor.patch with an optional label of letters, digits, `.` and `-`, so the flag needs no quotes.

`-tags` replaces the tags in `GOFLAGS`. `golib_dist` switches the framework to dist behavior and includes the game's `assets.go`, which embeds its assets folder:

```go
//go:build golib_dist

package main

import (
	"embed"

	"golib"
)

//go:embed all:assets
var assets embed.FS

func init() { golib.EmbedAssets(assets) }
```

Debug builds leave that file out, so they never embed assets. Before building, `dist` checks with `go list` that a game with an `assets/` folder embeds `assets` or `all:assets`, or files in it, as a demo's may (see [Build tags](#build-tags)), and stops with a `[fail]` line otherwise: without it the executable would build and then fail on the player's machine.

The libraries are the ones debug builds use: raylib from the archive for this platform in raylib-go's `libs/` folder, and libffi from the ffi module's `assets/libffi/` folder. `raylib_no_embed` and `ffi_no_embed` keep the executable from carrying its own copies, which raylib-go and ffi would otherwise write into the player's cache folder when the game first starts, and never check again: a damaged copy there would stop the game until someone deleted that folder, with no message (see [roadmap.md](roadmap.md#decisions)). Instead, the game loads the files next to it, and writes nothing on the player's machine but what it saves with `golib.SaveData`:

- Windows looks for a library in the executable's folder first.
- Linux's dynamic linker looks there because `-r $ORIGIN` writes that folder into the executable's `DT_RUNPATH`. Not tried on Linux yet.
- macOS looks for a library that is given by its bare name, as raylib-go gives raylib's, only in `DYLD_LIBRARY_PATH`, the working directory and system folders, never in the executable's folder. So macOS dist builds still carry raylib, and write it to `~/Library/Caches/github.com/` when the game first starts; raylib-go's copy for macOS is universal, so the copy there suits either processor. libffi is different: the ffi module would write the copy for the processor the game runs on to the same place, by the same name, and keep the first copy any game put there, so on a Mac with Apple silicon that once ran an Intel build, through Rosetta, a game running for Apple silicon would find the Intel copy and stop. So dist builds leave ffi's copy out, `ffi_no_embed`, and give ffi the path of the app's own, `@executable_path/../Frameworks/libffi.8.dylib`, through the package variable it reads its library's name from, `-X github.com/jupiterrider/ffi.filename`. A newer ffi that renamed the variable would make the game look for `libffi.8.dylib` by its bare name and stop, so `dist` checks that the executable holds the path and fails with a `[fail]` line otherwise.

Players have to keep the folder together, which unzipping it does. Windows also looks for libraries in the folders on `PATH`, so a `libffi-8.dll` from another program, such as MSYS2's, can hide a missing one on your machine: try the game from the unzipped folder.

#### Libraries that don't load

raylib-go and ffi load their libraries while Go initializes their packages, before `main` and `golib.Run`, and panic when they can't. A Windows dist build has no console, so a player who moved the executable out of its folder would see nothing happen. So on Windows, the framework's `golib/internal/startup` package loads `libffi-8.dll` and `raylib.dll` first, the same way. When one doesn't load, it writes `cannot load library <name>: <reason>` for each to stderr, with a line that says where the libraries go, shows the same in a message box when nobody would see the console (a dist build, or a debug build started from Explorer), and exits with code 1.

It can only run first because Go initializes packages in the order of their import paths, each as soon as the packages it imports are ready: `golib/internal/startup` comes right after `syscall`, before `os`, and raylib-go and ffi need `os`. So the package imports only `syscall` and `unsafe` (even `strings` would hold it back, through `unicode`), which its test checks; another test in the framework starts a test binary where the libraries can't be found and checks the message. The check runs only in builds with the `raylib_no_embed` and `ffi_no_embed` tags, which all of golib's Windows builds have: without them, the libraries come from inside the executable. A library that loads but isn't the one the game was built for, such as a `raylib.dll` of another raylib version, still makes raylib-go panic with no message in a dist build.

### Third-party licenses

The licenses of Go, jfxr, purego (Apache-2.0), ffi and libffi ask for their notices to go with the programs built from them. `THIRD-PARTY-LICENSES.txt` holds them, each under a heading that says what it is and where it is in the game:

| Heading | License text from |
| --- | --- |
| Go | `.tools/go/LICENSE`: the Go runtime and standard library are in every executable |
| jfxr | `framework/LICENSE-jfxr.txt` (BSD-3-Clause): GoLib's framework carries a Go version of jfxr's synthesizer, `framework/jfxr.go`, in every executable. Without the file, `dist` prints a `[warn]` line and leaves the heading empty |
| Each Go module the game is built from, as `go list -deps` reports with the dist build tags, except the game's own and GoLib's | The files in the module's folder whose names start with `LICENSE`, `LICENCE`, `COPYING`, `COPYRIGHT` or `NOTICE`. A module without one gets a `[warn]` line: find its license and add its notice by hand |
| raylib, and libffi when the platform has it | `libs/LICENSE` in raylib-go, `assets/libffi/LICENSE` in ffi. For raylib, also `tools/cli/notices/raylib-<version>.txt` (below) |
| Jolt Physics, in a game with rigid bodies; in a web build, JoltPhysics.js with it | `tools/cli/notices/jolt-physics.txt` and `jolt-physics-js.txt` (MIT), copied from Jolt's source at the pinned commit and from the npm package. Change them with `native/CMakeLists.txt`'s commit or `joltJSVersion` |
| The Steamworks API, in a game built with the build tag `steam` | No license text: a note, written in `tools/cli/steam.go`, that the library is Valve's and is redistributed under the Steamworks SDK Access Agreement (see [Steamworks](#steamworks)) |
| `assets/ATTRIBUTION.md`, when the game has one | The file itself: where the files in the assets folder that weren't made for the game come from, and their licenses (see [framework/README.md](../framework/README.md)) |

GoLib is left out because its license, zlib, asks for nothing in games (see [roadmap.md](roadmap.md#decisions)); jfxr's code inside it is the exception. The file starts with the game's title from `game.json`. `dist` writes it again on every build, so don't edit it: put what it should say in `assets/ATTRIBUTION.md`.

raylib's library includes other libraries, and raylib's `LICENSE` covers none of them. Most of them (GLFW, miniaudio, dr_libs, stb, jar_xm, jar_mod, sinfl, sdefl, rprand, rl_gputex) are under zlib, public domain, MIT-0 or a choice of public domain, and ask for no notice in programs. The others ask for one: cgltf, tinyobj_loader_c, vox_loader, m3d, par_shapes, QOI and QOA (MIT), glad's `khrplatform.h` (Khronos), and dirent, in the Windows library only. Their notices are written out in `tools/cli/notices/raylib-<version>.txt`, which `dist` embeds and adds under raylib's heading. The texts sit in comments in each library's header, in different forms, so they are copied by hand rather than extracted.

When raylib-go moves to a new raylib version, `golib test` fails until that file exists for it. To write it, copy the previous one, then check it against raylib-go's `external/` folder and `config.h`: which headers the C files include with the default settings, what each header's license says, and whether the prebuilt libraries contain them (search them for strings such as `KHR_materials_emissive_strength` for cgltf or `mtllib` for tinyobj_loader_c). `dist` prints a `[warn]` line, and leaves those notices out, while the file is missing.

### Icon and version information (Windows and macOS)

On Windows, the executable carries the game's icon, which Explorer, the title bar and the taskbar show, and the details that Explorer lists under Properties > Details and Task Manager uses as the program's name, in dist builds and in the debug builds of `build`, `run` and `shot` (not in F5's, which the Go extension builds). On macOS, `golib dist` wraps the executable in an app, `<title>.app`, which Finder shows and opens as one file, with the icon and the title in Finder, the Dock and the menu bar; debug builds are bare executables, so while one runs the framework puts the icon in the Dock itself. Both come from two optional files in the game's folder:

| File | Holds | Without it |
| --- | --- | --- |
| `icon.png` | The icon: a square PNG, ideally 256 by 256 pixels, transparent around the shape. Pixel art can be smaller, down to 16 by 16. | The system's default icon |
| `game.json` | The title, version and author, below. `golib new` writes one. | The folder name and version 0.0.0 |

Every field of `game.json` is optional. Save it as UTF-8; the byte order mark that Windows PowerShell 5.1 writes is fine.

| Field | Example | Becomes |
| --- | --- | --- |
| `title` | `"Rocks in Space"` | The file description, which Task Manager shows, and the product name. Default: the folder name. Keep it the same as `Config.Title`. |
| `version` | `"1.2.0"`, `"1.2.0-beta"` | The file and product version: major.minor.patch, each from 0 to 65535, optionally followed by a label after `-`, which marks a pre-release. `golib.GameVersion` returns it as written, in every build golib makes (see [Dist builds](#dist-builds)). Default: `0.0.0` for the details and the zip's name, and `""` for `golib.GameVersion`. |
| `author` | `"Ada Lovelace"` | The company name |
| `copyright` | `"Copyright 2026 Ada Lovelace"` | The copyright |
| `fileName` | `"RocksInSpace"` | Not a detail of the executable: the name of what a dist build gives players, in place of the game's folder name: the executable, its folder and zip, and the folder `golib.SaveData` saves in (see [Dist builds](#dist-builds)). Letters, digits, `-` and `_`, starting with a letter or a digit, up to 64, and not a name Windows keeps for a device, such as `con`. Default: the folder name. |
| `besideExecutable` | `["assets/locale"]` | Not a detail of the executable: files and folders of the game's folder, written with forward slashes, that `dist` copies next to the executable (next to the app on macOS), each under its own name, so `assets/locale` becomes `locale/`. They are for players to see and change, such as translations a game reads from beside its executable; whatever is in `assets/` stays inside the executable too. `dist --web` leaves them out, since a browser has no folder beside the game. Default: none. |
| `buildTags` | `{"demo": "dist"}` | Not a detail of the executable: the [build tags](#build-tags) the game is made with, each with the builds it may go in, `"any"`, or `"dist"` for dist and web builds only, such as a demo that never goes out as a debug build. `build`, and `run` without `--dist`, refuse a `"dist"` tag; the GoLib window shows a checkbox for each tag. Default: none. |
| `leaveOut` | `{"demo": ["assets/locale/*-full.txt", "assets/roms"]}` | Not a detail of the executable: for each [build tag](#build-tags), paths of the game's folder, written with forward slashes, that a dist build made with that tag (`dist --tags demo`, `run --dist --tags demo`) leaves out of what `besideExecutable` copies. A path is a file, a folder, which stays out with everything in it, or a pattern that Go's `path.Match` matches against the path of each file and folder, from the game's folder: `*` for any part of a name, `?` for one character, `[a-z]` for one of a set. It covers only the copies beside the executable: what the executable embeds is the game's `assets.go`'s choice (see [Build tags](#build-tags)). Default: none. |

```json
{
  "title": "Rocks in Space",
  "version": "1.2.0",
  "author": "Ada Lovelace"
}
```

A mistake in either file stops the build with a `[fail]` line that says what to fix: invalid JSON (with its line), an unknown field, a version that isn't major.minor.patch, an icon that isn't a square PNG of at least 16 pixels, a `besideExecutable` path outside the game's folder or two that would be copied under the same name, a `buildTags` tag that isn't one `--tags` takes or that isn't given `"dist"` or `"any"`, a `leaveOut` tag that isn't one `--tags` takes, or a `leaveOut` path outside the game's folder, with a backslash, or with a `[` that isn't closed. `dist` also stops when a `besideExecutable` path isn't there, or would replace a file it writes, such as `THIRD-PARTY-LICENSES.txt`. A dist build with a tag of `leaveOut` says what it left out, `[ok]   left out assets/locale/en-full.txt and assets/roms, as game.json's "leaveOut" asks for the build tag demo`, and gives a `[warn]` line for a path of that tag that matched nothing `besideExecutable` copies, which is most likely a typo. `dist` reports what it found, and checks both files on Linux too, so a mistake shows up wherever the game is built; debug builds say nothing while both files are fine, and don't check them on Linux and macOS.

How it works, in `tools/cli` (`dist.go`, `gameinfo.go`, `icon.go` and `winres.go`): golib resizes the icon to 16, 20, 24, 32, 40, 48, 64 and 256 pixels, averaging pixels to shrink and repeating them to grow, so pixel art stays sharp. It writes those images and the version information as Windows resources into a `.syso` file, the object file format the Go linker reads. The linker only picks up `.syso` files from the package's own folder, and `go build -overlay` doesn't cover them, so golib puts the file in the game's folder as `golib_windows_<arch>.syso` while it builds, then deletes it, even when the build fails. Debug and dist builds use the same name, so a file left by an interrupted build is replaced rather than linked twice, and `.gitignore` lists it. The same resources give the same file, so an unchanged game isn't linked again. The icon resource is named `GLFW_ICON`: GLFW, the library raylib opens windows with, gives an icon with that name to the game's window.

On macOS, `macapp.go` makes the app around the executable that `go build` wrote:

```text
<title>.app/Contents/
  Info.plist           the details: the title, the version (major.minor.patch, without its label, which macOS doesn't take), the copyright, the identifier golib.games.<game>, and the category Games, which macOS's Game Mode looks for
  MacOS/<game>         the executable, universal
  Frameworks/          libffi.8.dylib, and golibnative.dylib, libsteam_api.dylib and golibllm.dylib for the games that use them, each universal
  Resources/icon.icns  the icon: PNG images of 16 to 1024 pixels, resized as for Windows, in the types Apple's iconutil writes
```

The app is named after `title`, with `/` and `:`, which macOS keeps out of file names, replaced by `-`. golib then signs it ad hoc, with macOS's own `codesign --sign -`: no Apple developer account is involved, so macOS stops a downloaded app the first time, and the player opens it from System Settings, Privacy & Security, Open Anyway. Without that signature, macOS would call the app damaged, with no way to open it, because the linker signs the executable alone on Apple silicon and the app's other files wouldn't match. When `codesign` fails, `dist` makes the app anyway and says so in a `[warn]` line. `golib run --dist` starts the executable inside the app, which macOS then treats as the app. In debug builds, `golib.Run` reads `icon.png` from the game's folder and hands it to the Dock (`SetAppIcon` in `framework/internal/device/raylib_darwin.go`), since raylib's `SetWindowIcon` does nothing on macOS.

Dist builds on Linux and macOS don't use the two files yet.

#### Universal apps

A macOS dist build runs on Macs with Apple silicon and with Intel processors, without Rosetta, from one app, made on either kind of Mac. `dist` builds the game twice, with `GOOS=darwin` and `GOARCH=amd64`, then `arm64`, which Go does on either Mac since GoLib's builds need no C compiler, and joins the two executables into one universal Mach-O file, `universal` in `tools/cli/universal.go`: a header naming each processor's copy, then each copy at a multiple of its processor's page size, Intel's first, as Apple's `lipo` writes it, which comes with Xcode, so GoLib does it in Go instead. macOS runs the copy that fits the Mac. The libraries in the app's Frameworks folder are joined the same way:

- libffi, from the ffi module's `assets/libffi/darwin_amd64/` and `darwin_arm64/`.
- golibnative, for rigid bodies: this Mac's from `.tools/native/`, and the other processor's from `.tools/native/darwin-<arch>/`, which `dist` downloads from the release the first time, with its checksum, or which you build there by hand. Without either, `dist` fails rather than make an app that half the Macs can't open.
- golibllm, for language models: this Mac's from `.tools/llm/`, and the other's unpacked from its release into `.tools/llm-darwin-<arch>/`, beside `.tools/llm/` rather than inside it, since `setup` empties `.tools/llm/` to unpack its own. A library that only one release has goes in as it is.
- The Steamworks API, for `--tags steam`: Valve's `libsteam_api.dylib` is universal already and goes in as it is; one that isn't gets a `[warn]` line.

`codesign` then signs each library and the app, each copy inside them separately. On Apple silicon the linker signs its copy ad hoc on its own as well. Tried on an Intel Mac only so far: the Intel copy ran, and `codesign --verify --deep --strict` accepted the app and both copies' signatures.

## Build tags

`build`, `run`, `shot`, `listen`, `test`, `dist` and `web` take `--tags <tags>`: Go build tags, separated by commas, such as `--tags demo` or `--tags demo,steam`. A file of the game that starts with `//go:build demo` is built only with that tag, and one with `//go:build !demo` only without it, so one game builds in more than one way: a demo beside the full game, or a version for one store.

```go
// edition_demo.go
//go:build demo

package main

const demo = true
```

```go
// edition_full.go
//go:build !demo

package main

const demo = false
```

`./golib run --tags demo` plays the demo, `./golib dist --tags demo` and `./golib dist --web --tags demo` make it to share, and `./golib test --tags demo` vets and tests the files it is built from.

The tag `steam` is GoLib's for Steam: it puts the Steamworks API in the game, and needs `steamAppID` in `game.json` and `golib steam-sdk` first (see [Steamworks](#steamworks)).

- **Where they go.** After GoLib's own: a debug build gets `-tags=raylib_no_embed,ffi_no_embed,<tags>`, since `-tags` replaces the tags in `GOFLAGS` (see [Go toolchain and environment](#go-toolchain-and-environment)), a dist build `-tags=golib_dist,raylib_no_embed,ffi_no_embed,<tags>` (`golib_dist,<tags>` on macOS), a web build `-tags=golib_dist,<tags>`, and `golib test` gives them to `go vet` and `go test`. The command's first line names them: `[info] building with the build tags demo, from --tags`.
- **What they can be.** Each tag is letters, digits, `_` and `.`, and is listed once. In PowerShell, quote a list of them, `--tags 'demo,steam'` (see [PowerShell argument splitting](#powershell-argument-splitting)). GoLib's own tags, `golib_dist`, `raylib_no_embed` and `ffi_no_embed`, are set by the commands, and `--tags` can't name them.
- **What changes.** Only the files built, and the zip's name, which carries the tags after the version, so a demo's zip is never taken for the full game's: `rocks-1.2.0-demo-windows-amd64.zip`, `rocks-1.2.0-demo-web.zip`. The rest is the same as without them: the folders the builds go in, which a build with other tags replaces (`golib dist` empties `build/<game>/dist/` first, the zips of earlier builds included, so copy a zip elsewhere before making the other), the executable's name, the app's title, the icon and the version from `game.json`, and the folder `golib.SaveData` saves in, named after the game's folder. A demo that should keep its saved data apart from the full game's on the same machine saves it under names of its own.
- **Kept to dist builds.** A game that lists a tag as `"dist"` in `game.json`'s `buildTags`, such as `{"demo": "dist"}`, is never built with it as a debug build to play or hand out: `build`, and `run` without `--dist`, stop with a `[fail]` line that says to use `golib dist <game> --tags demo` or `golib run <game> --dist --tags demo` instead. `dist`, `run --dist` and `web` are dist builds and take it, and so do `shot` and `test`, which check the game without handing it to anyone.
- **Left out of a tagged build.** A demo that must not ship the full game's files keeps them out in two places, since a dist build puts files both inside the executable and beside it. Beside it, `game.json`'s `leaveOut` lists, for the tag, what `besideExecutable` should not copy: `"leaveOut": {"demo": ["assets/locale/*-full.txt", "assets/roms"]}` (see [Icon and version information](#icon-and-version-information-windows-and-macos)). Inside it, the files are what the game's own `go:embed` lines say, which golib can't change, so such a game keeps two embedding files instead of one `assets.go`: `assets.go` with `//go:build golib_dist && !demo`, which embeds `all:assets` as usual, and `assets_demo.go` with `//go:build golib_dist && demo`, which embeds only the folders and files the demo needs, as `go:embed` patterns:

  ```go
  //go:build golib_dist && demo

  package main

  import (
  	"embed"

  	"golib"
  )

  // The demo's assets: everything but the full game's levels, translations and ROMs.
  //
  //go:embed all:assets/sprites all:assets/sounds assets/levels/demo-*.tmx assets/locale/??.txt
  var assets embed.FS

  func init() { golib.EmbedAssets(assets) }
  ```

  A `go:embed` pattern that matches no file stops the build, which is how a typo shows up. `dist` accepts a game that embeds parts of its `assets/` folder as one that embeds it all, so whether the demo has every file it reads is the game's to check: play it with `golib run <game> --dist --tags demo`, where `golib.ReadAsset`, and every loader that reads the assets folder, returns an error for a file the demo left out.
- **Where they reach.** The GoLib window shows a checkbox for each tag in `game.json`'s `buildTags` (see [GoLib window](#golib-window)). VS Code's F5 and tasks build without tags: use the CLI.

## New games

`golib new <name>` creates `games/<name>/` from the files in `tools/template/game/`, and `golib new <name> --example` creates `examples/<name>/`, one of GoLib's examples, instead:

1. It checks the name: 1 to 32 lowercase letters, digits, `-` and `_`, starting with a letter. It refuses `golib`, which would clash with the framework's import path, names Windows reserves for devices, such as `con`, and folders that already exist in `games/` or `examples/`: a game and an example can't share a name, because `build/<name>/` and the commands go by the name alone.
2. It copies every `*.tmpl` file without its `.tmpl` suffix, replacing `{{name}}` with the name, `{{go}}` with the pinned Go version and `{{date}}` with today's date. The suffix stops Go and gopls from treating the templates as a module of their own.
3. It copies `framework/go.sum`, so `go mod tidy` finds the checksums it needs, then runs `go mod tidy` in the new folder.

If `go mod tidy` fails, `new` deletes the folder again, so it can simply run again. To change what new games start with, edit the templates, then try them with `golib new` on a throwaway name and `golib test`.

### Games and examples

`games()` lists the folders in `games/` that hold a `go.mod`, and `examples()` those in `examples/`. A command given a name looks in both, exactly and then whatever the letter case, and refuses a name found in both; `gameModule` and `gameDir` give the folder of the game it found, and messages name it that way, `examples/platformer` or `games/moonshot`. A command given no name picks the only game in `games/`, never an example. `test` with no game name tests the framework, every example, every game and `tools/cli`, in that order. A game in `games/` gets an `[info]` line from `new` saying that git ignores it, so it wants a repository of its own. The rules for both folders are in [architecture.md](architecture.md#your-games-and-the-examples).

## PowerShell argument splitting

Windows PowerShell 5.1 splits arguments that start with `-` and contain a dot before they reach a native program. `.\golib go -C examples/platformer mod edit -replace=golib=../../framework` arrives with `-replace=golib=` and `../../framework` as separate arguments. Quote such arguments: `'-replace=golib=../../framework'`. cmd and Git Bash pass them unchanged.

PowerShell also reads words joined by commas as a list, so `--tags demo,steam` doesn't reach golib as one argument. Quote the list: `.\golib dist --tags 'demo,steam'`. A single tag needs no quotes.

## Folders owned by the tooling

| Folder | Contents |
| --- | --- |
| `.tools/go/` | The Go toolchain |
| `.tools/gopath/` | Downloaded Go modules. Go makes them read-only; `clean --all` handles that. |
| `.tools/gocache/` | Go's build cache |
| `.tools/raylib/` | The raylib library, extracted from raylib-go; libffi, copied from the ffi module on Windows amd64 and macOS; and a `VERSION` file naming both versions |
| `.tools/native/` | GoLib's native library, `golibnative`, downloaded from its release or built by `native/build.sh` |
| `.tools/jolt/` | JoltPhysics.js, for web builds of games with rigid bodies |
| `.tools/steamworks/` | The Steamworks API's libraries, copied from Valve's SDK by `golib steam-sdk`, and a `VERSION` file naming the SDK's version (see [Steamworks](#steamworks)) |
| `.tools/android/` | Google's Android NDK and platform tools, downloaded by `golib android-sdk` once the developer accepts Google's license, and `debug-key.pem`, the key that signs debug APKs (see [Android](#android)) |
| `.tools/config/`, `.tools/home/` | Go's telemetry counters (Windows and Linux; macOS) |
| `.tools/gotools/` | Tools the VS Code Go extension installs, such as gopls |
| `build/<game>/` | A game's debug executable, next to its copies of the raylib libraries, of `golibnative` when it uses rigid bodies, and, built with `--tags steam`, of the Steamworks API, with `steam_appid.txt` |
| `build/native/` | `native/build.sh`'s CMake build |
| `build/<game>/shots/` | Screenshots from the latest `golib shot` |
| `build/<game>/listen/` | The sounds, pictures and measures from the latest `golib listen` |
| `build/<game>/dist/` | The latest `golib dist` build: the folder to share, `<game>/`, and its zip |
| `build/<game>/android/` | The latest `golib android` build: `lib/arm64-v8a/libmain.so` and the debug APK, `<game>.apk` |
| `build/golib/` | [The Go program](#the-go-program), `golib.exe` (`golib` on Linux and macOS), built by the scripts when a command needs it, and on Windows `golib-2.exe` and so on, built while `golib.exe` is running. `new` refuses `golib` as a game name, so no game's folder clashes with it. |

`.tools/` and `build/` are git-ignored. `golib setup` creates `.tools/` and `golib clean --all` removes it; `golib build`, `run`, `shot` and `dist` create `build/` and `golib clean` removes it. `.tools/downloads/` only exists while setup is downloading.

`.tools/` stays visible in the VS Code Explorer on purpose: nothing is hidden from the user. It is only excluded from search and file watching, for speed.

## Web builds

`golib web [game]` builds a game for the browser and serves it on this machine, so it can be played at a `http://localhost` address. A web build draws, sounds, reads input, runs post-processing shaders, reads fonts from files and saves in the browser's store. It cannot play `.xm`, `.mod` or `.qoa`, which browsers do not decode, and text from a font file lands within a few pixels of where the desktop puts it, not on it (see [roadmap.md](roadmap.md#web-build-started-2026-09-18)).

A site that shows the game inside an `<iframe>`, as itch.io does, sends key events to whichever document holds the keyboard focus. The web backend takes it when the game opens and at every click or touch, so a player only has to click the game once if the page around it takes the focus back. Nothing is needed in the page itself.

`golib test` checks that, in `framework/internal/device/webfocus_test.go`: it serves `web.js` in a page inside another page, in a browser with no window, lets the outer page take the keyboard away, clicks the game and asks who holds it. It needs no game and no web build, since `golib.open` is what a game's first frame calls, and it is skipped on a machine with no browser. A page served on its own already holds the keyboard, which is why this bug reached itch.io unseen.

Music is the one of those a game doesn't have to give up. Where `golib.NewMusic` is given a `.xm` or `.mod` file, a web build plays a file of the same name in `.ogg`, `.mp3` or `.wav` beside it, in that order, and runs without the music when there is none, saying so in the browser's console. `golib web` and `golib dist --web` say which file each module will be played from while they build: an `[info]` line when there is one, a `[warn]` line when the game will be quiet. A `.qoa` sound has no such way out and still stops the game in a browser.

```text
build/<game>/web/
  <game>.wasm     the game, built with GOOS=js GOARCH=wasm, with its assets inside
  index.html      the page: a canvas that fills the window, and the three files below
  wasm_exec.js    Go's own loader, copied from .tools/go/lib/wasm/
  golib.js        the other half of the web backend, copied from framework/internal/device/web.js
```

`--port <n>` chooses the port (8080 by default, and 0 picks a free one), and `--no-open` leaves the browser closed, for a machine with none. The server sends `.wasm` files as `application/wasm`, which browsers insist on, and asks for nothing to be cached, so a rebuild shows on the next reload.

`--lan` serves the game to the whole network this machine is on, instead of to this machine alone, and prints the address to type on a phone or a tablet on the same Wi-Fi: a touch screen is the one thing this machine cannot try for itself. Anyone on that network can open the game while it runs, which is why it takes a flag.

### Phones

A phone plays a web build, and two things in it are the phone's alone:

- **Fullscreen.** A browser grants it only while it handles a key, a click or a touch, so `golib.SetFullscreen` is remembered and asked for at the next one of those; on a phone that is a tap. The **page** goes fullscreen, not the canvas: a fullscreen canvas keeps the shape its box had when the phone turns from portrait to landscape, which left the game drawn into a corner of the screen on the first build uploaded to itch.io, and a message over the game would sit behind the canvas as well. While the game is the one that asked for fullscreen, the backend also measures the canvas against the screen rather than against its own box, and gives it that size in CSS pixels, so the game fills the screen from the first frame after the phone turns. `framework/internal/device/webscreen_test.go` checks both in a browser with no window: it plays the browser's part, since fullscreen needs a real tap, turns a page from portrait to landscape with the canvas's box left as it was, and asks how large the game is drawn.
- **Fingers.** Touch events become the fingers `Input.Touches` reports, and package golib moves the mouse pointer with the oldest of them and holds its left button, so a tap works a game written for a mouse. `framework/internal/device/webtouch_test.go` touches a page in a browser with no window and reads the input buffer the backend fills.

The page `golib web` and `golib dist --web` write is made for a phone too: the game fills the screen the phone really leaves (`100dvh`, without the part the address bar covers), a tap is the game's rather than a zoom, a scroll or a text selection (`touch-action: none`, `user-scalable=no`), and the edges under a notch are the game's as well (`viewport-fit=cover`).

A web build carries its assets inside, as a dist build does, so a game needs `assets.go` (see `golib.EmbedAssets`) and `ReadAsset` works unchanged, with no loading screen. It is built with the `golib_dist` tag for that reason.

The browser decides when to draw: the game waits for `requestAnimationFrame` in `device.EndFrame`, which is what paces it, and the fixed-step loop is the same one the desktop runs. Drawing doesn't cross into JavaScript one shape at a time: package golib writes its shapes into a buffer of numbers that `web.js` reads once a frame, and the keyboard, the mouse and the gamepads come back the same way, because a call per key would cost more than the game.

Sound goes through Web Audio. The synthesizers above the backend already turn a `SoundSpec`, a `.jfxr` file or a tune into the bytes of a WAV file, so the backend only hands those bytes to the browser and plays what comes back. The browser decodes them asynchronously while the contract is synchronous, so the first play of a sound waits for it: when every goroutine waits, Go hands the thread back to the page, which finishes the decoding and wakes the game. Browsers refuse to make a sound before the player has pressed a key or clicked, so the first of either starts the sound device.

Post-processing shaders are compiled for OpenGL ES, which is what browsers have: `device.ESShader` replaces the first lines of a game's `#version 330` shader and leaves the rest alone, so a shader that mixes whole numbers into float arithmetic, which ES refuses, still fails and says so on the page. `golib.SaveData` writes into the browser's own store for the address the game is served from, which survives the page being closed, and which a player clears with their browsing data.

`golib shot [game] [frame...] --web` checks a web build the way `golib shot` checks a desktop one. It serves the game, opens it in Microsoft Edge, Google Chrome or Chromium with no window and a profile of its own, without extensions or sync (Edge signed in to an account installs the person's extensions into a new profile, and one that opens a page of its own as it installs put the game's tab behind it, which then got no frames, in about one run in four), and writes into `build/<game>/shots-web/` the pictures the page posts back to it, because a page cannot write files. The frames, the input script and the scale travel in the address, and the page puts them where a game on the desktop finds them in its environment, so the framework reads them with `os.Getenv` either way. A game that stops says why back to the terminal. `--save` doesn't work there yet: a page cannot read a file from this machine.

A browser's own `--screenshot` is not used, and shouldn't be: it needs a fresh profile for every run and gives up on a page that takes more than about four seconds, which a game loading its assets often does.

The two backends draw the same picture. Measured by taking the same frames both ways: `examples/platformer`, `examples/tetris` and `examples/crates` come out byte for byte identical, sprites, tilemaps, cameras, text and blending included. Games with post-processing shaders differ by one or two levels of 255 on many pixels, and by more than eight on 0.01% of them, because GLSL arithmetic is not required to give the same answer on two graphics stacks.

Nothing is published by `golib web`: it serves on `127.0.0.1` for the person running it. To share a game, `golib dist [game] --web` builds it into `build/<game>/dist/web/` and zips what is in that folder:

```text
build/<game>/dist/
  web/                          the folder to serve
    index.html                  at the top of the zip, where a page host looks for it
    <game>.wasm, wasm_exec.js, golib.js
    THIRD-PARTY-LICENSES.txt    Go's license and jfxr's; a web build has no raylib in it
  <game>-<version>-web.zip      the file to upload to itch.io; <game>-<version>-demo-web.zip with --tags demo, and game.json's fileName in place of <game>
```

## Android

A game becomes an Android app through the raylib backend, as on the desktop, but built with a C compiler: raylib-go builds for Android only through cgo, which compiles raylib's C sources with Google's Android NDK and links them into the game. The game is a shared library, `libmain.so`, that Android's `NativeActivity` loads, so the app has no Java or Kotlin code. This is stage 1 of the Android build (see [the roadmap](roadmap.md#android-planned-2026-12-05)): debug APKs, for a phone connected over USB. Stage 3 builds APKs to share and bundles for Google Play.

### The NDK and adb

`golib setup` never downloads them: most people never build for Android, and Google lets developers use them under its own license, the Android Software Development Kit License Agreement, which is theirs to accept. `golib android-sdk` (`tools/cli/android.go`) says what it downloads and where that license is, and downloads nothing:

```sh
./golib android-sdk                    # says what, how big, and where the license is
./golib android-sdk --accept-license   # downloads, once you have read and accepted it
```

With `--accept-license` it downloads NDK r30 (about 700 MB, 2 GB unpacked) and the platform tools 37.0.3 (about 8 MB, with `adb`) from Google's repository, `dl.google.com/android/repository/`, through `.tools/android/downloads/`, checks each zip against the SHA-1 that Google's index, `repository2-3.xml`, gives it, unpacks them into `.tools/android/android-ndk-r30/` and `.tools/android/platform-tools/`, keeping which files run and the links the NDK has on Linux and macOS, and deletes the zips. Run again, it finds them by the `Pkg.Revision` of their `source.properties` and downloads nothing. The names and checksums are in `android.go`, one per system: moving to a newer NDK or platform tools means new ones from that index. Google builds the NDK for x86-64 Windows, Linux and macOS (one for Intel and Apple silicon both); Linux on ARM has none, and `android-sdk` says so.

### `golib android`

```sh
./golib android asteroids
```

`android [game]` builds the game into a debug APK, `build/<game>/android/<game>.apk`, and when a phone with USB debugging on is connected, installs it, starts it and shows its log until the game ends; Ctrl+C stops showing the log and leaves the game running on the phone. It takes `--tags` as `build` does, and a tag `game.json` keeps to dist builds too, since an Android build carries its assets as a dist build does. What it does:

1. Builds `build/<game>/android/lib/arm64-v8a/libmain.so` with golib's Go environment (see [Go toolchain and environment](#go-toolchain-and-environment)) and these on top: `GOOS=android`, `GOARCH=arm64`, `CGO_ENABLED=1`, `CC` and `CXX` the NDK's `clang` and `clang++` with `--target=aarch64-linux-android24`, `CGO_CFLAGS=-DGRAPHICS_API_OPENGL_ES3 -O2`, which gives raylib an OpenGL ES 3 context instead of the ES 2 one raylib-go asks for, and an empty `GOFLAGS`. The build is `-buildmode=c-shared` with the tag `golib_dist`, so the game's `assets/` folder goes inside, as in a dist build: a phone can't read the game's folder on the computer. It links with `-extldflags=-Wl,-z,max-page-size=16384,--wrap=fopen`: the first aligns the library for phones with 16 KB memory pages, which Google Play requires of apps for Android 15 and later, and the second is a flag raylib 6.0's Android platform needs, to open files from the APK, and raylib-go doesn't pass, without which the library fails to load with `cannot locate symbol "__real_fopen"`. The first build compiles raylib's C, about 20 seconds; later ones take a few. A game with an `assets/` folder needs an `assets.go`, as for a dist build. The library must hold `ANativeActivity_onCreate`, which raylib's native app glue gives a game that runs through `golib.Run`; a game whose main package is something else, such as a server for a game played in browsers with an Android app of its own, has none, and golib stops there with a `[fail]` instead of installing an app that closes as it opens.
2. Packs the APK in Go (`tools/cli/apk.go`), with neither the Android SDK's build tools nor a JDK: a binary `AndroidManifest.xml` for a `NativeActivity` with `hasCode="false"`, OpenGL ES 3 required, Android 7.0 (API level 24) at least, targeting Android 16 (API level 36), `debuggable`, a `singleTask` activity that handles every configuration change itself, so that neither turning the phone nor its icon starts the game a second time, and, with an `icon.png`, `android:icon` pointing at it; zipped with the library, compressed, which `extractNativeLibs` allows, and with the icon and `resources.arsc`, stored and on four-byte boundaries, which Android 11 and later ask of an app that targets them; and signed with APK Signature Scheme v2. The key is `.tools/android/debug-key.pem`, an RSA key and a certificate that golib makes the first time and that signs every debug APK built in this project; it never enters a repository. The app's name is `game.json`'s `title`, its version name the `version`, and its application ID `game.json`'s `androidID`, such as `"com.example.asteroids"`, or `org.golib.<game>` without one.
3. Finds the phone with `.tools/android/platform-tools/adb devices`, the first when there are several. With none, the APK is built and golib says how to connect one; a phone that hasn't allowed this computer yet is a `[fail]` that says to allow it on the phone's screen.
4. Installs with `adb install -r -d`, over what is there, even an older version. Android refuses to replace an app signed with another key, such as one built in another copy of GoLib, and golib then prints the `adb uninstall` command that removes it, which deletes what the game saved on the phone, and doesn't run it itself.
5. Starts the game with `adb shell am start` and the launcher's intent, and shows its log with `adb logcat --pid` and the tags `GoLib` (the game's `log` and what it prints), `Go` (panics), `raylib`, `libc` (native crashes) and `AndroidRuntime`, until the game's process ends.

To connect a phone: in its settings, tap the build number seven times, which turns on the developer options, turn on USB debugging there, connect it, and allow this computer on its screen. Some phones ask for more: Xiaomi's turn the screen off whatever `adb` asks, so unlock it before `golib android`; a game, once started, keeps the screen on itself. They also refuse apps installed from a computer, `INSTALL_FAILED_USER_RESTRICTED`, until "Install via USB" is on in their developer options, which may ask to sign in to a Mi account, and then ask on the screen before each install: tap Install, or the install fails the same way.

### `golib dist --android`

```sh
./golib dist asteroids --android
```

`dist [game] --android` builds the APK to share: `build/<game>/dist/android/<fileName>-<version><tags>-android-arm64.apk`, with `THIRD-PARTY-LICENSES.txt` next to it. Players copy it to their phone and open it there; Android asks them once to allow installing apps from the app they opened it with, a browser or a file app. It is built as `golib android` builds, but:

- **Not debuggable**, and with `THIRD-PARTY-LICENSES.txt` inside it too, the notices a desktop dist build writes, with raylib built into `libmain.so` from raylib-go's sources in place of raylib's library.
- **Its version** is `game.json`'s `version`, which a release needs: `versionName` as written, and `versionCode`, the number Android compares to know an update, as major × 10000 + minor × 100 + patch, so `1.2.3` is 10203. Each part goes up to 99, and a label such as `-beta` doesn't count, so two releases that differ only in their label have the same code: a phone installs the second over the first, but Google Play refuses it, and a phone refuses an APK whose code is lower than the installed one's.
- **Its ID** is `game.json`'s `androidID`, such as `"com.yourname.rocks"`. Without one it is `org.golib.<game>`, with a `[warn]`: Android knows an app by its ID, and a game that changes it after players have it becomes another app beside the first.
- **Its key** is the game's own, `games/<game>/keys/android-release.pem`, made by the first release, with a `keys/.gitignore` of `*` that keeps the key out of the game's repository and of GoLib's. golib says so with a `[warn]` when it makes it: **back it up somewhere other than this computer**. Every release after it signs with it, and Android installs an update only when it is signed with the same key, as Google Play does; a game whose key is lost can only ship as a new app. Never commit it, and never share it.
- **Not over a debug build.** `golib android` signs with the debug key of this copy of GoLib, so on a phone that has the game's debug build, the release APK doesn't install over it (Android says only that the app isn't installed): uninstall the debug build first, which deletes its saved data. `dist` says so with an `[info]`.
- **Files beside the executable**: a phone shows players no files beside an app, so what `besideExecutable` lists under `assets/` stays inside the APK with the rest, which golib says with an `[info]`, and anything outside `assets/` isn't carried, which is a `[warn]`.
- **The icon** is `icon.png` at 192 by 192 pixels, one picture Android scales for every screen, in `res/drawable-nodpi-v4/`, with a `resources.arsc` naming it. Without `icon.png` the app shows Android's default icon. Adaptive icons, a foreground and a background that the phone shapes, aren't built.

Not yet: an Android App Bundle (`.aab`), which Google Play takes instead of an APK; until then an APK is shared by hand, on itch.io or a page of the developer's own (see [docs/roadmap.md](roadmap.md#android-planned-2026-12-05)).

### What differs on a phone

`framework/internal/device/raylib_android.go` holds what differs from the desktop, which `raylib_desktop.go` and `raylib_other.go` hold:

- **Start.** `-buildmode=c-shared` never calls the game's `main`: raylib-go calls the function `rl.SetMain` gave it, on the thread Android's native app glue makes. The backend links that function to the game's `main.main` with `//go:linkname`, so a game needs nothing of its own for Android. When `main` returns, the backend closes the activity, waits for Android to take it down, and ends the process, so that the next time the game opens it starts from nothing, as a program does.
- **Screen.** `OpenWindow` asks Android, through JNI, to hold the screen upright when the game's screen is taller than it is wide and on its side otherwise (`sensorPortrait` or `sensorLandscape`), hides the status and navigation bars (`SYSTEM_UI_FLAG_IMMERSIVE_STICKY`), keeps the screen on, and opens raylib's window at 0 by 0, the whole screen, which package golib scales the game into as it does a window. Android turns the screen before raylib measures it, when the phone is held the game's way. When it isn't, such as a phone lying on its side as an upright game starts, raylib measures the window before the turn and keeps that size, and sizes the window's buffers to it, which Android then stretched over the turned screen; so every frame `MeasureWindow` lets the buffers take the window's own size again (`ANativeWindow_setBuffersGeometry` with 0 by 0), `WindowSize` and `FramebufferSize` report that size instead of raylib's, and `BeginFrame` and `EndTarget` set the viewport and projection to it. Waiting for the turn before the window opens doesn't work: Android's UI thread waits for the game's while the app starts, so the turn waits too. A phone with a camera in the screen keeps a black band on that side, outside the window.
- **Fingers.** `TouchPoints` reads raylib's touch points, and a handler of GoLib's in front of raylib's sees every landing first, so a finger that lands and lifts between two frames is reported once, and each finger gets a number never used before (`fingers.go`). `TouchScreen` is true, so `golib.PlayingWithTouch` starts true. The mouse never moves on its own and its buttons are never down: package golib moves it with the oldest finger.
- **Back.** The back button, or the gesture from a screen's edge, is `KeyEscape` to a game, and doesn't count as the keyboard for `golib.PlayingWithTouch`. Android sends its press and its release together, so the handler counts presses and `EndFrame` takes them.
- **Shaders.** A post-processing shader goes through `device.ESShader`, as on the web, into GLSL ES 3.00.
- **Saved data** goes in the app's own folder, `activity->internalDataPath`, which nothing else reads and uninstalling deletes; **languages** come from the phone's locale, its first language only; **logs** go to Android's log; one **monitor**, the screen.
- **Leaving and coming back.** raylib stops the game while it hasn't the focus, and keeps its graphics context for the next window. A second handler of GoLib's, in front of raylib's for the activity's commands, silences the game from the moment Android pauses it until it is back with the focus, hides the bars again, waits while the game has the focus but no window, ends the game if Android takes the activity down while it waits for the focus, and says in the log if Android dropped the graphics context, which GoLib can't recover from yet.
- **One activity.** The manifest makes the activity `singleTask` and takes every configuration change, and `golib android` starts it with the launcher's intent, so the game's icon brings back the running game instead of starting its `main` a second time in the same process, which raylib can't survive; a second start ends the process, saying so in the log.
- **Links.** `golib.OpenURL` sends a view intent through JNI, and logs that no app opens the link when none does. `golib.SetWindowSize` does nothing.
- **3D.** The 3D runs on OpenGL ES 3.0 through the same calls as on the desktop, found with `eglGetProcAddress`: `gpuShader` turns its shaders into GLSL ES 3.00, as the web backend does, with every float, whole number and sampler in high precision, and the depth-only framebuffers of shadow maps set their draw buffers with `glDrawBuffers`, which OpenGL ES has, instead of `glDrawBuffer`. After every 3D pass the first ten OpenGL ES errors are logged, and a framebuffer GoLib makes that OpenGL ES can't draw into is logged too, since a refused effect goes missing silently. The 3D draws there as on the desktop, but a phone's graphics card is far slower (see the frame rates measured in [docs/roadmap.md](roadmap.md#android-planned-2026-12-05)): GoLib changes no setting on its own, and a game asks `golib.OnAndroid` to choose lighter ones.
- **Rigid bodies.** A game whose `libmain.so` makes rigid bodies gets GoLib's native library in its APK, as `lib/arm64-v8a/libgolibnative.so`, which the game opens by that name; `golib android` downloads it from the release, native-4, into `.tools/native/android-arm64/golibnative.so`, checked against its checksum, and puts a copy stripped of its symbols by the NDK's `llvm-strip` in the APK, 3 MB instead of 28 (see [native/README.md](../native/README.md)). A release APK lists Jolt in its `THIRD-PARTY-LICENSES.txt`.
- **Not yet:** `Sound.SetLowPass` does nothing (raylib-go has no way to run Go on the sound device's thread there), language models (`golibllm`) aren't built for Android, and a phone of another maker is stage 2's to try.

## Adding a command

1. Write it in [the Go program](#the-go-program), `tools/cli`, and add it to `commands` in `main.go`. Only what has to work without Go goes in the scripts.
2. Register it in both dispatchers, as `Invoke-Cli '<name>' $options` in `golib.ps1` and `run_cli <name> "$@"` in `golib.sh`, and in both help texts.
3. If people run it often, add a task to `.vscode/tasks.json` and a button to `$Actions` in `tools/ui/golib-ui.ps1`.
4. Document it in the Commands tables of `AGENTS.md` and `README.md`.
5. Test on Windows (PowerShell, cmd and Git Bash) and on Linux or macOS.

`.claude/settings.json` already allows every `golib` subcommand, so no permission change is needed.

## GoLib window

`tools/ui/golib-ui.ps1` is a window with a button for each command, for people who would rather click than type. `golib-ui.cmd` starts it. It is Windows only: it uses WPF and Windows PowerShell 5.1, which come with Windows 10 and 11, so it needs nothing installed. Linux and macOS use `./golib <command>` or the VS Code tasks.

- **No build logic.** Each command button starts `golib.ps1` with the same arguments as typing `.\golib <command>`, shows its output as it arrives, and reports the exit code. Stop ends the command's whole process tree, including a game started by Run debug or Run dist.
- **Buttons come from the `$Actions` table** at the top of the script. `Command` is golib's arguments, where `{game}` is the game picked in the list, `{frames}` the frame numbers in the box and `{tags}` the build tags ticked; `Folder` opens a folder in Explorer instead; `Confirm` asks before running. A new CLI command usually needs one line there.
- **Build tags from `game.json`.** For a game whose `game.json` lists `buildTags`, a Tags row under the game list has a checkbox for each, kept ticked per game while the window is open. The command buttons that build give the ticked tags as `--tags` (`{tags}` in `$Actions`). A tag kept to dist builds turns off the buttons marked `Debug`, Run debug and Debug build, while it is ticked, as `golib` refuses them.
- **One command at a time.** While a command runs, the other command buttons are disabled, so two commands never write to `.tools/raylib/` or `build/` together.
- **Same rules as `golib.ps1`:** ASCII only, no PowerShell 7-only syntax, `Set-StrictMode -Version 3.0`.
- **Output without threads.** PowerShell script blocks can't run as callbacks on other threads, so the window reads the command's output with `ReadLineAsync` and collects the lines from a `DispatcherTimer` on its own thread.

## Line endings and file modes

- `.gitattributes` stores every text file with LF, except `*.cmd` and `*.bat`, which use CRLF because cmd.exe misparses LF batch files.
- `golib` must be committed as executable. From Windows, set the bit once with `git update-index --chmod=+x golib`.
- If the execute bit gets lost, for example after extracting a ZIP download, `sh golib <command>` works too.

## VS Code integration

| File | Provides |
| --- | --- |
| `.vscode/tasks.json` | "GoLib: ..." tasks that call the CLI (Terminal > Run Task...). "GoLib: run" is the default build task (Ctrl+Shift+B) and "GoLib: test" the default test task. Windows tasks run `cmd.exe /d /c .\golib.cmd`, so they work whatever the default terminal shell is. |
| `.vscode/settings.json` | Line endings and formatting defaults; `.tools/` and `build/` excluded from search and file watching. The Go extension uses `.tools/go` (`go.goroot`) with the CLI's environment (`go.toolsEnvVars`) and installs its tools, gopls and Delve, into `.tools/gotools/`. Tool update checks are off (`go.toolsManagement.checkForUpdates`), because they run `go` outside that environment on every debug session. |
| `.vscode/launch.json` | "GoLib: debug game" and "GoLib: debug example" (F5). Each asks for a folder name, in `games/` or in `examples/`, has Delve build the game into `build/<game>/`, and runs it from its folder with `.tools/raylib/` on the library search path. The `raylib_no_embed` and `ffi_no_embed` tags come from `GOFLAGS` in `go.toolsEnvVars`: the configuration sets no `buildFlags`, because whenever `buildFlags` is set the extension runs `go` outside the project environment to inspect Delve. The game sees the same redirected config folder as the tools. The Go extension offers to install Delve the first time. |
| `.vscode/extensions.json` | Recommended extensions: Go, EditorConfig, Claude Code. |

The Go extension looks for Go only when it starts. If it started before `golib setup` installed Go, for example because a `.go` file was open, it fails to activate and stays that way: run **Developer: Reload Window** after setup.

Known limitation: every time the Go extension starts, and when you run **Go: Locate Configured Go Tools**, it runs `go version -m` on its installed tools without `go.toolsEnvVars`. Go then updates its local telemetry counters in the user's config folder (`%APPDATA%\go\telemetry` on Windows). No setting redirects those calls. The counters stay on the machine unless the user opts in to uploading them with `go telemetry on`. On macOS every tool the extension starts writes there, because the redirect relies on `HOME`, which the settings leave alone.

## Planned architecture

The shell scripts are shrinking to bootstrappers: provision the pinned Go toolchain into `.tools/`, then hand over to [the Go program](#the-go-program), which implements every command once, for every platform. So far it has `dist`; the other commands live in the twin scripts until they move.
