package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"debug/macho"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// testProject is a project in a temporary folder, with a fake Go toolchain
// and fake modules. Its go command and its games record their runs instead
// of running.
type testProject struct {
	c              *cli
	stdout, stderr bytes.Buffer
	calls          []goCall
	embeds         []string // the embed patterns of the game's main package
	depEmbeds      []string // the embed patterns of the other packages
	modules        []goModule
	failing        string // the go subcommand that fails, such as "build"
	// resources holds the .syso files that were next to main.go during the
	// last go build, by name.
	resources map[string][]byte

	games      []gameRun
	gameCode   int  // the exit code of every game
	gameHangs  bool // games run until they are stopped
	gameFails  bool // games don't start
	shotsTaken int  // how many of the requested screenshots games save; -1 for all
	shotState  bool // games save their state beside each screenshot, as golib.SetShotState makes them

	sounds map[string][]byte // the files games write under golib listen, as golib.Run does

	signed    []string // the macOS apps signed, by path
	signError error    // what signing an app returns

	rigidBodies    bool // the games built make worlds of rigid bodies
	languageModels bool // the games built load language models
	ffiRenamed     bool // the ffi module has no variable filename for -X to set

	noNativeActivity bool // the game built for Android doesn't draw through golib

	served    map[string]string // the files download finds, by URL
	downloads []string          // the URLs downloaded
}

// newTestProject returns a project that builds for goos on amd64 processors,
// with a game folder for each of games.
func newTestProject(t *testing.T, goos string, games ...string) *testProject {
	t.Helper()
	root := t.TempDir()
	for _, game := range games {
		writeFile(t, filepath.Join(root, "games", game, "go.mod"), "module "+game+"\n")
	}
	writeFile(t, filepath.Join(root, ".tools", "go", "VERSION"), "go1.27.1\ntime 2026-09-01\n")
	writeFile(t, filepath.Join(root, ".tools", "go", "LICENSE"), "Go's license\n")
	writeFile(t, filepath.Join(root, "framework", jfxrLicenseFile), "jfxr's license\n")

	// The modules a game is built from, with the files golib reads.
	cache := filepath.Join(root, ".tools", "gopath", "pkg", "mod")
	purego := goModule{Path: "github.com/ebitengine/purego", Version: "v0.10.0", Dir: filepath.Join(cache, "purego")}
	writeFile(t, filepath.Join(purego.Dir, "LICENSE"), "purego's license\r\n")
	raylib := goModule{Path: raylibModule, Version: "v0.60.1", Dir: filepath.Join(cache, "raylib")}
	writeFile(t, filepath.Join(raylib.Dir, "LICENSE"), "  raylib-go's license, indented\n\n")
	writeFile(t, filepath.Join(raylib.Dir, "libs", "LICENSE"), "raylib's license\n")
	for suffix, name := range map[string]string{
		"win64_msvc16":    "raylib.dll",
		"winarm64_msvc16": "raylib.dll",
		"linux_amd64":     "libraylib.so.6.0.0",
		"macos":           "libraylib.6.0.0.dylib",
	} {
		writeArchive(t, filepath.Join(raylib.Dir, "libs", "raylib-6.0_"+suffix+".tar.gz"), name, "raylib for "+suffix)
	}
	ffi := goModule{Path: ffiModule, Version: "v0.7.0", Dir: filepath.Join(cache, "ffi")}
	writeFile(t, filepath.Join(ffi.Dir, "LICENSE"), "ffi's license\n")
	writeFile(t, filepath.Join(ffi.Dir, "COPYRIGHT.txt"), "ffi's copyright\n")
	writeFile(t, filepath.Join(ffi.Dir, "README.md"), "not a license\n")
	writeFile(t, filepath.Join(ffi.Dir, "assets", "libffi", "LICENSE"), "libffi's license\n")
	for platform, file := range libffiFiles {
		content := "libffi for " + platform
		if system, arch, _ := strings.Cut(platform, "/"); system == "darwin" {
			content = fakeMachO(arch, content)
		}
		writeFile(t, filepath.Join(ffi.Dir, filepath.FromSlash(file)), content)
	}

	tp := &testProject{shotsTaken: -1, modules: []goModule{
		purego, raylib, ffi,
		{Path: "golib", Version: "v0.0.0", Dir: filepath.Join(root, "framework")},
	}}
	p := &project{root: root, goos: goos, goarch: "amd64"}
	p.runGo = func(call goCall) ([]byte, error) {
		return tp.fakeGo(t, call)
	}
	p.runGame = func(run gameRun) (int, bool, error) {
		return tp.fakeGame(t, run)
	}
	p.signApp = func(app string) error {
		tp.signed = append(tp.signed, app)
		return tp.signError
	}
	// Jolt's files are served from here, as fakes with their own checksums.
	tp.served = map[string]string{}
	p.natives = map[string]string{}
	for _, platform := range []string{"windows/amd64", "linux/amd64", "darwin/amd64", "darwin/arm64"} {
		system, arch, _ := strings.Cut(platform, "/")
		ext := map[string]string{"windows": ".dll", "linux": ".so", "darwin": ".dylib"}[system]
		content := "golibnative for " + platform
		if system == "darwin" {
			content = fakeMachO(arch, content)
		}
		tp.served["https://github.com/"+nativeRepository+"/releases/download/"+nativeRelease+"/golibnative-"+system+"-"+arch+ext] = content
		p.natives[platform] = sha256Hex([]byte(content))
	}
	// golibllm's zips too: the library and, on Windows, a backend beside it.
	p.llms = map[string]string{}
	for _, platform := range []string{"windows/amd64", "linux/amd64", "darwin/amd64", "darwin/arm64"} {
		system, arch, _ := strings.Cut(platform, "/")
		ext := map[string]string{"windows": ".dll", "linux": ".so", "darwin": ".dylib"}[system]
		files := map[string]string{"golibllm" + ext: "golibllm for " + platform}
		if system == "darwin" {
			files["golibllm"+ext] = fakeMachO(arch, files["golibllm"+ext])
		}
		if system == "windows" {
			files["ggml-cpu-haswell.dll"] = "a backend"
		}
		content := zipOf(t, files)
		tp.served["https://github.com/"+nativeRepository+"/releases/download/"+llmRelease+"/golibllm-"+system+"-"+arch+".zip"] = content
		p.llms[platform] = sha256Hex([]byte(content))
	}
	for _, f := range joltJSFiles {
		content := "JoltPhysics.js's " + f.name
		tp.served["https://cdn.jsdelivr.net/npm/jolt-physics@"+joltJSVersion+"/dist/"+f.name] = content
		p.joltJS = append(p.joltJS, namedSum{f.name, sha256Hex([]byte(content))})
	}
	p.download = func(url string) ([]byte, error) {
		tp.downloads = append(tp.downloads, url)
		content, found := tp.served[url]
		if !found {
			return nil, errors.New(url + " answered 404 Not Found")
		}
		return []byte(content), nil
	}
	tp.c = &cli{project: p, stdout: &tp.stdout, stderr: &tp.stderr}
	return tp
}

