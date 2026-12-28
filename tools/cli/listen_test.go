package main

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"
)

// testWAV returns a WAV file of 16-bit samples, as golib.Run writes them.
func testWAV(rate int, channels ...[]float64) []byte {
	le := binary.LittleEndian
	size := 2 * len(channels) * len(channels[0])
	data := append([]byte("RIFF"), le.AppendUint32(nil, uint32(36+size))...)
	data = append(data, "WAVEfmt "...)
	data = le.AppendUint32(data, 16)
	data = le.AppendUint16(data, 1)
	data = le.AppendUint16(data, uint16(len(channels)))
	data = le.AppendUint32(data, uint32(rate))
	data = le.AppendUint32(data, uint32(rate*2*len(channels)))
	data = le.AppendUint16(data, uint16(2*len(channels)))
	data = le.AppendUint16(data, 16)
	data = append(data, "data"...)
	data = le.AppendUint32(data, uint32(size))
	for i := range channels[0] {
		for _, channel := range channels {
			data = le.AppendUint16(data, uint16(int16(max(-32768, min(math.Round(channel[i]*32768), 32767)))))
		}
	}
	return data
}

// sine returns seconds of a wave at hz, level high, at rate samples a second.
func sine(rate int, seconds, hz, level float64) []float64 {
	samples := make([]float64, int(seconds*float64(rate)))
	for i := range samples {
		samples[i] = level * math.Sin(2*math.Pi*hz*float64(i)/float64(rate))
	}
	return samples
}

func measureOf(t *testing.T, wav []byte) soundMeasures {
	t.Helper()
	track, err := readWAV(wav)
	if err != nil {
		t.Fatal(err)
	}
	return measure(track)
}

// TestLoudness checks the measure against the values EBU Tech 3341 gives for
// a sine at 1000 Hz in both channels: it is as loud, in LUFS, as its peak is
// high, in dBFS.
func TestLoudness(t *testing.T) {
	near := func(what string, got, want, off float64) {
		t.Helper()
		if math.Abs(got-want) > off {
			t.Errorf("%s: %.2f, want %.2f", what, got, want)
		}
	}
	for _, rate := range []int{22050, 44100, 48000} {
		for _, level := range []float64{-23, -33} {
			wave := sine(rate, 5, 1000, math.Pow(10, level/20))
			m := measureOf(t, testWAV(rate, wave, wave))
			near("loudness", m.Loudness, level, 0.1)
			near("peak", m.Peak, level, 0.1)
			near("one channel, which both speakers play", measureOf(t, testWAV(rate, wave)).Loudness, level, 0.1)
		}
	}
	// EBU Tech 3341's third case: the quiet parts don't count.
	quiet, loud := sine(44100, 10, 1000, math.Pow(10, -36.0/20)), sine(44100, 60, 1000, math.Pow(10, -23.0/20))
	wave := append(append(append([]float64{}, quiet...), loud...), quiet...)
	near("a loud part between quiet ones", measureOf(t, testWAV(44100, wave, wave)).Loudness, -23, 0.1)
	// Shorter than a block, and silent.
	near("a short sound", measureOf(t, testWAV(44100, sine(44100, 0.1, 1000, 0.1))).Loudness, -20, 0.3)
	near("silence", measureOf(t, testWAV(44100, make([]float64, 44100))).Loudness, quietest, 0)
}

// TestMeasure checks what golib listen measures besides the loudness.
func TestMeasure(t *testing.T) {
	for _, tt := range []struct {
		hz             float64
		low, mid, high float64
	}{{100, 1, 0, 0}, {1000, 0, 1, 0}, {8000, 0, 0, 1}} {
		m := measureOf(t, testWAV(44100, sine(44100, 1, tt.hz, 0.5)))
		if math.Abs(m.Low-tt.low) > 0.01 || math.Abs(m.Mid-tt.mid) > 0.01 || math.Abs(m.High-tt.high) > 0.01 {
			t.Errorf("%g Hz: low %.2f mid %.2f high %.2f, want %g %g %g", tt.hz, m.Low, m.Mid, m.High, tt.low, tt.mid, tt.high)
		}
	}
	late := append(make([]float64, 4410), sine(44100, 0.2, 500, 0.5)...)
	if m := measureOf(t, testWAV(44100, late)); math.Abs(m.Late-0.1) > 0.001 || math.Abs(m.Seconds-0.3) > 0.001 {
		t.Errorf("a sound after 0.1 s of silence: late %.3f of %.3f s", m.Late, m.Seconds)
	}
	if m := measureOf(t, testWAV(44100, sine(44100, 1, 500, 2))); m.Flattened < 0.5 || m.Peak < -0.01 {
		t.Errorf("a sound twice too loud: flattened %.2f, peak %.2f", m.Flattened, m.Peak)
	}
	if m := measureOf(t, testWAV(44100, sine(44100, 1, 500, 0.99))); m.Flattened != 0 {
		t.Errorf("a sound that fits: flattened %.4f", m.Flattened)
	}
	// 100 whole waves loop with no jump; a quarter more ends at the top of one.
	if m := measureOf(t, testWAV(44100, sine(44100, 1, 100, 0.5))); m.Seam > 1.1 {
		t.Errorf("whole waves: seam %.2f", m.Seam)
	}
	if m := measureOf(t, testWAV(44100, sine(44100, 1.0025, 100, 0.5))); m.Seam < 10 || m.End < 0.45 {
		t.Errorf("a wave cut at its top: seam %.2f, end %.2f", m.Seam, m.End)
	}
	if m := measureOf(t, testWAV(44100, nil)); m.Seconds != 0 || m.Loudness != quietest {
		t.Errorf("an empty sound: %+v", m)
	}
	for _, data := range []string{"", "RIFF", strings.Repeat("x", 60)} {
		if _, err := readWAV([]byte(data)); err == nil {
			t.Errorf("readWAV took %q", data)
		}
	}
}

