# GoLib command-line tool: Windows implementation.
# Runs on Windows PowerShell 5.1 (built into Windows 10 and 11) and PowerShell 7+.
#
# Do not run this file directly. Entry points:
#   golib.cmd   from cmd and PowerShell (.\golib <command>)
#   golib       from Git Bash or MSYS2, which delegates here
#
# tools/bootstrap/golib.sh is the Linux/macOS twin of this file. Both must expose the same
# commands, options, output format and exit codes: change one, change the other.
# Most commands live in tools/cli, a Go program that both scripts build and start (Invoke-Cli
# here): new, build, run, shot, listen, test, dist, web, android, android-sdk, steam-sdk and the end of setup. This file keeps what has to
# work before that program can be built: help, setup up to installing Go, doctor, go and clean.
# Keep this file ASCII-only: Windows PowerShell 5.1 reads files without a BOM as ANSI.
#
# Exit codes: 0 success, 1 failure, 2 usage error.

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 3.0

# Pinned Go toolchain. golib.sh pins the same version for Linux and macOS: change both together.
# Checksums come from https://go.dev/dl/?mode=json
$GoVersion = '1.27.1'
$GoSha256 = @{
    'amd64' = 'a3911b5e0e1b1053f25ed0675f4c1c6aad1e2bfcf253df2b9be4caabd2edd95d'
    'arm64' = '13b69b87bb0e83f96bc68560a8cace7f0343b1e03469f1110ea18d17e3234069'
}

# The raylib binding. Its version is pinned in framework/go.mod; the prebuilt raylib library
# for each platform ships inside the module, in its libs/ folder.
$RaylibModule = 'github.com/gen2brain/raylib-go/raylib'

$Root = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..\..'))
$ToolsDir = Join-Path $Root '.tools'
$BuildDir = Join-Path $Root 'build'
$GoRoot = Join-Path $ToolsDir 'go'
$GoExe = Join-Path $GoRoot 'bin\go.exe'
$RaylibDir = Join-Path $ToolsDir 'raylib'
$FrameworkDir = Join-Path $Root 'framework'
$GamesDir = Join-Path $Root 'games'       # the user's games, which git ignores
$ExamplesDir = Join-Path $Root 'examples' # GoLib's examples
# The Go side of golib, and where Invoke-Cli builds it. build/golib/ can't clash with a game's
# build folder: new refuses golib as a game name.
$CliDir = Join-Path $Root 'tools\cli'
$CliBuildDir = Join-Path $BuildDir 'golib'

$script:Failures = 0
$script:Warnings = 0
# The user's values of the variables Set-GoEnvironment changes, for Restore-UserEnvironment.
$script:UserEnvironment = @{}
foreach ($name in @('GOROOT', 'GOPATH', 'GOMODCACHE', 'GOCACHE', 'GOENV', 'GOTOOLCHAIN', 'CGO_ENABLED', 'GOFLAGS', 'PATH', 'APPDATA')) {
    $script:UserEnvironment[$name] = [Environment]::GetEnvironmentVariable($name)
}

function Show-Help {
    Write-Host @'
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
'@
}

# Prints one check result. Level is ok, info, warn or fail.
function Write-Check([string]$Level, [string]$Message) {
    if ($Level -eq 'warn') { $script:Warnings++ }
    if ($Level -eq 'fail') { $script:Failures++ }
    Write-Host ('{0,-6} {1}' -f "[$Level]", $Message)
}

function Write-Summary([string]$Command) {
    Write-Host ''
    Write-Host ('{0}: {1} failed, {2} warning(s)' -f $Command, $script:Failures, $script:Warnings)
}

function Stop-WithUsageError([string]$Message) {
    [Console]::Error.WriteLine("golib: $Message")
    [Console]::Error.WriteLine('Run "golib help" for usage.')
    exit 2
}

