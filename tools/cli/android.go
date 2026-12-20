package main

// Android builds: golib android-sdk downloads Google's NDK and platform tools
// into .tools/android/, once the developer accepts Google's license, and golib
// android builds a game into an APK, installs it on a phone connected over USB,
// starts it and shows its log (see docs/tooling.md#android and
// docs/roadmap.md#android-planned-2026-12-05).

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/rsa"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// What golib android-sdk downloads, from Google's repository, whose index,
// repository2-3.xml, gives each file's size and SHA-1, and puts in
// .tools/android/. Moving to a newer NDK or platform tools means new names and
// checksums from that index.
const (
	androidRepository    = "https://dl.google.com/android/repository/"
	androidLicenseURL    = "https://developer.android.com/studio/terms"
	androidNDKFolder     = "android-ndk-r30"
	androidNDKRevision   = "30.0.16248370"
	androidToolsFolder   = "platform-tools"
	androidToolsRevision = "37.0.3"
	acceptLicenseFlag    = "--accept-license"
	// nativeActivityEntry is the function Android's NativeActivity calls in
	// libmain.so, which raylib's native app glue defines.
	nativeActivityEntry = "ANativeActivity_onCreate"
)

// androidArchive is one zip of Google's repository.
type androidArchive struct {
	file string
	size int64
	sha1 string
}

// androidNDKArchives and androidToolsArchives are the NDK's and the platform
// tools' zips, by the system golib runs on. The NDK runs on x86-64 machines,
// and on Apple silicon and Windows on ARM through their translation.
var (
	androidNDKArchives = map[string]androidArchive{
		"windows": {"android-ndk-r30-windows.zip", 727980788, "9bf167a1985fa7d4a036186b78f702eab9179408"},
		"linux":   {"android-ndk-r30-linux.zip", 738633529, "5107f898313790e449e87eee2183d9a20602dee9"},
		"darwin":  {"android-ndk-r30-darwin.zip", 974984488, "c060be96767eefbb8e0a27796d6f43115fc1a0c4"},
	}
	androidToolsArchives = map[string]androidArchive{
		"windows": {"platform-tools_r37.0.3-win.zip", 8188601, "7fea85bc18d0480bc81d3603952d666f49496e5a"},
		"linux":   {"platform-tools_r37.0.3-linux.zip", 9571024, "e1579b288a7ae4e9bc28dedec6a154d78b3c04ed"},
		"darwin":  {"platform-tools_r37.0.3-darwin.zip", 16597626, "d48920e2650321710b4d15d3acd9e277d59cd55b"},
	}
)

// androidDir returns .tools/android/, or a file or folder in it.
func (c *cli) androidDir(names ...string) string {
	return c.path(append([]string{".tools", "android"}, names...)...)
}

// androidHost says whether the NDK has a build for this machine, and its
// name in the NDK's folders.
func (c *cli) androidHost() (string, bool) {
	if c.goos == "linux" && c.goarch != "amd64" {
		return "", false // Google builds the NDK for x86-64 Linux only
	}
	if _, found := androidNDKArchives[c.goos]; !found {
		return "", false
	}
	return c.goos + "-x86_64", true
}

// androidSDK downloads the NDK and the platform tools into .tools/android/,
// once the developer has accepted Google's license by passing
// --accept-license. Without it, it says what it would download and where the
// license is, and downloads nothing.
func (c *cli) androidSDK(options []string) int {
	accepted := false
	for _, option := range options {
		if option != acceptLicenseFlag {
			return c.usage(fmt.Sprintf("android-sdk takes no option but %s (got: %s)", acceptLicenseFlag, option))
		}
		accepted = true
	}
	if _, ok := c.androidHost(); !ok {
		c.check("fail", fmt.Sprintf("Google's Android NDK has no build for %s/%s, so golib can't build Android games here: use a Windows, macOS or x86-64 Linux machine", c.goos, c.goarch))
		return c.summary("android-sdk")
	}
	ndk, tools := androidNDKArchives[c.goos], androidToolsArchives[c.goos]
	if !accepted {
		c.check("info", fmt.Sprintf("golib android-sdk downloads Google's Android NDK r30 (%s, %s unpacked), the C compiler Android builds need, and the platform tools %s (%s), with adb, which installs games on a phone, into .tools/android/", fileSize(ndk.size), "about 2 GB", androidToolsRevision, fileSize(tools.size)))
		c.check("info", "Google lets you use them under its Android Software Development Kit License Agreement: "+androidLicenseURL)
		return c.usage(fmt.Sprintf("android-sdk downloads nothing until you accept that license: read it, and if you accept it, run golib android-sdk %s", acceptLicenseFlag))
	}
	c.check("info", "you accepted Google's Android Software Development Kit License Agreement ("+androidLicenseURL+") by running golib android-sdk "+acceptLicenseFlag)
	c.syncAndroidArchive("the Android NDK r30", ndk, androidNDKFolder, androidNDKRevision)
	c.syncAndroidArchive("the Android platform tools "+androidToolsRevision, tools, androidToolsFolder, androidToolsRevision)
	if c.failures == 0 {
		c.check("info", "build a game for a phone with: golib android <game>")
	}
	return c.summary("android-sdk")
}

