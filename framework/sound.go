package golib

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"path"
	"slices"
	"strings"
	"sync"

	"golib/internal/device"
)

// Waveform is the shape of a sound.
type Waveform int

// Waveforms, from the harshest to the softest.
const (
	WaveSquare   Waveform = iota // buzzy, like an 8-bit console
	WaveSaw                      // harsh and bright
	WaveTriangle                 // softer, a bit like a flute
	WaveSine                     // pure and smooth
	WaveNoise                    // hiss, for explosions and hits
)

const (
	soundSampleRate = 44100 // samples per second
	soundVoices     = 4     // copies of one sound that can play at the same time
)

// SoundSpec is the recipe for a sound effect: GoLib makes the sound from it, so
// games need no sound files. Fields left at their zero value get the default in
// their comment, so SoundSpec{} is a short beep.
//
//	shot := golib.NewSound(golib.SoundSpec{
//		Wave:      golib.WaveSquare,
//		Frequency: 1000,
//		Slide:     -4000, // the pitch falls: pew
//		Duration:  0.12,
//		Duty:      0.2,
//	})
//
// [Laser], [Explosion], [Pickup], [Jump], [Hurt] and [PowerUp] are ready-made
// recipes to start from.
type SoundSpec struct {
	Wave        Waveform // Shape of the sound. Default: WaveSquare.
	Frequency   float32  // Hz the sound starts at. Default: 440.
	Slide       float32  // Hz added every second; negative falls. Default: 0.
	Duration    float32  // Seconds the sound lasts. Default: 0.25.
	Attack      float32  // Seconds fading in, so the start doesn't click. Default: 0.005; negative for none, in a loop.
	Release     float32  // Seconds fading out at the end. Default: 0.05; negative for none, in a loop.
	Volume      float32  // Loudness, from 0 to 1. Default: 0.5.
	Duty        float32  // Part of each square wave that is high, from 0 to 1: 0.5 is even, 0.2 thin and nasal. Default: 0.5.
	Vibrato     float32  // Hz the pitch wobbles up and down. Default: 0, no wobble.
	VibratoRate float32  // Wobbles per second. Default: 12.

	// A tune's notes also fade as they sound, and can have a second wave a
	// little higher: see Voice.Decay and Voice.Detune.
	decay  float32 // seconds after which the sound is at a third of its loudness; 0 holds it
	detune float32 // cents higher a second wave sounds; 0 for none
}

// resolve returns the recipe with defaults applied and values kept in range.
func (spec SoundSpec) resolve() SoundSpec {
	if spec.Frequency <= 0 {
		spec.Frequency = 440
	}
	if spec.Duration <= 0 {
		spec.Duration = 0.25
	}
	if spec.Attack == 0 {
		spec.Attack = 0.005
	}
	if spec.Release == 0 {
		spec.Release = 0.05
	}
	if spec.Volume == 0 {
		spec.Volume = 0.5
	}
	if spec.Duty == 0 {
		spec.Duty = 0.5
	}
	if spec.VibratoRate == 0 {
		spec.VibratoRate = 12
	}
	spec.Duration = min(spec.Duration, 10)
	spec.Volume = max(0, min(spec.Volume, 1))
	spec.Duty = max(0.05, min(spec.Duty, 0.95))
	// A negative fade, none, stays negative: kept at 0 it would read as
	// unset, and resolving the recipe again, as samples does with the one
	// NewSound resolved, would give it the default fade back.
	spec.Attack = min(spec.Attack, spec.Duration)
	spec.Release = min(spec.Release, spec.Duration)
	return spec
}