# Returns the Go name of this machine's architecture (amd64, arm64), or $null if unsupported.
function Get-GoArch {
    # A 32-bit PowerShell on 64-bit Windows reports the real architecture in PROCESSOR_ARCHITEW6432.
    $arch = $env:PROCESSOR_ARCHITEW6432
    if (-not $arch) { $arch = $env:PROCESSOR_ARCHITECTURE }
    return @{ 'AMD64' = 'amd64'; 'ARM64' = 'arm64' }[$arch]
}

function Remove-Tree([string]$Path) {
    if (Test-Path -LiteralPath $Path) { Remove-Item -LiteralPath $Path -Recurse -Force }
}

# Checks shared by setup and doctor. Only reports; never changes anything.
function Test-Environment {
    $goArch = Get-GoArch
    $os = [Environment]::OSVersion.Version
    if ($os.Major -lt 10) {
        Write-Check fail "Windows $($os.Major).$($os.Minor) is not supported (Windows 10 or later required)"
    } elseif (-not $goArch) {
        Write-Check fail "$env:PROCESSOR_ARCHITECTURE processors are not supported (64-bit x86 or ARM required)"
    } else {
        Write-Check ok "platform windows/$goArch (Windows build $($os.Build))"
    }

    $ps = $PSVersionTable.PSVersion
    if ($ps.Major -gt 5 -or ($ps.Major -eq 5 -and $ps.Minor -ge 1)) {
        Write-Check ok "PowerShell $ps"
    } else {
        Write-Check fail "PowerShell $ps is too old (5.1 or later required)"
    }

    Write-Check info "project root $Root"

    foreach ($syncRoot in @($env:OneDrive, $env:OneDriveCommercial, $env:OneDriveConsumer)) {
        if ($syncRoot -and $Root.StartsWith($syncRoot, [StringComparison]::OrdinalIgnoreCase)) {
            Write-Check warn "project is inside OneDrive ($syncRoot): syncing downloaded tools is slow and can lock files. Prefer a local folder such as C:\dev"
            break
        }
    }

    $probe = Join-Path $Root ('.golib-write-test-' + [Guid]::NewGuid().ToString('N'))
    try {
        [System.IO.File]::WriteAllText($probe, '')
        [System.IO.File]::Delete($probe)
        Write-Check ok 'project folder is writable'
    } catch {
        Write-Check fail "cannot write to the project folder: $($_.Exception.Message)"
    }

    if (Get-Command git -ErrorAction SilentlyContinue) {
        $gitVersion = (git --version) -replace '^git version\s*', ''
        Write-Check ok "git $gitVersion"
    } else {
        Write-Check info 'git not found (optional: only needed to clone or update the repository)'
    }
}

# --- Go toolchain -------------------------------------------------------------------------

# Returns the version of the Go toolchain in .tools/go/ (such as 1.27.1), or $null.
function Get-InstalledGoVersion {
    $versionFile = Join-Path $GoRoot 'VERSION'
    if (-not (Test-Path -LiteralPath $versionFile -PathType Leaf)) { return $null }
    $first = @(Get-Content -LiteralPath $versionFile -TotalCount 1)
    if ($first.Count -eq 0) { return $null }
    return ([string]$first[0]) -replace '^go', ''
}

function Save-Url([string]$Url, [string]$Path) {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    # The progress bar slows Invoke-WebRequest down by an order of magnitude on PowerShell 5.1.
    $ProgressPreference = 'SilentlyContinue'
    $partial = "$Path.partial"
    try {
        Invoke-WebRequest -UseBasicParsing -Uri $Url -OutFile $partial
    } catch {
        Remove-Tree $partial
        throw "download failed: $Url ($($_.Exception.Message))"
    }
    Move-Item -LiteralPath $partial -Destination $Path -Force
}