// TestDrawSound checks where a sine is in its picture: a line at its
// frequency and nothing far from it.
func TestDrawSound(t *testing.T) {
	track, err := readWAV(testWAV(44100, sine(44100, 2, 1000, 0.5)))
	if err != nil {
		t.Fatal(err)
	}
	picture := drawSound(track)
	brightest, at := 0, 0
	for y := waveHeight; y < waveHeight+spectrumHeight; y++ {
		p := picture.RGBAAt(soundWidth/3, y)
		if light := int(p.R) + int(p.G) + int(p.B); light > brightest {
			brightest, at = light, y-waveHeight
		}
	}
	if hz := rowFrequency(at); hz < 930 || hz > 1070 {
		t.Errorf("the brightest row is at %.0f Hz, want 1000", hz)
	}
	if p := picture.RGBAAt(soundWidth/3, waveHeight+spectrumHeight/8); int(p.R)+int(p.G)+int(p.B) > 60 {
		t.Errorf("a sine at 1000 Hz drew %v at %.0f Hz", p, rowFrequency(spectrumHeight/8))
	}
	drawSound(soundtrack{channels: [][]float64{nil}, rate: 44100}) // an empty one draws nothing, and doesn't stop
}

func TestTimeStep(t *testing.T) {
	for seconds, want := range map[float64]float64{0.05: 0.01, 0.3: 0.05, 1: 0.1, 34: 5, 180: 20} {
		if got := timeStep(seconds); math.Abs(got-want) > 1e-9 {
			t.Errorf("timeStep(%g) = %g, want %g", seconds, got, want)
		}
	}
}

// soundsCode is a game's file with the ways games name their sounds; the line
// of each call is in TestNameSound.
const soundsCode = `package main

import "golib"

var theme = golib.NewTune(golib.TuneSpec{
	Tempo: 120,
})

var (
	click = newSfx(golib.SoundSpec{Frequency: float32(note(3))}, 1)
	a, b  = golib.Jump(), golib.Laser()
	bank  = struct{ hit, miss *golib.Sound }{
		hit:  golib.Hurt(),
		miss: golib.Explosion(),
	}
	named = map[string]*golib.Sound{"big boom": golib.Explosion()}
	list  = []*golib.Sound{golib.Pickup()}
)

func newSfx(spec golib.SoundSpec, gap int) *sfx {
	return &sfx{sound: golib.NewSound(spec)}
}

func (g *game) load() {
	g.wind = golib.NewSoundJfxr("{}")
	g.steps[2] = golib.NewSoundJfxr("{}")
	play(golib.NewSoundJfxr("{}"))
	return golib.PowerUp()
}
`