// samples renders the sound as 16-bit samples, one channel, at
// soundSampleRate. The same recipe always gives the same samples, hiss
// included.
func (spec SoundSpec) samples() []int16 {
	spec = spec.resolve()
	samples := make([]int16, int(spec.Duration*soundSampleRate))
	step := 1 / float64(soundSampleRate)
	phase := 0.0
	noise := 0.0
	noiseState := uint32(0x2545f491) // a fixed seed keeps the hiss the same every time
	detuned := spec.detune != 0 && spec.Wave != WaveNoise
	ratio := math.Pow(2, float64(spec.detune)/1200)
	phase2 := 0.5 // the second wave starts half a cycle on, so the two don't start as one
	// Decay leaves the same share of the loudness at every sample: fade is
	// what it has left, and falls by fadeStep each sample, which comes to
	// e^(-seconds/decay) without an exponential every sample.
	fade, fadeStep := 1.0, 1.0
	if spec.decay > 0 {
		fadeStep = math.Exp(-step / float64(spec.decay))
	}
	for i := range samples {
		seconds := float64(i) * step

		frequency := float64(spec.Frequency) + float64(spec.Slide)*seconds
		if spec.Vibrato != 0 {
			frequency += float64(spec.Vibrato) * math.Sin(2*math.Pi*float64(spec.VibratoRate)*seconds)
		}
		frequency = max(20, min(frequency, soundSampleRate/2))

		phase += frequency * step
		for phase >= 1 {
			phase--
			// Noise holds one random value per wave, so its hiss follows the frequency.
			noiseState = noiseState*1664525 + 1013904223
			noise = float64(noiseState>>8)/float64(1<<24)*2 - 1
		}

		value := spec.shape(phase, noise)
		if detuned {
			phase2 += min(frequency*ratio, soundSampleRate/2) * step
			phase2 -= math.Floor(phase2)
			value = (value + spec.shape(phase2, noise)) / 2
		}
		loudness := spec.envelope(seconds)
		if spec.decay > 0 {
			loudness *= fade
			fade *= fadeStep
		}
		samples[i] = int16(value * loudness * float64(spec.Volume) * math.MaxInt16)
	}
	return samples
}

// shape returns the wave's value, from -1 to 1, at a point in its cycle.
func (spec SoundSpec) shape(phase, noise float64) float64 {
	switch spec.Wave {
	case WaveSaw:
		return 2*phase - 1
	case WaveTriangle:
		return 4*math.Abs(phase-0.5) - 1
	case WaveSine:
		return math.Sin(2 * math.Pi * phase)
	case WaveNoise:
		return noise
	default: // WaveSquare
		if phase < float64(spec.Duty) {
			return 1
		}
		return -1
	}
}

// envelope returns the loudness, from 0 to 1, at a moment of the sound: it
// fades in over Attack and out over Release.
func (spec SoundSpec) envelope(seconds float64) float64 {
	loudness := 1.0
	if spec.Attack > 0 && seconds < float64(spec.Attack) {
		loudness = seconds / float64(spec.Attack)
	}
	if left := float64(spec.Duration) - seconds; spec.Release > 0 && left < float64(spec.Release) {
		loudness = min(loudness, max(0, left)/float64(spec.Release))
	}
	return loudness
}

// wav wraps samples in a WAV file, which is what raylib reads from memory: one
// channel, at soundSampleRate.
func wav(samples []int16) []byte {
	return wavOf(samples, 1, soundSampleRate)
}

// wavOf wraps samples in a WAV file, the channels of each moment one after
// another, at rate moments a second.
func wavOf(samples []int16, channels, rate int) []byte {
	const headerSize = 44
	data := make([]byte, 0, headerSize+2*len(samples))
	putText := func(text string) { data = append(data, text...) }
	putUint32 := func(value uint32) { data = binary.LittleEndian.AppendUint32(data, value) }
	putUint16 := func(value uint16) { data = binary.LittleEndian.AppendUint16(data, value) }

	putText("RIFF")
	putUint32(uint32(headerSize - 8 + 2*len(samples)))
	putText("WAVE")
	putText("fmt ")
	putUint32(16) // the size of this block
	putUint16(1)  // uncompressed samples
	putUint16(uint16(channels))
	putUint32(uint32(rate))                // samples per second
	putUint32(uint32(rate * channels * 2)) // bytes per second
	putUint16(uint16(channels * 2))        // bytes per sample, all channels
	putUint16(16)                          // bits per sample
	putText("data")
	putUint32(uint32(2 * len(samples)))
	for _, sample := range samples {
		putUint16(uint16(sample))
	}
	return data
}

