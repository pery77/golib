package main

import (
	"archive/zip"
	"bytes"
	"debug/pe"
	"errors"
	"image/png"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// readZip returns the names and contents of the entries in a zip file.
func readZip(t *testing.T, path string) (names []string, contents map[string]string) {
	t.Helper()
	archive, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	contents = map[string]string{}
	for _, file := range archive.File {
		names = append(names, file.Name)
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		reader.Close()
		if err != nil {
			t.Fatal(err)
		}
		contents[file.Name] = string(data)
	}
	return names, contents
}

func TestDistWindows(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.0.0", "author": "Ada"}`)
	tp.addIcon(t, "rocks")
	writeFile(t, tp.c.path("build", "rocks", "dist", "rocks.exe"), "from an earlier build")
	writeFile(t, tp.c.path("games", "rocks", "assets", attributionFile), "# Music by Ada\n")
	tp.embeds = []string{"all:assets"}

	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	zipFile := tp.c.path("build", "rocks", "dist", "rocks-1.0.0-windows-amd64.zip")
	stat, err := os.Stat(zipFile)
	if err != nil {
		t.Fatal(err)
	}
	want := `[ok]   games/rocks/game.json: the executable's details say "Rocks", version 1.0.0, by Ada
[ok]   games/rocks/icon.png (64 by 64 pixels): the game's icon, in 8 sizes from 16 to 256 pixels
[ok]   built games/rocks into build/rocks/dist/rocks/rocks.exe
[ok]   copied raylib.dll and libffi-8.dll next to it: the game loads them when it starts
[ok]   wrote THIRD-PARTY-LICENSES.txt next to it, with the licenses of Go 1.27.1, jfxr, github.com/ebitengine/purego v0.10.0, github.com/gen2brain/raylib-go/raylib v0.60.1, github.com/jupiterrider/ffi v0.7.0, raylib 6.0, libffi and assets/ATTRIBUTION.md
[ok]   zipped build/rocks/dist/rocks/ into build/rocks/dist/rocks-1.0.0-windows-amd64.zip (0.0 MB): share this file
[info] players unzip it and start rocks.exe, which needs the files next to it and writes nothing to their machine but what the game saves with golib.SaveData, and crash.txt if it crashes, in %AppData%\GoLib games\rocks

dist: 0 failed, 0 warning(s)
`
	if tp.stdout.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", tp.stdout.String(), want)
	}
	if stat.Size() == 0 {
		t.Error("the zip file is empty")
	}

	dir := tp.c.path("games", "rocks")
	const tags = "-tags=golib_dist,raylib_no_embed,ffi_no_embed"
	wantList := []string{"list", "-deps", tags, "-json=ImportPath,DepOnly,Module,EmbedPatterns", "."}
	wantBuild := []string{"build", "-trimpath", tags, "-ldflags=-s -w -X golib.saveName=rocks -H=windowsgui -X golib.gameVersion=1.0.0", "-o", tp.c.path("build", "rocks", "dist", "rocks", "rocks.exe"), "."}
	if len(tp.calls) != 2 || !slices.Equal(tp.calls[0].args, wantList) || !slices.Equal(tp.calls[1].args, wantBuild) {
		t.Errorf("go calls = %+v, want %q and %q", tp.calls, wantList, wantBuild)
	}
	for _, call := range tp.calls {
		if call.dir != dir {
			t.Errorf("go ran in %s, want the game's folder", call.dir)
		}
	}

	folder := tp.folder(t, "rocks")
	if len(folder) != 4 || folder["rocks.exe"] != "the game" || folder["raylib.dll"] != "raylib for win64_msvc16" || folder["libffi-8.dll"] != "libffi for windows/amd64" {
		t.Errorf("build/rocks/dist/rocks/ holds %q, want the game, raylib.dll, libffi-8.dll and %s", folder, noticesFile)
	}
	if entries, _ := os.ReadDir(tp.c.path("build", "rocks", "dist")); len(entries) != 2 {
		t.Errorf("build/rocks/dist/ holds %v, want the folder and the zip only", entries)
	}

	names, contents := readZip(t, zipFile)
	wantNames := []string{"rocks/", "rocks/" + noticesFile, "rocks/libffi-8.dll", "rocks/raylib.dll", "rocks/rocks.exe"}
	if !slices.Equal(names, wantNames) {
		t.Errorf("the zip holds %q, want %q", names, wantNames)
	}
	for name, content := range folder {
		if contents["rocks/"+name] != content {
			t.Errorf("rocks/%s in the zip differs from the file in the folder", name)
		}
	}

	notices := folder[noticesFile]
	rule := strings.Repeat("=", 78)
	for _, part := range []string{
		"Third-party licenses for Rocks\n\nRocks includes the software and files below, made by others.",
		"\nGo 1.27.1\nhttps://go.dev\nBuilt into rocks.exe: the Go runtime and standard library\n",
		"\n--- LICENSE ---\n\nGo's license\n",
		"\njfxr\nhttps://github.com/ttencate/jfxr\nBuilt into rocks.exe, in GoLib's framework: the synthesizer that makes sound effects from .jfxr files\n" + rule + "\n\n--- LICENSE-jfxr.txt ---\n\njfxr's license\n",
		"\ngithub.com/ebitengine/purego v0.10.0\nhttps://pkg.go.dev/github.com/ebitengine/purego@v0.10.0\nBuilt into rocks.exe\n",
		"\n--- LICENSE ---\n\npurego's license\n",
		"\n--- LICENSE ---\n\n  raylib-go's license, indented\n",
		"\n--- COPYRIGHT.txt ---\n\nffi's copyright\n\n--- LICENSE ---\n\nffi's license\n",
		"\nraylib 6.0\nhttps://www.raylib.com\nraylib.dll, next to rocks.exe, from github.com/gen2brain/raylib-go/raylib v0.60.1\n",
		"\n--- LICENSE ---\n\nraylib's license\n\n--- libraries inside raylib 6.0 ---\n\nraylib 6.0 contains the libraries below",
		"\nlibffi\nhttps://sourceware.org/libffi/\nlibffi-8.dll, next to rocks.exe, from github.com/jupiterrider/ffi v0.7.0\n",
		"\n--- LICENSE ---\n\nlibffi's license\n",
		"\n" + rule + "\nassets/ATTRIBUTION.md\nBuilt into rocks.exe: files in the game's assets folder that were not made for it\n" + rule + "\n\n--- ATTRIBUTION.md ---\n\n# Music by Ada\n",
	} {
		if !strings.Contains(notices, part) {
			t.Errorf("%s doesn't contain %q:\n%s", noticesFile, part, notices)
		}
	}
	if strings.Contains(notices, "golib") || strings.Contains(notices, "not a license") || strings.Contains(notices, "\r") {
		t.Errorf("%s lists GoLib, a README or carriage returns:\n%s", noticesFile, notices)
	}

	const syso = "golib_windows_amd64.syso"
	data, found := tp.resources[syso]
	if !found || len(tp.resources) != 1 {
		t.Fatalf("the build saw %d .syso files, want only %s", len(tp.resources), syso)
	}
	if _, err := os.Stat(filepath.Join(dir, syso)); err == nil {
		t.Errorf("%s is still in the game's folder after the build", syso)
	}
	file, err := pe.NewFile(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if file.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		t.Errorf("machine = %#x, want amd64", file.Machine)
	}
	section, err := file.Section(".rsrc").Data()
	if err != nil {
		t.Fatal(err)
	}
	if got := len(readResources(t, section)); got != 1+len(iconSizes)+1 {
		t.Errorf("%d resources, want the version, %d icons and their group", got, len(iconSizes))
	}
}