func (tp *testProject) fakeGo(t *testing.T, call goCall) ([]byte, error) {
	tp.calls = append(tp.calls, call)
	args := call.args
	if args[0] == tp.failing {
		return nil, errors.New("exit status 1")
	}
	switch args[0] {
	case "build":
		tp.resources = map[string][]byte{}
		sysos, _ := filepath.Glob(filepath.Join(call.dir, "*.syso"))
		for _, path := range sysos {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			tp.resources[filepath.Base(path)] = data
		}
		output := args[slices.Index(args, "-o")+1]
		content := "the game"
		if tp.rigidBodies {
			content = "the game, with " + physicsMarker
		}
		// A game for Android carries raylib's entry point, unless the test
		// says it doesn't draw through golib.
		if slices.Contains(call.env, "GOOS=android") && !tp.noNativeActivity {
			content += ", with " + nativeActivityEntry
		}
		if tp.languageModels {
			content += ", with " + llmMarker
		}
		// What -X gives ffi's filename is in the executable, as a string.
		if i := slices.IndexFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "-ldflags=") }); i >= 0 && !tp.ffiRenamed {
			if _, value, found := strings.Cut(args[i], ffiModule+".filename="); found {
				value, _, _ = strings.Cut(value, " ")
				content += ", loading " + value
			}
		}
		// A build for macOS is a Mach-O file, for the processor asked for.
		if slices.Contains(call.env, "GOOS=darwin") {
			arch := ""
			for _, v := range call.env {
				if a, found := strings.CutPrefix(v, "GOARCH="); found {
					arch = a
				}
			}
			content = fakeMachO(arch, content)
		}
		writeFile(t, output, content)
	case "list":
		var values []any
		if args[1] == "-m" {
			// go list -m -json: the modules named after -json.
			for _, m := range tp.modules {
				if slices.Contains(args, m.Path) {
					values = append(values, m)
				}
			}
		} else {
			// go list -deps: standard packages, then the modules'
			// packages, then the game's. A build for the browser has
			// none of raylib's: the framework leaves them out there.
			forWeb := slices.Contains(call.env, "GOOS=js")
			values = append(values, goPackage{ImportPath: "fmt"})
			if !forWeb {
				for _, m := range tp.modules {
					values = append(values, goPackage{ImportPath: m.Path, DepOnly: true, Module: &m, EmbedPatterns: tp.depEmbeds})
				}
				values = append(values, goPackage{ImportPath: "github.com/ebitengine/purego/internal/fakecgo", DepOnly: true, Module: &tp.modules[0]})
			}
			values = append(values, goPackage{ImportPath: "rocks", Module: &goModule{Path: "rocks", Main: true, Dir: call.dir}, EmbedPatterns: tp.embeds})
		}
		var output bytes.Buffer
		for _, value := range values {
			data, err := json.MarshalIndent(value, "", "\t")
			if err != nil {
				t.Fatal(err)
			}
			output.Write(data)
			output.WriteByte('\n')
		}
		return output.Bytes(), nil
	}
	return nil, nil
}