// syncAndroidArchive makes sure .tools/android/<folder>/ holds revision of
// what archive unpacks to, downloading and unpacking it when it doesn't.
func (c *cli) syncAndroidArchive(what string, archive androidArchive, folder, revision string) {
	target := c.androidDir(folder)
	if installedRevision(target) == revision {
		c.check("ok", fmt.Sprintf("%s in .tools/android/%s/", what, folder))
		return
	}
	download := c.androidDir("downloads", archive.file)
	if err := c.fetch(androidRepository+archive.file, download); err != nil {
		c.check("fail", fmt.Sprintf("cannot download %s: %v", what, err))
		return
	}
	sum, err := fileSHA1(download)
	if err == nil && sum != archive.sha1 {
		err = fmt.Errorf("%s isn't the file Google's index names: its SHA-1 is %s, not %s", archive.file, sum, archive.sha1)
	}
	if err != nil {
		os.Remove(download)
		c.check("fail", fmt.Sprintf("cannot download %s: %v", what, err))
		return
	}
	c.check("ok", fmt.Sprintf("downloaded %s (%s), checked against Google's checksum", what, fileSize(archive.size)))
	if err := os.RemoveAll(target); err != nil {
		c.check("fail", fmt.Sprintf("cannot empty .tools/android/%s/: %v", folder, err))
		return
	}
	if err := unzipTree(download, c.androidDir()); err != nil {
		c.check("fail", fmt.Sprintf("cannot unpack %s into .tools/android/: %v", archive.file, err))
		return
	}
	if got := installedRevision(target); got != revision {
		c.check("fail", fmt.Sprintf("%s didn't unpack into .tools/android/%s/ as expected (found revision %q)", archive.file, folder, got))
		return
	}
	os.Remove(download)
	os.Remove(filepath.Dir(download)) // only once empty
	c.check("ok", fmt.Sprintf("unpacked %s into .tools/android/%s/", what, folder))
}

// installedRevision returns the Pkg.Revision of the package unpacked in dir,
// from its source.properties, or "".
func installedRevision(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "source.properties"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		if key, value, found := strings.Cut(line, "="); found && strings.TrimSpace(key) == "Pkg.Revision" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// fetch downloads url into path, through a .part file, without holding it
// in memory: the NDK's zip is most of a gigabyte.
func fetch(url, path string) error {
	response, err := http.Get(url)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", url, response.Status)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	partial := path + ".part"
	out, err := os.Create(partial)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, response.Body)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(partial)
		return fmt.Errorf("%s: %w", url, err)
	}
	return os.Rename(partial, path)
}