// TestDistBesideExecutable copies what game.json's "besideExecutable" lists
// next to the executable, and into the zip: a folder under its own name, and
// a file.
func TestDistBesideExecutable(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.0.0", "besideExecutable": ["assets/locale", "README.txt"]}`)
	writeFile(t, tp.c.path("games", "rocks", "assets", "locale", "en.txt"), "language = English\n")
	writeFile(t, tp.c.path("games", "rocks", "assets", "locale", "fonts", "note.txt"), "a folder inside\n")
	writeFile(t, tp.c.path("games", "rocks", "README.txt"), "How to play\n")
	tp.embeds = []string{"all:assets"}

	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	want := "[ok]   copied assets/locale and README.txt next to it, as game.json's \"besideExecutable\" asks: players see them there\n"
	if !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant it to contain:\n%s", tp.stdout.String(), want)
	}
	folder := tp.c.path("build", "rocks", "dist", "rocks")
	for name, content := range map[string]string{
		"locale/en.txt":         "language = English\n",
		"locale/fonts/note.txt": "a folder inside\n",
		"README.txt":            "How to play\n",
	} {
		if data, err := os.ReadFile(filepath.Join(folder, filepath.FromSlash(name))); err != nil || string(data) != content {
			t.Errorf("%s next to the executable: %q, %v; want %q", name, data, err, content)
		}
	}
	_, contents := readZip(t, tp.c.path("build", "rocks", "dist", "rocks-1.0.0-windows-amd64.zip"))
	if contents["rocks/locale/en.txt"] != "language = English\n" || contents["rocks/README.txt"] != "How to play\n" {
		t.Errorf("the zip lacks the copies: %q", slices.Collect(maps.Keys(contents)))
	}
}