// soundFormats are the file types sound effects are read from, by extension:
// raylib reads the first four, and GoLib makes the sound in a .jfxr file.
var soundFormats = []string{".wav", ".ogg", ".mp3", ".qoa", ".jfxr"}

// Sound is a sound effect, ready to play: made in code with NewSound or one of
// the ready-made recipes, from jfxr settings with NewSoundJfxr, or read from a
// file with NewSoundFile. Keep it in the game's state, and play it as often as
// needed.
type Sound struct {
	spec   SoundSpec
	name   string // the file NewSoundFile was given; "" for a sound made in code
	jfxr   string // the settings NewSoundJfxr was given; "" for any other sound
	volume float32
	read   bool // the file has been read, successfully or not
	err    error
	voices []device.Sound // the same sound several times over, so it can overlap itself
	next   int
	pans   []float32 // each voice's side, so a plain Play puts a panned one back in the middle

	looping    bool         // Loop was called, and Stop wasn't since
	loop       device.Music // the sound as a stream, which the backend repeats without a gap
	loopData   []byte       // raylib streams from this, so it has to stay reachable
	loopLoaded bool
	loopPlaced bool    // LoopAt set the loop's volume and side
	lowPass    float32 // what SetLowPass was given
}

// NewSound returns the sound effect spec describes. It is made the first time
// it plays, so games can create their sounds before Run opens the window.
func NewSound(spec SoundSpec) *Sound {
	return noteSound(&Sound{spec: spec.resolve(), volume: 1})
}

// NewSoundFile returns the sound effect in the game's assets folder named
// name, which is relative to that folder and uses forward slashes, as in
// [ReadAsset]. The file is a .wav, .ogg, .mp3 or .qoa file, which the sound
// keeps whole in memory: use [NewMusic] for long tracks. It can also be a
// .jfxr file saved from jfxr, the sound effect maker at
// https://jfxr.frozenfractal.com: GoLib makes the sound from its settings, as
// jfxr does.
//
//	var coin = golib.NewSoundFile("sounds/coin.wav") // games/<game>/assets/sounds/coin.wav
//	var jump = golib.NewSoundFile("sounds/jump.jfxr")
//
// The file is read the first time the sound plays, even when there is no
// sound device, so a file that is missing or can't be read stops Run with an
// error under golib shot too.
func NewSoundFile(name string) *Sound {
	return noteSound(&Sound{name: name, volume: 1})
}

// NewSoundJfxr returns the sound effect that a .jfxr file with these contents
// would give NewSoundFile, with no file: jfxr settings, as JSON, written in
// the code or worked out as the game runs. Settings left out keep jfxr's
// defaults, as they do in a file.
//
//	var zap = golib.NewSoundJfxr(`{"waveform": "square", "sustain": 0.1, "decay": 0.2, "frequency": 880}`)
//
// A mistake in the settings is found the first time the sound plays, and
// stops Run with an error, as a mistake in a .jfxr file does. A game that
// makes many sounds this way, one for each set of settings, frees the ones it
// no longer needs with [Sound.Unload].
func NewSoundJfxr(settings string) *Sound {
	return noteSound(&Sound{jfxr: settings, volume: 1})
}

// Play plays the sound, over any copy of it that is already playing. Up to
// four copies sound at once; the fifth replaces the oldest.
//
// Nothing is heard when there is no sound device, so screenshots from golib
// shot stay silent.
func (s *Sound) Play() {
	s.play(1, 1)
}

// PlayWith plays the sound like Play, but louder, quieter, higher or lower,
// so that the same sound over and over doesn't tire the ear:
//
//	hit.PlayWith(1, golib.RandomFloat(0.9, 1.1))  // a little different every time
//	boom.PlayWith(0.4, 0.7)                       // far away: quieter and deeper
//
// volume goes from 0, silent, to 1, as loud as Play, under the sound's own
// [Sound.SetVolume] and the game's [SetVolume]. pitch is 1 for the sound as
// it is, 2 an octave higher and half as long, 0.5 an octave lower and twice
// as long, from 0.25 to 4. Both are kept inside those limits, and the next
// Play sounds as it always did.
func (s *Sound) PlayWith(volume, pitch float32) {
	s.play(playbackLimits(volume, pitch))
}

