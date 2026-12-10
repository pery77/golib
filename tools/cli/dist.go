package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// dist builds a game for players (see docs/tooling.md#dist-builds): a folder
// in build/<game>/dist/ with the executable, the libraries it loads and the
// licenses of the third-party software in it, and a zip of that folder to
// share. On Windows the executable carries the game's icon and version
// information; on macOS it goes inside an app that carries them.
func (c *cli) dist(options []string) int {
	options, exitCode := c.takeTags("dist", options)
	if exitCode != 0 {
		return exitCode
	}
	var names []string
	web, android := false, false
	for _, option := range options {
		switch {
		case option == "--web":
			web = true
		case option == "--android":
			android = true
		case strings.HasPrefix(option, "-"):
			return c.usage("unknown option for dist: " + option)
		default:
			names = append(names, option)
		}
	}
	if web && android {
		return c.usage("dist builds for the browser or for Android, not both at once: run it twice")
	}
	game, exitCode := c.resolveGame("dist", names)
	if game == "" {
		return exitCode
	}
	c.reportTags()
	switch {
	case web:
		c.distWeb(game)
	case android:
		c.distAndroid(game)
	default:
		c.distGame(game)
	}
	return c.summary("dist")
}

// distGame makes the dist build of game, reporting each step, and returns the
// path of its executable, inside the app on macOS. It returns "" after
// reporting a failure.
func (c *cli) distGame(game string) string {
	dir := c.gameDir(game)
	shown := c.gameModule(game) // how messages name the game's folder
	// Windows and Linux games load raylib and libffi from the executable's
	// folder, as debug builds do. macOS looks for them in system folders and
	// the working directory only, so there the executable carries raylib,
	// universal, and copies it into the player's cache folder, as raylib-go
	// does by default, and loads libffi from the app's Frameworks folder
	// (see macLibffiPath).
	beside := c.goos != "darwin"
	tags := "golib_dist"
	if beside {
		tags += "," + debugTags
	} else {
		tags += ",ffi_no_embed"
	}
	tags = c.withTags(tags)

	packages, err := c.listPackages(dir, tags)
	if err != nil {
		c.check("fail", "could not inspect "+shown+" (see the Go errors above)")
		return ""
	}
	if isDir(filepath.Join(dir, "assets")) && !embedsAssets(packages) {
		// A game embeds its assets from assets.go (see golib.EmbedAssets).
		// Without it, the executable would build fine and fail on the
		// player's machine.
		c.check("fail", shown+"/assets/ would be missing from the dist build: add "+shown+"/assets.go, as the golib.EmbedAssets documentation shows")
		return ""
	}

	if !c.checkSteam(game) {
		return ""
	}

	// Players get files named after game.json's "fileName", or the folder.
	name := c.fileName(game)
	distDir := c.path("build", game, "dist")
	folder := filepath.Join(distDir, name)
	shownFolder := "build/" + game + "/dist/" + name + "/"
	exe := c.executable(name)
	if err := os.RemoveAll(distDir); err != nil {
		c.check("fail", fmt.Sprintf("cannot empty build/%s/dist/ (is the game still running?): %v", game, err))
		return ""
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		c.check("fail", fmt.Sprintf("cannot create %s: %v", shownFolder, err))
		return ""
	}

	modules := thirdPartyModules(packages)
	info, ok := c.buildExecutable(game, name, tags, filepath.Join(folder, exe))
	if !ok {
		return ""
	}
	built, exePath := exe, filepath.Join(folder, exe)
	if c.goos == "darwin" {
		if built = c.makeApp(game, folder, exe, info, modules); built == "" {
			return ""
		}
		exePath = filepath.Join(folder, built, "Contents", "MacOS", exe)
		// -X sets nothing, silently, when a newer ffi renames the variable,
		// and the game would look for libffi by its bare name and stop.
		if slices.ContainsFunc(modules, func(m goModule) bool { return m.Path == ffiModule }) {
			data, err := os.ReadFile(exePath)
			if err != nil || !bytes.Contains(data, []byte(macLibffiPath)) {
				c.check("fail", fmt.Sprintf("%s %s didn't take the path of the app's libffi, so the game would stop as it starts: GoLib sets its package variable filename with -X, which this version may have renamed (see docs/tooling.md#dist-builds)", ffiModule, ffiVersion(modules)))
				return ""
			}
		}
		c.check("ok", fmt.Sprintf("built %s into %s%s, universal: one app for Macs with Apple silicon and with Intel processors", shown, shownFolder, built))
	} else {
		c.check("ok", fmt.Sprintf("built %s into %s%s", shown, shownFolder, built))
	}

	libraries, err := findLibraries(c.goos+"/"+c.goarch, modules)
	if err != nil {
		c.check("fail", "cannot find the libraries the game loads: "+err.Error())
		return ""
	}
	for i, l := range libraries {
		if c.goos == "darwin" && l.from.Path == ffiModule {
			libraries[i].where = built + "/Contents/Frameworks/" + macLibffiName
		}
	}
	var names []string
	for _, l := range libraries {
		names = append(names, l.name)
	}
	if beside {
		for _, l := range libraries {
			if err := l.copyTo(folder); err != nil {
				c.check("fail", fmt.Sprintf("cannot copy %s next to the executable: %v", l.name, err))
				return ""
			}
		}
		c.check("ok", fmt.Sprintf("copied %s next to it: the game loads them when it starts", joinWords(names)))
		if !slices.ContainsFunc(libraries, func(l library) bool { return l.from.Path == ffiModule }) && c.goos != "linux" {
			c.check("warn", fmt.Sprintf("%s ships no libffi for %s/%s, so the game stops as soon as it starts (see docs/roadmap.md)", ffiModule, c.goos, c.goarch))
		}
	}

	// A game with rigid bodies loads golibnative, next to the executable,
	// or in the app's Frameworks folder on macOS.
	// makeApp has put it in the app.
	nativeWhere := c.nativeName() + ", next to " + exe
	var usesNative bool
	if c.goos == "darwin" {
		nativeWhere = built + "/Contents/Frameworks/" + c.nativeName()
		usesNative, err = usesRigidBodies(exePath)
	} else {
		usesNative, err = c.copyNative(game, exePath, folder)
	}
	if err != nil {
		c.check("fail", fmt.Sprintf("cannot copy %s into the game: %v", c.nativeName(), err))
		return ""
	}
	notices := c.gameNotices(game, exe, modules, libraries, beside)
	if usesNative {
		c.check("ok", fmt.Sprintf("put GoLib's native library in the game, %s, for its rigid bodies", nativeWhere))
		notices = append(notices, joltNotice(nativeWhere+": GoLib's native library, for the rigid bodies", false))
	}

	// A game built with the build tag steam loads the Steamworks API, next
	// to the executable, or in the app's Frameworks folder on macOS, where
	// makeApp has put it. It never carries steam_appid.txt: a player's copy
	// starts through Steam.
	if c.withSteam() {
		steamWhere := c.steamFileName() + ", next to " + exe
		if c.goos == "darwin" {
			steamWhere = built + "/Contents/Frameworks/" + c.steamFileName()
		} else if _, err := c.copySteam(folder); err != nil {
			c.check("fail", fmt.Sprintf("cannot copy %s into the game: %v", c.steamFileName(), err))
			return ""
		}
		c.check("ok", fmt.Sprintf("put the Steamworks API in the game, %s, for Steam", steamWhere))
		notices = append(notices, c.steamNotice(steamWhere+": Valve's Steamworks API, for Steam"))
	}

	// A game with a language model loads golibllm and its backends, next to
	// the executable or in the app's Frameworks folder, and its models from
	// models/ there or in the app's Resources. makeApp has put them in the
	// app.
	usesLLM, err := usesLanguageModels(exePath)
	if err != nil {
		c.check("fail", err.Error())
		return ""
	}
	if usesLLM {
		llmWhere, modelsWhere := c.llmName()+", next to "+exe, "models/, next to "+exe
		if c.goos == "darwin" {
			llmWhere, modelsWhere = built+"/Contents/Frameworks/"+c.llmName(), built+"/Contents/Resources/models/"
		} else {
			if _, err := c.copyLLM(game, exePath, folder); err != nil {
				c.check("fail", fmt.Sprintf("cannot copy %s into the game: %v", c.llmName(), err))
				return ""
			}
			if !c.syncModels(game, info) {
				return ""
			}
			names, err := c.copyModels(game, filepath.Join(folder, modelsFolder))
			if err != nil {
				c.check("fail", fmt.Sprintf("cannot copy the game's language models: %v", err))
				return ""
			}
			if len(names) == 0 {
				c.check("warn", fmt.Sprintf("%s loads a language model, and its %s folder has none to copy", c.gameModule(game), modelsFolder))
			}
		}
		c.check("ok", fmt.Sprintf("put GoLib's library for language models in the game, %s, and its models in %s", llmWhere, modelsWhere))
		notices = append(notices, llamaNotice(llmWhere+": GoLib's library for language models"))
	}
	text, err := thirdPartyNotices(info.Title, notices)
	if err == nil {
		err = os.WriteFile(filepath.Join(folder, noticesFile), text, 0o644)
	}
	if err != nil {
		c.check("fail", "cannot write "+noticesFile+": "+err.Error())
		return ""
	}
	var titles []string
	for _, n := range notices {
		titles = append(titles, n.title)
	}
	c.check("ok", fmt.Sprintf("wrote %s next to it, with the licenses of %s", noticesFile, joinWords(titles)))
	if !c.copyBeside(game, folder, info) {
		return ""
	}

	osName, arch := c.goos, c.goarch
	if osName == "darwin" {
		osName, arch = "macos", "universal"
	}
	zipName := fmt.Sprintf("%s-%s%s-%s-%s.zip", name, info.Version, c.tagsInName(), osName, arch)
	size, err := zipFolder(folder, filepath.Join(distDir, zipName))
	if err != nil {
		c.check("fail", "cannot zip "+shownFolder+": "+err.Error())
		return ""
	}
	c.check("ok", fmt.Sprintf("zipped %s into build/%s/dist/%s (%.1f MB): share this file", shownFolder, game, zipName, float64(size)/1e6))

	switch c.goos {
	case "windows":
		c.check("info", fmt.Sprintf("players unzip it and start %s, which needs the files next to it and writes nothing to their machine but what the game saves with golib.SaveData, and crash.txt if it crashes, in %%AppData%%\\GoLib games\\%s", exe, name))
	case "linux":
		c.check("info", fmt.Sprintf("players unzip it and start %s, which needs the files next to it, and libX11.so.6, libGL.so.1 and libffi.so.8 from their system. What the game saves with golib.SaveData, and crash.txt if it crashes, goes in ~/.config/GoLib games/%s", exe, name))
	default:
		var raylib []string
		for _, l := range libraries {
			if l.from.Path != ffiModule {
				raylib = append(raylib, l.name)
			}
		}
		frameworks := []string{macLibffiName}
		if usesNative {
			frameworks = append(frameworks, c.nativeName())
		}
		c.check("info", fmt.Sprintf("players unzip it and open %s, on a Mac with Apple silicon or an Intel processor, which runs its own copy of the game, without Rosetta. The app carries %s inside, and copies it into the player's ~/Library/Caches folder when it first starts, and loads %s from Contents/Frameworks/. What the game saves with golib.SaveData, and crash.txt if it crashes, goes in ~/Library/Application Support/GoLib games/%s. No Apple developer account signs the app, so the first time macOS stops it: players open it from System Settings, Privacy & Security, Open Anyway", built, joinWords(raylib), joinWords(frameworks), name))
	}
	return exePath
}