func TestDistBesideExecutableFailures(t *testing.T) {
	for _, tt := range []struct{ name, beside, want string }{
		{"missing", `["assets/locale"]`, "[fail] games/rocks/assets/locale, which game.json's \"besideExecutable\" lists, isn't there: add it, or take it off the list\n"},
		{"taken name", `["docs/THIRD-PARTY-LICENSES.txt"]`, "[fail] docs/THIRD-PARTY-LICENSES.txt, from game.json's \"besideExecutable\", would replace the THIRD-PARTY-LICENSES.txt that dist puts next to the executable: rename it\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tp := newTestProject(t, "windows", "rocks")
			writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"besideExecutable": `+tt.beside+`}`)
			writeFile(t, tp.c.path("games", "rocks", "docs", "THIRD-PARTY-LICENSES.txt"), "mine\n")
			if code := tp.c.dist(nil); code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			if !strings.Contains(tp.stdout.String(), tt.want) {
				t.Errorf("output:\n%s\nwant it to contain:\n%s", tp.stdout.String(), tt.want)
			}
		})
	}
}

// TestDistLeaveOut leaves out of what "besideExecutable" copies what
// "leaveOut" gives the build's tags: a file, a pattern and a folder, and a
// whole entry of "besideExecutable", and copies everything without the tag.
func TestDistLeaveOut(t *testing.T) {
	gameJSON := `{
	"version": "1.0.0",
	"besideExecutable": ["assets/locale", "assets/roms", "README.txt"],
	"leaveOut": {
		"demo": ["assets/locale/en-full.txt", "assets/locale/*-full.txt", "assets/locale/extra", "assets/roms", "assets/typo"],
		"itch": ["README.txt"]
	}
}`
	files := map[string]string{
		"assets/locale/en.txt":           "English, demo\n",
		"assets/locale/en-full.txt":      "English, full game\n",
		"assets/locale/es-full.txt":      "Spanish, full game\n",
		"assets/locale/extra/notes.txt":  "notes\n",
		"assets/locale/fonts/readme.txt": "kept\n",
		"assets/roms/game.rom":           "a ROM\n",
		"README.txt":                     "How to play\n",
	}
	setUp := func(t *testing.T) *testProject {
		tp := newTestProject(t, "windows", "rocks")
		writeFile(t, tp.c.path("games", "rocks", gameInfoFile), gameJSON)
		for name, content := range files {
			writeFile(t, tp.c.path("games", "rocks", filepath.FromSlash(name)), content)
		}
		tp.embeds = []string{"all:assets"}
		return tp
	}
	copied := func(tp *testProject) []string {
		var names []string
		folder := tp.c.path("build", "rocks", "dist", "rocks")
		filepath.WalkDir(folder, func(name string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() {
				relative, _ := filepath.Rel(folder, name)
				if relative = filepath.ToSlash(relative); strings.Contains(relative, "/") || relative == "README.txt" {
					names = append(names, relative)
				}
			}
			return nil
		})
		slices.Sort(names)
		return names
	}

	t.Run("demo", func(t *testing.T) {
		tp := setUp(t)
		if code := tp.c.dist([]string{"--tags", "demo"}); code != 0 {
			t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
		}
		for _, want := range []string{
			"[ok]   copied assets/locale and README.txt next to it, as game.json's \"besideExecutable\" asks: players see them there\n",
			"[warn] game.json's \"leaveOut\" has assets/typo for the build tag demo, which matches nothing that \"besideExecutable\" copies: check the path\n",
			"[ok]   left out assets/locale/en-full.txt, assets/locale/es-full.txt, assets/locale/extra and assets/roms, as game.json's \"leaveOut\" asks for the build tag demo\n",
		} {
			if !strings.Contains(tp.stdout.String(), want) {
				t.Errorf("output:\n%s\nwant it to contain:\n%s", tp.stdout.String(), want)
			}
		}
		want := []string{"README.txt", "locale/en.txt", "locale/fonts/readme.txt"}
		if got := copied(tp); !slices.Equal(got, want) {
			t.Errorf("next to the executable: %q, want %q", got, want)
		}
		if _, err := os.Stat(tp.c.path("build", "rocks", "dist", "rocks", "roms")); err == nil {
			t.Error("roms/ is next to the executable, want it left out")
		}
	})

	t.Run("without the tag", func(t *testing.T) {
		tp := setUp(t)
		if code := tp.c.dist(nil); code != 0 {
			t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
		}
		if strings.Contains(tp.stdout.String(), "leaveOut") {
			t.Errorf("output:\n%s\nwant no word of \"leaveOut\"", tp.stdout.String())
		}
		want := []string{"README.txt", "locale/en-full.txt", "locale/en.txt", "locale/es-full.txt", "locale/extra/notes.txt", "locale/fonts/readme.txt", "roms/game.rom"}
		if got := copied(tp); !slices.Equal(got, want) {
			t.Errorf("next to the executable: %q, want %q", got, want)
		}
	})

	t.Run("two tags", func(t *testing.T) {
		tp := setUp(t)
		if code := tp.c.run([]string{"--dist", "--tags", "itch,demo"}); code != 0 {
			t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
		}
		for _, want := range []string{
			"[ok]   copied assets/locale next to it, as game.json's \"besideExecutable\" asks: players see them there\n",
			"[ok]   left out README.txt, as game.json's \"leaveOut\" asks for the build tag itch\n",
		} {
			if !strings.Contains(tp.stdout.String(), want) {
				t.Errorf("output:\n%s\nwant it to contain:\n%s", tp.stdout.String(), want)
			}
		}
		want := []string{"locale/en.txt", "locale/fonts/readme.txt"}
		if got := copied(tp); !slices.Equal(got, want) {
			t.Errorf("next to the executable: %q, want %q", got, want)
		}
	})
}

func TestDistWindowsWithoutGameInfoOrIcon(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	if code := tp.c.dist([]string{"rocks"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	want := `[info] games/rocks has no game.json, so the executable's details say "rocks", version 0.0.0: add one to set the title, version and author (see docs/tooling.md)
[info] games/rocks has no icon.png, so the game shows Windows' default icon: add a square PNG, ideally 256 by 256 pixels
[ok]   built games/rocks into build/rocks/dist/rocks/rocks.exe
`
	if !strings.HasPrefix(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant it to start with:\n%s", tp.stdout.String(), want)
	}
	if _, err := os.Stat(tp.c.path("build", "rocks", "dist", "rocks-0.0.0-windows-amd64.zip")); err != nil {
		t.Errorf("zip with version 0.0.0: %v", err)
	}
	if notices := tp.folder(t, "rocks")[noticesFile]; !strings.HasPrefix(notices, "Third-party licenses for rocks\n") {
		t.Errorf("%s starts:\n%s\nwant the folder name as the title", noticesFile, notices)
	}
	file, err := pe.NewFile(bytes.NewReader(tp.resources["golib_windows_amd64.syso"]))
	if err != nil {
		t.Fatal(err)
	}
	section, err := file.Section(".rsrc").Data()
	if err != nil {
		t.Fatal(err)
	}
	if resources := readResources(t, section); len(resources) != 1 || resources[0].kind != rtVersion {
		t.Errorf("resources = %v, want the version information only", resources)
	}
}

func TestDistWindowsOnARM(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	tp.c.goarch = "arm64"
	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	want := "[ok]   copied raylib.dll next to it: the game loads them when it starts\n" +
		"[warn] github.com/jupiterrider/ffi ships no libffi for windows/arm64, so the game stops as soon as it starts (see docs/roadmap.md)\n"
	if !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant it to contain:\n%s", tp.stdout.String(), want)
	}
	if folder := tp.folder(t, "rocks"); len(folder) != 3 || folder["raylib.dll"] != "raylib for winarm64_msvc16" {
		t.Errorf("build/rocks/dist/rocks/ holds %q, want the game, the ARM raylib.dll and %s", folder, noticesFile)
	}
	if _, found := tp.resources["golib_windows_arm64.syso"]; !found {
		t.Errorf("the build saw %v, want the arm64 resources", tp.resources)
	}
	if _, err := os.Stat(tp.c.path("build", "rocks", "dist", "rocks-0.0.0-windows-arm64.zip")); err != nil {
		t.Error(err)
	}
}

func TestDistLinux(t *testing.T) {
	tp := newTestProject(t, "linux", "rocks", "snake")
	if code := tp.c.dist([]string{"snake"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	want := `[ok]   built games/snake into build/snake/dist/snake/snake
[ok]   copied libraylib.so.6.0.0 next to it: the game loads them when it starts
[ok]   wrote THIRD-PARTY-LICENSES.txt next to it, with the licenses of Go 1.27.1, jfxr, github.com/ebitengine/purego v0.10.0, github.com/gen2brain/raylib-go/raylib v0.60.1, github.com/jupiterrider/ffi v0.7.0 and raylib 6.0
[ok]   zipped build/snake/dist/snake/ into build/snake/dist/snake-0.0.0-linux-amd64.zip (0.0 MB): share this file
[info] players unzip it and start snake, which needs the files next to it, and libX11.so.6, libGL.so.1 and libffi.so.8 from their system. What the game saves with golib.SaveData, and crash.txt if it crashes, goes in ~/.config/GoLib games/snake
`
	if !strings.HasPrefix(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant it to start with:\n%s", tp.stdout.String(), want)
	}
	wantBuild := []string{"build", "-trimpath", "-tags=golib_dist,raylib_no_embed,ffi_no_embed", "-ldflags=-s -w -X golib.saveName=snake -r $ORIGIN", "-o", tp.c.path("build", "snake", "dist", "snake", "snake"), "."}
	if builds := tp.builds(); len(builds) != 1 || !slices.Equal(builds[0], wantBuild) {
		t.Errorf("go builds = %q, want one: %q", builds, wantBuild)
	}
	if len(tp.resources) != 0 {
		t.Errorf("the build saw .syso files: %v", tp.resources)
	}
	if folder := tp.folder(t, "snake"); len(folder) != 3 || folder["libraylib.so.6.0.0"] != "raylib for linux_amd64" {
		t.Errorf("build/snake/dist/snake/ holds %q, want the game, libraylib.so.6.0.0 and %s", folder, noticesFile)
	}
	if info, err := os.Stat(tp.c.path("build", "snake", "dist", "snake", "libraylib.so.6.0.0")); err != nil || (os.PathSeparator == '/' && info.Mode().Perm() != 0o755) {
		t.Errorf("libraylib.so.6.0.0: %v, %v; want the archive's mode, 755", info, err)
	}

	// game.json and icon.png are checked, and said to be left out.
	tp = newTestProject(t, "linux", "rocks")
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "2.0.0"}`)
	tp.addIcon(t, "rocks")
	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("with game.json and icon.png: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	if want := "[info] only Windows and macOS builds carry the icon from icon.png and the details from game.json so far\n[ok]   built"; !strings.HasPrefix(tp.stdout.String(), want) {
		t.Errorf("with game.json and icon.png, output:\n%s\nwant it to start with:\n%s", tp.stdout.String(), want)
	}
	if _, err := os.Stat(tp.c.path("build", "rocks", "dist", "rocks-2.0.0-linux-amd64.zip")); err != nil {
		t.Error(err)
	}
}