// fileSHA1 is the SHA-1 of the file at path, in hexadecimal, which is what
// Google's index gives.
func fileSHA1(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// unzipTree unpacks the zip at path into dir, keeping its folders, which
// files run, and the links the NDK has on Linux and macOS.
func unzipTree(path, dir string) error {
	r, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		name := filepath.FromSlash(f.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("%s holds %q, outside its folder", filepath.Base(path), f.Name)
		}
		target := filepath.Join(dir, name)
		mode := f.Mode()
		if mode.IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		in, err := f.Open()
		if err != nil {
			return err
		}
		if mode&os.ModeSymlink != 0 {
			link, err := io.ReadAll(in)
			in.Close()
			if err != nil {
				return err
			}
			if err := os.Symlink(string(link), target); err != nil {
				return err
			}
			continue
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode.Perm()|0o600)
		if err != nil {
			in.Close()
			return err
		}
		_, err = io.Copy(out, in)
		in.Close()
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// androidIDWord is one word of an application ID.
var androidIDWord = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// validAndroidID says whether id can be an application ID: two words or
// more, joined by dots, each of letters, digits and underscores, starting
// with a letter.
func validAndroidID(id string) bool {
	words := strings.Split(id, ".")
	if len(words) < 2 {
		return false
	}
	for _, word := range words {
		if !androidIDWord.MatchString(word) {
			return false
		}
	}
	return true
}

// defaultAndroidID is the application ID of a game whose game.json gives
// none: org.golib.<game>, with what can't be in an ID turned into _.
func defaultAndroidID(game string) string {
	word := []byte(strings.ToLower(game))
	for i, b := range word {
		if !(b >= 'a' && b <= 'z' || b >= '0' && b <= '9' || b == '_') {
			word[i] = '_'
		}
	}
	if len(word) == 0 || word[0] < 'a' || word[0] > 'z' {
		word = append([]byte("game_"), word...)
	}
	return "org.golib." + string(word)
}

// androidTags is what an Android build is built with: its assets go inside
// it, as a dist build's do, because a phone can't read the game's folder.
const androidTags = "golib_dist"

// androidABI is the only kind of phone golib builds for: 64-bit ARM.
const androidABI = "arm64-v8a"

// androidEnv returns the environment that builds for Android: cgo on, with
// the NDK's clang for 64-bit ARM phones, and raylib's OpenGL ES 3 path (see
// docs/tooling.md#android).
func (c *cli) androidEnv(host string) []string {
	bin := c.androidDir(androidNDKFolder, "toolchains", "llvm", "prebuilt", host, "bin")
	compiler := func(name string) string {
		path := filepath.ToSlash(filepath.Join(bin, c.executable(name)))
		if strings.ContainsAny(path, " '") {
			path = `"` + path + `"`
		}
		return path + fmt.Sprintf(" --target=aarch64-linux-android%d", apkMinSDK)
	}
	return []string{
		"GOOS=android", "GOARCH=arm64", "CGO_ENABLED=1",
		"CC=" + compiler("clang"), "CXX=" + compiler("clang++"),
		"CGO_CFLAGS=-DGRAPHICS_API_OPENGL_ES3 -O2",
		"GOFLAGS=", // the desktop's debug tags mean nothing here
	}
}

// androidLinkFlags returns -ldflags for an Android build: info's, without
// symbol tables, linked so that the library loads on phones with 16 KB memory
// pages, and with fopen wrapped, which raylib 6.0's Android platform needs
// and raylib-go doesn't ask for.
func androidLinkFlags(info gameInfo) string {
	flags := "-s -w -extldflags=-Wl,-z,max-page-size=16384,--wrap=fopen"
	if more := info.linkFlags(); more != "" {
		flags += " " + more
	}
	return flags
}

// android builds a game into a debug APK, build/<game>/android/<game>.apk,
// and, with a phone connected over USB, installs it there, starts it and
// shows its log until it ends.
func (c *cli) android(options []string) int {
	options, exitCode := c.takeTags("android", options)
	if exitCode != 0 {
		return exitCode
	}
	for _, option := range options {
		if strings.HasPrefix(option, "-") {
			return c.usage("unknown option for android: " + option)
		}
	}
	game, exitCode := c.resolveGame("android", options)
	if game == "" {
		return exitCode
	}
	c.reportTags()
	apk, id := c.buildAPK(game, false)
	if apk == "" {
		return c.summary("android")
	}
	c.playOnPhone(game, apk, id)
	return c.summary("android")
}

// buildAPK builds game for Android and packs it into a signed APK. A debug
// one, for golib android, goes into build/<game>/android/ and is signed with
// the debug key of this copy of GoLib; a release one, for golib dist
// --android, goes into build/<game>/dist/android/ with its licenses, and is
// signed with the game's own key. It returns the APK's path and the
// application ID, or "" after a failure.
func (c *cli) buildAPK(game string, release bool) (apk, id string) {
	host, ok := c.androidHost()
	if !ok {
		c.check("fail", fmt.Sprintf("Google's Android NDK has no build for %s/%s, so golib can't build Android games here", c.goos, c.goarch))
		return "", ""
	}
	if installedRevision(c.androidDir(androidNDKFolder)) == "" {
		c.check("fail", "the Android NDK isn't in .tools/android/: run golib android-sdk, which says what it downloads and under which license")
		return "", ""
	}
	dir := c.gameDir(game)
	shown := c.gameModule(game)
	info, _, err := readGameInfo(dir)
	if err != nil {
		c.check("fail", fmt.Sprintf("%s/%s: %v", shown, gameInfoFile, err))
		return "", ""
	}
	id = info.AndroidID
	if id == "" {
		id = defaultAndroidID(game)
	}
	versionCode, err := androidVersionCode(info.version)
	if err != nil {
		c.check("fail", fmt.Sprintf("%s/%s: %v", shown, gameInfoFile, err))
		return "", ""
	}
	if release && !info.versionGiven {
		c.check("fail", fmt.Sprintf("%s/%s has no \"version\": give it one, such as \"1.0.0\", which Android shows and compares to know an update", shown, gameInfoFile))
		return "", ""
	}
	if release && info.AndroidID == "" {
		c.check("warn", fmt.Sprintf("%s/%s has no \"androidID\", so the app is %s: give it one of your own, such as \"com.yourname.%s\", before players install it, since Android knows an app by it and it can't change after", shown, gameInfoFile, id, strings.TrimPrefix(id, "org.golib.")))
	}
	env := c.androidEnv(host)
	tags := c.withTags(androidTags)
	packages, err := c.listPackagesWith(dir, tags, env)
	if err != nil {
		c.check("fail", "could not inspect "+shown+" (see the Go errors above)")
		return "", ""
	}
	if isDir(filepath.Join(dir, "assets")) && !embedsAssets(packages) {
		c.check("fail", shown+"/assets/ would be missing from the Android build: add "+shown+"/assets.go, as the golib.EmbedAssets documentation shows")
		return "", ""
	}

	libDir := c.path("build", game, "android", "lib", androidABI)
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		c.check("fail", fmt.Sprintf("cannot create %s/: %v", c.shown(libDir), err))
		return "", ""
	}
	library := filepath.Join(libDir, "libmain.so")
	_, err = c.runGo(goCall{
		dir:  dir,
		args: []string{"build", "-buildmode=c-shared", "-trimpath", "-tags=" + tags, "-ldflags=" + androidLinkFlags(info), "-o", library, "."},
		env:  env,
	})
	if err != nil {
		c.check("fail", fmt.Sprintf("Android build failed for %s (see the Go errors above)", shown))
		return "", ""
	}
	os.Remove(filepath.Join(libDir, "libmain.h")) // the C header c-shared writes
	data, err := os.ReadFile(library)
	if err != nil {
		c.check("fail", fmt.Sprintf("cannot read %s: %v", c.shown(library), err))
		return "", ""
	}
	// raylib's native app glue gives the library the function Android's
	// NativeActivity calls first. A game whose main package never draws
	// through golib, such as a server for a game played in browsers, has
	// none, and its app would close as it opens.
	if !bytes.Contains(data, []byte(nativeActivityEntry)) {
		c.check("fail", fmt.Sprintf("%s doesn't run through golib.Run on Android, so its library has no %s and the app would close as it opens: golib android builds games that draw with golib, and a game that is something else, such as a server with its own Android app, builds that app its own way", shown, nativeActivityEntry))
		return "", ""
	}
	c.check("ok", fmt.Sprintf("built %s (%s) for 64-bit ARM phones", c.shown(library), fileSize(int64(len(data)))))

	manifest := apkManifest{id: id, label: info.Title, versionName: info.Version, versionCode: max(versionCode, 1), debuggable: !release}
	files := []apkFile{{name: "lib/" + androidABI + "/libmain.so", data: data}}
	usesNative := bytes.Contains(data, []byte(physicsMarker))
	if usesNative {
		native := c.androidNative(game)
		if native == "" {
			return "", ""
		}
		nativeData, err := c.strippedNative(host, native, filepath.Join(libDir, androidNativeName))
		if err != nil {
			c.check("fail", fmt.Sprintf("cannot put %s in the APK: %v", c.shown(native), err))
			return "", ""
		}
		files = append(files, apkFile{name: "lib/" + androidABI + "/" + androidNativeName, data: nativeData})
		c.check("ok", fmt.Sprintf("%s makes rigid bodies: the APK carries GoLib's native library, with Jolt Physics, as %s (%s)", shown, androidNativeName, fileSize(int64(len(nativeData)))))
	}
	icon, found, err := readIcon(filepath.Join(dir, iconFile))
	switch {
	case err != nil:
		c.check("fail", fmt.Sprintf("%s/%s: %v", shown, iconFile, err))
		return "", ""
	case found:
		manifest.icon = true
		files = append(files, iconFiles(id, encodePNG(resize(icon, apkIconSize)))...)
		if release {
			c.check("ok", fmt.Sprintf("%s/%s: the app's icon, at %d by %d pixels", shown, iconFile, apkIconSize, apkIconSize))
		}
	case release:
		c.check("info", fmt.Sprintf("%s has no %s, so the app shows Android's default icon: add a square PNG, ideally 256 by 256 pixels", shown, iconFile))
	}

	var key *rsa.PrivateKey
	var cert []byte
	var made bool
	if release {
		folder := c.path("build", game, "dist", "android")
		if err := os.RemoveAll(folder); err != nil {
			c.check("fail", fmt.Sprintf("cannot empty build/%s/dist/android/: %v", game, err))
			return "", ""
		}
		if err := os.MkdirAll(folder, 0o755); err != nil {
			c.check("fail", fmt.Sprintf("cannot create build/%s/dist/android/: %v", game, err))
			return "", ""
		}
		text, titles, ok := c.androidNotices(game, info, packages, usesNative)
		if !ok {
			return "", ""
		}
		files = append(files, apkFile{name: noticesFile, data: text})
		if err := os.WriteFile(filepath.Join(folder, noticesFile), text, 0o644); err != nil {
			c.check("fail", "cannot write "+noticesFile+": "+err.Error())
			return "", ""
		}
		c.check("ok", fmt.Sprintf("wrote %s into the APK and next to it, with the licenses of %s", noticesFile, joinWords(titles)))
		c.besideOnAndroid(game, info)
		keyPath := c.gameDir(game, androidKeyFolder, androidKeyFile)
		if key, cert, made, err = c.releaseKey(keyPath, info.Title); err != nil {
			c.check("fail", fmt.Sprintf("cannot read or make the game's signing key, %s/%s/%s: %v", shown, androidKeyFolder, androidKeyFile, err))
			return "", ""
		}
		if made {
			c.check("warn", fmt.Sprintf("made the game's signing key, %s/%s/%s, which signs every release of it from now on: back it up somewhere safe, outside this computer. An update signed with another key doesn't install over the game, and Google Play doesn't take it. The %s in that folder keeps the key out of any git repository", shown, androidKeyFolder, androidKeyFile, ".gitignore"))
		} else {
			c.check("ok", fmt.Sprintf("signed with the game's key, %s/%s/%s", shown, androidKeyFolder, androidKeyFile))
		}
		apk = filepath.Join(folder, fmt.Sprintf("%s-%s%s-android-arm64.apk", info.FileName, info.Version, c.tagsInName()))
	} else {
		keyPath := c.androidDir("debug-key.pem")
		if key, cert, made, err = loadSigningKey(keyPath, "GoLib debug"); err != nil {
			c.check("fail", fmt.Sprintf("cannot read or make the debug signing key: %v", err))
			return "", ""
		}
		if made {
			c.check("info", "made a debug signing key, .tools/android/debug-key.pem, which signs every debug APK built here: it never leaves this machine")
		}
		apk = c.path("build", game, "android", game+".apk")
	}
	if err := writeAPK(apk, manifest, files, key, cert); err != nil {
		c.check("fail", fmt.Sprintf("cannot write %s: %v", c.shown(apk), err))
		return "", ""
	}
	size := int64(0)
	if stat, err := os.Stat(apk); err == nil {
		size = stat.Size()
	}
	if release {
		c.check("ok", fmt.Sprintf("packed and signed %s (%s), version %s (code %d) of %s: share this file", c.shown(apk), fileSize(size), info.Version, manifest.versionCode, id))
	} else {
		c.check("ok", fmt.Sprintf("packed and signed %s (%s), a debug APK of %s", c.shown(apk), fileSize(size), id))
	}
	return apk, id
}

// The game's own signing key, for release APKs: in its folder, which goes
// with the game, in a folder of its own that git never takes.
const (
	androidKeyFolder = "keys"
	androidKeyFile   = "android-release.pem"
)

// releaseKey reads the game's signing key from path, or makes one there,
// named after the game, with a .gitignore beside it that keeps everything in
// its folder out of git, whichever repository the game is in.
func (c *cli) releaseKey(path, name string) (key *rsa.PrivateKey, cert []byte, made bool, err error) {
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return nil, nil, false, err
	}
	ignore := filepath.Join(folder, ".gitignore")
	if !isFile(ignore) {
		text := "# The game's signing key: never in a repository. Back it up instead.\n*\n"
		if err := os.WriteFile(ignore, []byte(text), 0o644); err != nil {
			return nil, nil, false, err
		}
	}
	key, cert, made, err = loadSigningKey(path, name)
	if err == nil && made {
		err = os.Chmod(path, 0o600)
	}
	return key, cert, made, err
}