// copyBeside copies the files and folders of game's folder that game.json's
// "besideExecutable" lists into folder, next to the executable, each under
// its own name: assets/locale becomes locale. What "leaveOut" gives the
// build tags of this build stays out. It returns false after reporting a
// failure.
func (c *cli) copyBeside(game, folder string, info gameInfo) bool {
	if len(info.BesideExecutable) == 0 {
		return true
	}
	shown := c.gameModule(game)
	leave := c.leaveOutPatterns(info)
	var names []string
	for _, p := range info.BesideExecutable {
		source := filepath.Join(c.gameDir(game), filepath.FromSlash(p))
		name := path.Base(path.Clean(p))
		target := filepath.Join(folder, name)
		if _, err := os.Stat(source); err != nil {
			c.check("fail", fmt.Sprintf("%s/%s, which %s's \"besideExecutable\" lists, isn't there: add it, or take it off the list", shown, p, gameInfoFile))
			return false
		}
		if _, err := os.Lstat(target); err == nil {
			c.check("fail", fmt.Sprintf("%s, from %s's \"besideExecutable\", would replace the %s that dist puts next to the executable: rename it", p, gameInfoFile, name))
			return false
		}
		copied, err := copyTree(source, target, path.Clean(p), leave)
		if err != nil {
			c.check("fail", fmt.Sprintf("cannot copy %s/%s next to the executable: %v", shown, p, err))
			return false
		}
		if copied {
			names = append(names, p)
		}
	}
	if len(names) > 0 {
		c.check("ok", fmt.Sprintf("copied %s next to it, as %s's \"besideExecutable\" asks: players see them there", joinWords(names), gameInfoFile))
	}
	for _, l := range leave {
		if !l.matched {
			c.check("warn", fmt.Sprintf("%s's \"leaveOut\" has %s for the build tag %s, which matches nothing that \"besideExecutable\" copies: check the path", gameInfoFile, l.pattern, l.tag))
		}
	}
	for _, tag := range strings.Split(c.tags, ",") {
		var left []string
		for _, l := range leave {
			if l.tag == tag {
				left = append(left, l.left...)
			}
		}
		if len(left) > 0 {
			slices.Sort(left)
			c.check("ok", fmt.Sprintf("left out %s, as %s's \"leaveOut\" asks for the build tag %s", joinWords(left), gameInfoFile, tag))
		}
	}
	return true
}