func TestDistMacOS(t *testing.T) {
	tp := newTestProject(t, "darwin", "rocks")
	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	want := `[info] games/rocks has no game.json, so the executable's details say "rocks", version 0.0.0: add one to set the title, version and author (see docs/tooling.md)
[info] games/rocks has no icon.png, so the game shows macOS's default icon: add a square PNG, ideally 256 by 256 pixels
[ok]   built games/rocks into build/rocks/dist/rocks/rocks.app, universal: one app for Macs with Apple silicon and with Intel processors
[ok]   wrote THIRD-PARTY-LICENSES.txt next to it, with the licenses of Go 1.27.1, jfxr, github.com/ebitengine/purego v0.10.0, github.com/gen2brain/raylib-go/raylib v0.60.1, github.com/jupiterrider/ffi v0.7.0, raylib 6.0 and libffi
[ok]   zipped build/rocks/dist/rocks/ into build/rocks/dist/rocks-0.0.0-macos-universal.zip (0.0 MB): share this file
[info] players unzip it and open rocks.app, on a Mac with Apple silicon or an Intel processor, which runs its own copy of the game, without Rosetta. The app carries libraylib.6.0.0.dylib inside, and copies it into the player's ~/Library/Caches folder when it first starts, and loads libffi.8.dylib from Contents/Frameworks/. What the game saves with golib.SaveData, and crash.txt if it crashes, goes in ~/Library/Application Support/GoLib games/rocks. No Apple developer account signs the app, so the first time macOS stops it: players open it from System Settings, Privacy & Security, Open Anyway
`
	if !strings.HasPrefix(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant it to start with:\n%s", tp.stdout.String(), want)
	}
	// A build for each processor. raylib, universal, stays embedded: no
	// raylib_no_embed. libffi is loaded from the app's Frameworks folder.
	var builds []goCall
	for _, call := range tp.calls {
		if call.args[0] == "build" {
			builds = append(builds, call)
		}
	}
	if len(builds) != len(macArchs) {
		t.Fatalf("go builds = %+v, want one for each of %q", builds, macArchs)
	}
	for i, arch := range macArchs {
		wantBuild := []string{"build", "-trimpath", "-tags=golib_dist,ffi_no_embed", "-ldflags=-s -w -X golib.saveName=rocks -X github.com/jupiterrider/ffi.filename=@executable_path/../Frameworks/libffi.8.dylib", "-o", tp.c.path("build", "rocks", "dist", "rocks", "rocks-"+arch), "."}
		if wantEnv := []string{"GOOS=darwin", "GOARCH=" + arch}; !slices.Equal(builds[i].args, wantBuild) || !slices.Equal(builds[i].env, wantEnv) {
			t.Errorf("go build %d = %q with %q, want %q with %q", i, builds[i].args, builds[i].env, wantBuild, wantEnv)
		}
	}
	folder := tp.folder(t, "rocks")
	if len(folder) != 1 {
		t.Errorf("build/rocks/dist/rocks/ holds the files %q, want %s only, next to the app", folder, noticesFile)
	}
	for _, part := range []string{
		"\nraylib 6.0\nhttps://www.raylib.com\nBuilt into rocks, from github.com/gen2brain/raylib-go/raylib v0.60.1\n",
		"\nlibffi\nhttps://sourceware.org/libffi/\nrocks.app/Contents/Frameworks/libffi.8.dylib, from github.com/jupiterrider/ffi v0.7.0\n",
	} {
		if !strings.Contains(folder[noticesFile], part) {
			t.Errorf("%s doesn't contain %q", noticesFile, part)
		}
	}

	// The executable is in the app, universal, beside libffi, universal too.
	// The app has no icon without icon.png, and is signed after libffi.
	app := tp.c.path("build", "rocks", "dist", "rocks", "rocks.app")
	contents := readFolder(t, filepath.Join(app, "Contents"))
	if len(contents) != 1 || !strings.Contains(contents["Info.plist"], "<key>CFBundleExecutable</key>\n\t<string>rocks</string>") {
		t.Errorf("rocks.app/Contents/ holds %q, want Info.plist naming the executable", contents)
	}
	if strings.Contains(contents["Info.plist"], "CFBundleIconFile") {
		t.Error("Info.plist names an icon, but the game has no icon.png")
	}
	macOS := readFolder(t, filepath.Join(app, "Contents", "MacOS"))
	if got := machOContents(macOS["rocks"]); len(macOS) != 1 || len(got) != 2 || got["amd64"] != "the game, loading "+macLibffiPath || got["arm64"] != "the game, loading "+macLibffiPath {
		t.Errorf("rocks.app/Contents/MacOS/ holds %q, want the executable only, with a copy for amd64 and one for arm64", macOS)
	}
	frameworks := readFolder(t, filepath.Join(app, "Contents", "Frameworks"))
	if got := machOContents(frameworks[macLibffiName]); len(frameworks) != 1 || got["amd64"] != "libffi for darwin/amd64" || got["arm64"] != "libffi for darwin/arm64" {
		t.Errorf("rocks.app/Contents/Frameworks/ holds %q, want libffi.8.dylib only, joined from the ffi module's two", frameworks)
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "Resources")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("rocks.app/Contents/Resources/ exists without an icon.png: %v", err)
	}
	if want := []string{filepath.Join(app, "Contents", "Frameworks", macLibffiName), app}; !slices.Equal(tp.signed, want) {
		t.Errorf("signed %q, want %q", tp.signed, want)
	}
	if parts, _ := filepath.Glob(filepath.Join(tp.c.path("build", "rocks", "dist", "rocks"), "rocks-*")); len(parts) > 0 {
		t.Errorf("the builds for each processor were left behind: %q", parts)
	}
}