// androidVersionCode is the versionCode Android compares to know an update,
// from the game's version: major, minor and patch, two digits each, so 1.2.3
// is 10203. The label of a version such as 1.2.0-beta doesn't count.
func androidVersionCode(v version) (uint32, error) {
	if v.major > 99 || v.minor > 99 || v.patch > 99 {
		return 0, fmt.Errorf("\"version\" %d.%d.%d has a part over 99, which Android's version code, two digits for each, can't hold", v.major, v.minor, v.patch)
	}
	return uint32(v.major)*10000 + uint32(v.minor)*100 + uint32(v.patch), nil
}

// androidNotices returns THIRD-PARTY-LICENSES.txt for game's Android build,
// and the titles in it: what dist lists for a desktop build, with raylib
// built into libmain.so from raylib-go's sources, and Jolt when the APK
// carries GoLib's native library. ok is false after a failure, reported.
func (c *cli) androidNotices(game string, info gameInfo, packages []goPackage, usesNative bool) (text []byte, titles []string, ok bool) {
	modules := thirdPartyModules(packages)
	notices := c.gameNotices(game, "libmain.so", modules, nil, false)
	for _, m := range modules {
		if m.Path != raylibModule {
			continue
		}
		archives, _ := filepath.Glob(filepath.Join(m.Dir, "libs", "raylib-*_*.tar.gz"))
		version := "(unknown version)"
		if len(archives) > 0 {
			version = strings.TrimPrefix(filepath.Base(archives[0]), "raylib-")
			version, _, _ = strings.Cut(version, "_")
		}
		n := notice{
			title: "raylib " + version,
			url:   "https://www.raylib.com",
			where: fmt.Sprintf("Built into libmain.so, from the sources in %s %s", m.Path, m.Version),
			files: []string{filepath.Join(m.Dir, "libs", "LICENSE")},
		}
		if more, found := raylibNotice(version); found {
			n.texts = append(n.texts, more)
		} else {
			c.check("warn", fmt.Sprintf("GoLib has no notices for the libraries inside raylib %s, so %s leaves them out: add tools/cli/notices/raylib-%s.txt (see docs/tooling.md)", version, noticesFile, version))
		}
		notices = append(notices, n)
	}
	if usesNative {
		notices = append(notices, joltNotice(androidNativeName+": GoLib's native library, for the rigid bodies", false))
	}
	text, err := thirdPartyNotices(info.Title, notices)
	if err != nil {
		c.check("fail", "cannot write "+noticesFile+": "+err.Error())
		return nil, nil, false
	}
	for _, n := range notices {
		titles = append(titles, n.title)
	}
	return text, titles, true
}