// leaveOut is a path of game.json's "leaveOut", the build tag it is given
// for, the paths it kept from being copied, from the game's folder, and
// whether it matched any, even one that another path left out first.
type leaveOut struct {
	pattern, tag string
	left         []string
	matched      bool
}

// leaveOutPatterns returns the paths of info's "leaveOut" for the build tags
// --tags gave, in the order of the tags.
func (c *cli) leaveOutPatterns(info gameInfo) []*leaveOut {
	if c.tags == "" {
		return nil
	}
	var patterns []*leaveOut
	for _, tag := range strings.Split(c.tags, ",") {
		for _, p := range info.LeaveOut[tag] {
			patterns = append(patterns, &leaveOut{pattern: path.Clean(p), tag: tag})
		}
	}
	return patterns
}

// leftOut reports whether one of leave matches name, a path from the game's
// folder: the same path, or a pattern path.Match matches with it. It records
// name in what the first that matches left out.
func leftOut(name string, leave []*leaveOut) bool {
	var first *leaveOut
	for _, l := range leave {
		if matched, _ := path.Match(l.pattern, name); matched || l.pattern == name {
			l.matched = true
			if first == nil {
				first = l
			}
		}
	}
	if first != nil {
		first.left = append(first.left, name)
	}
	return first != nil
}