func (tp *testProject) fakeGame(t *testing.T, run gameRun) (int, bool, error) {
	tp.games = append(tp.games, run)
	if tp.gameFails {
		return 0, false, errors.New("file not found")
	}
	if tp.gameHangs {
		return 0, true, nil
	}
	if folder := tp.c.lookupEnv(run.env, "GOLIB_LISTEN_DIR"); folder != "" {
		for name, data := range tp.sounds {
			writeFile(t, filepath.Join(folder, name), string(data))
		}
	}
	// Under golib shot, save the screenshots golib.Run would.
	shots := tp.c.lookupEnv(run.env, "GOLIB_SHOT_DIR")
	if frames := tp.c.lookupEnv(run.env, "GOLIB_SHOT_FRAMES"); shots != "" && frames != "" {
		for i, frame := range strings.Split(frames, ",") {
			if tp.shotsTaken >= 0 && i >= tp.shotsTaken {
				break
			}
			name := "frame-" + strings.Repeat("0", 6-len(frame)) + frame
			writeFile(t, filepath.Join(shots, name+".png"), shotPicture())
			if tp.shotState {
				writeFile(t, filepath.Join(shots, name+".json"), `{"score": 1}`)
			}
		}
	}
	return tp.gameCode, false, nil
}

// builds returns the arguments of each go build.
func (tp *testProject) builds() [][]string {
	var builds [][]string
	for _, call := range tp.calls {
		if call.args[0] == "build" {
			builds = append(builds, call.args)
		}
	}
	return builds
}

// folder returns the names and contents of the files in the game's dist
// folder.
func (tp *testProject) folder(t *testing.T, game string) map[string]string {
	t.Helper()
	return readFolder(t, tp.c.path("build", game, "dist", game))
}

// readFolder returns the names and contents of the files in dir.
func readFolder(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		files[entry.Name()] = string(data)
	}
	return files
}

// addIcon gives game a valid icon.png.
func (tp *testProject) addIcon(t *testing.T, game string) {
	t.Helper()
	icon, err := os.ReadFile(writePNG(t, checkerboard(64)))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, tp.c.path("games", game, iconFile), string(icon))
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeMachO returns a Mach-O file for arch processors, amd64 or arm64, with
// no load commands, followed by content: what fakes of macOS programs and
// libraries hold.
func fakeMachO(arch, content string) string {
	cpu := map[string]uint32{"amd64": 0x01000007, "arm64": 0x0100000c}[arch]
	le := binary.LittleEndian
	header := le.AppendUint32(nil, 0xfeedfacf) // a 64-bit Mach-O file
	header = le.AppendUint32(header, cpu)
	header = le.AppendUint32(header, 3) // its subtype: all of them
	header = le.AppendUint32(header, 2) // an executable
	header = append(header, make([]byte, 16)...)
	return string(header) + content
}

// fakeUniversal returns a universal file with a fakeMachO for each of
// macArchs, each with content.
func fakeUniversal(content string) string {
	var files [][]byte
	for _, arch := range macArchs {
		files = append(files, []byte(fakeMachO(arch, content)))
	}
	joined, err := universal(files...)
	if err != nil {
		panic(err)
	}
	return string(joined)
}

// machOContents returns what follows the header of each copy in a
// universal file of fakeMachO's, by processor, or of data itself as "" when
// it isn't one.
func machOContents(data string) map[string]string {
	found, err := machOSlices([]byte(data))
	if err != nil {
		return map[string]string{"": data}
	}
	contents := map[string]string{}
	for _, s := range found {
		contents[machOArch(macho.Cpu(s.cpu))] = string(s.data[32:])
	}
	return contents
}

// writeArchive writes a .tar.gz file that holds one file.
func writeArchive(t *testing.T, path, name, content string) {
	t.Helper()
	var data bytes.Buffer
	zipped := gzip.NewWriter(&data)
	files := tar.NewWriter(zipped)
	if err := files.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := files.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(files.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, data.String())
}

// zipOf returns a zip holding files, by name.
func zipOf(t *testing.T, files map[string]string) string {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, content := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte(content))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// shotPicture is the screenshot the games of a test project save: 1280 by 720
// pixels of one color, as a PNG file.
var shotPicture = sync.OnceValue(func() string {
	picture := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	draw.Draw(picture, picture.Bounds(), image.NewUniform(color.RGBA{200, 100, 50, 255}), image.Point{}, draw.Src)
	var file bytes.Buffer
	if err := png.Encode(&file, picture); err != nil {
		panic(err)
	}
	return file.String()
})