function Install-Go {
    $installed = Get-InstalledGoVersion
    if ($installed -eq $GoVersion) {
        Write-Check ok "Go $GoVersion already installed in .tools/go/"
        return
    }
    $goArch = Get-GoArch
    $file = "go$GoVersion.windows-$goArch.zip"
    $url = "https://go.dev/dl/$file"
    $downloads = Join-Path $ToolsDir 'downloads'
    New-Item -ItemType Directory -Force -Path $downloads | Out-Null
    $archive = Join-Path $downloads $file

    Write-Check info "downloading $url"
    try {
        Save-Url $url $archive
    } catch {
        Remove-Tree $downloads
        throw
    }
    $hash = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($hash -ne $GoSha256[$goArch]) {
        Remove-Tree $downloads
        throw "checksum mismatch for $file (expected $($GoSha256[$goArch]), got $hash). The download was deleted; run setup again"
    }

    # Extract next to the final location, then swap, so an interrupted setup never leaves a broken .tools/go/.
    $staging = Join-Path $ToolsDir 'go.partial'
    Remove-Tree $staging
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [System.IO.Compression.ZipFile]::ExtractToDirectory($archive, $staging)
    Remove-Tree $GoRoot
    Move-Item -LiteralPath (Join-Path $staging 'go') -Destination $GoRoot
    Remove-Tree $staging
    Remove-Tree $downloads
    if ($installed) {
        Write-Check ok "Go $GoVersion installed in .tools/go/ (replaced $installed)"
    } else {
        Write-Check ok "Go $GoVersion installed in .tools/go/"
    }
}

# Points Go at the toolchain and caches in .tools/, for this process and the programs it starts.
# Nothing outside the project changes, and nothing persists after golib exits.
function Set-GoEnvironment {
    $env:GOROOT = $GoRoot
    $env:GOPATH = Join-Path $ToolsDir 'gopath'
    $env:GOMODCACHE = Join-Path $ToolsDir 'gopath\pkg\mod'
    $env:GOCACHE = Join-Path $ToolsDir 'gocache'
    $env:GOENV = 'off'                        # ignore any global "go env -w" settings
    $env:GOTOOLCHAIN = 'local'                # never download a different Go version
    $env:CGO_ENABLED = '0'                    # raylib-go without a C compiler
    # Debug builds load raylib and libffi from build/ or .tools/ instead of extracting them into
    # a user folder. golib dist replaces these tags, so dist builds embed both.
    $env:GOFLAGS = '-tags=raylib_no_embed,ffi_no_embed'
    $env:PATH = (Join-Path $GoRoot 'bin') + ';' + $env:PATH
    # Go writes telemetry counters to the user's config folder (%APPDATA%\go\telemetry).
    # Redirect that folder into .tools/; Restore-UserEnvironment puts it back.
    $env:APPDATA = Join-Path $ToolsDir 'config'
}

# Undoes Set-GoEnvironment: puts back the user's values, and removes the variables the user didn't have.
function Restore-UserEnvironment {
    foreach ($name in $script:UserEnvironment.Keys) {
        [Environment]::SetEnvironmentVariable($name, $script:UserEnvironment[$name])
    }
}

# Prints a failure and exits unless the pinned Go toolchain is installed; then sets up its environment.
function Assert-Toolchain([string]$Command) {
    $installed = Get-InstalledGoVersion
    if ($installed -ne $GoVersion) {
        if ($installed) {
            Write-Check fail "Go $installed is in .tools/go/, but GoLib needs $GoVersion (run: golib setup)"
        } else {
            Write-Check fail 'the Go toolchain is not installed (run: golib setup)'
        }
        Write-Summary $Command
        exit 1
    }
    Set-GoEnvironment
}

# --- Modules, games and raylib --------------------------------------------------------------

# Game names: folders in $Dir, games/ unless it says examples/, that contain a go.mod.
function Get-Games([string]$Dir = $GamesDir) {
    if (-not (Test-Path -LiteralPath $Dir -PathType Container)) { return @() }
    return @(Get-ChildItem -LiteralPath $Dir -Directory |
        Where-Object { Test-Path -LiteralPath (Join-Path $_.FullName 'go.mod') -PathType Leaf } |
        ForEach-Object { $_.Name } | Sort-Object)
}