// copyTree copies the file or folder at source, and everything in it, to
// target, apart from what leave matches. name is source's path from the
// game's folder, with forward slashes, which leave's patterns are matched
// against, as are the paths of what is inside it. A folder that matches
// stays out with everything in it. copied is false when source itself stays
// out.
func copyTree(source, target, name string, leave []*leaveOut) (copied bool, err error) {
	if leftOut(name, leave) {
		return false, nil
	}
	err = filepath.WalkDir(source, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(source, file)
		if err != nil {
			return err
		}
		if relative != "." && leftOut(path.Join(name, filepath.ToSlash(relative)), leave) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		to := filepath.Join(target, relative)
		if entry.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		return copyFile(file, to)
	})
	return true, err
}

// buildExecutable builds game's executable, called name, into output with
// the build tags tags, and returns what game.json says. On Windows it adds
// the game's icon and version information; on macOS it reports what the app will say. It returns false after reporting a failure.
func (c *cli) buildExecutable(game, name, tags, output string) (gameInfo, bool) {
	dir := c.gameDir(game)
	// golib.SaveData saves in a folder named as the executable is.
	ldflags := "-s -w -X golib.saveName=" + name
	var info gameInfo
	var ok bool
	switch c.goos {
	case "windows":
		// -H=windowsgui makes a program that opens no console window.
		ldflags += " -H=windowsgui"
		var removeResources func()
		info, removeResources, ok = c.addWindowsResources(game, name, true)
		defer removeResources()
	case "linux":
		// The dynamic linker looks for the libraries in the executable's
		// folder too.
		ldflags += " -r $ORIGIN"
		info, ok = c.checkGameFiles(game)
	case "darwin":
		// The app distGame puts the executable in carries both files.
		info, _, _, ok = c.readGameFiles(game, true)
	default:
		info, ok = c.checkGameFiles(game)
	}
	if !ok {
		return info, false
	}
	if flags := info.linkFlags(); flags != "" {
		ldflags += " " + flags
	}

	// -tags replaces raylib_no_embed and ffi_no_embed from GOFLAGS, so dist
	// builds embed both libraries unless tags names them again.
	build := func(output string, env []string) bool {
		_, err := c.runGo(goCall{dir: dir, args: []string{"build", "-trimpath", "-tags=" + tags, "-ldflags=" + ldflags, "-o", output, "."}, env: env})
		if err != nil {
			c.check("fail", "dist build failed for "+c.gameModule(game)+" (see the Go errors above)")
		}
		return err == nil
	}
	if c.goos != "darwin" {
		return info, build(output, nil)
	}

	// On macOS, a build for each processor, joined into one universal
	// executable. libffi is loaded from the app (see macLibffiPath).
	ldflags += " -X " + ffiModule + ".filename=" + macLibffiPath
	var parts []string
	defer func() {
		for _, part := range parts {
			os.Remove(part)
		}
	}()
	for _, arch := range macArchs {
		part := output + "-" + arch
		parts = append(parts, part)
		if !build(part, []string{"GOOS=darwin", "GOARCH=" + arch}) {
			return info, false
		}
	}
	if err := writeUniversal(output, parts...); err != nil {
		c.check("fail", fmt.Sprintf("cannot make the universal executable of %s: %v", c.gameModule(game), err))
		return info, false
	}
	return info, true
}