// play plays one copy of the sound, volume times as loud as the sound's own
// volume and pitch times its pitch.
func (s *Sound) play(volume, pitch float32) {
	s.playPanned(volume, pitch, 0)
}

// playPanned plays one copy of the sound as play does, from the side pan
// says: -1 left, 0 the middle, 1 right.
func (s *Sound) playPanned(volume, pitch, pan float32) {
	if !s.load() {
		return
	}
	if len(s.pans) != len(s.voices) {
		s.pans = make([]float32, len(s.voices))
	}
	voice := s.voices[s.next]
	device.SetSoundVolume(voice, s.volume*volume)
	device.SetSoundPitch(voice, pitch)
	if s.pans[s.next] != pan {
		device.SetSoundPan(voice, pan)
		s.pans[s.next] = pan
	}
	device.PlaySound(voice)
	s.next = (s.next + 1) % len(s.voices)
}

// PlayAt plays the sound as if it came from position in a 3D world, heard
// from what camera looks at, its Target, turned as the camera is: quieter
// the farther it is, silent past 50 meters, and from the left or the right.
// An explosion, a door, an enemy's step:
//
//	explosion.PlayAt(barrel.position, s.camera)
func (s *Sound) PlayAt(position Vector3, camera *Camera3D) {
	volume, pan := heardFrom(position, camera)
	if volume <= 0 {
		s.load() // a mistake in the file still shows
		return
	}
	s.playPanned(volume, 1, pan)
}

// LoopAt loops the sound, as Loop does, as if it came from position, as
// PlayAt plays it: an engine, a waterfall, a fire. Call it in every update
// the sound should go on, so its volume and its side follow it and the
// camera; Loop puts it back in the middle, and Stop stops it.
func (s *Sound) LoopAt(position Vector3, camera *Camera3D) {
	volume, pan := heardFrom(position, camera)
	if !s.startLoop() {
		return
	}
	device.SetMusicVolume(s.loop, s.volume*volume)
	device.SetMusicPan(s.loop, pan)
	s.loopPlaced = true
}

// The distances a sound is heard over in 3D: as loud as Play within
// soundNear meters, quieter farther away, and fading to silence over the
// last 10 meters before soundFar.
const (
	soundNear = 2
	soundFar  = 50
)

// heardFrom returns how loud a sound at position is from camera's target,
// from 0 to 1, and from which side, from -1, left, to 1, right.
func heardFrom(position Vector3, camera *Camera3D) (volume, pan float32) {
	if camera == nil {
		reportError(errors.New("golib: Sound.PlayAt and LoopAt need the camera the world is seen through"))
		return 1, 0
	}
	away := position.Sub(camera.Target)
	distance := away.Length()
	if distance >= soundFar {
		return 0, 0
	}
	volume = soundNear / max(distance, soundNear) * Clamp((soundFar-distance)/10, 0, 1)
	if distance > 1e-4 {
		// Never wholly in one ear, and in the middle up close.
		pan = Clamp(away.Scale(1/distance).Dot(camera.Right()), -1, 1) * 0.8 * min(1, distance/soundNear)
	}
	return volume, pan
}

// The pitches PlayWith takes: two octaves down and two octaves up.
const (
	minPitch = 0.25
	maxPitch = 4
)

// playbackLimits keeps a volume and a pitch inside what PlayWith takes.
func playbackLimits(volume, pitch float32) (float32, float32) {
	return Clamp(volume, 0, 1), Clamp(pitch, minPitch, maxPitch)
}

// Loop plays the sound over and over, with no gap, until Stop: an engine, an
// alarm, rain. Calling it while the sound loops changes nothing, so a game
// can call it in every update that wants the sound:
//
//	if thrusting {
//		engine.Loop()
//	} else {
//		engine.Stop()
//	}
//
// Play still plays copies over the loop. As with Play, nothing is heard when
// there is no sound device, under golib shot and in tests, but [Sound.Looping]
// reports the loop all the same.
func (s *Sound) Loop() {
	if !s.startLoop() {
		return
	}
	if s.loopPlaced {
		device.SetMusicVolume(s.loop, s.volume)
		device.SetMusicPan(s.loop, 0)
		s.loopPlaced = false
	}
}