func TestDistMacOSApp(t *testing.T) {
	tp := newTestProject(t, "darwin", "_rocks")
	writeFile(t, tp.c.path("games", "_rocks", gameInfoFile), `{"title": "Rocks: in Space & more", "version": "1.2.3-beta", "copyright": "Copyright 2026 Ada"}`)
	tp.addIcon(t, "_rocks")
	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	for _, line := range []string{
		`[ok]   games/_rocks/game.json: the executable's details say "Rocks: in Space & more", version 1.2.3-beta`,
		"[ok]   games/_rocks/icon.png (64 by 64 pixels): the game's icon, in 7 sizes from 16 to 1024 pixels\n",
		"[ok]   built games/_rocks into build/_rocks/dist/_rocks/Rocks- in Space & more.app, universal: one app for Macs with Apple silicon and with Intel processors\n",
		"players unzip it and open Rocks- in Space & more.app,",
	} {
		if !strings.Contains(tp.stdout.String(), line) {
			t.Errorf("output:\n%s\nwant it to contain:\n%s", tp.stdout.String(), line)
		}
	}
	app := tp.c.path("build", "_rocks", "dist", "_rocks", "Rocks- in Space & more.app")
	plist, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range []string{
		"<key>CFBundleDisplayName</key>\n\t<string>Rocks: in Space &amp; more</string>",
		"<key>CFBundleExecutable</key>\n\t<string>_rocks</string>",
		"<key>CFBundleIconFile</key>\n\t<string>icon.icns</string>",
		"<key>CFBundleIdentifier</key>\n\t<string>golib.games.rocks</string>",
		"<key>CFBundleShortVersionString</key>\n\t<string>1.2.3</string>",
		"<key>CFBundleVersion</key>\n\t<string>1.2.3</string>",
		"<key>LSApplicationCategoryType</key>\n\t<string>public.app-category.games</string>",
		"<key>NSHighResolutionCapable</key>\n\t<true/>",
		"<key>NSHumanReadableCopyright</key>\n\t<string>Copyright 2026 Ada</string>",
	} {
		if !strings.Contains(string(plist), entry) {
			t.Errorf("Info.plist:\n%s\nwant it to contain:\n%s", plist, entry)
		}
	}
	icns, err := os.ReadFile(filepath.Join(app, "Contents", "Resources", "icon.icns"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(icns, []byte("icns")) {
		t.Errorf("icon.icns starts with %q, want icns", icns[:min(4, len(icns))])
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "MacOS", "_rocks")); err != nil {
		t.Error(err)
	}

	// An app that can't be signed is still made, with a warning.
	tp = newTestProject(t, "darwin", "rocks")
	tp.signError = errors.New("codesign: exit status 1")
	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("unsigned: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	if want := "[warn] could not sign rocks.app, so macOS may call it damaged once players download it: codesign: exit status 1\n"; !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("unsigned: output:\n%s\nwant a warning:\n%s", tp.stdout.String(), want)
	}
}

func TestMacIcon(t *testing.T) {
	icns := macIcon(checkerboard(64))
	if string(icns[:4]) != "icns" || int(be.Uint32(icns[4:])) != len(icns) {
		t.Fatalf("header %q, length %d; want icns and the file's length, %d", icns[:4], be.Uint32(icns[4:]), len(icns))
	}
	var kinds []string
	for rest := icns[8:]; len(rest) > 0; {
		if len(rest) < 8 {
			t.Fatalf("%d bytes left over after the images", len(rest))
		}
		kind, length := string(rest[:4]), int(be.Uint32(rest[4:]))
		if length < 8 || length > len(rest) {
			t.Fatalf("%s: length %d, with %d bytes left", kind, length, len(rest))
		}
		img, err := png.Decode(bytes.NewReader(rest[8:length]))
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		i := slices.IndexFunc(macIconImages, func(m struct {
			kind string
			size int
		}) bool {
			return m.kind == kind
		})
		if i < 0 {
			t.Fatalf("unknown image type %q", kind)
		}
		if size := macIconImages[i].size; img.Bounds().Dx() != size || img.Bounds().Dy() != size {
			t.Errorf("%s is %v, want %d by %d", kind, img.Bounds().Size(), size, size)
		}
		kinds = append(kinds, kind)
		rest = rest[length:]
	}
	if len(kinds) != len(macIconImages) {
		t.Errorf("icon.icns holds %q, want one image of each of the %d types", kinds, len(macIconImages))
	}
}

// TestDistFileName checks that game.json's "fileName" names what players
// get, the executable, its folder, the zip and the save folder, in place of
// the game's folder, which stays the name of everything in build/<game>/.
func TestDistFileName(t *testing.T) {
	tp := newTestProject(t, "windows", "_rocks")
	writeFile(t, tp.c.path("games", "_rocks", gameInfoFile), `{"title": "Rocks", "fileName": "RocksInSpace", "version": "1.0.0"}`)
	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	folder := tp.c.path("build", "_rocks", "dist", "RocksInSpace")
	build := tp.builds()
	if len(build) != 1 || !slices.Contains(build[0], "-ldflags=-s -w -X golib.saveName=RocksInSpace -H=windowsgui -X golib.gameVersion=1.0.0") || !slices.Contains(build[0], filepath.Join(folder, "RocksInSpace.exe")) {
		t.Errorf("go builds = %q, want RocksInSpace.exe in %s, saving in RocksInSpace", build, folder)
	}
	if _, err := os.Stat(tp.c.path("build", "_rocks", "dist", "RocksInSpace-1.0.0-windows-amd64.zip")); err != nil {
		t.Error(err)
	}
	for _, want := range []string{
		"[ok]   built games/_rocks into build/_rocks/dist/RocksInSpace/RocksInSpace.exe\n",
		`players unzip it and start RocksInSpace.exe, which needs the files next to it and writes nothing to their machine but what the game saves with golib.SaveData, and crash.txt if it crashes, in %AppData%\GoLib games\RocksInSpace`,
	} {
		if !strings.Contains(tp.stdout.String(), want) {
			t.Errorf("output:\n%s\nwant it to contain:\n%s", tp.stdout.String(), want)
		}
	}

	// run --dist starts it from that folder.
	if code := tp.c.run([]string{"--dist"}); code != 0 {
		t.Fatalf("run --dist: exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	if len(tp.games) != 1 || tp.games[0].exe != filepath.Join(folder, "RocksInSpace.exe") || tp.games[0].dir != folder {
		t.Errorf("run --dist: game runs = %+v, want RocksInSpace.exe in %s", tp.games, folder)
	}

	// On macOS the app keeps the title's name, and the executable inside it
	// and the identifier take the file name.
	tp = newTestProject(t, "darwin", "_rocks")
	writeFile(t, tp.c.path("games", "_rocks", gameInfoFile), `{"title": "Rocks", "fileName": "RocksInSpace"}`)
	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("macOS: exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	contents := tp.c.path("build", "_rocks", "dist", "RocksInSpace", "Rocks.app", "Contents")
	if _, err := os.Stat(filepath.Join(contents, "MacOS", "RocksInSpace")); err != nil {
		t.Errorf("macOS: %v", err)
	}
	plist, err := os.ReadFile(filepath.Join(contents, "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plist), "<string>golib.games.RocksInSpace</string>") {
		t.Errorf("macOS: Info.plist doesn't name the app golib.games.RocksInSpace:\n%s", plist)
	}
}

func TestAppNames(t *testing.T) {
	for _, tt := range []struct{ title, game, app, id string }{
		{"Rocks", "rocks", "Rocks.app", "golib.games.rocks"},
		{"Rocks/Stones: 2", "rocks-2", "Rocks-Stones- 2.app", "golib.games.rocks-2"},
		{"  .hidden", "_secret", "hidden.app", "golib.games.secret"},
		{"...", "__", "__.app", "golib.games.game"},
	} {
		if got := appName(tt.title, tt.game); got != tt.app {
			t.Errorf("appName(%q, %q) = %q, want %q", tt.title, tt.game, got, tt.app)
		}
		if got := bundleIdentifier(tt.game); got != tt.id {
			t.Errorf("bundleIdentifier(%q) = %q, want %q", tt.game, got, tt.id)
		}
	}
}

func TestDistRaylibWithoutNotices(t *testing.T) {
	tp := newTestProject(t, "linux", "rocks")
	libs := filepath.Join(tp.modules[1].Dir, "libs")
	if err := os.Rename(filepath.Join(libs, "raylib-6.0_linux_amd64.tar.gz"), filepath.Join(libs, "raylib-9.9_linux_amd64.tar.gz")); err != nil {
		t.Fatal(err)
	}
	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, tp.stdout.String())
	}
	want := "[warn] GoLib has no notices for the libraries inside raylib 9.9, so THIRD-PARTY-LICENSES.txt leaves them out: add tools/cli/notices/raylib-9.9.txt (see docs/tooling.md)\n"
	if !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant a warning:\n%s", tp.stdout.String(), want)
	}
	notices := tp.folder(t, "rocks")[noticesFile]
	if !strings.Contains(notices, "\nraylib 9.9\n") || strings.Contains(notices, "libraries inside raylib") {
		t.Errorf("%s:\n%s\nwant raylib 9.9 with its LICENSE only", noticesFile, notices)
	}
}

func TestDistWithoutJfxrLicense(t *testing.T) {
	tp := newTestProject(t, "linux", "rocks")
	if err := os.Remove(tp.c.path("framework", jfxrLicenseFile)); err != nil {
		t.Fatal(err)
	}
	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, tp.stdout.String())
	}
	want := "[warn] framework/LICENSE-jfxr.txt is missing: copy it back from GoLib, or add jfxr's license to THIRD-PARTY-LICENSES.txt by hand\n"
	if !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant a warning:\n%s", tp.stdout.String(), want)
	}
	if notices := tp.folder(t, "rocks")[noticesFile]; !strings.Contains(notices, "\njfxr\n") {
		t.Errorf("%s:\n%s\nwant jfxr's heading, to fill in by hand", noticesFile, notices)
	}
}

