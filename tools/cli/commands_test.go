package main

import (
	"bytes"
	"debug/pe"
	"image"
	"image/color"
	"image/draw"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestBuild(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	if code := tp.c.build(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	if want := "[ok]   built games/rocks into build/rocks/rocks.exe\n\nbuild: 0 failed, 0 warning(s)\n"; tp.stdout.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}
	dir := tp.c.path("games", "rocks")
	wantCalls := [][]string{
		{"build", "-o", tp.c.path("build", "rocks", "rocks.exe"), "."},
		{"list", "-m", "-json", raylibModule, ffiModule},
	}
	for i, call := range tp.calls {
		if i >= len(wantCalls) || !slices.Equal(call.args, wantCalls[i]) || call.dir != dir || call.env != nil {
			t.Errorf("go call %d = %+v, want %q in %s", i, call, wantCalls, dir)
		}
	}

	// The executable carries the version information, as dist builds do.
	if _, found := tp.resources["golib_windows_amd64.syso"]; !found || len(tp.resources) != 1 {
		t.Errorf("the build saw %d .syso files, want only golib_windows_amd64.syso", len(tp.resources))
	}
	if sysos, _ := filepath.Glob(filepath.Join(dir, "*.syso")); len(sysos) > 0 {
		t.Errorf("left behind in the game's folder: %v", sysos)
	}

	tools := readFolder(t, tp.c.path(".tools", "raylib"))
	wantTools := map[string]string{
		"raylib.dll":   "raylib for win64_msvc16",
		"libffi-8.dll": "libffi for windows/amd64",
		"VERSION":      "v0.60.1\nffi v0.7.0\n",
	}
	if !mapsEqual(tools, wantTools) {
		t.Errorf(".tools/raylib/ holds %q, want %q", tools, wantTools)
	}
	built := readFolder(t, tp.c.path("build", "rocks"))
	if len(built) != 3 || built["raylib.dll"] != wantTools["raylib.dll"] || built["libffi-8.dll"] != wantTools["libffi-8.dll"] || built["rocks.exe"] != "the game" {
		t.Errorf("build/rocks/ holds %q, want the game and both libraries", built)
	}

	// .tools/raylib/ stays as it is while VERSION matches.
	writeFile(t, tp.c.path(".tools", "raylib", "raylib.dll"), "kept")
	if code := tp.c.build([]string{"rocks"}); code != 0 {
		t.Fatalf("second build: exit code %d", code)
	}
	if built := readFolder(t, tp.c.path("build", "rocks")); built["raylib.dll"] != "kept" {
		t.Errorf("second build copied %q, want the library already in .tools/raylib/", built["raylib.dll"])
	}
	// Libraries that are up to date aren't written again: a running game
	// keeps them open, and Windows can't write them. Read-only files stand
	// in for that.
	for _, name := range []string{"raylib.dll", "libffi-8.dll"} {
		if err := os.Chmod(tp.c.path("build", "rocks", name), 0o444); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(tp.c.path("build", "rocks", name), 0o644)
	}
	if code := tp.c.build(nil); code != 0 {
		t.Errorf("build with up-to-date libraries that can't be written: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	if err := os.Chmod(tp.c.path("build", "rocks", "raylib.dll"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A different raylib-go version replaces it.
	tp.modules[1].Version = "v0.61.0"
	if code := tp.c.build(nil); code != 0 {
		t.Fatalf("third build: exit code %d", code)
	}
	tools = readFolder(t, tp.c.path(".tools", "raylib"))
	if tools["raylib.dll"] != wantTools["raylib.dll"] || tools["VERSION"] != "v0.61.0\nffi v0.7.0\n" {
		t.Errorf("after a raylib-go update, .tools/raylib/ holds %q", tools)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for key, value := range a {
		if other, found := b[key]; !found || other != value {
			return false
		}
	}
	return true
}

// TestBuildWindowsResources checks that a debug build carries the icon and
// the details without reporting them.
func TestBuildWindowsResources(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.0.0"}`)
	tp.addIcon(t, "rocks")
	if code := tp.c.build(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	if want := "[ok]   built games/rocks into build/rocks/rocks.exe\n\nbuild: 0 failed, 0 warning(s)\n"; tp.stdout.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}
	file, err := pe.NewFile(bytes.NewReader(tp.resources["golib_windows_amd64.syso"]))
	if err != nil {
		t.Fatal(err)
	}
	section, err := file.Section(".rsrc").Data()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(readResources(t, section)); got != 1+len(iconSizes)+1 {
		t.Errorf("%d resources, want the version, %d icons and their group", got, len(iconSizes))
	}
}

func TestBuildLinux(t *testing.T) {
	tp := newTestProject(t, "linux", "rocks")
	// Linux debug builds neither check nor mention game.json.
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks"}`)
	if code := tp.c.build(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, tp.stdout.String())
	}
	if want := "[ok]   built games/rocks into build/rocks/rocks\n\nbuild: 0 failed, 0 warning(s)\n"; tp.stdout.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}
	if len(tp.resources) != 0 {
		t.Errorf("the build saw .syso files: %v", tp.resources)
	}
	// Linux games load the system's libffi.
	tools := readFolder(t, tp.c.path(".tools", "raylib"))
	if len(tools) != 2 || tools["libraylib.so.6.0.0"] != "raylib for linux_amd64" {
		t.Errorf(".tools/raylib/ holds %q, want libraylib.so.6.0.0 and VERSION", tools)
	}
	if built := readFolder(t, tp.c.path("build", "rocks")); len(built) != 2 || built["libraylib.so.6.0.0"] == "" {
		t.Errorf("build/rocks/ holds %q, want the game and libraylib.so.6.0.0", built)
	}
}

func TestBuildFailures(t *testing.T) {
	tests := []struct {
		name, failing, gameInfo, want string
		change                        func(tp *testProject)
	}{
		{name: "failing build", failing: "build", want: "[fail] build failed for games/rocks (see the Go errors above)"},
		{name: "failing go list", failing: "list", want: "[fail] cannot find github.com/gen2brain/raylib-go/raylib and github.com/jupiterrider/ffi for games/rocks (run: golib setup)"},
		{name: "missing module", change: func(tp *testProject) { tp.modules = tp.modules[:2] }, want: "[fail] cannot find github.com/gen2brain/raylib-go/raylib and github.com/jupiterrider/ffi for games/rocks (run: golib setup)"},
		{name: "raylib-go not downloaded", change: func(tp *testProject) { tp.modules[1].Dir = "" }, want: "[fail] github.com/gen2brain/raylib-go/raylib v0.60.1 is not downloaded yet (run: golib setup)"},
		{name: "ffi not downloaded", change: func(tp *testProject) { tp.modules[2].Dir = "" }, want: "[fail] github.com/jupiterrider/ffi v0.7.0 is not downloaded yet (run: golib setup)"},
		{name: "bad game.json", gameInfo: `{"version": "one"}`, want: `[fail] games/rocks/game.json: "version" is "one": write major.minor.patch, such as "1.0.0" or "1.2.0-beta"`},
		{name: "unknown processor", change: func(tp *testProject) { tp.c.goarch = "386" }, want: `[fail] cannot make the Windows resources of games/rocks: GoLib can't make Windows resources for "386" processors: use amd64 or arm64`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tp := newTestProject(t, "windows", "rocks")
			tp.failing = tt.failing
			if tt.change != nil {
				tt.change(tp)
			}
			if tt.gameInfo != "" {
				writeFile(t, tp.c.path("games", "rocks", gameInfoFile), tt.gameInfo)
			}
			if code := tp.c.build(nil); code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			if want := tt.want + "\n\nbuild: 1 failed, 0 warning(s)\n"; tp.stdout.String() != want {
				t.Errorf("output:\n%s\nwant:\n%s", tp.stdout.String(), want)
			}
			if sysos, _ := filepath.Glob(tp.c.path("games", "rocks", "*.syso")); len(sysos) > 0 {
				t.Errorf("left behind in the game's folder: %v", sysos)
			}
		})
	}

	// Without libffi in the ffi module, Linux builds still work.
	tp := newTestProject(t, "linux", "rocks")
	tp.modules[2].Dir = ""
	if code := tp.c.build(nil); code != 0 {
		t.Errorf("Linux build without the ffi module's files: exit code %d, output:\n%s", code, tp.stdout.String())
	}
}

func TestRun(t *testing.T) {
	t.Setenv("GOLIB_SHOT_FRAMES", "5")
	tp := newTestProject(t, "windows", "rocks")
	if code := tp.c.run(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	want := `[ok]   built games/rocks into build/rocks/rocks.exe
[info] running build/rocks/rocks.exe with games/rocks/ as the working directory

run: rocks exited with code 0
`
	if tp.stdout.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}
	if len(tp.games) != 1 {
		t.Fatalf("%d games ran, want 1", len(tp.games))
	}
	game := tp.games[0]
	if game.exe != tp.c.path("build", "rocks", "rocks.exe") || game.dir != tp.c.path("games", "rocks") || game.timeout != 0 {
		t.Errorf("game run = %+v, want build/rocks/rocks.exe in games/rocks/, with no time limit", game)
	}
	if value := tp.c.lookupEnv(game.env, "GOLIB_SHOT_FRAMES"); value != "" {
		t.Errorf("the game got GOLIB_SHOT_FRAMES=%s from the user's environment", value)
	}

	tp = newTestProject(t, "windows", "rocks")
	tp.gameCode = 3
	if code := tp.c.run([]string{"rocks"}); code != 1 || !strings.HasSuffix(tp.stdout.String(), "\nrun: rocks exited with code 3\n") {
		t.Errorf("a game that exits with code 3: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	tp = newTestProject(t, "windows", "rocks")
	tp.gameFails = true
	if code := tp.c.run(nil); code != 1 || !strings.Contains(tp.stdout.String(), "[fail] cannot start build/rocks/rocks.exe: file not found\n\nrun: 1 failed") {
		t.Errorf("a game that doesn't start: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	tp = newTestProject(t, "windows", "rocks")
	tp.failing = "build"
	if code := tp.c.run(nil); code != 1 || len(tp.games) > 0 || !strings.HasSuffix(tp.stdout.String(), "\nrun: 1 failed, 0 warning(s)\n") {
		t.Errorf("a game that doesn't build: exit code %d, %d runs, output:\n%s", code, len(tp.games), tp.stdout.String())
	}
}

func TestRunLinux(t *testing.T) {
	t.Setenv("LD_LIBRARY_PATH", "/opt/lib")
	tp := newTestProject(t, "linux", "rocks")
	if code := tp.c.run(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, tp.stdout.String())
	}
	want := tp.c.path("build", "rocks") + string(os.PathListSeparator) + "/opt/lib"
	if got := tp.c.lookupEnv(tp.games[0].env, "LD_LIBRARY_PATH"); got != want {
		t.Errorf("LD_LIBRARY_PATH = %q, want %q", got, want)
	}
	if !strings.Contains(tp.stdout.String(), "[info] running build/rocks/rocks with games/rocks/ as the working directory\n") {
		t.Errorf("output:\n%s", tp.stdout.String())
	}
}

func TestRunDist(t *testing.T) {
	t.Setenv("GOLIB_SHOT_FRAMES", "5")
	tp := newTestProject(t, "windows", "rocks")
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.0.0", "author": "Ada"}`)
	if code := tp.c.run([]string{"--dist", "rocks"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	folder := tp.c.path("build", "rocks", "dist", "rocks")
	want := "[info] running build/rocks/dist/rocks/rocks.exe as a player would, from its own folder\n\nrun: rocks exited with code 0\n"
	if !strings.HasSuffix(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant it to end with:\n%s", tp.stdout.String(), want)
	}
	if len(tp.games) != 1 {
		t.Fatalf("%d games ran, want 1", len(tp.games))
	}
	game := tp.games[0]
	if game.exe != filepath.Join(folder, "rocks.exe") || game.dir != folder || game.timeout != 0 {
		t.Errorf("game run = %+v, want rocks.exe in %s, with no time limit", game, folder)
	}
	if value := tp.c.lookupEnv(game.env, "GOLIB_SHOT_FRAMES"); value != "" {
		t.Errorf("the game got GOLIB_SHOT_FRAMES=%s from the user's environment", value)
	}

	// A dist build finds its libraries next to itself, so it runs with the
	// player's own environment: pointing it at the debug build's libraries
	// would hide one missing from the folder to share.
	t.Setenv("LD_LIBRARY_PATH", "/opt/lib")
	tp = newTestProject(t, "linux", "rocks")
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.0.0", "author": "Ada"}`)
	if code := tp.c.run([]string{"--dist"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	if got := tp.c.lookupEnv(tp.games[0].env, "LD_LIBRARY_PATH"); got != "/opt/lib" {
		t.Errorf("LD_LIBRARY_PATH = %q, want the player's own /opt/lib", got)
	}

	// On macOS the executable runs from inside the app, as it does when
	// players open the app.
	tp = newTestProject(t, "darwin", "rocks")
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks"}`)
	if code := tp.c.run([]string{"--dist"}); code != 0 {
		t.Fatalf("macOS: exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	if want := tp.c.path("build", "rocks", "dist", "rocks", "Rocks.app", "Contents", "MacOS", "rocks"); len(tp.games) != 1 || tp.games[0].exe != want {
		t.Errorf("macOS: game runs = %+v, want %s", tp.games, want)
	}

	// A dist build that fails leaves no game running.
	tp = newTestProject(t, "windows", "rocks")
	tp.failing = "build"
	if code := tp.c.run([]string{"--dist"}); code != 1 || len(tp.games) > 0 {
		t.Errorf("a game that doesn't build: exit code %d, %d runs, output:\n%s", code, len(tp.games), tp.stdout.String())
	}
}

func TestRunOptionUsage(t *testing.T) {
	tests := []struct {
		options []string
		want    string
	}{
		{[]string{"-v"}, "unknown option for run: -v"},
		{[]string{"--dist=1"}, "unknown option for run: --dist=1"},
		{[]string{"rocks", "snake"}, "run takes at most one game name (got: rocks snake)"},
		{[]string{"--dist"}, "run needs a game name (games: rocks, snake)"},
	}
	for _, tt := range tests {
		tp := newTestProject(t, "windows", "rocks", "snake")
		if code := tp.c.run(tt.options); code != 2 {
			t.Errorf("run %q: exit code %d, want 2", tt.options, code)
		}
		if want := "golib: " + tt.want + "\nRun \"golib help\" for usage.\n"; tp.stderr.String() != want {
			t.Errorf("run %q: stderr %q, want %q", tt.options, tp.stderr.String(), want)
		}
		if len(tp.calls) > 0 || len(tp.games) > 0 {
			t.Errorf("run %q: go or the game ran after a usage mistake", tt.options)
		}
	}
}

func TestShot(t *testing.T) {
	t.Setenv("GOLIB_SHOT_INPUT", "Space@1")
	tp := newTestProject(t, "windows", "rocks", "snake")
	writeFile(t, tp.c.path("build", "rocks", "shots", "frame-000001.png"), "an old picture")
	if code := tp.c.shot([]string{"90", "rocks", "30", "--input", "Enter@1 Right@2-9", "030"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	want := `[ok]   built games/rocks into build/rocks/rocks.exe
[info] running rocks for 90 frame(s) in a hidden window, playing Enter@1 Right@2-9
[ok]   frame 30: build/rocks/shots/frame-000030.png
[ok]   frame 90: build/rocks/shots/frame-000090.png

shot: 0 failed, 0 warning(s)
`
	if tp.stdout.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}
	if len(tp.games) != 1 {
		t.Fatalf("%d games ran, want 1", len(tp.games))
	}
	game := tp.games[0]
	shots := tp.c.path("build", "rocks", "shots")
	for name, value := range map[string]string{
		"GOLIB_SHOT_DIR":    shots,
		"GOLIB_SHOT_FRAMES": "30,90",
		"GOLIB_SHOT_INPUT":  "Enter@1 Right@2-9",
	} {
		if got := tp.c.lookupEnv(game.env, name); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}
	if game.timeout != shotTimeout || game.dir != tp.c.path("games", "rocks") {
		t.Errorf("game run = %+v, want a time limit of %v, in games/rocks/", game, shotTimeout)
	}
	if files := readFolder(t, shots); len(files) != 2 {
		t.Errorf("build/rocks/shots/ holds %q, want only the new screenshots", files)
	}

	// The default frame, --input=, and no input from the user's environment.
	tp = newTestProject(t, "linux", "rocks")
	if code := tp.c.shot([]string{"--input="}); code != 0 {
		t.Fatalf("default frame: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	if want := "[info] running rocks for 60 frame(s) in a hidden window\n[ok]   frame 60: build/rocks/shots/frame-000060.png\n"; !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("default frame, output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}
	env := tp.games[0].env
	if tp.c.lookupEnv(env, "GOLIB_SHOT_FRAMES") != "60" || slices.ContainsFunc(env, func(entry string) bool { return strings.HasPrefix(entry, "GOLIB_SHOT_INPUT=") }) {
		t.Errorf("default frame, environment has %q", env)
	}
	if tp.c.lookupEnv(env, "LD_LIBRARY_PATH") == "" {
		t.Error("a Linux game got no LD_LIBRARY_PATH")
	}
}

func TestShotFailures(t *testing.T) {
	tests := []struct {
		name string
		set  func(tp *testProject)
		want string
	}{
		{"missing screenshot", func(tp *testProject) { tp.shotsTaken = 1 }, "[ok]   frame 1: build/rocks/shots/frame-000001.png\n[fail] frame 2: no screenshot was saved\n"},
		{"failing game", func(tp *testProject) { tp.gameCode = 2 }, "[fail] rocks exited with code 2 (see its output above)\n[ok]   frame 1"},
		{"game that never ends", func(tp *testProject) { tp.gameHangs = true; tp.shotsTaken = 0 }, "[fail] rocks didn't finish within 120 seconds and was stopped (does Update or Draw loop forever? A long run may need --timeout)\n[fail] frame 1: no screenshot was saved\n"},
		{"game that doesn't start", func(tp *testProject) { tp.gameFails = true }, "[fail] cannot start build/rocks/rocks.exe: file not found\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tp := newTestProject(t, "windows", "rocks")
			tt.set(tp)
			if code := tp.c.shot([]string{"2", "1"}); code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			if !strings.Contains(tp.stdout.String(), tt.want) {
				t.Errorf("output:\n%s\nwant it to contain:\n%s", tp.stdout.String(), tt.want)
			}
		})
	}
}

func TestShotUsage(t *testing.T) {
	tests := []struct {
		options []string
		want    string
	}{
		{[]string{""}, "shot got an empty argument"},
		{[]string{"--input"}, `shot --input needs input to play, for example: --input "Enter@1 Right@30-90"`},
		{[]string{"-v"}, "unknown option for shot: -v"},
		{[]string{"--frames=3"}, "unknown option for shot: --frames=3"},
		{[]string{"0"}, "frame numbers go from 1 to 999999 (got: 0)"},
		{[]string{"1234567"}, "frame numbers go from 1 to 999999 (got: 1234567)"},
		{[]string{"rocks", "snake"}, "shot takes at most one game name (got: rocks snake)"},
		{[]string{"60"}, "shot needs a game name (games: rocks, snake)"},
	}
	for _, tt := range tests {
		tp := newTestProject(t, "windows", "rocks", "snake")
		if code := tp.c.shot(tt.options); code != 2 {
			t.Errorf("shot %q: exit code %d, want 2", tt.options, code)
		}
		if want := "golib: " + tt.want + "\nRun \"golib help\" for usage.\n"; tp.stderr.String() != want {
			t.Errorf("shot %q: stderr %q, want %q", tt.options, tp.stderr.String(), want)
		}
		if len(tp.calls) > 0 || len(tp.games) > 0 {
			t.Errorf("shot %q: go or the game ran after a usage mistake", tt.options)
		}
	}
}

func TestTest(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks", "snake")
	writeFile(t, tp.c.path("framework", "go.mod"), "module golib\n")
	writeFile(t, tp.c.path("tools", "cli", "go.mod"), "module cli\n")
	t.Setenv("PATH", "user-path")
	if code := tp.c.test(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	want := `[ok]   framework: vet and tests passed
[ok]   games/rocks: vet and tests passed
[ok]   games/snake: vet and tests passed
[ok]   tools/cli: vet and tests passed

test: 0 failed, 0 warning(s)
`
	if tp.stdout.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}
	libraryPath := "PATH=" + tp.c.path(".tools", "raylib") + string(os.PathListSeparator) + tp.c.path(".tools", "native") + string(os.PathListSeparator) + tp.c.path(".tools", "llm") + string(os.PathListSeparator) + tp.c.path(".tools", "go", "bin") + string(os.PathListSeparator) + "user-path"
	var tests []goCall
	for _, call := range tp.calls {
		if call.args[0] == "test" {
			tests = append(tests, call)
		}
	}
	if len(tests) != 4 {
		t.Fatalf("go test ran %d times, want 4", len(tests))
	}
	for i, module := range []string{"framework", "games/rocks", "games/snake", "tools/cli"} {
		call := tests[i]
		if call.dir != tp.c.path(filepath.FromSlash(module)) || !slices.Equal(call.args, []string{"test", "./..."}) {
			t.Errorf("test %d = %+v, want go test ./... in %s", i, call, module)
		}
		wantEnv := []string{libraryPath}
		if module == "tools/cli" {
			wantEnv = nil
		}
		if !slices.Equal(call.env, wantEnv) {
			t.Errorf("%s: go test got %q, want %q", module, call.env, wantEnv)
		}
	}

	tp = newTestProject(t, "windows", "rocks")
	tp.failing = "vet"
	if code := tp.c.test(nil); code != 1 || !strings.HasPrefix(tp.stdout.String(), "[fail] games/rocks: go vet found problems (see above)\n") {
		t.Errorf("failing vet: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	tp = newTestProject(t, "windows", "rocks")
	tp.failing = "test"
	if code := tp.c.test(nil); code != 1 || !strings.HasPrefix(tp.stdout.String(), "[fail] games/rocks: tests failed (see above)\n") {
		t.Errorf("failing tests: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	tp = newTestProject(t, "windows", "rocks")
	tp.modules = nil
	if code := tp.c.test(nil); code != 1 || !strings.HasPrefix(tp.stdout.String(), "[fail] games/rocks: cannot find ") {
		t.Errorf("no raylib-go: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	tp = newTestProject(t, "windows")
	if code := tp.c.test(nil); code != 0 || tp.stdout.String() != "[warn] no Go modules to test\n\ntest: 0 failed, 1 warning(s)\n" {
		t.Errorf("no modules: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	// A game's name tests only that game.
	tp = newTestProject(t, "windows", "rocks", "snake")
	writeFile(t, tp.c.path("framework", "go.mod"), "module golib\n")
	if code := tp.c.test([]string{"Snake"}); code != 0 || tp.stdout.String() != "[ok]   games/snake: vet and tests passed\n\ntest: 0 failed, 0 warning(s)\n" {
		t.Errorf("test Snake: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	for _, call := range tp.calls {
		if call.args[0] != "list" && call.dir != tp.c.path("games", "snake") {
			t.Errorf("test Snake ran go %q in %s", call.args, call.dir)
		}
	}
	// --run runs only the tests it names, and shows their logs.
	tp = newTestProject(t, "windows", "rocks", "snake")
	if code := tp.c.test([]string{"--run", "TestJump", "snake"}); code != 0 {
		t.Fatalf("test --run TestJump snake: exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	for _, call := range tp.calls {
		if call.args[0] == "test" && !slices.Equal(call.args, []string{"test", "-v", "-run", "TestJump", "./..."}) {
			t.Errorf("test --run gave go %q", call.args)
		}
	}
	for _, tt := range []struct {
		options []string
		want    string
	}{
		{[]string{"--run"}, "golib: test --run needs the names of the tests to run, as a pattern, such as: golib test --run TestJump\n"},
		{[]string{"tetris"}, "golib: no game named \"tetris\" in games/ or examples/ (games: rocks, snake)\n"},
		{[]string{"rocks", "snake"}, "golib: test takes at most one game name (got: rocks snake)\n"},
	} {
		tp = newTestProject(t, "windows", "rocks", "snake")
		if code := tp.c.test(tt.options); code != 2 || tp.stderr.String() != tt.want+"Run \"golib help\" for usage.\n" {
			t.Errorf("test %q: exit code %d, stderr %q", tt.options, code, tp.stderr.String())
		}
	}
}

// On macOS the go command loses DYLD_LIBRARY_PATH (see testExec), so go test
// starts the test binaries of the framework and the games through
// /usr/bin/env, which gives it back to them. GoLib's own programs load no
// libraries and run as they are.
func TestTestOnMacOSGivesTestBinariesTheLibraries(t *testing.T) {
	tp := newTestProject(t, "darwin", "rocks")
	writeFile(t, tp.c.path("framework", "go.mod"), "module golib\n")
	writeFile(t, tp.c.path("tools", "cli", "go.mod"), "module cli\n")
	t.Setenv("DYLD_LIBRARY_PATH", "/opt/lib")
	if code := tp.c.test([]string{"--tags", "demo"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	libraryPath := "DYLD_LIBRARY_PATH=" + tp.c.path(".tools", "raylib") + string(os.PathListSeparator) + tp.c.path(".tools", "native") + string(os.PathListSeparator) + tp.c.path(".tools", "llm") + string(os.PathListSeparator) + "/opt/lib"
	want := map[string][]string{
		"framework":   {"test", "-tags=raylib_no_embed,ffi_no_embed,demo", "-exec", "/usr/bin/env " + libraryPath, "./..."},
		"games/rocks": {"test", "-tags=raylib_no_embed,ffi_no_embed,demo", "-exec", "/usr/bin/env " + libraryPath, "./..."},
		"tools/cli":   {"test", "-tags=raylib_no_embed,ffi_no_embed,demo", "./..."},
	}
	tested := 0
	for _, call := range tp.calls {
		if call.args[0] != "test" {
			continue
		}
		tested++
		module, _ := filepath.Rel(tp.c.path(), call.dir)
		if args := want[filepath.ToSlash(module)]; !slices.Equal(call.args, args) {
			t.Errorf("%s: go %q, want go %q", module, call.args, args)
		}
	}
	if tested != len(want) {
		t.Errorf("go test ran %d times, want %d", tested, len(want))
	}
}

func TestTestExecQuotesAPathWithSpaces(t *testing.T) {
	for _, tt := range []struct{ libraryPath, want string }{
		{"DYLD_LIBRARY_PATH=/Users/ana/golib/.tools/raylib", "/usr/bin/env DYLD_LIBRARY_PATH=/Users/ana/golib/.tools/raylib"},
		{"DYLD_LIBRARY_PATH=/Users/ana/my games/.tools/raylib", "/usr/bin/env 'DYLD_LIBRARY_PATH=/Users/ana/my games/.tools/raylib'"},
		{"DYLD_LIBRARY_PATH=/Users/ana/ana's games/.tools/raylib", `/usr/bin/env "DYLD_LIBRARY_PATH=/Users/ana/ana's games/.tools/raylib"`},
		// A quote inside a part without spaces isn't one to go test.
		{"DYLD_LIBRARY_PATH=/Users/ana/ana's/.tools/raylib", "/usr/bin/env DYLD_LIBRARY_PATH=/Users/ana/ana's/.tools/raylib"},
	} {
		got, err := testExec(tt.libraryPath)
		if err != nil || got != tt.want {
			t.Errorf("testExec(%q) = %q, %v, want %q", tt.libraryPath, got, err, tt.want)
		}
	}
	if _, err := testExec(`DYLD_LIBRARY_PATH=/Users/ana/"ana's" games/.tools/raylib`); err == nil {
		t.Error("a path with spaces and both kinds of quotes gave no error")
	}
}

// newTemplates gives tp's project a game template and a framework go.sum.
func newTemplates(t *testing.T, tp *testProject) {
	t.Helper()
	template := tp.c.path("tools", "template", "game")
	writeFile(t, filepath.Join(template, "go.mod.tmpl"), "module {{name}}\n\ngo {{go}}\n")
	writeFile(t, filepath.Join(template, "DESIGN.md.tmpl"), "# {{name}}\n\nStarted on {{date}}.\n")
	writeFile(t, filepath.Join(template, "notes.txt"), "not a template")
	writeFile(t, tp.c.path("framework", "go.sum"), "checksums\n")
}

func TestNewGame(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	newTemplates(t, tp)
	if code := tp.c.newGame([]string{"space-rocks_2"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	want := `[ok]   created games/space-rocks_2/ from tools/template/game/
[info] games/space-rocks_2/ stays out of GoLib's repository, as all of games/ does: to keep its history, give it a git repository of its own (git init in its folder)
[info] next: golib run space-rocks_2, and describe the game in games/space-rocks_2/DESIGN.md

new: 0 failed, 0 warning(s)
`
	if tp.stdout.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}
	dir := tp.c.path("games", "space-rocks_2")
	files := readFolder(t, dir)
	wantFiles := map[string]string{
		"go.mod":    "module space-rocks_2\n\ngo 1.27.1\n",
		"DESIGN.md": "# space-rocks_2\n\nStarted on " + time.Now().Format("2006-01-02") + ".\n",
		"go.sum":    "checksums\n",
	}
	if !mapsEqual(files, wantFiles) {
		t.Errorf("games/space-rocks_2/ holds %q, want %q", files, wantFiles)
	}
	if len(tp.calls) != 1 || tp.calls[0].dir != dir || !slices.Equal(tp.calls[0].args, []string{"mod", "tidy"}) {
		t.Errorf("go calls = %+v, want go mod tidy in the new folder", tp.calls)
	}

	// --example makes one of GoLib's examples, in examples/.
	tp = newTestProject(t, "windows")
	newTemplates(t, tp)
	if code := tp.c.newGame([]string{"--example", "orbits"}); code != 0 {
		t.Fatalf("an example: exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	want = `[ok]   created examples/orbits/ from tools/template/game/
[info] next: golib run orbits, and describe the game in examples/orbits/DESIGN.md

new: 0 failed, 0 warning(s)
`
	if tp.stdout.String() != want {
		t.Errorf("an example, output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}
	if !isFile(tp.c.path("examples", "orbits", "go.mod")) {
		t.Error("an example left no examples/orbits/go.mod behind")
	}

	tp = newTestProject(t, "windows")
	newTemplates(t, tp)
	tp.failing = "mod"
	if code := tp.c.newGame([]string{"rocks"}); code != 1 {
		t.Errorf("failing go mod tidy: exit code %d, want 1", code)
	}
	if want := "[fail] go mod tidy failed for games/rocks (see the Go errors above); the folder was deleted, so new can run again\n"; !strings.HasPrefix(tp.stdout.String(), want) {
		t.Errorf("failing go mod tidy, output:\n%s", tp.stdout.String())
	}
	if _, err := os.Stat(tp.c.path("games", "rocks")); err == nil {
		t.Error("failing go mod tidy left games/rocks/ behind")
	}

	tp = newTestProject(t, "windows")
	if code := tp.c.newGame([]string{"rocks"}); code != 1 || !strings.HasPrefix(tp.stdout.String(), "[fail] cannot create games/rocks/: tools/template/game/ has no *.tmpl files\n") {
		t.Errorf("no templates: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	if _, err := os.Stat(tp.c.path("games", "rocks")); err == nil {
		t.Error("a failed new left games/rocks/ behind")
	}
}

func TestNewGameUsage(t *testing.T) {
	invalid := func(name string) string {
		return `invalid game name "` + name + `": use 1 to 32 lowercase letters, digits, - and _, starting with a letter`
	}
	tests := []struct {
		options []string
		want    string
	}{
		{nil, "new needs one game name, for example: golib new moonshot"},
		{[]string{"a", "b"}, "new needs one game name, for example: golib new moonshot"},
		{[]string{"Rocks"}, invalid("Rocks")},
		{[]string{"1up"}, invalid("1up")},
		{[]string{"space rocks"}, invalid("space rocks")},
		{[]string{""}, invalid("")},
		{[]string{strings.Repeat("a", 33)}, invalid(strings.Repeat("a", 33))},
		{[]string{"_"}, invalid("_")},
		{[]string{"_1up"}, invalid("_1up")},
		{[]string{"__rocks"}, invalid("__rocks")},
		{[]string{"golib"}, `the game name "golib" is reserved: pick another one`},
		{[]string{"com1"}, `the game name "com1" is reserved: pick another one`},
		{[]string{"rocks"}, "games/rocks already exists: pick another name, or delete that folder first"},
		{[]string{"--example", "rocks"}, "games/rocks already exists: pick another name, or delete that folder first"},
		{[]string{"tetris"}, "examples/tetris already exists: pick another name, or delete that folder first"},
		{[]string{"--private", "pong"}, "unknown option for new: --private"},
	}
	for _, tt := range tests {
		tp := newTestProject(t, "windows", "rocks")
		newTemplates(t, tp)
		writeFile(t, tp.c.path("examples", "tetris", "go.mod"), "module tetris\n")
		if code := tp.c.newGame(tt.options); code != 2 {
			t.Errorf("new %q: exit code %d, want 2", tt.options, code)
		}
		if want := "golib: " + tt.want + "\nRun \"golib help\" for usage.\n"; tp.stderr.String() != want {
			t.Errorf("new %q: stderr %q, want %q", tt.options, tp.stderr.String(), want)
		}
	}
	// 32 characters is the longest name.
	tp := newTestProject(t, "windows")
	newTemplates(t, tp)
	if code := tp.c.newGame([]string{strings.Repeat("a", 32)}); code != 0 {
		t.Errorf("a 32-character name: exit code %d, stderr %q", code, tp.stderr.String())
	}
}

func TestLibraryPath(t *testing.T) {
	sep := string(os.PathListSeparator)
	for _, tt := range []struct {
		goos string
		env  []string
		want string
	}{
		{"windows", []string{"Path=a", "OTHER=b"}, "PATH=dir" + sep + "a"},
		{"windows", nil, "PATH=dir"},
		{"linux", []string{"LD_LIBRARY_PATH=a", "LD_LIBRARY_PATH=b"}, "LD_LIBRARY_PATH=dir" + sep + "b"},
		{"linux", []string{"ld_library_path=a"}, "LD_LIBRARY_PATH=dir"},
		{"darwin", []string{"DYLD_LIBRARY_PATH="}, "DYLD_LIBRARY_PATH=dir"},
	} {
		p := &project{goos: tt.goos}
		if got := p.libraryPath("dir", tt.env); got != tt.want {
			t.Errorf("%s, %q: libraryPath = %q, want %q", tt.goos, tt.env, got, tt.want)
		}
	}
}

// TestHelperGame is a stand-in game for TestWaitForGame, which runs the test
// binary itself.
func TestHelperGame(t *testing.T) {
	switch os.Getenv("GOLIB_TEST_GAME") {
	case "exit3":
		os.Exit(3)
	case "exit-1":
		os.Exit(-1)
	case "hang":
		time.Sleep(time.Minute)
		os.Exit(0)
	}
}

func TestWaitForGame(t *testing.T) {
	game := func(behavior string) *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperGame$")
		cmd.Env = append(os.Environ(), "GOLIB_TEST_GAME="+behavior)
		return cmd
	}
	if code, timedOut, err := waitForGame(game("exit3"), 0); code != 3 || timedOut || err != nil {
		t.Errorf("a game that exits with code 3: %d, %v, %v", code, timedOut, err)
	}
	// Unix keeps the low 8 bits of an exit code.
	wantMinus1 := -1
	if runtime.GOOS != "windows" {
		wantMinus1 = 255
	}
	if code, _, err := waitForGame(game("exit-1"), 0); code != wantMinus1 || err != nil {
		t.Errorf("a game that exits with code -1: %d, %v; want %d", code, err, wantMinus1)
	}
	start := time.Now()
	if code, timedOut, err := waitForGame(game("hang"), 200*time.Millisecond); code != 0 || !timedOut || err != nil {
		t.Errorf("a game that never ends: %d, %v, %v; want it stopped", code, timedOut, err)
	}
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Errorf("stopping the game took %v", elapsed)
	}
	if _, _, err := waitForGame(exec.Command(filepath.Join(t.TempDir(), "missing.exe")), 0); err == nil {
		t.Error("a missing executable: no error")
	}
}

func TestSetup(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	writeFile(t, tp.c.path("framework", "go.mod"), "module golib\n")
	writeFile(t, tp.c.path("tools", "cli", "go.mod"), "module cli\n")
	if code := tp.c.setup([]string{"--warnings=2"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	want := `[ok]   framework: modules downloaded, raylib library for raylib-go v0.60.1 in .tools/raylib/
[ok]   games/rocks: modules downloaded, raylib library for raylib-go v0.60.1 in .tools/raylib/
[ok]   GoLib's native library native-2, for rigid bodies, downloaded into .tools/native/
[ok]   JoltPhysics.js 1.1.0, for rigid bodies in web builds, downloaded into .tools/jolt/
[ok]   GoLib's library for language models llm-3 downloaded into .tools/llm/

setup: 0 failed, 2 warning(s)
Setup complete.
`
	if tp.stdout.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}
	var downloads []string
	for _, call := range tp.calls {
		if slices.Equal(call.args, []string{"mod", "download"}) {
			downloads = append(downloads, tp.c.shown(call.dir))
		}
	}
	if !slices.Equal(downloads, []string{"framework", "games/rocks"}) {
		t.Errorf("go mod download ran in %q, want the framework and the game", downloads)
	}
	if tools := readFolder(t, tp.c.path(".tools", "raylib")); tools["VERSION"] != "v0.60.1\nffi v0.7.0\n" {
		t.Errorf(".tools/raylib/ holds %q", tools)
	}
	if native := readFolder(t, tp.c.path(".tools", "native")); native["golibnative.dll"] != "golibnative for windows/amd64" || len(native) != 1 {
		t.Errorf(".tools/native/ holds %q", native)
	}
	if llm := readFolder(t, tp.c.path(".tools", "llm")); llm["golibllm.dll"] != "golibllm for windows/amd64" || llm["ggml-cpu-haswell.dll"] != "a backend" {
		t.Errorf(".tools/llm/ holds %q", llm)
	}
	if jolt := readFolder(t, tp.c.path(".tools", "jolt")); len(jolt) != 2 || jolt["jolt-physics.wasm.js"] != "JoltPhysics.js's jolt-physics.wasm.js" {
		t.Errorf(".tools/jolt/ holds %q", jolt)
	}

	// Run again, setup downloads nothing it already has.
	tp.downloads = nil
	tp.stdout.Reset()
	if code := tp.c.setup(nil); code != 0 || len(tp.downloads) != 0 || !strings.Contains(tp.stdout.String(), "[ok]   JoltPhysics.js 1.1.0, for rigid bodies in web builds, in .tools/jolt/\n") {
		t.Errorf("setup again: exit code %d, downloaded %q, output:\n%s", code, tp.downloads, tp.stdout.String())
	}

	tp = newTestProject(t, "windows", "rocks", "snake")
	tp.failing = "mod"
	if code := tp.c.setup(nil); code != 1 {
		t.Errorf("failing downloads: exit code %d, want 1", code)
	}
	want = `[fail] could not download the Go modules for games/rocks (see the errors above)
[fail] could not download the Go modules for games/snake (see the errors above)
[ok]   GoLib's native library native-2, for rigid bodies, downloaded into .tools/native/
[ok]   JoltPhysics.js 1.1.0, for rigid bodies in web builds, downloaded into .tools/jolt/
[ok]   GoLib's library for language models llm-3 downloaded into .tools/llm/

setup: 2 failed, 0 warning(s)
Setup incomplete. Fix the [fail] items above, then run setup again.
`
	if tp.stdout.String() != want {
		t.Errorf("failing downloads, output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}

	tp = newTestProject(t, "windows", "rocks")
	tp.modules[1].Dir = ""
	if code := tp.c.setup(nil); code != 1 || !strings.HasPrefix(tp.stdout.String(), "[fail] games/rocks: github.com/gen2brain/raylib-go/raylib v0.60.1 is not downloaded yet") {
		t.Errorf("raylib-go missing: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	tp = newTestProject(t, "windows")
	if code := tp.c.setup([]string{"--warnings=0"}); code != 0 || !strings.HasPrefix(tp.stdout.String(), "[info] no Go modules yet: nothing more to download\n") {
		t.Errorf("no modules: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	for _, options := range [][]string{{"--all"}, {"--warnings=-1"}, {"--warnings=x"}, {"--warnings"}} {
		tp := newTestProject(t, "windows")
		if code := tp.c.setup(options); code != 2 || !strings.HasPrefix(tp.stderr.String(), "golib: setup takes no options (got: ") {
			t.Errorf("setup %q: exit code %d, stderr %q", options, code, tp.stderr.String())
		}
	}
}

func TestShortInput(t *testing.T) {
	if got := shortInput("Enter@1  Right@2-9"); got != "Enter@1 Right@2-9" {
		t.Errorf("short script: %q", got)
	}
	long := strings.Repeat("Right@10 ", 30)
	want := strings.Repeat("Right@10 ", 11) + "... (30 events)"
	if got := shortInput(long); got != want {
		t.Errorf("long script: %q, want %q", got, want)
	}
}

// TestShotSaveAndScale checks shot --save, which gives a game data to start
// from, and shot --scale, which enlarges the screenshots.
func TestShotSaveAndScale(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	state := tp.c.path("build", "rocks", "level8.json")
	writeFile(t, state, `{"progress": {"Level": 8}}`)
	if code := tp.c.shot([]string{"--save", state, "--scale=3"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	if want := "[info] running rocks for 60 frame(s) in a hidden window, starting with the data in build/rocks/level8.json, enlarged 3 times\n"; !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant a line:\n%s", tp.stdout.String(), want)
	}
	if len(tp.games) != 1 {
		t.Fatalf("%d games ran, want 1", len(tp.games))
	}
	env := tp.games[0].env
	if got := tp.c.lookupEnv(env, "GOLIB_SHOT_SAVE"); got != state {
		t.Errorf("GOLIB_SHOT_SAVE = %q, want the file's whole path %q", got, state)
	}
	if got := tp.c.lookupEnv(env, "GOLIB_SHOT_SCALE"); got != "3" {
		t.Errorf("GOLIB_SHOT_SCALE = %q, want %q", got, "3")
	}

	// Without the options, a game gets neither variable.
	tp = newTestProject(t, "windows", "rocks")
	if code := tp.c.shot(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	env = tp.games[0].env
	if tp.c.lookupEnv(env, "GOLIB_SHOT_SAVE") != "" || tp.c.lookupEnv(env, "GOLIB_SHOT_SCALE") != "" {
		t.Errorf("a plain shot passed %q", env)
	}

	// A file that isn't there fails before the game runs.
	tp = newTestProject(t, "windows", "rocks")
	missing := tp.c.path("build", "rocks", "no-such-file.json")
	if code := tp.c.shot([]string{"--save", missing}); code != 1 {
		t.Errorf("a missing file: exit code %d, want 1", code)
	}
	if want := "[fail] shot --save: there is no file build/rocks/no-such-file.json"; !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("a missing file, output:\n%s\nwant a line starting with:\n%s", tp.stdout.String(), want)
	}
	if len(tp.games) > 0 {
		t.Error("the game ran although --save named a file that isn't there")
	}
}

func TestShotSaveAndScaleUsage(t *testing.T) {
	tests := []struct {
		options []string
		want    string
	}{
		{[]string{"--save"}, "shot --save needs a JSON file"},
		{[]string{"--save="}, "shot --save needs a JSON file"},
		{[]string{"--scale"}, "shot --scale needs a whole number from 1 to 8"},
		{[]string{"--scale", "0"}, "shot --scale takes a whole number from 1 to 8"},
		{[]string{"--scale", "9"}, "shot --scale takes a whole number from 1 to 8"},
		{[]string{"--scale=three"}, "shot --scale takes a whole number from 1 to 8"},
		{[]string{"--scaled=2"}, "unknown option for shot: --scaled=2"},
	}
	for _, tt := range tests {
		tp := newTestProject(t, "windows", "rocks")
		if code := tp.c.shot(tt.options); code != 2 {
			t.Errorf("shot %q: exit code %d, want 2", tt.options, code)
		}
		if !strings.Contains(tp.stderr.String(), tt.want) {
			t.Errorf("shot %q: stderr %q, want it to mention %q", tt.options, tp.stderr.String(), tt.want)
		}
		if len(tp.games) > 0 {
			t.Errorf("shot %q: the game ran after a usage mistake", tt.options)
		}
	}
}

// TestGameVersionInEveryBuild checks that every build golib makes gives
// golib.GameVersion the version from game.json, and that a game without one,
// or with a game.json that has a mistake, gets none.
func TestGameVersionInEveryBuild(t *testing.T) {
	const flag = "-X golib.gameVersion=1.2.0-beta"
	for _, goos := range []string{"windows", "linux"} {
		for _, tt := range []struct {
			name string
			do   func(c *cli) int
		}{
			{"build", func(c *cli) int { return c.build(nil) }},
			{"run", func(c *cli) int { return c.run(nil) }},
			{"shot", func(c *cli) int { return c.shot(nil) }},
			{"run --dist", func(c *cli) int { return c.run([]string{"--dist"}) }},
			{"dist", func(c *cli) int { return c.dist(nil) }},
			{"dist --web", func(c *cli) int { return c.dist([]string{"--web"}) }},
			{"web build", func(c *cli) int {
				if c.buildWeb("rocks") == "" {
					return 1
				}
				return 0
			}},
			{"test", func(c *cli) int { return c.test([]string{"rocks"}) }},
		} {
			t.Run(goos+" "+tt.name, func(t *testing.T) {
				tp := newTestProject(t, goos, "rocks")
				writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.2.0-beta"}`)
				writeFile(t, tp.c.path(".tools", "go", "lib", "wasm", wasmExecFile), "// Go's own loader\n")
				writeFile(t, tp.c.path("framework", "internal", "device", "web.js"), "// the web backend\n")
				if code := tt.do(tp.c); code != 0 {
					t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
				}
				linked := 0
				for _, call := range tp.calls {
					if call.args[0] != "build" && call.args[0] != "test" {
						continue
					}
					linked++
					if !slices.ContainsFunc(call.args, func(arg string) bool {
						return strings.HasPrefix(arg, "-ldflags=") && strings.Contains(arg, flag)
					}) {
						t.Errorf("go %s got %q, want -ldflags with %s", call.args[0], call.args, flag)
					}
				}
				if linked == 0 {
					t.Error("no go build or go test ran")
				}
			})
		}
	}

	for name, content := range map[string]string{
		"no version": `{"title": "Rocks"}`,
		"a mistake":  `{"title": "Rocks", "version": "1.0.0", "author": "Ada\nLovelace"}`,
	} {
		t.Run(name, func(t *testing.T) {
			tp := newTestProject(t, "linux", "rocks")
			writeFile(t, tp.c.path("games", "rocks", gameInfoFile), content)
			tp.c.build(nil)
			tp.c.test([]string{"rocks"})
			for _, call := range tp.calls {
				if slices.ContainsFunc(call.args, func(arg string) bool { return strings.Contains(arg, "golib.gameVersion") }) {
					t.Errorf("go %s got %q, want no version", call.args[0], call.args)
				}
			}
		})
	}
}

// TestShotSheet checks shot --sheet, which joins the screenshots into contact
// sheets of twelve, shrunk and labeled.
func TestShotSheet(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	frames := []string{"rocks", "--sheet"}
	for frame := 1; frame <= 14; frame++ {
		frames = append(frames, strconv.Itoa(frame))
	}
	if code := tp.c.shot(frames); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	for _, want := range []string{
		"[ok]   sheet of frames 1 to 12: build/rocks/shots/sheet-1.png\n",
		"[ok]   sheet of frames 13 to 14: build/rocks/shots/sheet-2.png\n",
	} {
		if !strings.Contains(tp.stdout.String(), want) {
			t.Errorf("output:\n%s\nwant a line:\n%s", tp.stdout.String(), want)
		}
	}
	// The game's pictures are 1280 by 720: a cell is 640 by 360, with 4 between.
	sheet, err := loadPNG(tp.c.path("build", "rocks", "shots", "sheet-1.png"))
	if err != nil {
		t.Fatal(err)
	}
	if size := sheet.Bounds().Size(); size != image.Pt(3*640+2*4, 4*(360+21)+3*4) {
		t.Errorf("sheet-1.png is %v, want 3 cells by 4", size)
	}
	// The picture keeps its corner; the label's strip under it is black.
	if r, g, b, _ := sheet.At(0, 0).RGBA(); r>>8 != 200 || g>>8 != 100 || b>>8 != 50 {
		t.Errorf("the picture's corner is %d, %d, %d, want the screenshot's", r>>8, g>>8, b>>8)
	}
	if r, g, b, _ := sheet.At(600, 362).RGBA(); r != 0 || g != 0 || b != 0 {
		t.Errorf("the label's strip is %d, %d, %d, want black", r>>8, g>>8, b>>8)
	}
	if r, g, b, _ := sheet.At(600, 300).RGBA(); r>>8 != 200 || g>>8 != 100 || b>>8 != 50 {
		t.Errorf("a cell's pixel is %d, %d, %d, want the screenshot's 200, 100, 50", r>>8, g>>8, b>>8)
	}
	sheet, err = loadPNG(tp.c.path("build", "rocks", "shots", "sheet-2.png"))
	if err != nil {
		t.Fatal(err)
	}
	if size := sheet.Bounds().Size(); size != image.Pt(2*640+4, 360+21) {
		t.Errorf("sheet-2.png is %v, want 2 cells in a row", size)
	}

	// With no screenshot to join, it says so.
	tp = newTestProject(t, "windows", "rocks")
	tp.shotsTaken = 0
	if code := tp.c.shot([]string{"--sheet"}); code != 1 {
		t.Errorf("no screenshots: exit code %d, want 1", code)
	}
	if want := "[fail] sheet: there are no screenshots to put on one\n"; !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("no screenshots, output:\n%s\nwant a line:\n%s", tp.stdout.String(), want)
	}
}

// TestShotCrop checks shot --crop, which saves the same part of each
// screenshot enlarged, and the line that says a frame has the game's state.
func TestShotCrop(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	tp.shotState = true
	if code := tp.c.shot([]string{"rocks", "--crop", "100,50,240,100", "--scale=2"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	// The pictures are 1280 by 720 whatever --scale says, in this fake game: the
	// part is 480 by 200 of them at scale 2, enlarged twice to about 960 wide.
	if want := "[ok]   frame 60: build/rocks/shots/frame-000060.png, with the game's state in frame-000060.json\n"; !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant a line:\n%s", tp.stdout.String(), want)
	}
	if want := "[ok]   crop of frame 60, enlarged 2 times: build/rocks/shots/frame-000060-crop.png\n"; !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant a line:\n%s", tp.stdout.String(), want)
	}
	crop, err := loadPNG(tp.c.path("build", "rocks", "shots", "frame-000060-crop.png"))
	if err != nil {
		t.Fatal(err)
	}
	if size := crop.Bounds().Size(); size != image.Pt(960, 400) {
		t.Errorf("the crop is %v, want 960x400", size)
	}

	for _, bad := range []string{"1,2,3", "a,b,c,d", "0,0,0,10", "-1,0,10,10"} {
		tp := newTestProject(t, "windows", "rocks")
		if code := tp.c.shot([]string{"rocks", "--crop", bad}); code != 2 {
			t.Errorf("--crop %s: exit code %d, want 2", bad, code)
		}
	}
	tp = newTestProject(t, "windows", "rocks")
	if code := tp.c.shot([]string{"rocks", "--crop", "2000,0,10,10"}); code != 1 {
		t.Errorf("a crop outside the picture: exit code %d, want 1", code)
	}
}

// TestShotCompare checks shot --compare, which compares the desktop's
// screenshots with the web's, and shot --input @file.
func TestShotCompare(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	web := tp.c.path("build", "rocks", "shots-web")
	writeFile(t, filepath.Join(web, "frame-000060.png"), shotPicture())
	other := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	draw.Draw(other, other.Bounds(), image.NewUniform(color.RGBA{200, 100, 50, 255}), image.Point{}, draw.Src)
	draw.Draw(other, image.Rect(0, 0, 10, 10), image.NewUniform(color.RGBA{0, 0, 0, 255}), image.Point{}, draw.Src)
	if err := savePNG(filepath.Join(web, "frame-000090.png"), other); err != nil {
		t.Fatal(err)
	}
	script := tp.c.path("build", "rocks", "script.txt")
	writeFile(t, script, "Enter@1\nRight@10-20\n")
	if code := tp.c.shot([]string{"rocks", "60", "90", "120", "--compare", "--input", "@" + script}); code != 1 {
		t.Errorf("exit code %d, want 1 for the frame with nothing to compare with", code)
	}
	for _, want := range []string{
		"playing Enter@1 Right@10-20\n",
		"[ok]   frame 60: the same pixels as build/rocks/shots-web/frame-000060.png\n",
		"[warn] frame 90: 100 of 921600 pixels differ from build/rocks/shots-web/frame-000090.png (0.01%), in red in build/rocks/shots/frame-000090-diff.png\n",
		"[fail] compare: there is no build/rocks/shots-web/frame-000120.png to compare frame 120 with: take it first\n",
	} {
		if !strings.Contains(tp.stdout.String(), want) {
			t.Errorf("output:\n%s\nwant a line:\n%s", tp.stdout.String(), want)
		}
	}
	if !isFile(tp.c.path("build", "rocks", "shots", "frame-000090-diff.png")) || isFile(tp.c.path("build", "rocks", "shots", "frame-000060-diff.png")) {
		t.Error("want a diff picture for frame 90 only")
	}
	tp = newTestProject(t, "windows", "rocks")
	if code := tp.c.shot([]string{"rocks", "--input", "@no-such-file.txt"}); code != 2 {
		t.Errorf("a script file that isn't there: exit code %d, want 2", code)
	}
}

// TestShotOutAndTimeout checks shot --out, which saves in a folder of its own
// and leaves its other files there, and shot --timeout.
func TestShotOutAndTimeout(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	out := tp.c.path("build", "rocks", "qa", "menu")
	writeFile(t, filepath.Join(out, "notes.md"), "mine")
	writeFile(t, filepath.Join(out, "frame-000001.png"), "an old picture")
	if code := tp.c.shot([]string{"rocks", "30", "--out", out, "--timeout=600"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	if want := "[ok]   frame 30: build/rocks/qa/menu/frame-000030.png\n"; !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant a line:\n%s", tp.stdout.String(), want)
	}
	if got := tp.c.lookupEnv(tp.games[0].env, "GOLIB_SHOT_DIR"); got != out {
		t.Errorf("GOLIB_SHOT_DIR = %q, want %q", got, out)
	}
	if tp.games[0].timeout != 600*time.Second {
		t.Errorf("the game may run %v, want 10 minutes", tp.games[0].timeout)
	}
	if !isFile(filepath.Join(out, "notes.md")) || isFile(filepath.Join(out, "frame-000001.png")) {
		t.Error("--out's folder lost a file of its own, or kept an old screenshot")
	}
	for _, bad := range [][]string{{"--out", ""}, {"--timeout", "0"}, {"--timeout", "9999"}, {"--timeout", "soon"}} {
		tp := newTestProject(t, "windows", "rocks")
		if code := tp.c.shot(append([]string{"rocks"}, bad...)); code != 2 {
			t.Errorf("%q: exit code %d, want 2", bad, code)
		}
	}
}