func TestNameSound(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sounds.go")
	writeFile(t, file, soundsCode)
	call := func(line int, in, called string) listenedCall {
		return listenedCall{File: filepath.ToSlash(file), Line: line, In: in, Call: called}
	}
	for _, tt := range []struct {
		want  string
		sound listenedSound
	}{
		{"theme", listenedSound{Calls: []listenedCall{call(5, "main.init", "NewTune")}}},
		{"click", listenedSound{Calls: []listenedCall{call(21, "main.newSfx", "NewSound"), call(10, "main.init", "newSfx")}}},
		{"a", listenedSound{Calls: []listenedCall{call(11, "main.init", "Jump")}}},
		{"b", listenedSound{Calls: []listenedCall{call(11, "main.init", "Laser")}}},
		{"bank.hit", listenedSound{Calls: []listenedCall{call(13, "main.init", "Hurt")}}},
		{"bank.miss", listenedSound{Calls: []listenedCall{call(14, "main.init", "Explosion")}}},
		{"named.big-boom", listenedSound{Calls: []listenedCall{call(16, "main.init", "Explosion")}}},
		{"list", listenedSound{Calls: []listenedCall{call(17, "main.init", "Pickup")}}},
		{"wind", listenedSound{Calls: []listenedCall{call(25, "main.(*game).load", "NewSoundJfxr")}}},
		{"steps.2", listenedSound{Calls: []listenedCall{call(26, "main.(*game).load", "NewSoundJfxr")}}},
		{"sound-7", listenedSound{Calls: []listenedCall{call(27, "main.(*game).load", "NewSoundJfxr")}}},
		{"sound-7", listenedSound{Calls: []listenedCall{call(28, "main.(*game).load", "PowerUp")}}},
		{"sound-7", listenedSound{Calls: []listenedCall{{File: "gone.go", Line: 1, In: "main.init", Call: "NewSound"}}}},
		{"sound-7", listenedSound{}},
		{"coin", listenedSound{Asset: "sounds/coin.jfxr", Calls: []listenedCall{call(5, "main.init", "NewTune")}}},
		{"a-b", listenedSound{Asset: "music/a b.ogg"}},
	} {
		if got := (gameSource{}).nameSound(tt.sound, 7); got != tt.want {
			t.Errorf("nameSound(%+v) = %q, want %q", tt.sound, got, tt.want)
		}
	}
	taken := map[string]bool{}
	for _, want := range []string{"hit", "hit-2", "Hit-3"} {
		if got := uniqueName(strings.TrimRight(want, "-23"), taken); got != want {
			t.Errorf("uniqueName gave %q, want %q", got, want)
		}
	}
}