// besideOnAndroid says what becomes, on a phone, of the files game.json's
// "besideExecutable" lists: a phone shows players no files beside an app,
// and the game reads those in assets/ from inside itself, as it does on the
// desktop; the others it doesn't have.
func (c *cli) besideOnAndroid(game string, info gameInfo) {
	var inside, outside []string
	for _, p := range info.BesideExecutable {
		if strings.HasPrefix(filepath.ToSlash(p), "assets/") {
			inside = append(inside, p)
		} else {
			outside = append(outside, p)
		}
	}
	if len(inside) > 0 {
		c.check("info", fmt.Sprintf("%s, which %s's \"besideExecutable\" lists, stays inside the APK with the rest of assets/: players can't see an app's files on a phone", joinWords(inside), gameInfoFile))
	}
	if len(outside) > 0 {
		c.check("warn", fmt.Sprintf("%s, which %s's \"besideExecutable\" lists, isn't in assets/, so the APK doesn't carry it: move it into assets/ if the game needs it on a phone", joinWords(outside), gameInfoFile))
	}
}

// adbPath is adb, in the platform tools golib android-sdk downloads.
func (c *cli) adbPath() string {
	return c.androidDir(androidToolsFolder, c.executable("adb"))
}

// runADB runs adb with args and returns what it printed, both streams.
func (c *cli) runADB(args ...string) ([]byte, error) {
	if c.adb != nil {
		return c.adb(args...)
	}
	return exec.Command(c.adbPath(), args...).CombinedOutput()
}

