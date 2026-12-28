package main

import (
	"encoding/binary"
	"errors"
	"math"
	"slices"
)

// soundtrack is a sound's samples, from -1 to 1, a slice for each channel.
type soundtrack struct {
	channels [][]float64
	rate     int // samples a second
}

// readWAV reads a WAV file of 16-bit samples, as golib.Run writes them.
func readWAV(data []byte) (soundtrack, error) {
	if len(data) < 44 || string(data[:4]) != "RIFF" || string(data[8:16]) != "WAVEfmt " || string(data[36:40]) != "data" {
		return soundtrack{}, errors.New("it isn't a WAV file written by GoLib")
	}
	channels, rate := int(binary.LittleEndian.Uint16(data[22:])), int(binary.LittleEndian.Uint32(data[24:]))
	if channels < 1 || rate < 1 || binary.LittleEndian.Uint16(data[34:]) != 16 {
		return soundtrack{}, errors.New("its samples aren't 16 bits each")
	}
	samples := data[44:]
	track := soundtrack{channels: make([][]float64, channels), rate: rate}
	length := len(samples) / 2 / channels
	for c := range track.channels {
		track.channels[c] = make([]float64, length)
		for i := range length {
			track.channels[c][i] = float64(int16(binary.LittleEndian.Uint16(samples[2*(i*channels+c):]))) / 32768
		}
	}
	return track, nil
}

// length returns how many samples each channel has.
func (t soundtrack) length() int { return len(t.channels[0]) }

// mono returns the channels mixed into one.
func (t soundtrack) mono() []float64 {
	if len(t.channels) == 1 {
		return t.channels[0]
	}
	mixed := make([]float64, t.length())
	for _, channel := range t.channels {
		for i, sample := range channel {
			mixed[i] += sample / float64(len(t.channels))
		}
	}
	return mixed
}

// quietest is the loudness, in decibels, that stands for silence.
const quietest = -100.0

// decibels returns a level, 1 being full scale, in decibels: 0 at full scale.
func decibels(level float64) float64 {
	if level <= 0 {
		return quietest
	}
	return max(quietest, 20*math.Log10(level))
}

// soundMeasures is what golib listen measures of a sound: what a person would
// notice by ear, as numbers.
type soundMeasures struct {
	Seconds  float64 `json:"seconds"`
	Channels int     `json:"channels"`
	Rate     int     `json:"rate"`

	// Loudness is how loud it sounds, in LUFS, the measure broadcasters and
	// streaming services use (ITU-R BS.1770): 0 is as loud as gets, and 10
	// less sounds about half as loud. Peak is its highest sample, in dBFS.
	Loudness float64 `json:"loudnessLUFS"`
	Peak     float64 `json:"peakDBFS"`

	// Flattened is the share of its samples, from 0 to 1, stuck at full scale,
	// which is what is left of a sound too loud to fit.
	Flattened float64 `json:"flattened"`

	// Low, Mid and High are the shares of its energy, from 0 to 1, below
	// 250 Hz, up to 4000 Hz, and above.
	Low  float64 `json:"low"`
	Mid  float64 `json:"mid"`
	High float64 `json:"high"`

	// Late is how many seconds it is silent for at its start.
	Late float64 `json:"late"`

	// End is how far from silence its last sample is, from 0 to 1: a sound
	// that stops there clicks. Seam is how much bigger the jump from its last
	// sample back to its first is than any near it: a loop that jumps clicks.
	End      float64 `json:"end"`
	Seam     float64 `json:"seam"`
	SeamJump float64 `json:"seamJump"` // the jump itself, from 0 to 2
}

// The frequencies, in Hz, that part a sound's lows from its mids and those
// from its highs.
const (
	lowsEnd    = 250
	highsStart = 4000
)

// measure measures a sound.
func measure(t soundtrack) soundMeasures {
	n := t.length()
	m := soundMeasures{Seconds: float64(n) / float64(t.rate), Channels: len(t.channels), Rate: t.rate, Loudness: quietest, Peak: quietest}
	if n == 0 {
		return m
	}
	peak, flat := 0.0, 0
	first := n // the first sample that isn't silence
	for _, channel := range t.channels {
		run := 0
		for i, sample := range channel {
			level := math.Abs(sample)
			peak = max(peak, level)
			if level > 0.001 && i < first {
				first = i
			}
			// One sample at full scale is a peak; several in a row are a wave
			// with its top cut off.
			if level >= 32767.0/32768 {
				if run++; run == 2 {
					flat += 2
				} else if run > 2 {
					flat++
				}
			} else {
				run = 0
			}
		}
		m.End = max(m.End, math.Abs(channel[n-1]))
		if jump := math.Abs(channel[0] - channel[n-1]); jump > m.SeamJump {
			m.SeamJump, m.Seam = jump, jump/max(biggestStep(channel, t.rate/20), 1e-4)
		}
	}
	m.Peak = decibels(peak)
	m.Flattened = float64(flat) / float64(n*len(t.channels))
	m.Late = float64(first) / float64(t.rate)
	m.Loudness = loudness(t)
	m.Low, m.Mid, m.High = bands(t)
	return m
}

// biggestStep returns the biggest difference between a sample and the next in
// the first and the last near samples.
func biggestStep(samples []float64, near int) float64 {
	step := 0.0
	for i := 1; i < len(samples); i++ {
		if i < near || i >= len(samples)-near {
			step = max(step, math.Abs(samples[i]-samples[i-1]))
		}
	}
	return step
}