// listenProject is a test project whose game rocks makes four sounds.
func listenProject(t *testing.T) *testProject {
	t.Helper()
	tp := newTestProject(t, "linux", "rocks")
	list, err := json.Marshal([]map[string]any{
		{"wav": "0001.wav", "kind": "sound", "volume": 1, "calls": []listenedCall{{File: tp.c.path("games", "rocks", "sounds.go"), Line: 3, In: "main.init", Call: "Laser"}}},
		{"wav": "0002.wav", "kind": "file", "asset": "sounds/boom.ogg", "volume": 0.5},
		{"kind": "file", "asset": "music/theme.xm", "music": true, "volume": 1, "skip": "no samples"},
		{"wav": "0004.wav", "kind": "tune", "music": true, "loops": true, "volume": 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, tp.c.path("games", "rocks", "sounds.go"), "package main\n\nvar zap = golib.Laser()\n")
	tp.sounds = map[string][]byte{
		"sounds.json": list,
		"0001.wav":    testWAV(44100, sine(44100, 0.5, 1000, 0.1)),
		"0002.wav":    testWAV(44100, sine(44100, 1.0025, 100, 0.5)),
		"0004.wav":    testWAV(44100, sine(44100, 1, 500, 2)),
	}
	return tp
}

func TestListen(t *testing.T) {
	tp := listenProject(t)
	// Twice, since the second time finds what the first saved.
	for range 2 {
		tp.stdout.Reset()
		if code := tp.c.listen([]string{"rocks"}); code != 0 {
			t.Fatalf("exit code %d:\n%s%s", code, tp.stdout.String(), tp.stderr.String())
		}
	}
	output := tp.stdout.String()
	for _, want := range []string{
		"[ok]   zap (sound): 0.50 s, -20.0 LUFS, peak -20.0 dB, low 0% mid 100% high 0%\n",
		"[warn] boom (sounds/boom.ogg): 1.0 s, ",
		", at volume 0.5, low 100% mid 0% high 0%: it stops before it has faded out",
		"[info] theme: not saved: no samples\n",
		"[warn] sound-4 (tune): ", "too loud to fit: ", "lower the Volume of its voices\n",
		"[info] 2 sound effects, half of them over ",
		"[ok]   in build/rocks/listen/: ",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("the output misses %q:\n%s", want, output)
		}
	}
	files := readFolder(t, tp.c.path("build", "rocks", "listen"))
	for _, name := range []string{"zap.wav", "zap.png", "boom.wav", "boom.png", "sound-4.wav", "sound-4.png", "sounds.json"} {
		if files[name] == "" {
			t.Errorf("build/rocks/listen/ has no %s", name)
		}
	}
	if len(files) != 7 {
		t.Errorf("build/rocks/listen/ holds %d files, want 7", len(files))
	}
	var reports []map[string]any
	if err := json.Unmarshal([]byte(files["sounds.json"]), &reports); err != nil {
		t.Fatal(err)
	}
	if r := reports[0]; r["name"] != "zap" || r["madeAt"] != "games/rocks/sounds.go:3" || r["seconds"] != 0.5 {
		t.Errorf("sounds.json says %v", r)
	}
	// The folder the game wrote in is gone.
	if left, _ := filepath.Glob(tp.c.path("build", "rocks", "listening-*")); len(left) != 0 {
		t.Errorf("left behind: %q", left)
	}
}

// TestListenOut checks --only, and that --out leaves alone what listen didn't
// save.
func TestListenOut(t *testing.T) {
	tp := listenProject(t)
	folder := tp.c.path("evidence")
	writeFile(t, filepath.Join(folder, "mine.wav"), "mine")
	if code := tp.c.listen([]string{"--out", folder}); code != 0 {
		t.Fatalf("exit code %d:\n%s", code, tp.stdout.String())
	}
	if code := tp.c.listen([]string{"--only=ZAP", "--out=" + folder, "rocks"}); code != 0 {
		t.Fatalf("exit code %d:\n%s", code, tp.stdout.String())
	}
	files := readFolder(t, folder)
	if len(files) != 4 || files["mine.wav"] != "mine" || files["zap.wav"] == "" || files["zap.png"] == "" {
		t.Errorf("the folder holds %d files, want mine.wav, zap.wav, zap.png and sounds.json", len(files))
	}
	// A sounds.json of someone else's is left alone too.
	writeFile(t, filepath.Join(folder, "sounds.json"), `{"mine": true}`)
	tp.stdout.Reset()
	if code := tp.c.listen([]string{"--out", folder}); code != 1 || !strings.Contains(tp.stdout.String(), "isn't one golib listen wrote") {
		t.Errorf("exit code %d:\n%s", code, tp.stdout.String())
	}
	if got := readFolder(t, folder)["sounds.json"]; got != `{"mine": true}` {
		t.Errorf("sounds.json was replaced by %s", got)
	}
}

func TestListenProblems(t *testing.T) {
	for _, tt := range []struct {
		name    string
		break_  func(tp *testProject)
		options []string
		want    string
	}{
		{"build fails", func(tp *testProject) { tp.failing = "build" }, nil, "[fail] build failed for games/rocks"},
		{"game doesn't start", func(tp *testProject) { tp.gameFails = true }, nil, "[fail] cannot start build/rocks/rocks: file not found"},
		{"game never ends", func(tp *testProject) { tp.gameHangs = true }, nil, "[fail] rocks didn't finish within 120 seconds and was stopped"},
		{"game fails", func(tp *testProject) { tp.gameCode = 3 }, nil, "[fail] rocks exited with code 3"},
		{"no list", func(tp *testProject) { tp.sounds = nil }, nil, "[fail] rocks ended without listing its sounds"},
		{"sound with a mistake", func(tp *testProject) {
			tp.sounds["sounds.json"] = []byte(`[{"kind": "file", "asset": "a/coin.wav", "error": "no such file"}]`)
		}, nil, "[fail] coin: no such file"},
		{"unknown name", nil, []string{"--only", "zap,pow"}, "[fail] there is no sound named pow: the game makes zap, boom, theme, sound-4"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tp := listenProject(t)
			if tt.break_ != nil {
				tt.break_(tp)
			}
			if code := tp.c.listen(tt.options); code != 1 || !strings.Contains(tp.stdout.String(), tt.want) {
				t.Errorf("exit code %d, want 1 and %q:\n%s", code, tt.want, tp.stdout.String())
			}
		})
	}
	tp := listenProject(t)
	tp.sounds = map[string][]byte{"sounds.json": []byte("[]")}
	if code := tp.c.listen(nil); code != 0 || !strings.Contains(tp.stdout.String(), "[info] rocks makes no sounds before golib.Run") {
		t.Errorf("a silent game: exit code %d:\n%s", code, tp.stdout.String())
	}
}

func TestListenUsage(t *testing.T) {
	for _, tt := range []struct {
		options []string
		want    string
	}{
		{[]string{""}, "listen got an empty argument"},
		{[]string{"--only"}, "listen --only needs the names of the sounds"},
		{[]string{"--out="}, "listen --out needs a folder"},
		{[]string{"--loud"}, "unknown option for listen: --loud"},
		{[]string{"rocks", "snake"}, "listen takes at most one game name (got: rocks snake)"},
	} {
		tp := listenProject(t)
		if code := tp.c.listen(tt.options); code != 2 || !strings.Contains(tp.stderr.String(), tt.want) {
			t.Errorf("listen %q: exit code %d and %q, want 2 and %q", tt.options, code, tp.stderr.String(), tt.want)
		}
		if len(tp.calls) != 0 || len(tp.games) != 0 {
			t.Errorf("listen %q: go or the game ran after a usage mistake", tt.options)
		}
	}
}