// playOnPhone installs the APK on the phone connected over USB, starts it,
// and shows its log until it ends. With no phone, it says how to connect one.
func (c *cli) playOnPhone(game, apk, id string) {
	if c.adb == nil && !isFile(c.adbPath()) {
		c.check("info", fmt.Sprintf("adb isn't in .tools/android/%s/, so golib can't install the APK on a phone: run golib android-sdk", androidToolsFolder))
		return
	}
	output, err := c.runADB("devices")
	if err != nil {
		c.check("fail", fmt.Sprintf("adb couldn't list the phones: %v: %s", err, strings.TrimSpace(string(output))))
		return
	}
	phones, unauthorized := connectedPhones(output)
	if len(phones) == 0 {
		if unauthorized {
			c.check("fail", "the phone hasn't allowed USB debugging from this computer yet: allow it on the phone's screen, then run golib android "+game+" again")
			return
		}
		c.check("info", "no phone connected: to play it, connect a phone with USB debugging on (see docs/tooling.md#android) and run golib android "+game+" again")
		return
	}
	phone := phones[0]
	if len(phones) > 1 {
		c.check("info", fmt.Sprintf("%d phones connected: installing on %s, the first", len(phones), phone))
	}
	output, err = c.runADB("-s", phone, "install", "-r", "-d", apk)
	if err != nil || !bytes.Contains(output, []byte("Success")) {
		text := strings.TrimSpace(string(output))
		if strings.Contains(text, "INSTALL_FAILED_UPDATE_INCOMPATIBLE") {
			c.check("fail", fmt.Sprintf("the phone has %s already, signed with another key, and Android won't replace it: uninstall it, which deletes what it saved there, with: %s -s %s uninstall %s, then run golib android %s again", id, c.shown(c.adbPath()), phone, id, game))
			return
		}
		if strings.Contains(text, "INSTALL_FAILED_USER_RESTRICTED") {
			// Xiaomi's phones refuse apps from adb unless the developer
			// options allow them, and ask on the screen for each one.
			c.check("fail", fmt.Sprintf("the phone refused to install %s from this computer (INSTALL_FAILED_USER_RESTRICTED): on a Xiaomi, Redmi or POCO phone turn on \"Install via USB\" in the developer options, keep the phone unlocked and tap Install when it asks, then run golib android %s again", id, game))
			return
		}
		c.check("fail", fmt.Sprintf("adb couldn't install %s on %s: %s", c.shown(apk), phone, text))
		return
	}
	c.check("ok", fmt.Sprintf("installed %s on %s", id, phone))
	c.runADB("-s", phone, "shell", "am", "force-stop", id)
	// Started as the launcher starts it, so that its icon brings this run back
	// rather than starting the game again beside it.
	output, err = c.runADB("-s", phone, "shell", "am", "start", "-a", "android.intent.action.MAIN", "-c", "android.intent.category.LAUNCHER", "-n", id+"/android.app.NativeActivity")
	if err != nil || bytes.Contains(output, []byte("Error")) {
		c.check("fail", fmt.Sprintf("adb couldn't start %s: %s", id, strings.TrimSpace(string(output))))
		return
	}
	pid := ""
	for range 50 {
		output, err = c.runADB("-s", phone, "shell", "pidof", id)
		if pid = strings.TrimSpace(string(output)); err == nil && pid != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if pid == "" {
		c.check("fail", fmt.Sprintf("%s started and ended at once: see its log with %s -s %s logcat", id, c.shown(c.adbPath()), phone))
		return
	}
	c.check("ok", fmt.Sprintf("started %s on the phone: its log follows until it ends (Ctrl+C stops showing it)", id))
	interrupted := c.followLog(phone, id, pid)
	if interrupted {
		c.check("info", "stopped showing the log: the game goes on on the phone")
		return
	}
	c.check("ok", "the game ended")
}

// connectedPhones reads adb devices' list: the phones ready, and whether one
// is waiting for its owner to allow USB debugging.
func connectedPhones(list []byte) (phones []string, unauthorized bool) {
	lines := bufio.NewScanner(bytes.NewReader(list))
	for lines.Scan() {
		fields := strings.Fields(lines.Text())
		if len(fields) != 2 {
			continue
		}
		switch fields[1] {
		case "device":
			phones = append(phones, fields[0])
		case "unauthorized":
			unauthorized = true
		}
	}
	return phones, unauthorized
}

// followLog shows the log of the game's process, pid, on the phone, its own
// lines, raylib's, Go's panics and native crashes, until the process ends or
// Ctrl+C. It reports whether Ctrl+C stopped it.
func (c *cli) followLog(phone, id, pid string) (interrupted bool) {
	if c.adb != nil {
		return false // tests have no phone to follow
	}
	logcat := exec.Command(c.adbPath(), "-s", phone, "logcat", "--pid="+pid, "-v", "tag",
		"GoLib:V", "Go:V", "raylib:V", "libc:V", "AndroidRuntime:V", "*:S")
	logcat.Stdout, logcat.Stderr = c.stdout, c.stderr
	if err := logcat.Start(); err != nil {
		c.check("fail", fmt.Sprintf("cannot show the game's log: %v", err))
		return false
	}
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt)
	defer signal.Stop(interrupts)
	ended := make(chan struct{})
	go func() {
		for {
			output, err := exec.Command(c.adbPath(), "-s", phone, "shell", "pidof", id).Output()
			if err != nil || !slices.Contains(strings.Fields(string(output)), pid) {
				close(ended)
				return
			}
			time.Sleep(time.Second)
		}
	}()
	select {
	case <-ended:
	case <-interrupts:
		interrupted = true
	}
	time.Sleep(300 * time.Millisecond) // the last lines
	logcat.Process.Kill()
	logcat.Wait()
	return interrupted
}

