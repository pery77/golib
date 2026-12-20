package main

import (
	"archive/zip"
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestAndroidIDs(t *testing.T) {
	for id, valid := range map[string]bool{
		"com.example.asteroids": true,
		"org.golib.my_game2":    true,
		"A.b":                   true,
		"asteroids":             false, // one word
		"com.example.2fast":     false, // a word starting with a digit
		"com.example.my-game":   false,
		"com..example":          false,
		"":                      false,
	} {
		if got := validAndroidID(id); got != valid {
			t.Errorf("validAndroidID(%q) = %v, want %v", id, got, valid)
		}
	}
	for game, want := range map[string]string{
		"asteroids":  "org.golib.asteroids",
		"my-game":    "org.golib.my_game",
		"Rocks2":     "org.golib.rocks2",
		"2fast":      "org.golib.game_2fast",
		"_privategm": "org.golib.game__privategm",
	} {
		if got := defaultAndroidID(game); got != want || !validAndroidID(got) {
			t.Errorf("defaultAndroidID(%q) = %q, want %q", game, got, want)
		}
	}

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, gameInfoFile), `{"androidID": "com.example.my-game"}`)
	if _, _, err := readGameInfo(dir); err == nil || !strings.Contains(err.Error(), `"androidID" is "com.example.my-game"`) {
		t.Errorf("a wrong androidID: got %v", err)
	}
	writeFile(t, filepath.Join(dir, gameInfoFile), `{"androidID": "com.example.rocks"}`)
	if info, _, err := readGameInfo(dir); err != nil || info.AndroidID != "com.example.rocks" {
		t.Errorf("androidID: got %q, %v", info.AndroidID, err)
	}
}

func TestAndroidSDKWaitsForTheLicense(t *testing.T) {
	tp := newTestProject(t, "windows")
	tp.c.fetch = func(url, path string) error {
		t.Errorf("downloaded %s before the license was accepted", url)
		return errors.New("no")
	}
	if code := tp.c.androidSDK(nil); code != 2 {
		t.Errorf("exit code %d, want 2", code)
	}
	if !strings.Contains(tp.stdout.String(), androidLicenseURL) || !strings.Contains(tp.stderr.String(), "golib android-sdk --accept-license") {
		t.Errorf("doesn't say where the license is and how to accept it:\n%s%s", tp.stdout.String(), tp.stderr.String())
	}
	if code := tp.c.androidSDK([]string{"--yes"}); code != 2 {
		t.Errorf("an unknown option: exit code %d, want 2", code)
	}
	if isDir(tp.c.androidDir()) {
		t.Error(".tools/android/ exists, though nothing was accepted")
	}

	tp = newTestProject(t, "linux")
	tp.c.goarch = "arm64"
	if code := tp.c.androidSDK([]string{acceptLicenseFlag}); code != 1 || !strings.Contains(tp.stdout.String(), "no build for linux/arm64") {
		t.Errorf("Linux on ARM: exit code %d, output:\n%s", code, tp.stdout.String())
	}
}

// fakeAndroidArchives serves zips in place of Google's, with their checksums
// in the tables golib checks against, and returns what was fetched.
func fakeAndroidArchives(t *testing.T, tp *testProject) *[]string {
	t.Helper()
	ndk, tools := androidNDKArchives, androidToolsArchives
	t.Cleanup(func() { androidNDKArchives, androidToolsArchives = ndk, tools })
	contents := map[string]string{
		androidRepository + "ndk.zip": zipOf(t, map[string]string{
			androidNDKFolder + "/source.properties":                                     "Pkg.Desc = Android NDK\nPkg.Revision = " + androidNDKRevision + "\n",
			androidNDKFolder + "/toolchains/llvm/prebuilt/windows-x86_64/bin/clang.exe": "clang",
		}),
		androidRepository + "tools.zip": zipOf(t, map[string]string{
			androidToolsFolder + "/source.properties": "Pkg.Revision=" + androidToolsRevision + "\n",
			androidToolsFolder + "/adb.exe":           "adb",
		}),
	}
	sum := func(name string) string {
		h := sha1.Sum([]byte(contents[androidRepository+name]))
		return hex.EncodeToString(h[:])
	}
	androidNDKArchives = map[string]androidArchive{"windows": {"ndk.zip", 100, sum("ndk.zip")}}
	androidToolsArchives = map[string]androidArchive{"windows": {"tools.zip", 10, sum("tools.zip")}}
	var fetched []string
	tp.c.fetch = func(url, path string) error {
		fetched = append(fetched, url)
		content, found := contents[url]
		if !found {
			return errors.New(url + " answered 404 Not Found")
		}
		writeFile(t, path, content)
		return nil
	}
	return &fetched
}