// TestJfxrLicenseForTheProject checks that the framework has the license dist
// copies for jfxr.
func TestJfxrLicenseForTheProject(t *testing.T) {
	framework := filepath.Join("..", "..", "framework")
	if _, err := os.Stat(filepath.Join(framework, "go.mod")); err != nil {
		t.Skip("not in a GoLib project:", err)
	}
	license, err := os.ReadFile(filepath.Join(framework, jfxrLicenseFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(license), "Copyright (c) 2014, Thomas ten Cate") {
		t.Errorf("framework/%s starts:\n%.80s\nwant jfxr's license", jfxrLicenseFile, license)
	}
}

// TestRaylibNoticesForTheProject fails when the framework moves to a raylib
// version that tools/cli/notices has no file for.
func TestRaylibNoticesForTheProject(t *testing.T) {
	goMod, err := os.ReadFile(filepath.Join("..", "..", "framework", "go.mod"))
	if err != nil {
		t.Skip("not in a GoLib project:", err)
	}
	var moduleVersion string
	for _, line := range strings.Split(string(goMod), "\n") {
		if fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require ")); len(fields) >= 2 && fields[0] == raylibModule {
			moduleVersion = fields[1]
		}
	}
	cache := os.Getenv("GOMODCACHE")
	if moduleVersion == "" || cache == "" {
		t.Skip("framework/go.mod names no raylib-go version, or GOMODCACHE is unset: run golib test")
	}
	archives, _ := filepath.Glob(filepath.Join(cache, "github.com", "gen2brain", "raylib-go", "raylib@"+moduleVersion, "libs", "raylib-*.tar.gz"))
	if len(archives) == 0 {
		t.Skipf("raylib-go %s isn't downloaded: run golib setup", moduleVersion)
	}
	for _, archive := range archives {
		version, _, _ := strings.Cut(strings.TrimPrefix(filepath.Base(archive), "raylib-"), "_")
		text, found := raylibNotice(version)
		if !found {
			t.Fatalf("raylib-go %s holds raylib %s, but tools/cli/notices/raylib-%s.txt doesn't exist: check which libraries in raylib's src/external/ ask for a notice, and write them there", moduleVersion, version, version)
		}
		for _, library := range []string{"cgltf", "tinyobj_loader_c", "vox_loader", "m3d", "par_shapes", "QOI", "QOA", "glad", "dirent"} {
			if !strings.Contains(text.text, "\n"+library+", ") {
				t.Errorf("tools/cli/notices/raylib-%s.txt has no section for %s", version, library)
			}
		}
	}
}

