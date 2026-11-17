//go:build !js

package device

import (
	"math"
	"sync/atomic"
	"unsafe"
)

// lowPassRate is the rate the sound device mixes at, near enough: raylib
// doesn't say, and between 44,100 and 48,000 a filter moves by a tone.
const lowPassRate = 48000

// lowPassSettings are a filter's numbers: a biquad with no resonance, as Web
// Audio's lowpass with its Q at 0.7 is, falling 12 dB an octave.
type lowPassSettings struct {
	b0, b1, b2, a1, a2 float32
}

// lowPass is a filter on one stream. process runs on the sound device's
// thread, and takes its settings as one pointer, so set can change them from
// the game's. A nil pointer lets all of it through.
type lowPass struct {
	settings atomic.Pointer[lowPassSettings]
	left     [2]float32 // what the left channel carries from sample to sample
	right    [2]float32
}

// set makes the filter soften what is higher than hertz, or nothing for 0 or
// a frequency too high to hear the difference.
func (f *lowPass) set(hertz float32) {
	if hertz <= 0 || hertz >= lowPassRate*0.45 {
		f.settings.Store(nil)
		return
	}
	w := 2 * math.Pi * float64(hertz) / lowPassRate
	alpha := math.Sin(w) / (2 * math.Sqrt2 / 2)
	cos := math.Cos(w)
	a0 := 1 + alpha
	f.settings.Store(&lowPassSettings{
		b0: float32((1 - cos) / 2 / a0),
		b1: float32((1 - cos) / a0),
		b2: float32((1 - cos) / 2 / a0),
		a1: float32(-2 * cos / a0),
		a2: float32((1 - alpha) / a0),
	})
}

// process filters frames of stereo samples, in place. raylib-go hands them
// over as a slice of length frames, half of them, so it goes by the first
// sample's address.
func (f *lowPass) process(data []float32, frames int) {
	s := f.settings.Load()
	if s == nil || frames == 0 || len(data) == 0 {
		return
	}
	samples := unsafe.Slice(&data[0], frames*2)
	for i := 0; i+1 < len(samples); i += 2 {
		samples[i] = s.step(samples[i], &f.left)
		samples[i+1] = s.step(samples[i+1], &f.right)
	}
}

// step filters one sample of a channel.
func (s *lowPassSettings) step(in float32, carry *[2]float32) float32 {
	out := s.b0*in + carry[0]
	carry[0] = s.b1*in - s.a1*out + carry[1]
	carry[1] = s.b2*in - s.a2*out
	return out
}