// loudness returns how loud a sound is in LUFS, as ITU-R BS.1770-4 measures
// it: its energy with the ear's own weighting, over blocks of 0.4 seconds,
// leaving out the silent ones and those far below the rest. A sound shorter
// than a block is measured whole. One channel counts as two, since it comes
// out of both speakers.
func loudness(t soundtrack) float64 {
	block := t.rate * 2 / 5
	hop := block / 4
	n := t.length()
	// The energy of each quarter of a block, all channels together.
	hops := make([]float64, n/hop+1)
	whole := 0.0
	for _, channel := range t.channels {
		weight := weighting(t.rate)
		for i, sample := range channel {
			y := weight(sample)
			hops[i/hop] += y * y
			whole += y * y
		}
	}
	double := 1.0
	if len(t.channels) == 1 {
		double = 2
	}
	lufs := func(power float64) float64 {
		if power <= 0 {
			return quietest
		}
		return max(quietest, -0.691+10*math.Log10(double*power))
	}
	if n < block {
		return lufs(whole / float64(n))
	}
	var blocks []float64
	for i := 0; (i+4)*hop <= n; i++ {
		blocks = append(blocks, (hops[i]+hops[i+1]+hops[i+2]+hops[i+3])/float64(4*hop))
	}
	average := func(above float64) float64 {
		sum, count := 0.0, 0
		for _, power := range blocks {
			if lufs(power) > above {
				sum, count = sum+power, count+1
			}
		}
		if count == 0 {
			return 0
		}
		return sum / float64(count)
	}
	return lufs(average(max(-70, lufs(average(-70))-10)))
}

// weighting returns BS.1770's filter for samples at rate: a shelf that lifts
// the highs, as a head does, then a high-pass that leaves out the deep lows.
func weighting(rate int) func(x float64) float64 {
	k := math.Tan(math.Pi * 1681.974450955533 / float64(rate))
	q := 0.7071752369554196
	high := math.Pow(10, 3.999843853973347/20)
	band := math.Pow(high, 0.4996667741545416)
	a0 := 1 + k/q + k*k
	shelf := biquad((high+band*k/q+k*k)/a0, 2*(k*k-high)/a0, (high-band*k/q+k*k)/a0, 2*(k*k-1)/a0, (1-k/q+k*k)/a0)
	k = math.Tan(math.Pi * 38.13547087602444 / float64(rate))
	q = 0.5003270373238773
	a0 = 1 + k/q + k*k
	pass := biquad(1, -2, 1, 2*(k*k-1)/a0, (1-k/q+k*k)/a0)
	return func(x float64) float64 { return pass(shelf(x)) }
}

// biquad returns a two-pole filter with these coefficients.
func biquad(b0, b1, b2, a1, a2 float64) func(x float64) float64 {
	var x1, x2, y1, y2 float64
	return func(x float64) float64 {
		y := b0*x + b1*x1 + b2*x2 - a1*y1 - a2*y2
		x1, x2, y1, y2 = x, x1, y, y1
		return y
	}
}

// bands returns the shares of a sound's energy in its lows, mids and highs.
func bands(t soundtrack) (low, mid, high float64) {
	samples := t.mono()
	size := spectrumSize(len(samples))
	for at := 0; at < max(1, len(samples)-size/2); at += size / 2 {
		for i, power := range spectrum(samples, at, size) {
			switch hz := float64(i) * float64(t.rate) / float64(size); {
			case i == 0: // no sound, only samples off center
			case hz < lowsEnd:
				low += power
			case hz < highsStart:
				mid += power
			default:
				high += power
			}
		}
	}
	if total := low + mid + high; total > 0 {
		return low / total, mid / total, high / total
	}
	return 0, 0, 0
}

// spectrumSize returns how many samples to take each spectrum of a sound from,
// a power of two: more tell close pitches apart, fewer tell close moments
// apart, which short sounds need.
func spectrumSize(length int) int {
	size := 4096
	for size > 512 && size > length/8 {
		size /= 2
	}
	return size
}

// spectrum returns the power of each frequency in size samples from at on, a
// power of two, the ones past the end being silence: entry i is that of i
// times the sample rate over size, up to half the rate. A sine at full scale
// has a power of 1.
func spectrum(samples []float64, at, size int) []float64 {
	values := make([]complex128, size)
	for i := range values {
		if j := at + i; j >= 0 && j < len(samples) {
			// Hann's window, so the cut at each end adds no frequencies.
			values[i] = complex(samples[j]*(0.5-0.5*math.Cos(2*math.Pi*float64(i)/float64(size))), 0)
		}
	}
	fourier(values)
	powers := make([]float64, size/2)
	for i := range powers {
		re, im := real(values[i])*4/float64(size), imag(values[i])*4/float64(size)
		powers[i] = re*re + im*im
	}
	return powers
}

// fourier replaces values, a power of two of them, by their Fourier
// transform.
func fourier(values []complex128) {
	n := len(values)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			values[i], values[j] = values[j], values[i]
		}
	}
	for size := 2; size <= n; size *= 2 {
		half := size / 2
		turns := make([]complex128, half)
		for i := range turns {
			sin, cos := math.Sincos(-2 * math.Pi * float64(i) / float64(size))
			turns[i] = complex(cos, sin)
		}
		for start := 0; start < n; start += size {
			for i, turn := range turns {
				a, b := values[start+i], values[start+i+half]*turn
				values[start+i], values[start+i+half] = a+b, a-b
			}
		}
	}
}

// median returns the middle one of values, which it sorts.
func median(values []float64) float64 {
	slices.Sort(values)
	return values[len(values)/2]
}