# Go modules in the project, as paths relative to the root: framework first, then each example
# and each game.
function Get-Modules {
    $modules = @()
    if (Test-Path -LiteralPath (Join-Path $FrameworkDir 'go.mod') -PathType Leaf) { $modules += 'framework' }
    foreach ($example in Get-Games $ExamplesDir) { $modules += "examples/$example" }
    foreach ($game in Get-Games) { $modules += "games/$game" }
    return $modules
}

# Returns the raylib-go version whose library is in .tools/raylib/, or $null. It is the first line
# of .tools/raylib/VERSION.
function Get-RaylibVersion {
    $versionFile = Join-Path $RaylibDir 'VERSION'
    if (-not (Test-Path -LiteralPath $versionFile -PathType Leaf)) { return $null }
    $first = @(Get-Content -LiteralPath $versionFile -TotalCount 1)
    if ($first.Count -eq 0) { return $null }
    return ([string]$first[0]).Trim()
}

# Returns where Invoke-Cli builds and starts tools/cli: build/golib/golib.exe, unless that program
# is running, as it is while a game started by run or shot is open. Windows can't replace a
# running program, and go build moves only one copy out of its way, so the next name that isn't
# in use is taken instead: golib-2.exe, golib-3.exe and so on. go build keeps each up to date.
function Get-CliExe {
    for ($i = 1; ; $i++) {
        $name = if ($i -eq 1) { 'golib.exe' } else { "golib-$i.exe" }
        $path = Join-Path $CliBuildDir $name
        if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { return $path }
        try {
            # A running program's file can't be opened for writing.
            [System.IO.File]::Open($path, 'Open', 'ReadWrite', 'None').Dispose()
            return $path
        } catch {
            continue
        }
    }
}

# Builds tools/cli into build/golib/ when its code has changed, then runs it with the command and
# its options, and exits with its exit code. The CLI gives the go commands it runs GoLib's
# environment itself, so it starts with the user's.
function Invoke-Cli([string]$Command, [string[]]$Options) {
    Assert-Toolchain $Command
    $exe = Get-CliExe
    # go build leaves an up-to-date executable alone, so this costs about a tenth of a second.
    & $GoExe -C $CliDir build -o $exe . | Out-Host
    if ($LASTEXITCODE -ne 0) {
        Write-Check fail 'could not build tools/cli, the part of golib written in Go (see the Go errors above)'
        Write-Summary $Command
        exit 1
    }
    Restore-UserEnvironment
    & $exe $Command @Options
    exit $LASTEXITCODE
}

# --- Commands -------------------------------------------------------------------------------

function Invoke-Setup([string[]]$Options) {
    if ($Options.Count -gt 0) { Stop-WithUsageError "setup takes no options (got: $($Options -join ' '))" }
    Test-Environment
    if ($script:Failures -gt 0) {
        Write-Summary 'setup'
        Write-Host 'Setup stopped. Fix the [fail] items above, then run setup again.'
        exit 1
    }
    if (-not (Test-Path -LiteralPath $ToolsDir -PathType Container)) {
        New-Item -ItemType Directory -Path $ToolsDir | Out-Null
    }
    Write-Check ok 'local tools folder ready: .tools/'

    try {
        Install-Go
    } catch {
        Write-Check fail $_.Exception.Message
        Write-Summary 'setup'
        exit 1
    }
    # tools/cli downloads the Go modules, fills .tools/raylib/ and prints the summary, which
    # counts the warnings printed so far.
    Invoke-Cli 'setup' @("--warnings=$script:Warnings")
}