func TestAndroidSDKDownloads(t *testing.T) {
	tp := newTestProject(t, "windows")
	fetched := fakeAndroidArchives(t, tp)
	if code := tp.c.androidSDK([]string{acceptLicenseFlag}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	if len(*fetched) != 2 {
		t.Errorf("fetched %v, want the NDK and the platform tools", *fetched)
	}
	for _, path := range []string{
		filepath.Join(androidNDKFolder, "toolchains", "llvm", "prebuilt", "windows-x86_64", "bin", "clang.exe"),
		filepath.Join(androidToolsFolder, "adb.exe"),
	} {
		if !isFile(tp.c.androidDir(path)) {
			t.Errorf(".tools/android/%s is missing", filepath.ToSlash(path))
		}
	}
	if isDir(tp.c.androidDir("downloads")) {
		t.Error("the downloaded zips stayed in .tools/android/downloads/")
	}

	// Run again, it finds them there and downloads nothing.
	tp.stdout.Reset()
	*fetched = nil
	if code := tp.c.androidSDK([]string{acceptLicenseFlag}); code != 0 || len(*fetched) != 0 {
		t.Errorf("second run: exit code %d, fetched %v", code, *fetched)
	}
	if !strings.Contains(tp.stdout.String(), "[ok]   the Android NDK r30 in .tools/android/"+androidNDKFolder+"/") {
		t.Errorf("second run doesn't say the NDK is there:\n%s", tp.stdout.String())
	}

	// A file that isn't the one Google's index names is refused and removed.
	tp = newTestProject(t, "windows")
	fakeAndroidArchives(t, tp)
	androidNDKArchives["windows"] = androidArchive{"ndk.zip", 100, strings.Repeat("0", 40)}
	if code := tp.c.androidSDK([]string{acceptLicenseFlag}); code != 1 || !strings.Contains(tp.stdout.String(), "isn't the file Google's index names") {
		t.Errorf("a wrong checksum: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	if isFile(tp.c.androidDir("downloads", "ndk.zip")) || isDir(tp.c.androidDir(androidNDKFolder)) {
		t.Error("the wrong file was kept or unpacked")
	}
}

func TestUnzipTreeStaysInside(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.zip")
	writeFile(t, path, zipOf(t, map[string]string{"../outside.txt": "no"}))
	dir := t.TempDir()
	if err := unzipTree(path, dir); err == nil || !strings.Contains(err.Error(), "outside its folder") {
		t.Errorf("got %v, want a refusal", err)
	}
	if isFile(filepath.Join(filepath.Dir(dir), "outside.txt")) {
		t.Error("the file went outside the folder")
	}
}

// fakePhone stands for adb and a phone connected over USB: it answers adb's
// commands from its fields and records them.
type fakePhone struct {
	devices string // what adb devices prints
	install string // what adb install prints
	calls   [][]string
}

func (p *fakePhone) adb(args ...string) ([]byte, error) {
	p.calls = append(p.calls, args)
	switch {
	case args[0] == "devices":
		return []byte("List of devices attached\n" + p.devices), nil
	case slices.Contains(args, "install"):
		if !strings.Contains(p.install, "Success") {
			return []byte(p.install), errors.New("exit status 1")
		}
		return []byte(p.install), nil
	case slices.Contains(args, "pidof"):
		return []byte("4242\n"), nil
	}
	return nil, nil
}

// installFakeNDK puts what golib android looks for in .tools/android/.
func installFakeNDK(t *testing.T, tp *testProject) {
	t.Helper()
	writeFile(t, tp.c.androidDir(androidNDKFolder, "source.properties"), "Pkg.Revision = "+androidNDKRevision+"\n")
}

func TestAndroidBuildsAndPlays(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	writeFile(t, filepath.Join(tp.c.root, "games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.2.0", "androidID": "com.example.rocks"}`)
	phone := &fakePhone{devices: "0A1B2C3D\tdevice\n", install: "Performing Streamed Install\nSuccess\n"}
	tp.c.adb = phone.adb
	if code := tp.c.android([]string{"rocks"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}

	// The build: c-shared, cgo with the NDK's clang, the assets inside.
	var build goCall
	for _, call := range tp.calls {
		if call.args[0] == "build" {
			build = call
		}
	}
	if !slices.Contains(build.args, "-buildmode=c-shared") || !slices.Contains(build.args, "-tags="+androidTags) {
		t.Errorf("build arguments: %v", build.args)
	}
	env := strings.Join(build.env, "\n")
	for _, want := range []string{"GOOS=android", "GOARCH=arm64", "CGO_ENABLED=1", "--target=aarch64-linux-android24", "-DGRAPHICS_API_OPENGL_ES3"} {
		if !strings.Contains(env, want) {
			t.Errorf("the build's environment has no %s:\n%s", want, env)
		}
	}
	if flags := build.args[slices.IndexFunc(build.args, func(a string) bool { return strings.HasPrefix(a, "-ldflags=") })]; !strings.Contains(flags, "--wrap=fopen") || !strings.Contains(flags, "max-page-size=16384") || !strings.Contains(flags, "golib.gameVersion=1.2.0") {
		t.Errorf("link flags: %s", flags)
	}

	// The APK: the manifest and the library, signed.
	apk, err := os.ReadFile(filepath.Join(tp.c.root, "build", "rocks", "android", "rocks.apk"))
	if err != nil {
		t.Fatal(err)
	}
	files := checkAPK(t, apk)
	if files["lib/arm64-v8a/libmain.so"] != "the game, with "+nativeActivityEntry {
		t.Errorf("the APK's library: %q", files["lib/arm64-v8a/libmain.so"])
	}
	for _, text := range []string{"com.example.rocks", "Rocks", "1.2.0", "android.app.NativeActivity", "android.app.lib_name", "debuggable"} {
		if !bytes.Contains([]byte(files["AndroidManifest.xml"]), utf16Bytes(text)) {
			t.Errorf("the manifest doesn't hold %q", text)
		}
	}
	if !isFile(tp.c.androidDir("debug-key.pem")) {
		t.Error("no debug key in .tools/android/")
	}

	// The phone: installed over what was there, started.
	var commands []string
	for _, call := range phone.calls {
		commands = append(commands, strings.Join(call, " "))
	}
	all := strings.Join(commands, "\n")
	for _, want := range []string{"-s 0A1B2C3D install -r -d ", "-s 0A1B2C3D shell am start -a android.intent.action.MAIN -c android.intent.category.LAUNCHER -n com.example.rocks/android.app.NativeActivity"} {
		if !strings.Contains(all, want) {
			t.Errorf("adb wasn't asked to %q:\n%s", want, all)
		}
	}
	if !strings.Contains(tp.stdout.String(), "[ok]   started com.example.rocks on the phone") {
		t.Errorf("output:\n%s", tp.stdout.String())
	}

	// A second build signs with the same key.
	before, _ := os.ReadFile(tp.c.androidDir("debug-key.pem"))
	tp.c.android([]string{"rocks"})
	after, _ := os.ReadFile(tp.c.androidDir("debug-key.pem"))
	if !bytes.Equal(before, after) {
		t.Error("the second build made a new key")
	}
}

func TestAndroidFailures(t *testing.T) {
	// No NDK.
	tp := newTestProject(t, "windows", "rocks")
	if code := tp.c.android([]string{"rocks"}); code != 1 || !strings.Contains(tp.stdout.String(), "run golib android-sdk") {
		t.Errorf("without the NDK: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	// No phone: the APK is built, and golib says how to connect one.
	tp = newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	tp.c.adb = (&fakePhone{}).adb
	if code := tp.c.android([]string{"rocks"}); code != 0 || !strings.Contains(tp.stdout.String(), "[info] no phone connected") {
		t.Errorf("without a phone: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	// A phone that hasn't allowed this computer yet.
	tp = newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	tp.c.adb = (&fakePhone{devices: "0A1B2C3D\tunauthorized\n"}).adb
	if code := tp.c.android([]string{"rocks"}); code != 1 || !strings.Contains(tp.stdout.String(), "allow it on the phone's screen") {
		t.Errorf("an unauthorized phone: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	// The app is on the phone with another key.
	tp = newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	tp.c.adb = (&fakePhone{devices: "0A1B2C3D\tdevice\n", install: "Failure [INSTALL_FAILED_UPDATE_INCOMPATIBLE: signatures do not match]"}).adb
	if code := tp.c.android([]string{"rocks"}); code != 1 || !strings.Contains(tp.stdout.String(), "uninstall org.golib.rocks") {
		t.Errorf("another key: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	// A game that doesn't draw through golib, such as a server for a game
	// played in browsers, has no NativeActivity entry point.
	tp = newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	tp.noNativeActivity = true
	fake := &fakePhone{devices: "0A1B2C3D\tdevice\n"}
	tp.c.adb = fake.adb
	if code := tp.c.android([]string{"rocks"}); code != 1 || !strings.Contains(tp.stdout.String(), "doesn't run through golib.Run") {
		t.Errorf("no NativeActivity: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	if slices.ContainsFunc(fake.calls, func(args []string) bool { return slices.Contains(args, "install") }) {
		t.Error("an app that would close as it opens was installed")
	}

	// A Xiaomi phone that doesn't allow installs over USB.
	tp = newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	tp.c.adb = (&fakePhone{devices: "0A1B2C3D\tdevice\n", install: "Failure [INSTALL_FAILED_USER_RESTRICTED: Install canceled by user]"}).adb
	if code := tp.c.android([]string{"rocks"}); code != 1 || !strings.Contains(tp.stdout.String(), "Install via USB") {
		t.Errorf("installs over USB off: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	// An unknown option.
	if code := tp.c.android([]string{"rocks", "--release"}); code != 2 {
		t.Errorf("an unknown option: exit code %d", code)
	}
}

func TestConnectedPhones(t *testing.T) {
	phones, unauthorized := connectedPhones([]byte("List of devices attached\n0A1B2C3D\tdevice\nemulator-5554\toffline\nR58M\tunauthorized\nZY22\tdevice\n\n"))
	if !slices.Equal(phones, []string{"0A1B2C3D", "ZY22"}) || !unauthorized {
		t.Errorf("got %v, %v", phones, unauthorized)
	}
}

func utf16Bytes(s string) []byte {
	var out []byte
	for _, unit := range utf16.Encode([]rune(s)) {
		out = binary.LittleEndian.AppendUint16(out, unit)
	}
	return out
}

// checkAPK checks an APK's v2 signature as Android does, and returns its
// files by name.
func checkAPK(t *testing.T, apk []byte) map[string]string {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(apk), int64(len(apk)))
	if err != nil {
		t.Fatalf("the APK isn't a zip: %v", err)
	}
	files := map[string]string{}
	for _, f := range r.File {
		in, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var data bytes.Buffer
		data.ReadFrom(in)
		in.Close()
		files[f.Name] = data.String()
	}
	if len(r.File) == 0 || r.File[0].Name != "AndroidManifest.xml" {
		t.Errorf("the manifest isn't first")
	}

	// The signing block ends where the central directory starts.
	at := bytes.LastIndex(apk, []byte(zipEndOfDirectory))
	directory := int(binary.LittleEndian.Uint32(apk[at+16:]))
	if string(apk[directory-16:directory]) != apkSigBlockMagic {
		t.Fatal("no APK signing block before the central directory")
	}
	size := binary.LittleEndian.Uint64(apk[directory-24:])
	blockStart := directory - int(size) - 8
	if binary.LittleEndian.Uint64(apk[blockStart:]) != size {
		t.Fatal("the signing block's two sizes differ")
	}
	pairs := apk[blockStart+8 : directory-24]
	pairLength := binary.LittleEndian.Uint64(pairs)
	if binary.LittleEndian.Uint32(pairs[8:]) != apkSigV2ID {
		t.Fatal("the signing block holds no v2 signature")
	}
	value := pairs[12 : 8+pairLength]

	// The signer: signed data, signatures, public key.
	field := func(b []byte) ([]byte, []byte) {
		n := binary.LittleEndian.Uint32(b)
		return b[4 : 4+n], b[4+n:]
	}
	signers, _ := field(value)
	signer, _ := field(signers)
	signedData, rest := field(signer)
	signatures, rest := field(rest)
	publicKey, _ := field(rest)
	key, err := x509.ParsePKIXPublicKey(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	signature, _ := field(signatures)
	if binary.LittleEndian.Uint32(signature) != apkSigRSASHA256 {
		t.Fatal("not RSA with SHA-256")
	}
	sig, _ := field(signature[4:])
	sum := sha256.Sum256(signedData)
	if err := rsa.VerifyPKCS1v15(key.(*rsa.PublicKey), crypto.SHA256, sum[:], sig); err != nil {
		t.Fatalf("the signature doesn't verify: %v", err)
	}

	// The digest the signed data holds is the APK's, with the end of the
	// central directory pointing at the signing block, as v2 computes it.
	digests, _ := field(signedData)
	digest, _ := field(digests)
	want, _ := field(digest[4:])
	end := slices.Clone(apk[at:])
	binary.LittleEndian.PutUint32(end[16:], uint32(blockStart))
	if got := apkDigest(apk[:blockStart], apk[directory:at], end); !bytes.Equal(got, want) {
		t.Fatal("the APK's digest isn't the one signed")
	}
	return files
}

func TestAndroidVersionCode(t *testing.T) {
	for _, tt := range []struct {
		version string
		code    uint32
		fails   bool
	}{
		{"1.2.3", 10203, false},
		{"0.1.0", 100, false},
		{"2.0.0-beta", 20000, false},
		{"99.99.99", 999999, false},
		{"1.100.0", 0, true},
	} {
		v, err := parseVersion(tt.version)
		if err != nil {
			t.Fatalf("%s: %v", tt.version, err)
		}
		code, err := androidVersionCode(v)
		if (err != nil) != tt.fails || code != tt.code {
			t.Errorf("%s: code %d, error %v", tt.version, code, err)
		}
	}
}

// TestDistAndroid makes a release APK: named for sharing, signed with a key
// made in the game's folder and kept out of git, with the icon and the
// licenses inside, and resources.arsc stored and aligned, as Android 11
// and later ask of an app that targets them.
func TestDistAndroid(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	tp.addIcon(t, "rocks")
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.2.3", "fileName": "RocksInSpace", "androidID": "com.example.rocks", "besideExecutable": ["assets/locale", "README.txt"]}`)
	if code := tp.c.dist([]string{"rocks", "--android"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
	}
	out := tp.stdout.String()
	folder := tp.c.path("build", "rocks", "dist", "android")
	data, err := os.ReadFile(filepath.Join(folder, "RocksInSpace-1.2.3-android-arm64.apk"))
	if err != nil {
		t.Fatalf("%v, output:\n%s", err, out)
	}
	files := checkAPK(t, data)
	manifest := []byte(files["AndroidManifest.xml"])
	if bytes.Contains(manifest, utf16Bytes("debuggable")) {
		t.Error("a release APK is debuggable")
	}
	var code [4]byte
	binary.LittleEndian.PutUint32(code[:], 10203)
	if !bytes.Contains(manifest, code[:]) {
		t.Error("the manifest doesn't hold the version code 10203")
	}
	if files[apkIconPath] == "" || files["resources.arsc"] == "" {
		t.Error("the APK has no icon")
	}
	if !strings.Contains(files[noticesFile], "raylib") || !isFile(filepath.Join(folder, noticesFile)) {
		t.Errorf("the licenses aren't in the APK and next to it:\n%s", files[noticesFile])
	}
	r, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	for _, f := range r.File {
		if f.Name != "resources.arsc" {
			continue
		}
		offset, _ := f.DataOffset()
		if f.Method != zip.Store || offset%4 != 0 {
			t.Errorf("resources.arsc: method %d, data at %d", f.Method, offset)
		}
	}

	// The key, in the game's folder, with a .gitignore that keeps it there.
	key := tp.c.path("games", "rocks", androidKeyFolder, androidKeyFile)
	ignore, _ := os.ReadFile(filepath.Join(filepath.Dir(key), ".gitignore"))
	if !isFile(key) || !strings.Contains(string(ignore), "\n*\n") {
		t.Errorf("the key or its .gitignore is missing: %q", ignore)
	}
	for _, want := range []string{"[warn] made the game's signing key", "stays inside the APK", "README.txt, which game.json's \"besideExecutable\" lists, isn't in assets/", "version 1.2.3 (code 10203) of com.example.rocks"} {
		if !strings.Contains(out, want) {
			t.Errorf("the output doesn't say %q:\n%s", want, out)
		}
	}

	// The next release signs with the same key.
	before, _ := os.ReadFile(key)
	tp.stdout.Reset()
	if code := tp.c.dist([]string{"rocks", "--android"}); code != 0 || !strings.Contains(tp.stdout.String(), "[ok]   signed with the game's key") {
		t.Errorf("exit code %d, output:\n%s", code, tp.stdout.String())
	}
	after, _ := os.ReadFile(key)
	if !bytes.Equal(before, after) {
		t.Error("the second release made a new key")
	}
}

func TestDistAndroidFailures(t *testing.T) {
	// No version: Android needs one to know an update.
	tp := newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks"}`)
	if code := tp.c.dist([]string{"rocks", "--android"}); code != 1 || !strings.Contains(tp.stdout.String(), "has no \"version\"") {
		t.Errorf("without a version: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	// A version Android's code can't hold.
	tp = newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.100.0"}`)
	if code := tp.c.dist([]string{"rocks", "--android"}); code != 1 || !strings.Contains(tp.stdout.String(), "over 99") {
		t.Errorf("a part over 99: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	// No androidID: built, with a warning.
	tp = newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.0.0"}`)
	if code := tp.c.dist([]string{"rocks", "--android"}); code != 0 || !strings.Contains(tp.stdout.String(), "has no \"androidID\", so the app is org.golib.rocks") {
		t.Errorf("without an androidID: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	// Both at once.
	if code := tp.c.dist([]string{"rocks", "--android", "--web"}); code != 2 {
		t.Errorf("--android and --web: exit code %d", code)
	}
}

// TestAndroidDistOnlyTags: a tag game.json keeps to dist builds goes into
// a release APK's name, and golib android takes it too, to try that build on
// a phone, as shot and test do.
func TestAndroidDistOnlyTags(t *testing.T) {
	tp := newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	tp.c.adb = (&fakePhone{}).adb
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.0.0", "androidID": "com.example.rocks", "buildTags": {"demo": "dist"}}`)
	if code := tp.c.dist([]string{"rocks", "--android", "--tags", "demo"}); code != 0 {
		t.Fatalf("dist: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	if !isFile(tp.c.path("build", "rocks", "dist", "android", "rocks-1.0.0-demo-android-arm64.apk")) {
		t.Errorf("no demo APK, output:\n%s", tp.stdout.String())
	}
	if code := tp.c.android([]string{"rocks", "--tags", "demo"}); code != 0 {
		t.Errorf("android: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	for _, call := range tp.calls {
		if call.args[0] == "build" && !slices.Contains(call.args, "-tags="+androidTags+",demo") {
			t.Errorf("build arguments: %v", call.args)
		}
	}
}

// TestAndroidRigidBodies: a game that makes rigid bodies gets GoLib's native
// library in its APK, named as Android installs it, downloaded when the
// release has it for Android, and Jolt's notice in a release; without one,
// golib says where it goes.
func TestAndroidRigidBodies(t *testing.T) {
	// No Android build of the library, in the release or by hand.
	tp := newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	tp.rigidBodies = true
	tp.c.adb = (&fakePhone{}).adb
	if code := tp.c.android([]string{"rocks"}); code != 1 || !strings.Contains(tp.stdout.String(), "has no Android build yet: build one into .tools/native/android-arm64/golibnative.so") {
		t.Errorf("without the library: exit code %d, output:\n%s", code, tp.stdout.String())
	}

	// Built by hand.
	tp = newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	tp.rigidBodies = true
	tp.c.adb = (&fakePhone{}).adb
	writeFile(t, tp.c.androidNativeFile(), "golibnative for android/arm64, by hand")
	if code := tp.c.android([]string{"rocks"}); code != 0 || !strings.Contains(tp.stdout.String(), "built by hand in .tools/native/android-arm64/") {
		t.Fatalf("built by hand: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	apk, _ := os.ReadFile(tp.c.path("build", "rocks", "android", "rocks.apk"))
	if files := checkAPK(t, apk); files["lib/arm64-v8a/libgolibnative.so"] != "golibnative for android/arm64, by hand" {
		t.Errorf("the APK's native library: %q", files["lib/arm64-v8a/libgolibnative.so"])
	}

	// From the release, in a release APK with Jolt's notice.
	tp = newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	tp.rigidBodies = true
	content := "golibnative for android/arm64"
	tp.served["https://github.com/"+nativeRepository+"/releases/download/"+nativeRelease+"/golibnative-android-arm64.so"] = content
	tp.c.natives["android/arm64"] = sha256Hex([]byte(content))
	writeFile(t, tp.c.path("games", "rocks", gameInfoFile), `{"title": "Rocks", "version": "1.0.0", "androidID": "com.example.rocks"}`)
	if code := tp.c.dist([]string{"rocks", "--android"}); code != 0 {
		t.Fatalf("from the release: exit code %d, output:\n%s", code, tp.stdout.String())
	}
	apk, _ = os.ReadFile(tp.c.path("build", "rocks", "dist", "android", "rocks-1.0.0-android-arm64.apk"))
	files := checkAPK(t, apk)
	if files["lib/arm64-v8a/libgolibnative.so"] != content || !strings.Contains(files[noticesFile], "Jolt") {
		t.Errorf("the APK's library %q, notices:\n%s", files["lib/arm64-v8a/libgolibnative.so"], files[noticesFile])
	}

	// A game without rigid bodies carries no library.
	tp = newTestProject(t, "windows", "rocks")
	installFakeNDK(t, tp)
	tp.c.adb = (&fakePhone{}).adb
	tp.c.android([]string{"rocks"})
	apk, _ = os.ReadFile(tp.c.path("build", "rocks", "android", "rocks.apk"))
	if _, found := checkAPK(t, apk)["lib/arm64-v8a/libgolibnative.so"]; found {
		t.Error("a game without rigid bodies carries the native library")
	}
}