// distAndroid builds game into a release APK, signed with the game's own
// key, into build/<game>/dist/android/: the file to share, which a phone
// installs once its owner allows apps from where it came from.
func (c *cli) distAndroid(game string) {
	apk, id := c.buildAPK(game, true)
	if apk == "" {
		return
	}
	c.check("info", "players open the APK on their phone, which asks them once to allow apps from where it came, a browser or a file app. Google Play takes Android App Bundles instead, which golib doesn't build yet (see docs/roadmap.md)")
	c.check("info", fmt.Sprintf("a phone with the debug build of golib android has %s signed with another key, so the APK doesn't install over it: uninstall it there first, which deletes its saves, as .tools/android/%s/adb uninstall %s does", id, androidToolsFolder, id))
}

// androidNativeName is golibnative's name inside an APK, in lib/arm64-v8a/:
// Android installs only the files there named lib*.so.
const androidNativeName = "libgolibnative.so"

// androidNativeFile is where golibnative for Android phones goes, as the
// Android job of .github/workflows/native.yml builds it.
func (c *cli) androidNativeFile() string {
	return c.path(".tools", "native", "android-arm64", "golibnative.so")
}

// strippedNative returns golibnative for the APK without the symbol tables
// that the release's build keeps, which make it 29 MB on the phone instead of
// 2: stripped by the NDK's llvm-strip into out, or as it is when the NDK has
// no llvm-strip.
func (c *cli) strippedNative(host, file, out string) ([]byte, error) {
	strip := c.androidDir(androidNDKFolder, "toolchains", "llvm", "prebuilt", host, "bin", c.executable("llvm-strip"))
	if !isFile(strip) {
		return os.ReadFile(file)
	}
	if output, err := exec.Command(strip, "--strip-unneeded", "-o", out, file).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("llvm-strip: %v: %s", err, strings.TrimSpace(string(output)))
	}
	return os.ReadFile(out)
}

