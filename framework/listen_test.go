package golib

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// hearSounds turns listening on, as golib listen does, for the length of a
// test.
func hearSounds(t *testing.T) {
	t.Helper()
	listening.on, listening.heard = true, nil
	t.Cleanup(func() { listening.on, listening.heard = false, nil })
}

// readListened reads the list Run wrote in dir.
func readListened(t *testing.T, dir string) []listenedSound {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, listenListFile))
	if err != nil {
		t.Fatal(err)
	}
	var list []listenedSound
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	return list
}

// TestListen checks that Run writes the sounds made before it, with no window,
// when golib listen starts the game.
func TestListen(t *testing.T) {
	hearSounds(t)
	useAssets(t, map[string][]byte{
		"sounds/blip.wav":   wavOf([]int16{0, 1000, -2000, 500}, 2, 22050),
		"sounds/broken.wav": []byte("not a sound"),
		"music/theme.xm":    []byte("a module"),
	})
	NewSound(SoundSpec{Attack: -1, Release: -1})
	Laser().SetVolume(0.5)
	NewSoundJfxr(`{"sustain": 0.1}`)
	NewSoundFile("sounds/blip.wav")
	NewSoundFile("sounds/broken.wav")
	NewSoundFile("sounds/missing.wav")
	NewTune(TuneSpec{Voices: []Voice{{Notes: "c4 e4"}}}).SetVolume(0.25)
	NewTune(TuneSpec{Voices: []Voice{{Notes: "h4"}}})
	NewMusic("music/theme.xm")

	dir := t.TempDir()
	t.Setenv(listenDirEnv, dir)
	if err := Run(&quitGame{}, Config{}); err != nil {
		t.Fatal(err)
	}
	list := readListened(t, dir)
	want := []struct {
		kind, asset string
		wav         bool
		music, loop bool
		volume      float32
		err, skip   string
	}{
		{kind: "sound", wav: true, loop: true, volume: 1},
		{kind: "sound", wav: true, volume: 0.5},
		{kind: "jfxr", wav: true, volume: 1},
		{kind: "file", asset: "sounds/blip.wav", wav: true, volume: 1},
		{kind: "file", asset: "sounds/broken.wav", volume: 1, err: "could not be read"},
		{kind: "file", asset: "sounds/missing.wav", volume: 1, err: "missing.wav"},
		{kind: "tune", wav: true, music: true, loop: true, volume: 0.25},
		{kind: "tune", music: true, loop: true, volume: 1, err: `"h4"`},
		{kind: "file", asset: "music/theme.xm", music: true, loop: true, volume: 1, skip: "note by note"},
	}
	if len(list) != len(want) {
		t.Fatalf("Run listed %d sounds, want %d: %+v", len(list), len(want), list)
	}
	for i, w := range want {
		got := list[i]
		if got.Kind != w.kind || got.Asset != w.asset || got.Music != w.music || got.Loops != w.loop || got.Volume != w.volume {
			t.Errorf("sound %d: got %+v, want %+v", i, got, w)
		}
		if (got.WAV != "") != w.wav || !strings.Contains(got.Error, w.err) || (w.err == "") != (got.Error == "") ||
			!strings.Contains(got.Skip, w.skip) || (w.skip == "") != (got.Skip == "") {
			t.Errorf("sound %d: got file %q, error %q and skip %q, want %+v", i, got.WAV, got.Error, got.Skip, w)
		}
	}

	// The lines in this package, tests included, are left out: the first call
	// is the one that got into it.
	if call := list[1].Calls[0]; call.In != "testing.tRunner" || call.Call != "TestListen" || call.Line == 0 {
		t.Errorf("the laser was made by %+v, want the call of TestListen in testing.tRunner", call)
	}
	// A file keeps its channels and its rate, and GoLib's own sounds theirs.
	for i, w := range map[int][2]int{0: {1, soundSampleRate}, 3: {2, 22050}} {
		data, err := os.ReadFile(filepath.Join(dir, list[i].WAV))
		if err != nil {
			t.Fatal(err)
		}
		channels, rate := int(binary.LittleEndian.Uint16(data[22:])), int(binary.LittleEndian.Uint32(data[24:]))
		if channels != w[0] || rate != w[1] {
			t.Errorf("sound %d has %d channels at %d Hz, want %d at %d", i, channels, rate, w[0], w[1])
		}
	}
}

// TestListenOff checks that a game that isn't listened to remembers nothing.
func TestListenOff(t *testing.T) {
	NewSound(SoundSpec{})
	NewTune(TuneSpec{})
	if len(listening.heard) != 0 {
		t.Errorf("%d sounds were remembered with golib listen off", len(listening.heard))
	}
}

func TestFunctionName(t *testing.T) {
	for function, want := range map[string]string{
		"golib.NewSound":        "NewSound",
		"main.(*bank).load":     "load",
		"main.newOf[...]":       "newOf",
		"example.com/a/b.sound": "sound",
	} {
		if got := functionName(function); got != want {
			t.Errorf("functionName(%q) = %q, want %q", function, got, want)
		}
	}
}