// gameNotices returns what THIRD-PARTY-LICENSES.txt lists for game, whose
// executable is called exe: Go, jfxr, the modules, the libraries, which are
// beside the executable or inside it, and the files that the game's
// assets/ATTRIBUTION.md lists.
func (c *cli) gameNotices(game, exe string, modules []goModule, libraries []library, beside bool) []notice {
	goVersion, err := c.goVersion()
	if err != nil {
		goVersion = "(unknown version)"
	}
	notices := []notice{{
		title: "Go " + goVersion,
		url:   "https://go.dev",
		where: "Built into " + exe + ": the Go runtime and standard library",
		files: []string{c.path(".tools", "go", "LICENSE")},
	}}
	jfxr := notice{
		title: "jfxr",
		url:   "https://github.com/ttencate/jfxr",
		where: "Built into " + exe + ", in GoLib's framework: the synthesizer that makes sound effects from .jfxr files",
	}
	if license := c.path("framework", jfxrLicenseFile); isFile(license) {
		jfxr.files = []string{license}
	} else {
		c.check("warn", fmt.Sprintf("framework/%s is missing: copy it back from GoLib, or add jfxr's license to %s by hand", jfxrLicenseFile, noticesFile))
	}
	notices = append(notices, jfxr)
	for _, m := range modules {
		files := moduleLicenseFiles(m.Dir)
		if len(files) == 0 {
			c.check("warn", fmt.Sprintf("%s has no license file in its folder: find its license and add its notice to %s by hand", m.Path, noticesFile))
		}
		notices = append(notices, notice{
			title: m.Path + " " + m.Version,
			url:   "https://pkg.go.dev/" + m.Path + "@" + m.Version,
			where: "Built into " + exe,
			files: files,
		})
	}
	for _, l := range libraries {
		where := l.name + ", next to " + exe
		switch {
		case l.where != "":
			where = l.where
		case !beside:
			where = "Built into " + exe
		}
		n := notice{
			title: l.title,
			url:   l.url,
			where: fmt.Sprintf("%s, from %s %s", where, l.from.Path, l.from.Version),
			files: []string{l.license},
		}
		if l.from.Path == raylibModule {
			text, found := raylibNotice(l.version)
			if found {
				n.texts = append(n.texts, text)
			} else {
				c.check("warn", fmt.Sprintf("GoLib has no notices for the libraries inside raylib %s, so %s leaves them out: add tools/cli/notices/raylib-%s.txt (see docs/tooling.md)", l.version, noticesFile, l.version))
			}
		}
		notices = append(notices, n)
	}
	// Games write where the files in their assets folder come from, and under
	// which license, in assets/ATTRIBUTION.md (see framework/README.md).
	if attribution := c.gameDir(game, "assets", attributionFile); isFile(attribution) {
		notices = append(notices, notice{
			title: "assets/" + attributionFile,
			where: "Built into " + exe + ": files in the game's assets folder that were not made for it",
			files: []string{attribution},
		})
	}
	return notices
}

