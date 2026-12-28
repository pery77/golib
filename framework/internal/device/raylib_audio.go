//go:build !js

package device

import (
	"errors"
	"slices"

	rl "github.com/gen2brain/raylib-go/raylib"
)

// OpenAudio starts the sound device and reports whether it is ready. A game
// on a machine with no sound plays on in silence.
func OpenAudio() bool {
	rl.InitAudioDevice()
	return rl.IsAudioDeviceReady()
}

// CloseAudio closes the sound device.
func CloseAudio() {
	rl.CloseAudioDevice()
}

// SetMasterVolume sets how loud everything is, from 0 to 1.
func SetMasterVolume(volume float32) {
	rl.SetMasterVolume(volume)
}

// PlayableFormats returns the sound file formats this machine decodes, in
// the order to prefer them when there is a choice. raylib reads all of them:
// the tracker modules are music only, which package golib knows. A format
// missing from this list is one the machine cannot play at all, and package
// golib looks for another file rather than stopping the game: see the web
// backend, where a browser decodes only the first three.
func PlayableFormats() []string {
	return []string{".ogg", ".mp3", ".wav", ".qoa", ".xm", ".mod"}
}

// NewWave reads the samples of a sound file held in memory, or says why it
// couldn't. format is the file's extension, such as ".wav".
func NewWave(format string, data []byte) (Wave, error) {
	// Without the window, raylib would otherwise print a line for each file.
	rl.SetTraceLogLevel(rl.LogWarning)
	wave := rl.LoadWaveFromMemory(format, data, int32(len(data)))
	if !rl.IsWaveValid(wave) {
		return Wave{}, errors.New("raylib could not read it: see the raylib warnings above")
	}
	return wave, nil
}

// WaveSamples returns the samples NewWave read, from -1 to 1, the channels of
// each moment one after another, with how many channels there are and how many
// moments a second. golib listen measures them.
func WaveSamples(wave Wave) (samples []float32, channels, rate int) {
	if wave.FrameCount == 0 || wave.Channels == 0 {
		return nil, 0, 0
	}
	loaded := rl.LoadWaveSamples(wave)
	defer rl.UnloadWaveSamples(loaded)
	return slices.Clone(loaded), int(wave.Channels), int(wave.SampleRate)
}

// UnloadWave frees the samples NewWave read.
func UnloadWave(wave Wave) {
	rl.UnloadWave(wave)
}

// NewSound makes a sound ready to play from a wave, and reports whether it
// is ready. It needs the sound device.
func NewSound(wave Wave) (Sound, bool) {
	sound := rl.LoadSoundFromWave(wave)
	if sound.FrameCount == 0 {
		return Sound{}, false
	}
	return sound, true
}

// NewSoundAlias returns another voice of a sound, which plays the same
// samples on its own, so the sound can overlap itself.
func NewSoundAlias(sound Sound) Sound {
	return rl.LoadSoundAlias(sound)
}

// UnloadSound frees a sound made by NewSound.
func UnloadSound(sound Sound) {
	delete(lowPasses, sound.Stream.Buffer)
	rl.UnloadSound(sound)
}

// UnloadSoundAlias frees a voice made by NewSoundAlias.
func UnloadSoundAlias(sound Sound) {
	delete(lowPasses, sound.Stream.Buffer)
	rl.UnloadSoundAlias(sound)
}

// PlaySound plays a sound from its start, over any copy already playing.
func PlaySound(sound Sound) {
	rl.PlaySound(sound)
}

// StopSound silences a sound.
func StopSound(sound Sound) {
	rl.StopSound(sound)
}

// SetSoundVolume sets how loud a sound plays, from 0 to 1.
func SetSoundVolume(sound Sound, volume float32) {
	rl.SetSoundVolume(sound, volume)
}

// SetSoundPan sets which side a sound plays from: -1 left, 0 the middle,
// 1 right.
func SetSoundPan(sound Sound, pan float32) {
	rl.SetSoundPan(sound, pan)
}

// SetMusicPan sets which side a music plays from: -1 left, 0 the middle, 1
// right.
func SetMusicPan(music Music, pan float32) {
	rl.SetMusicPan(music, pan)
}

// SetSoundLowPass softens what is higher than hertz in a sound; 0 lets all of
// it through.
func SetSoundLowPass(sound Sound, hertz float32) {
	setLowPass(sound.Stream, hertz)
}

// SetMusicLowPass softens what is higher than hertz in a music; 0 lets all of
// it through.
func SetMusicLowPass(music Music, hertz float32) {
	setLowPass(music.Stream, hertz)
}

// lowPasses are the streams that have a filter, by their buffer. A filter
// stays on its stream once there, letting all through at 0: raylib-go's
// DetachAudioStreamProcessor can't tell one filter's callback from another's.
var lowPasses = map[*rl.AudioBuffer]*lowPass{}

// setLowPass sets a stream's filter, giving it one the first time.
func setLowPass(stream rl.AudioStream, hertz float32) {
	filter := lowPasses[stream.Buffer]
	if filter == nil {
		if hertz <= 0 {
			return
		}
		filter = &lowPass{}
		lowPasses[stream.Buffer] = filter
		attachLowPass(stream, filter)
	}
	filter.set(hertz)
}

// SetSoundPitch sets how high a sound plays: 1 as it is, 2 an octave higher.
func SetSoundPitch(sound Sound, pitch float32) {
	rl.SetSoundPitch(sound, pitch)
}

// NewMusic opens a stream of sound from a file held in memory, repeating with
// no gap when looping, or says why it couldn't. format is the file's
// extension, such as ".ogg". The data has to stay reachable while the music
// plays: the backend streams from it.
func NewMusic(format string, data []byte, looping bool) (Music, error) {
	stream := rl.LoadMusicStreamFromMemory(format, data, int32(len(data)))
	if !rl.IsMusicValid(stream) {
		return Music{}, errors.New("raylib could not read it: see the raylib warnings above")
	}
	stream.Looping = looping
	return stream, nil
}

// PlayMusic starts a music from its beginning.
func PlayMusic(music Music) {
	rl.PlayMusicStream(music)
}

// PauseMusic stops a music where it is, for ResumeMusic to carry on.
func PauseMusic(music Music) {
	rl.PauseMusicStream(music)
}

// ResumeMusic carries on a paused music.
func ResumeMusic(music Music) {
	rl.ResumeMusicStream(music)
}

// StopMusic stops a music and goes back to its beginning.
func StopMusic(music Music) {
	rl.StopMusicStream(music)
}

// UpdateMusic gives a playing music the samples it needs for this frame.
// Without it every frame, music stops after a few seconds.
func UpdateMusic(music Music) {
	rl.UpdateMusicStream(music)
}

// SetMusicVolume sets how loud a music plays, from 0 to 1.
func SetMusicVolume(music Music, volume float32) {
	rl.SetMusicVolume(music, volume)
}

// SetMusicPitch plays a music faster and higher, or slower and lower: 1 as
// it is, 2 twice as fast and an octave up.
func SetMusicPitch(music Music, pitch float32) {
	rl.SetMusicPitch(music, pitch)
}

// MusicPlaying reports whether a music is playing now.
func MusicPlaying(music Music) bool {
	return rl.IsMusicStreamPlaying(music)
}

// UnloadMusic frees a music.
func UnloadMusic(music Music) {
	delete(lowPasses, music.Stream.Buffer)
	rl.UnloadMusicStream(music)
}

// SoundPlaying reports whether a sound is playing now.
func SoundPlaying(sound Sound) bool {
	return rl.IsSoundPlaying(sound)
}