// startLoop starts the loop if it isn't playing, and reports whether it is
// ready.
func (s *Sound) startLoop() bool {
	s.looping = true
	if !s.load() || !s.loadLoop() {
		return false
	}
	if !device.MusicPlaying(s.loop) {
		device.PlayMusic(s.loop)
	}
	return true
}

// Stop silences the sound: its loop, and every copy Play started.
func (s *Sound) Stop() {
	s.looping = false
	for _, voice := range s.voices {
		device.StopSound(voice)
	}
	if s.loopLoaded {
		device.StopMusic(s.loop)
	}
}

// Looping reports whether the sound loops: Loop was called, and Stop wasn't
// since.
func (s *Sound) Looping() bool {
	return s.looping
}

// SetVolume sets how loud this sound is, from 0 (silent) to 1 (full), under
// the volume [SetVolume] sets for everything. Use it to balance sound files
// that are louder than the rest. It works before the sound plays.
func (s *Sound) SetVolume(volume float32) {
	s.volume = max(0, min(volume, 1))
	for _, voice := range s.voices {
		device.SetSoundVolume(voice, s.volume)
	}
	if s.loopLoaded {
		device.SetMusicVolume(s.loop, s.volume)
	}
}

// SetLowPass softens what is higher than hertz in this sound, as if heard
// through a wall or under water, in its loop and its copies alike, those
// playing now too: 400 is through a wall, 1500 a muffled room, 0 lets all of
// it through again. It works before the sound plays, and can change every
// update, for a door that opens or a player who goes inside.
func (s *Sound) SetLowPass(hertz float32) {
	hertz = max(hertz, 0)
	if hertz == s.lowPass {
		return
	}
	s.lowPass = hertz
	for _, voice := range s.voices {
		device.SetSoundLowPass(voice, hertz)
	}
	if s.loopLoaded {
		device.SetMusicLowPass(s.loop, hertz)
	}
}

// load makes or reads the sound the first time it plays, and reports whether
// it is ready to play, which needs the sound device. Without one, a sound
// file is still read once, so that a mistake in it shows. A mistake is
// reported to Run every time the sound plays.
func (s *Sound) load() bool {
	if len(s.voices) > 0 {
		return true
	}
	if s.err != nil {
		reportError(s.err)
		return false
	}
	ready := audio.isReady()
	if !ready && ((s.name == "" && s.jfxr == "") || s.read) {
		return false // a sound made from a SoundSpec has no mistakes to find
	}
	s.read = true
	wave, err := s.wave()
	if err != nil {
		s.err = err
		reportError(err)
		return false
	}
	defer device.UnloadWave(wave)
	if !ready {
		return false
	}
	first, ok := device.NewSound(wave)
	if !ok {
		return false
	}
	s.voices = append(s.voices, first)
	for range soundVoices - 1 {
		s.voices = append(s.voices, device.NewSoundAlias(first))
	}
	for _, voice := range s.voices {
		device.SetSoundVolume(voice, s.volume)
		if s.lowPass > 0 {
			device.SetSoundLowPass(voice, s.lowPass)
		}
	}
	audio.track(s)
	return true
}