func TestDistModuleWithoutLicense(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	tp.modules = append(tp.modules, goModule{Path: "example.com/unlicensed", Version: "v1.0.0", Dir: t.TempDir()})
	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, tp.stdout.String())
	}
	want := "[warn] example.com/unlicensed has no license file in its folder: find its license and add its notice to THIRD-PARTY-LICENSES.txt by hand\n"
	if !strings.Contains(tp.stdout.String(), want) || !strings.HasSuffix(tp.stdout.String(), "dist: 0 failed, 1 warning(s)\n") {
		t.Errorf("output:\n%s\nwant a warning:\n%s", tp.stdout.String(), want)
	}
	if notices := tp.folder(t, "rocks")[noticesFile]; !strings.Contains(notices, "\nexample.com/unlicensed v1.0.0\n") {
		t.Errorf("%s doesn't name the module:\n%s", noticesFile, notices)
	}
}

func TestDistChecksAssets(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	writeFile(t, tp.c.path("games", "rocks", "assets", "music.xm"), "music")
	if code := tp.c.dist(nil); code != 1 {
		t.Errorf("assets without assets.go: exit code %d, want 1", code)
	}
	if want := "[fail] games/rocks/assets/ would be missing from the dist build: add games/rocks/assets.go, as the golib.EmbedAssets documentation shows\n"; !strings.HasPrefix(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant it to start with:\n%s", tp.stdout.String(), want)
	}
	if len(tp.builds()) > 0 {
		t.Error("go build ran for a game whose assets would be missing")
	}

	// A demo's assets_demo.go embeds parts of the folder (see
	// docs/tooling.md#build-tags).
	for _, patterns := range [][]string{{"assets"}, {"shaders/*.fs", "all:assets"}, {"all:assets/sprites", "assets/locale/??.txt"}} {
		tp := newTestProject(t, "windows", "rocks")
		writeFile(t, tp.c.path("games", "rocks", "assets", "music.xm"), "music")
		tp.embeds = patterns
		if code := tp.c.dist(nil); code != 0 || len(tp.builds()) != 1 {
			t.Errorf("embed patterns %q: exit code %d and %d builds, want 0 and 1; output:\n%s", patterns, code, len(tp.builds()), tp.stdout.String())
		}
	}

	tp = newTestProject(t, "windows", "rocks")
	writeFile(t, tp.c.path("games", "rocks", "assets", "music.xm"), "music")
	tp.embeds = []string{"shaders/*.fs", "assets.txt"}
	if code := tp.c.dist(nil); code != 1 {
		t.Errorf("embed patterns outside the assets folder: exit code %d, want 1", code)
	}

	// Only the game's own package counts.
	tp = newTestProject(t, "windows", "rocks")
	writeFile(t, tp.c.path("games", "rocks", "assets", "music.xm"), "music")
	tp.depEmbeds = []string{"assets"}
	if code := tp.c.dist(nil); code != 1 {
		t.Errorf("a dependency that embeds nothing: exit code %d, want 1", code)
	}
}

