//go:build !js

package device

import (
	"encoding/binary"
	"math"
	"testing"
	"time"
)

// loudness returns how loud a sine at hertz comes out of the filter, against
// how loud it went in, past the first samples, where the filter settles.
func loudness(f *lowPass, hertz float64) float64 {
	const frames = 4800
	samples := make([]float32, frames*2)
	for i := range frames {
		v := float32(math.Sin(2 * math.Pi * hertz * float64(i) / lowPassRate))
		samples[2*i], samples[2*i+1] = v, v
	}
	// As raylib-go gives them: a slice only half as long as the samples.
	f.process(samples[:frames], frames)
	peak := 0.0
	for _, v := range samples[frames:] {
		peak = max(peak, math.Abs(float64(v)))
	}
	return peak
}

func TestLowPassSoftensWhatIsHigh(t *testing.T) {
	f := &lowPass{}
	f.set(500)
	if got := loudness(f, 100); got < 0.95 {
		t.Errorf("100 Hz through a 500 Hz filter is %.3f as loud, want about all of it", got)
	}
	if got := loudness(f, 500); got < 0.65 || got > 0.75 {
		t.Errorf("500 Hz through a 500 Hz filter is %.3f as loud, want about 0.71, 3 dB down", got)
	}
	if got := loudness(f, 5000); got > 0.02 {
		t.Errorf("5,000 Hz through a 500 Hz filter is %.3f as loud, want about 40 dB down", got)
	}
}

func TestLowPassAtZeroLetsAllThrough(t *testing.T) {
	f := &lowPass{}
	f.set(500)
	f.set(0)
	if got := loudness(f, 15000); got < 0.99 {
		t.Errorf("15,000 Hz with the filter off is %.3f as loud, want all of it", got)
	}
}

// wavOf is a second of a sine as a WAV file, one channel of 16-bit samples.
func wavOf(hertz float64) []byte {
	const rate = 44100
	data := make([]byte, 0, 44+2*rate)
	le32 := func(v uint32) { data = binary.LittleEndian.AppendUint32(data, v) }
	le16 := func(v uint16) { data = binary.LittleEndian.AppendUint16(data, v) }
	data = append(data, "RIFF"...)
	le32(36 + 2*rate)
	data = append(data, "WAVEfmt "...)
	le32(16)
	le16(1)
	le16(1)
	le32(rate)
	le32(2 * rate)
	le16(2)
	le16(16)
	data = append(data, "data"...)
	le32(2 * rate)
	for i := range rate {
		le16(uint16(int16(20000 * math.Sin(2*math.Pi*hertz*float64(i)/rate))))
	}
	return data
}

// On a real sound device, the filter runs on the device's own thread, as a
// stream plays: the numbers it carries from sample to sample show it did.
func TestLowPassRunsOnAPlayingStream(t *testing.T) {
	if !OpenAudio() {
		t.Skip("no sound device")
	}
	defer CloseAudio()
	music, err := NewMusic(".wav", wavOf(220), true)
	if err != nil {
		t.Fatal(err)
	}
	defer UnloadMusic(music)
	SetMusicVolume(music, 0)
	SetMusicLowPass(music, 500)
	filter := lowPasses[music.Stream.Buffer]
	if filter == nil {
		t.Fatal("the stream has no filter after SetMusicLowPass")
	}
	PlayMusic(music)
	for range 50 {
		UpdateMusic(music)
		time.Sleep(10 * time.Millisecond)
	}
	StopMusic(music)
	if filter.left == [2]float32{} && filter.right == [2]float32{} {
		t.Error("half a second of a stream playing never reached its filter")
	}
}

// A sound and its aliases each have a filter of their own, which runs as it
// plays, and go on playing after their filters are unloaded with them.
func TestLowPassRunsOnPlayingSounds(t *testing.T) {
	if !OpenAudio() {
		t.Skip("no sound device")
	}
	defer CloseAudio()
	wave, err := NewWave(".wav", wavOf(220))
	if err != nil {
		t.Fatal(err)
	}
	defer UnloadWave(wave)
	first, ok := NewSound(wave)
	if !ok {
		t.Fatal("no sound from the wave")
	}
	alias := NewSoundAlias(first)
	for _, s := range []Sound{first, alias} {
		SetSoundVolume(s, 0)
		SetSoundLowPass(s, 500)
		PlaySound(s)
	}
	one, two := lowPasses[first.Stream.Buffer], lowPasses[alias.Stream.Buffer]
	if one == nil || two == nil || one == two {
		t.Fatalf("a sound's filter is %p and its alias's %p, want one each", one, two)
	}
	time.Sleep(300 * time.Millisecond)
	if one.left == [2]float32{} || two.left == [2]float32{} {
		t.Error("sounds playing for 0.3 s never reached their filters")
	}
	UnloadSoundAlias(alias)
	UnloadSound(first)
	if len(lowPasses) != 0 && (lowPasses[first.Stream.Buffer] != nil || lowPasses[alias.Stream.Buffer] != nil) {
		t.Error("filters stay listed after their sounds are unloaded")
	}
}