// androidNative returns golibnative for Android phones, for a game that makes
// rigid bodies: downloaded from nativeRelease into .tools/native/
// android-arm64/ when the release has it, or built by hand there. It returns
// "" after a failure, reported.
func (c *cli) androidNative(game string) string {
	file := c.androidNativeFile()
	if sum, found := c.natives["android/arm64"]; found {
		url := fmt.Sprintf("https://github.com/%s/releases/download/%s/golibnative-android-arm64.so", nativeRepository, nativeRelease)
		downloaded, err := c.syncDownload(url, sum, file)
		if err != nil {
			c.check("fail", fmt.Sprintf("cannot download GoLib's native library %s for Android: %v", nativeRelease, err))
			return ""
		}
		if downloaded {
			c.check("ok", fmt.Sprintf("GoLib's native library %s for Android downloaded into .tools/native/android-arm64/", nativeRelease))
		}
		return file
	}
	if isFile(file) {
		c.check("info", fmt.Sprintf("GoLib's native library for Android, built by hand in .tools/native/android-arm64/ (%s has no Android build yet)", nativeRelease))
		return file
	}
	c.check("fail", fmt.Sprintf("%s makes rigid bodies, which need GoLib's native library on the phone too, and %s has no Android build yet: build one into .tools/native/android-arm64/golibnative.so (see native/README.md)", c.gameModule(game), nativeRelease))
	return ""
}