function Invoke-Doctor([string[]]$Options) {
    if ($Options.Count -gt 0) { Stop-WithUsageError "doctor takes no options (got: $($Options -join ' '))" }
    Test-Environment
    if (Test-Path -LiteralPath $ToolsDir -PathType Container) {
        Write-Check ok '.tools/ exists'
    } else {
        Write-Check info '.tools/ not created yet (run: golib setup)'
    }

    $installed = Get-InstalledGoVersion
    if ($installed -eq $GoVersion) {
        Write-Check ok "Go $GoVersion in .tools/go/"
    } elseif ($installed) {
        Write-Check warn "Go $installed is in .tools/go/, but GoLib needs $GoVersion (run: golib setup)"
    } else {
        Write-Check warn 'Go toolchain not installed (run: golib setup)'
    }

    $games = @(Get-Games)
    if (Test-Path -LiteralPath (Join-Path $FrameworkDir 'go.mod') -PathType Leaf) {
        Write-Check ok 'framework module in framework/'
    } else {
        Write-Check fail 'framework/go.mod is missing: the framework is not in this project'
    }
    if ($games.Count -gt 0) {
        Write-Check info "games in games/: $($games -join ', ')"
    } else {
        Write-Check info 'no games in games/ yet'
    }
    $examples = @(Get-Games $ExamplesDir)
    if ($examples.Count -gt 0) {
        Write-Check info "examples in examples/: $($examples -join ', ')"
    }

    # Read go.mod as text instead of asking Go, so doctor starts nothing and changes nothing.
    $libNames = @('raylib.dll')
    if ((Get-GoArch) -eq 'amd64') { $libNames += 'libffi-8.dll' }
    $missingLibs = @($libNames | Where-Object { -not (Test-Path -LiteralPath (Join-Path $RaylibDir $_) -PathType Leaf) })
    foreach ($module in Get-Modules) {
        $goMod = Get-Content -Raw -LiteralPath (Join-Path $Root "$module\go.mod")
        $match = [regex]::Match($goMod, '(?m)^\s*(?:require\s+)?github\.com/gen2brain/raylib-go/raylib\s+(v\S+)')
        if (-not $match.Success) {
            Write-Check warn "${module}: go.mod does not require $RaylibModule"
        } elseif ((Get-RaylibVersion) -eq $match.Groups[1].Value -and $missingLibs.Count -eq 0) {
            Write-Check ok "${module}: raylib library for raylib-go $($match.Groups[1].Value) ready"
        } else {
            Write-Check warn "${module}: raylib library for raylib-go $($match.Groups[1].Value) not ready (run: golib setup)"
        }
    }

    # Rigid bodies: GoLib's native library and JoltPhysics.js, which setup downloads. Only games
    # with rigid bodies need them, so a missing one is information, not a warning.
    if (Test-Path -LiteralPath (Join-Path $ToolsDir 'native\golibnative.dll') -PathType Leaf) {
        Write-Check ok "GoLib's native library, for rigid bodies, in .tools/native/"
    } else {
        Write-Check info "GoLib's native library, for rigid bodies, not in .tools/native/ (run: golib setup; only games with rigid bodies need it)"
    }
    $joltDir = Join-Path $ToolsDir 'jolt'
    if ((Test-Path -LiteralPath (Join-Path $joltDir 'jolt-physics.wasm.js') -PathType Leaf) -and (Test-Path -LiteralPath (Join-Path $joltDir 'jolt-physics.wasm.wasm') -PathType Leaf)) {
        Write-Check ok 'JoltPhysics.js, for rigid bodies in web builds, in .tools/jolt/'
    } else {
        Write-Check info 'JoltPhysics.js, for rigid bodies in web builds, not in .tools/jolt/ (run: golib setup; only games with rigid bodies need it)'
    }

    # Steam: the Steamworks API, which golib steam-sdk copies from the SDK, which stays out of the
    # project. Only games built with --tags steam need it, so a missing one is information.
    if ((Get-GoArch) -ne 'amd64') {
        Write-Check info "Steam has no Steamworks API library for windows/$(Get-GoArch), so games can't be built with --tags steam here"
    } elseif (Test-Path -LiteralPath (Join-Path $ToolsDir 'steamworks\win64\steam_api64.dll') -PathType Leaf) {
        $steamVersion = 'of unknown version'
        $steamVersionFile = Join-Path $ToolsDir 'steamworks\VERSION'
        if (Test-Path -LiteralPath $steamVersionFile -PathType Leaf) {
            $line = @(Get-Content -LiteralPath $steamVersionFile -TotalCount 1)
            if ($line.Count -gt 0 -and $line[0].Trim()) { $steamVersion = $line[0].Trim() }
        }
        Write-Check ok "Steamworks API $steamVersion, for games built with --tags steam, in .tools/steamworks/"
    } else {
        Write-Check info 'Steamworks API, for games built with --tags steam, not in .tools/steamworks/ (only they need it: download the Steamworks SDK from partner.steamgames.com, then run: golib steam-sdk <path to steamworks_sdk_XXX.zip>)'
    }

    Write-Summary 'doctor'
    if ($script:Failures -gt 0) { exit 1 }
    exit 0
}