// encoded returns the sound as a file in memory and its type, such as ".wav":
// made from its spec, read from its file, or made from its .jfxr settings.
func (s *Sound) encoded() (format string, data []byte, err error) {
	if s.jfxr != "" {
		sound, err := parseJfxr([]byte(s.jfxr))
		if err != nil {
			return "", nil, fmt.Errorf("golib.NewSoundJfxr: %w", err)
		}
		return ".wav", wav(sound.samples()), nil
	}
	if s.name == "" {
		return ".wav", wav(s.spec.samples()), nil
	}
	format = strings.ToLower(path.Ext(s.name))
	if !slices.Contains(soundFormats, format) {
		return "", nil, fmt.Errorf("golib.NewSoundFile(%q): GoLib plays sound effects from %s files, not %q ones: convert the sound to one of those", s.name, strings.Join(soundFormats, ", "), format)
	}
	data, err = ReadAsset(s.name)
	if err != nil {
		return "", nil, fmt.Errorf("golib.NewSoundFile(%q): %w", s.name, err)
	}
	if format == ".jfxr" {
		sound, err := parseJfxr(data)
		if err != nil {
			return "", nil, fmt.Errorf("golib.NewSoundFile(%q): %w", s.name, err)
		}
		return ".wav", wav(sound.samples()), nil
	}
	return format, data, nil
}

// wave returns the sound's samples, made from its spec or read from its file.
func (s *Sound) wave() (device.Wave, error) {
	format, data, err := s.encoded()
	if err != nil {
		return device.Wave{}, err
	}
	wave, err := device.NewWave(format, data)
	if err != nil {
		return device.Wave{}, fmt.Errorf("golib: the sound %s could not be read: %w", s.describe(), err)
	}
	return wave, nil
}

// loadLoop makes the stream Loop plays, the first time it loops, and reports
// whether it is ready. It needs the voices loaded, and so a sound device.
func (s *Sound) loadLoop() bool {
	if s.loopLoaded {
		return true
	}
	format, data, err := s.encoded()
	if err != nil {
		s.err = err
		reportError(err)
		return false
	}
	stream, err := device.NewMusic(format, data, true)
	if err != nil {
		s.err = fmt.Errorf("golib: the sound %s could not be looped: %w", s.describe(), err)
		reportError(s.err)
		return false
	}
	s.loop, s.loopData, s.loopLoaded = stream, data, true
	device.SetMusicVolume(stream, s.volume)
	if s.lowPass > 0 {
		device.SetMusicLowPass(stream, s.lowPass)
	}
	return true
}

// describe names the sound in messages: its file, or "made in code".
func (s *Sound) describe() string {
	if s.jfxr != "" {
		return "made from jfxr settings"
	}
	if s.name == "" {
		return "made in code"
	}
	return fmt.Sprintf("%q", s.name)
}

// Unload frees the memory a sound holds, and stops it. A game that makes
// sounds as it runs, such as from jfxr settings it works out with
// [NewSoundJfxr], unloads each one it no longer needs, so they don't pile up.
// A sound made once, as a package variable, never needs it: Run frees every
// sound when it ends. An unloaded sound can still play: it is made or read
// again then.
func (s *Sound) Unload() {
	s.Stop()
	s.unload()
	audio.untrack(s)
}

// unload frees the sound, so that it is made or read again if a game runs
// again.
func (s *Sound) unload() {
	for i, voice := range s.voices {
		if i == 0 {
			device.UnloadSound(voice)
		} else {
			device.UnloadSoundAlias(voice)
		}
	}
	if s.loopLoaded {
		device.StopMusic(s.loop)
		device.UnloadMusic(s.loop)
	}
	s.voices, s.next, s.read, s.err = nil, 0, false, nil
	s.looping, s.loop, s.loopData, s.loopLoaded = false, device.Music{}, nil, false
}

// audioDevice is the sound device Run opens while a game plays. golib shot
// leaves it closed, so screenshots are silent and fast.
type audioDevice struct {
	sync.Mutex
	ready  bool
	volume float32
	sounds []*Sound // made while the device was open
	music  []*Music // played while the device was open
}

var audio = audioDevice{volume: 1}

// SetVolume sets how loud every sound is, from 0 (silent) to 1 (full). It
// works before Run too, so a game can start quiet.
func SetVolume(volume float32) {
	volume = max(0, min(volume, 1))
	audio.Lock()
	defer audio.Unlock()
	audio.volume = volume
	if audio.ready {
		device.SetMasterVolume(volume)
	}
}

// open starts the sound device. A game that plays nothing doesn't notice it.
func (a *audioDevice) open() {
	ready := device.OpenAudio()
	a.Lock()
	defer a.Unlock()
	a.ready = ready
	if a.ready {
		device.SetMasterVolume(a.volume)
	}
}

