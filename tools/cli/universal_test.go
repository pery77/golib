package main

import (
	"bytes"
	"debug/macho"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// universal joins copies for each processor as lipo does: Intel's first,
// each at its processor's page size, and Go's debug/macho reads it back.
func TestUniversal(t *testing.T) {
	arm, intel := fakeMachO("arm64", "for Apple silicon"), fakeMachO("amd64", "for Intel")
	joined, err := universal([]byte(arm), []byte(intel))
	if err != nil {
		t.Fatal(err)
	}
	fat, err := macho.NewFatFile(bytes.NewReader(joined))
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		cpu     macho.Cpu
		align   uint32
		content string
	}{
		{macho.CpuAmd64, 12, intel},
		{macho.CpuArm64, 14, arm},
	}
	if len(fat.Arches) != len(want) {
		t.Fatalf("%d copies, want %d", len(fat.Arches), len(want))
	}
	for i, w := range want {
		a := fat.Arches[i]
		if a.Cpu != w.cpu || a.Align != w.align || a.Offset%(1<<w.align) != 0 {
			t.Errorf("copy %d: %v aligned to 2^%d at %d, want %v aligned to 2^%d", i, a.Cpu, a.Align, a.Offset, w.cpu, w.align)
		}
		if got := string(joined[a.Offset : a.Offset+a.Size]); got != w.content {
			t.Errorf("copy %d holds %q, want %q", i, got, w.content)
		}
	}
	if archs, err := machOArchs(joined); err != nil || !slices.Equal(archs, []string{"amd64", "arm64"}) {
		t.Errorf("machOArchs = %q, %v; want amd64 and arm64", archs, err)
	}

	// A universal file's copies join others, once each.
	thin, _ := universal([]byte(intel))
	if again, err := universal(thin, []byte(arm)); err != nil || !bytes.Equal(again, joined) {
		t.Errorf("joining a universal file with Intel's copy and Apple silicon's: %v, want the same file", err)
	}
	if _, err := universal(joined, []byte(arm)); err == nil || err.Error() != "two copies for arm64" {
		t.Errorf("two copies for one processor: %v, want an error", err)
	}
	if _, err := universal([]byte("not a program")); err == nil || !strings.HasPrefix(err.Error(), "not a macOS program or library") {
		t.Errorf("a file that isn't Mach-O: %v, want an error", err)
	}
}

// A game with a language model carries golibllm universal, joined from this
// Mac's in .tools/llm/ and the other processor's, downloaded beside it.
func TestLanguageModelsInTheMacOSApp(t *testing.T) {
	tp := newTestProject(t, "darwin", "rocks")
	tp.languageModels = true
	writeFile(t, filepath.Join(tp.c.llmDir(), "golibllm.dylib"), fakeMachO("amd64", "golibllm here"))
	if code := tp.c.dist(nil); code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, tp.stdout.String())
	}
	app := tp.c.path("build", "rocks", "dist", "rocks", "rocks.app")
	frameworks := readFolder(t, filepath.Join(app, "Contents", "Frameworks"))
	got := machOContents(frameworks["golibllm.dylib"])
	if len(got) != 2 || got["amd64"] != "golibllm here" || got["arm64"] != "golibllm for darwin/arm64" {
		t.Errorf("rocks.app/Contents/Frameworks/golibllm.dylib holds %q, want this Mac's copy and the release's for arm64", got)
	}
	if !isFile(tp.c.path(".tools", "llm-darwin-arm64", "golibllm.dylib")) {
		t.Error("the copy for arm64 wasn't kept in .tools/llm-darwin-arm64/")
	}
	if !slices.Contains(tp.signed, filepath.Join(app, "Contents", "Frameworks", "golibllm.dylib")) {
		t.Errorf("signed %q, without golibllm.dylib", tp.signed)
	}
}

// A Steamworks API with no copy for one processor goes in the app, with a
// warning that the game can't load it on those Macs.
func TestSteamNotUniversal(t *testing.T) {
	tp := steamProject(t, "darwin")
	if err := os.WriteFile(tp.c.steamFile(), []byte(fakeMachO("amd64", "osx, Intel only")), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := tp.c.dist([]string{"--tags", "steam"}); code != 0 {
		t.Fatalf("exit code %d, output:\n%s", code, tp.stdout.String())
	}
	if want := "[warn] the Steamworks API, libsteam_api.dylib, has no copy for arm64, only for amd64, so the game can't load it on those Macs: use a newer one\n"; !strings.Contains(tp.stdout.String(), want) {
		t.Errorf("output:\n%s\nwant a warning:\n%s", tp.stdout.String(), want)
	}
}

// A dist build whose executable didn't take the path of the app's libffi,
// as when a newer ffi renamed its variable, fails instead of making an app
// that stops as it starts.
func TestMacLibffiPathChecked(t *testing.T) {
	tp := newTestProject(t, "darwin", "rocks")
	tp.ffiRenamed = true
	if code := tp.c.dist(nil); code != 1 || !strings.Contains(tp.stdout.String(), "[fail] github.com/jupiterrider/ffi v0.7.0 didn't take the path of the app's libffi, so the game would stop as it starts") {
		t.Errorf("exit code %d, output:\n%s", code, tp.stdout.String())
	}
}