// addWindowsResources writes the Windows resources of game, its icon from
// icon.png and the details Explorer shows from game.json, into a .syso file
// next to its main.go, where the next go build links them into the
// executable, called name. With describe, it reports what it found. It
// returns what game.json says, and a function that deletes the file, to
// call once the build is over, even after a failure. ok is false after
// reporting a failure.
func (c *cli) addWindowsResources(game, name string, describe bool) (info gameInfo, remove func(), ok bool) {
	// Go links the .syso files in a package's folder into the program, and
	// only from there, so the resources sit next to main.go for the length of
	// the build. .gitignore lists the name. Debug and dist builds use the
	// same name, so a file left by an interrupted build is replaced, not
	// linked twice.
	path := filepath.Join(c.gameDir(game), "golib_windows_"+c.goarch+".syso")
	remove = func() {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			c.check("warn", fmt.Sprintf("could not delete %s/%s after the build: delete it by hand (%v)", c.gameModule(game), filepath.Base(path), err))
		}
	}
	info, icon, _, ok := c.readGameFiles(game, describe)
	if !ok {
		return info, remove, false
	}
	data, err := windowsResources(info, icon, name, c.goarch)
	if err == nil {
		err = os.WriteFile(path, data, 0o644)
	}
	if err != nil {
		c.check("fail", "cannot make the Windows resources of "+c.gameModule(game)+": "+err.Error())
		return info, remove, false
	}
	return info, remove, true
}

// checkGameFiles checks game.json and icon.png on platforms that don't use
// them yet, so a mistake shows up wherever the game is built, says that this
// platform leaves them out, and returns what game.json says. It returns false
// after reporting a failure.
func (c *cli) checkGameFiles(game string) (gameInfo, bool) {
	info, _, found, ok := c.readGameFiles(game, false)
	if ok && found {
		c.check("info", "only Windows and macOS builds carry the icon from icon.png and the details from game.json so far")
	}
	return info, ok
}

// readGameFiles reads game.json and icon.png from game's folder. With
// describe, it reports what the executable's details and icon will be. icon
// is nil when the game has no icon.png, and found is true when the game has
// either file. ok is false after reporting a failure.
func (c *cli) readGameFiles(game string, describe bool) (info gameInfo, icon *image.NRGBA, found, ok bool) {
	dir := c.gameDir(game)
	shown := c.gameModule(game)

	info, infoFound, err := readGameInfo(dir)
	if err != nil {
		c.check("fail", fmt.Sprintf("%s/%s: %v", shown, gameInfoFile, err))
		return info, nil, false, false
	}
	if describe {
		details := fmt.Sprintf("%q, version %s", info.Title, info.Version)
		if info.Author != "" {
			details += ", by " + info.Author
		}
		if infoFound {
			c.check("ok", fmt.Sprintf("%s/%s: the executable's details say %s", shown, gameInfoFile, details))
		} else {
			c.check("info", fmt.Sprintf("%s has no %s, so the executable's details say %s: add one to set the title, version and author (see docs/tooling.md)", shown, gameInfoFile, details))
		}
	}

	icon, iconFound, err := readIcon(filepath.Join(dir, iconFile))
	if err != nil {
		c.check("fail", fmt.Sprintf("%s/%s: %v", shown, iconFile, err))
		return info, nil, false, false
	}
	sizes, system := iconSizes, "Windows'"
	if c.goos == "darwin" {
		sizes, system = macIconSizes, "macOS's"
	}
	switch {
	case describe && iconFound:
		size := icon.Bounds().Dx()
		c.check("ok", fmt.Sprintf("%s/%s (%d by %d pixels): the game's icon, in %d sizes from %d to %d pixels", shown, iconFile, size, size, len(sizes), sizes[0], sizes[len(sizes)-1]))
	case describe:
		c.check("info", fmt.Sprintf("%s has no %s, so the game shows %s default icon: add a square PNG, ideally 256 by 256 pixels", shown, iconFile, system))
	}
	return info, icon, infoFound || iconFound, true
}

// windowsResources returns a .syso file with the Windows resources of the
// game whose executable is called name, built for arch processors: the version information from
// info, and the icon, unless icon is nil.
func windowsResources(info gameInfo, icon *image.NRGBA, name, arch string) ([]byte, error) {
	target, found := targets[arch]
	if !found {
		return nil, fmt.Errorf("GoLib can't make Windows resources for %q processors: use amd64 or arm64", arch)
	}
	resources := []resource{{kind: rtVersion, id: 1, data: versionInfo(info, name)}}
	if icon != nil {
		resources = append(resources, iconResources(icon)...)
	}
	section, addressFields := resourceSection(resources)
	return objectFile(target, section, addressFields), nil
}