// close frees every sound and music that was made and closes the device.
func (a *audioDevice) close() {
	a.Lock()
	sounds, music, ready := a.sounds, a.music, a.ready
	a.sounds, a.music, a.ready = nil, nil, false
	a.Unlock()
	for _, sound := range sounds {
		sound.unload()
	}
	for _, track := range music {
		track.unload()
	}
	if ready {
		device.CloseAudio()
	}
}

func (a *audioDevice) isReady() bool {
	a.Lock()
	defer a.Unlock()
	return a.ready
}

// track remembers a sound, so close can free it.
func (a *audioDevice) track(sound *Sound) {
	a.Lock()
	defer a.Unlock()
	a.sounds = append(a.sounds, sound)
}

// untrack forgets a sound that was freed.
func (a *audioDevice) untrack(sound *Sound) {
	a.Lock()
	defer a.Unlock()
	a.sounds = slices.DeleteFunc(a.sounds, func(s *Sound) bool { return s == sound })
}

// trackMusic remembers a music the first time it is played, so that Run keeps
// it fed and reports what went wrong if it can't be read.
func (a *audioDevice) trackMusic(music *Music) {
	if music.tracked {
		return
	}
	music.tracked = true
	a.Lock()
	defer a.Unlock()
	a.music = append(a.music, music)
}

// updateMusic gives every playing music and looping sound the samples it
// needs for this frame, and reports the first music that could not be read. Run calls it once a
// frame: without it, music stops after a few seconds.
func (a *audioDevice) updateMusic() error {
	a.Lock()
	music := a.music
	a.Unlock()
	for _, track := range music {
		if track.err != nil {
			return track.err
		}
		if track.Playing() {
			device.UpdateMusic(track.stream)
		}
	}
	a.Lock()
	sounds := a.sounds
	a.Unlock()
	for _, sound := range sounds {
		if sound.looping && sound.loopLoaded {
			device.UpdateMusic(sound.loop)
		}
	}
	return nil
}

// Laser returns a falling zap, for shots.
func Laser() *Sound {
	return NewSound(SoundSpec{
		Wave: WaveSquare, Frequency: 1040, Slide: -5200, Duration: 0.14,
		Attack: 0.001, Release: 0.1, Volume: 0.35, Duty: 0.18, Vibrato: 18, VibratoRate: 35,
	})
}

// Explosion returns a low burst of noise, for things breaking apart.
func Explosion() *Sound {
	return NewSound(SoundSpec{
		Wave: WaveNoise, Frequency: 950, Slide: -620, Duration: 0.5,
		Attack: 0.001, Release: 0.45, Volume: 0.5, Vibrato: 8, VibratoRate: 9,
	})
}

// Pickup returns a bright blip that rises, for coins and collecting.
func Pickup() *Sound {
	return NewSound(SoundSpec{
		Wave: WaveSquare, Frequency: 1320, Slide: 900, Duration: 0.12,
		Attack: 0.001, Release: 0.08, Volume: 0.3,
	})
}

// Jump returns a soft rising note, for jumps.
func Jump() *Sound {
	return NewSound(SoundSpec{
		Wave: WaveTriangle, Frequency: 220, Slide: 760, Duration: 0.16,
		Attack: 0.001, Release: 0.1, Volume: 0.4, Vibrato: 8, VibratoRate: 18,
	})
}

// Hurt returns a harsh falling note, for taking damage.
func Hurt() *Sound {
	return NewSound(SoundSpec{
		Wave: WaveSaw, Frequency: 420, Slide: -900, Duration: 0.25,
		Attack: 0.001, Release: 0.2, Volume: 0.45,
	})
}

// PowerUp returns a rising fanfare, for upgrades and extra lives.
func PowerUp() *Sound {
	return NewSound(SoundSpec{
		Wave: WaveSquare, Frequency: 440, Slide: 540, Duration: 0.35,
		Attack: 0.002, Release: 0.12, Volume: 0.35, Duty: 0.25,
	})
}