function Invoke-GoCommand([string[]]$Options) {
    if ($Options.Count -eq 0) { Stop-WithUsageError 'go needs arguments, for example: golib go version' }
    Assert-Toolchain 'go'
    # go run and go test start programs that load raylib when they do, as games do. build, run,
    # shot and test put the libraries next to the executable; here they come from .tools/raylib/,
    # so that "golib go test ./..." and generators written against raylib work. GoLib's native
    # library, for rigid bodies, comes from .tools/native/ after them.
    if (Test-Path -LiteralPath $RaylibDir) { $env:PATH = $RaylibDir + ';' + (Join-Path $ToolsDir 'native') + ';' + $env:PATH }
    & $GoExe @Options
    exit $LASTEXITCODE
}

function Invoke-Clean([string[]]$Options) {
    $all = $false
    foreach ($option in $Options) {
        if ($option -eq '--all') { $all = $true } else { Stop-WithUsageError "unknown option for clean: $option" }
    }
    $targets = @($BuildDir)
    if ($all) { $targets += $ToolsDir }
    $removed = 0
    foreach ($target in $targets) {
        if (Test-Path -LiteralPath $target) {
            try {
                Remove-Item -LiteralPath $target -Recurse -Force
            } catch {
                # Windows can't delete the file of a running program, such as a game golib started.
                [Console]::Error.WriteLine($_.Exception.Message)
                [Console]::Error.WriteLine(('golib: cannot delete {0}/ completely (see the error above)' -f (Split-Path -Leaf $target)))
                [Console]::Error.WriteLine('Close the games that golib started, and any program running from that folder, then run clean again.')
                exit 1
            }
            Write-Host ('removed {0}/' -f (Split-Path -Leaf $target))
            $removed++
        }
    }
    if ($removed -eq 0) { Write-Host 'Nothing to clean.' }
    exit 0
}

$command = if ($args.Count -gt 0) { [string]$args[0] } else { 'help' }
$options = @(if ($args.Count -gt 1) { $args[1..($args.Count - 1)] })

switch -CaseSensitive ($command) {
    'setup'  { Invoke-Setup $options }
    'doctor' { Invoke-Doctor $options }
    'new'    { Invoke-Cli 'new' $options }
    'build'  { Invoke-Cli 'build' $options }
    'dist'   { Invoke-Cli 'dist' $options }
    'run'    { Invoke-Cli 'run' $options }
    'shot'   { Invoke-Cli 'shot' $options }
    'listen' { Invoke-Cli 'listen' $options }
    'test'   { Invoke-Cli 'test' $options }
    'web'    { Invoke-Cli 'web' $options }
    'steam-sdk' { Invoke-Cli 'steam-sdk' $options }
    'android' { Invoke-Cli 'android' $options }
    'android-sdk' { Invoke-Cli 'android-sdk' $options }
    'go'     { Invoke-GoCommand $options }
    'clean'  { Invoke-Clean $options }
    'help'   { Show-Help; exit 0 }
    '-h'     { Show-Help; exit 0 }
    '--help' { Show-Help; exit 0 }
    default  { Stop-WithUsageError "unknown command `"$command`"" }
}