// goPackage is what go list says about a package.
type goPackage struct {
	ImportPath    string
	DepOnly       bool // a dependency, rather than the package go list was asked about
	Module        *goModule
	EmbedPatterns []string
}

// listPackages returns the package in dir and every package it is built
// from, with the build tags tags.
func (c *cli) listPackages(dir, tags string) ([]goPackage, error) {
	return c.listPackagesWith(dir, tags, nil)
}

// listPackagesWith lists the packages a build is made of, with env on top of
// GoLib's environment, such as GOOS=js for a web build.
func (c *cli) listPackagesWith(dir, tags string, env []string) ([]goPackage, error) {
	output, err := c.runGo(goCall{
		dir:    dir,
		args:   []string{"list", "-deps", "-tags=" + tags, "-json=ImportPath,DepOnly,Module,EmbedPatterns", "."},
		env:    env,
		output: true,
	})
	if err != nil {
		return nil, err
	}
	var packages []goPackage
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var p goPackage
		err := decoder.Decode(&p)
		if errors.Is(err, io.EOF) {
			return packages, nil
		}
		if err != nil {
			fmt.Fprintln(c.stderr, "go list:", err)
			return nil, err
		}
		packages = append(packages, p)
	}
}

// embedsAssets reports whether the main package of packages embeds the
// game's assets folder, or files in it, as a demo built with a tag may embed
// only what it needs (see docs/tooling.md#build-tags).
func embedsAssets(packages []goPackage) bool {
	for _, p := range packages {
		if p.DepOnly {
			continue
		}
		for _, pattern := range p.EmbedPatterns {
			pattern = strings.TrimPrefix(pattern, "all:")
			if pattern == "assets" || strings.HasPrefix(pattern, "assets/") {
				return true
			}
		}
	}
	return false
}

// thirdPartyModules returns the modules that packages come from, sorted by
// path, apart from the game's own and GoLib's: GoLib's license, zlib, asks
// for no notice in games.
func thirdPartyModules(packages []goPackage) []goModule {
	var modules []goModule
	for _, p := range packages {
		m := p.Module
		if m == nil || m.Main || m.Path == "golib" || slices.ContainsFunc(modules, func(seen goModule) bool { return seen.Path == m.Path }) {
			continue
		}
		modules = append(modules, *m)
	}
	slices.SortFunc(modules, func(a, b goModule) int { return strings.Compare(a.Path, b.Path) })
	return modules
}

// zipFolder writes the folder dir and everything in it into a new zip file
// at path, and returns the zip file's size. Unzipping it gives one folder
// with everything inside.
func zipFolder(dir, path string) (int64, error) {
	return zipTree(dir, path, filepath.Dir(dir))
}

// zipInside writes what is in dir, without the folder itself, so that
// unzipping gives the files themselves. It is what itch.io wants: it opens
// the index.html it finds at the top of a zip.
func zipInside(dir, path string) (int64, error) {
	return zipTree(dir, path, dir)
}

// zipTree writes dir into a zip file at path, naming what it holds from top.
func zipTree(dir, path, top string) (int64, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, err
	}
	archive := zip.NewWriter(file)
	err = filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(top, name)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil // the folder itself, when its name is left out
		}
		header.Name = filepath.ToSlash(relative)
		if entry.IsDir() {
			header.Name += "/"
			_, err = archive.CreateHeader(header)
			return err
		}
		header.Method = zip.Deflate
		writer, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		content, err := os.Open(name)
		if err != nil {
			return err
		}
		defer content.Close()
		_, err = io.Copy(writer, content)
		return err
	})
	err = errors.Join(err, archive.Close())
	var size int64
	if err == nil {
		var stat os.FileInfo
		if stat, err = file.Stat(); err == nil {
			size = stat.Size()
		}
	}
	err = errors.Join(err, file.Close())
	if err != nil {
		os.Remove(path)
		return 0, err
	}
	return size, nil
}

// ffiVersion returns the version of the ffi module in modules.
func ffiVersion(modules []goModule) string {
	for _, m := range modules {
		if m.Path == ffiModule {
			return m.Version
		}
	}
	return ""
}

// joinWords joins words as a list in a sentence: "a", "a and b", "a, b and c".
func joinWords(words []string) string {
	if len(words) <= 1 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}