func TestDistFailures(t *testing.T) {
	tests := []struct {
		name, goos, goarch, gameInfo, icon, failing, want string
		noRaylib                                          bool
	}{
		{name: "failing go list", goos: "windows", failing: "list", want: "[fail] could not inspect games/rocks (see the Go errors above)"},
		{name: "bad game.json", goos: "windows", gameInfo: `{"version": "one"}`, want: `[fail] games/rocks/game.json: "version" is "one"`},
		{name: "bad game.json on Linux", goos: "linux", gameInfo: `{"version": "one"}`, want: `[fail] games/rocks/game.json: "version" is "one"`},
		{name: "bad icon.png", goos: "windows", icon: "not a png", want: "[fail] games/rocks/icon.png: not a PNG image"},
		{name: "bad icon.png on macOS", goos: "darwin", icon: "not a png", want: "[fail] games/rocks/icon.png: not a PNG image"},
		{name: "unknown processor", goos: "windows", goarch: "386", want: `[fail] cannot make the Windows resources of games/rocks: GoLib can't make Windows resources for "386" processors`},
		{name: "failing build", goos: "windows", failing: "build", want: "[fail] dist build failed for games/rocks (see the Go errors above)"},
		{name: "failing build on Linux", goos: "linux", failing: "build", want: "[fail] dist build failed for games/rocks (see the Go errors above)"},
		{name: "no raylib library", goos: "linux", noRaylib: true, want: "[fail] cannot find the libraries the game loads: github.com/gen2brain/raylib-go/raylib v0.60.1 has no single libs/raylib-*_linux_amd64.tar.gz (run: golib setup)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tp := newTestProject(t, tt.goos, "rocks")
			if tt.goarch != "" {
				tp.c.goarch = tt.goarch
			}
			if tt.gameInfo != "" {
				writeFile(t, tp.c.path("games", "rocks", gameInfoFile), tt.gameInfo)
			}
			if tt.icon != "" {
				writeFile(t, tp.c.path("games", "rocks", iconFile), tt.icon)
			}
			if tt.noRaylib {
				if err := os.RemoveAll(filepath.Join(tp.modules[1].Dir, "libs")); err != nil {
					t.Fatal(err)
				}
			}
			tp.failing = tt.failing
			if code := tp.c.dist(nil); code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			if !strings.Contains(tp.stdout.String(), "\n"+tt.want) && !strings.HasPrefix(tp.stdout.String(), tt.want) {
				t.Errorf("output:\n%s\nwant a line starting %q", tp.stdout.String(), tt.want)
			}
			if !strings.HasSuffix(tp.stdout.String(), "\ndist: 1 failed, 0 warning(s)\n") {
				t.Errorf("output:\n%s\nwant it to end with the summary of one failure", tp.stdout.String())
			}
			if tt.failing == "" && !tt.noRaylib && len(tp.builds()) > 0 {
				t.Error("go build ran after a failure")
			}
			sysos, _ := filepath.Glob(tp.c.path("games", "rocks", "*.syso"))
			if len(sysos) > 0 {
				t.Errorf("left behind in the game's folder: %v", sysos)
			}
			if zips, _ := filepath.Glob(tp.c.path("build", "rocks", "dist", "*.zip")); len(zips) > 0 {
				t.Errorf("a failed dist build made %v", zips)
			}
		})
	}
}

func TestDistUsage(t *testing.T) {
	tests := []struct {
		games   []string
		options []string
		want    string
	}{
		{nil, nil, "golib: there are no games in games/ yet (create one: golib new <name>)\n"},
		{[]string{"rocks", "snake"}, nil, "golib: dist needs a game name (games: rocks, snake)\n"},
		{[]string{"rocks", "snake"}, []string{"pong"}, `golib: no game named "pong" in games/ or examples/ (games: rocks, snake)` + "\n"},
		{[]string{"rocks"}, []string{"rocks", "snake"}, "golib: dist takes at most one game name (got: rocks snake)\n"},
	}
	for _, tt := range tests {
		tp := newTestProject(t, "windows", tt.games...)
		if code := tp.c.dist(tt.options); code != 2 {
			t.Errorf("games %v, options %q: exit code %d, want 2", tt.games, tt.options, code)
		}
		if want := tt.want + "Run \"golib help\" for usage.\n"; tp.stderr.String() != want || tp.stdout.Len() > 0 {
			t.Errorf("games %v, options %q: printed %q and %q, want %q on stderr only", tt.games, tt.options, tp.stdout.String(), tp.stderr.String(), want)
		}
		if len(tp.calls) > 0 {
			t.Errorf("games %v, options %q: go ran after a usage mistake", tt.games, tt.options)
		}
	}
}

func TestJoinWords(t *testing.T) {
	for _, tt := range []struct {
		words []string
		want  string
	}{
		{nil, ""},
		{[]string{"a"}, "a"},
		{[]string{"a", "b"}, "a and b"},
		{[]string{"a", "b", "c"}, "a, b and c"},
	} {
		if got := joinWords(tt.words); got != tt.want {
			t.Errorf("joinWords(%q) = %q, want %q", tt.words, got, tt.want)
		}
	}
}
