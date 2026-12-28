package golib

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"golib/internal/device"
)

// listenDirEnv is the environment variable golib listen starts a game with:
// the folder to write the game's sounds in, as WAV files, instead of playing.
// See docs/tooling.md#listening.
const listenDirEnv = "GOLIB_LISTEN_DIR"

// listenListFile is the file, beside the WAV files, that lists them.
const listenListFile = "sounds.json"

// listening remembers every sound and music a game makes, for golib listen.
// In any other run it is off and holds nothing.
var listening = struct {
	sync.Mutex
	on    bool
	heard []heardSound
}{on: os.Getenv(listenDirEnv) != ""}

// heardSound is a sound or a music a game made, and the calls that made it.
type heardSound struct {
	sound *Sound
	music *Music
	calls []listenCall
}

// listenCall is a line of the game that called something on the way to making
// a sound. golib listen finds the sound's name there: the variable the call's
// result goes in.
type listenCall struct {
	File string `json:"file"`
	Line int    `json:"line"`
	In   string `json:"in"`   // the function the line is in, such as "main.init" for a package variable
	Call string `json:"call"` // the function it calls, such as "NewSound"
}

// listenedSound is what the list says about one sound. tools/cli/listen.go
// reads it.
type listenedSound struct {
	WAV    string       `json:"wav,omitempty"`   // its file, beside the list; "" when there is none
	Kind   string       `json:"kind"`            // "sound", "jfxr", "tune" or "file"
	Asset  string       `json:"asset,omitempty"` // the file in the assets folder it was read from
	Music  bool         `json:"music,omitempty"` // a Music, which loops
	Loops  bool         `json:"loops,omitempty"` // made to be played over and over
	Volume float32      `json:"volume"`          // what SetVolume was given before Run, 1 otherwise
	Error  string       `json:"error,omitempty"` // the mistake that keeps it from playing
	Skip   string       `json:"skip,omitempty"`  // why there is no WAV, when that is no mistake
	Calls  []listenCall `json:"calls"`           // from the call that made it outwards
}

// noteSound remembers a sound just made, under golib listen, and returns it.
func noteSound(sound *Sound) *Sound {
	if listening.on {
		listening.Lock()
		defer listening.Unlock()
		listening.heard = append(listening.heard, heardSound{sound: sound, calls: gameCalls()})
	}
	return sound
}

// noteMusic remembers a music just made, under golib listen, and returns it.
func noteMusic(music *Music) *Music {
	if listening.on {
		listening.Lock()
		defer listening.Unlock()
		listening.heard = append(listening.heard, heardSound{music: music, calls: gameCalls()})
	}
	return music
}

// gameCalls returns the lines outside this package that led to the call being
// made now, the innermost first.
func gameCalls() []listenCall {
	pcs := make([]uintptr, 32)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	var calls []listenCall
	called := ""
	for {
		frame, more := frames.Next()
		name := frame.Function
		if name != "" && !strings.HasPrefix(name, "golib.") && !strings.HasPrefix(name, "runtime.") {
			calls = append(calls, listenCall{File: frame.File, Line: frame.Line, In: name, Call: called})
		}
		called = functionName(name)
		if !more {
			return calls
		}
	}
}

// functionName returns the name a call of function is written with: NewSound
// for golib.NewSound, load for main.(*bank).load, and newOf for main.newOf[...].
func functionName(function string) string {
	function, _, _ = strings.Cut(function, "[")
	return function[strings.LastIndex(function, ".")+1:]
}

// writeListened writes every sound the game made before Run into dir, as WAV
// files, with a list of them. golib listen measures them.
func writeListened(dir string) error {
	listening.Lock()
	heard := listening.heard
	listening.Unlock()
	list := make([]listenedSound, 0, len(heard))
	for i, h := range heard {
		entry, data := h.render()
		entry.Calls = h.calls
		if data != nil {
			entry.WAV = fmt.Sprintf("%04d.wav", i+1)
			if err := os.WriteFile(filepath.Join(dir, entry.WAV), data, 0o644); err != nil {
				return fmt.Errorf("golib.Run: could not save a sound for golib listen: %w", err)
			}
		}
		list = append(list, entry)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("golib.Run: could not list the sounds for golib listen: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, listenListFile), append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("golib.Run: could not list the sounds for golib listen: %w", err)
	}
	return nil
}

// render makes the sound, or reads its file, and returns it as a WAV file with
// what the list says of it. There is no WAV file when it has a mistake or is
// music only the sound device can play.
func (h heardSound) render() (listenedSound, []byte) {
	var entry listenedSound
	var format string
	var data []byte
	var err error
	if h.music != nil {
		entry = listenedSound{Kind: "file", Asset: h.music.name, Music: true, Loops: true, Volume: h.music.volume}
		if h.music.tune != nil {
			entry.Kind, entry.Asset = "tune", ""
		}
		format, data, err = h.music.read()
	} else {
		s := h.sound
		entry = listenedSound{Kind: "file", Asset: s.name, Volume: s.volume}
		switch {
		case s.jfxr != "":
			entry.Kind = "jfxr"
		case s.name == "":
			entry.Kind = "sound"
			// A recipe with no fades is one made to loop: see SoundSpec.
			entry.Loops = s.spec.Attack < 0 && s.spec.Release < 0
		}
		format, data, err = s.encoded()
	}
	switch {
	case err != nil:
		entry.Error = err.Error()
		return entry, nil
	case data == nil:
		entry.Skip = "this machine doesn't play " + path.Ext(entry.Asset) + " files"
		return entry, nil
	case entry.Kind != "file" || strings.EqualFold(path.Ext(entry.Asset), ".jfxr"):
		return entry, data // GoLib made it: a WAV file already
	case format == ".xm" || format == ".mod":
		entry.Skip = format + " music is played note by note as the game runs, so there are no samples to write"
		return entry, nil
	}
	if data, err = decodedWAV(format, data); err != nil {
		entry.Error = fmt.Sprintf("golib: the sound %q could not be read: %v", entry.Asset, err)
		return entry, nil
	}
	return entry, data
}

// decodedWAV returns a sound file as a WAV file of 16-bit samples.
func decodedWAV(format string, data []byte) ([]byte, error) {
	wave, err := device.NewWave(format, data)
	if err != nil {
		return nil, err
	}
	defer device.UnloadWave(wave)
	decoded, channels, rate := device.WaveSamples(wave)
	if len(decoded) == 0 {
		return nil, errors.New("it holds no samples")
	}
	samples := make([]int16, len(decoded))
	for i, sample := range decoded {
		samples[i] = clipSample(int(math.Round(float64(sample) * math.MaxInt16)))
	}
	return wavOf(samples, channels, rate), nil
}
