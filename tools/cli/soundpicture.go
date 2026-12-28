package main

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"
)

// The layout of the picture golib listen draws of a sound: its wave on top,
// its spectrum below, low notes at the bottom, both from left to right as it
// plays, and a strip of seconds under them.
const (
	soundWidth     = 960 // pixels, all of them for the sound
	waveHeight     = 120
	spectrumHeight = 360
	soundScale     = 2 // how many pixels a pixel of a digit takes
	secondsHeight  = 7 * soundScale

	// The spectrum's lowest and highest frequencies, in Hz, and the power, in
	// decibels, drawn black.
	spectrumLowest  = 40.0
	spectrumHighest = 20000.0
	spectrumFloor   = -90.0
)

var (
	waveColor  = color.RGBA{90, 200, 250, 255}
	flatColor  = color.RGBA{255, 60, 60, 255} // where the wave is at full scale
	gridColor  = color.RGBA{70, 70, 70, 70}
	labelColor = color.RGBA{255, 230, 0, 255}
)

// drawSound draws a sound's wave and its spectrum.
func drawSound(t soundtrack) *image.RGBA {
	picture := image.NewRGBA(image.Rect(0, 0, soundWidth, waveHeight+spectrumHeight+secondsHeight))
	draw.Draw(picture, picture.Bounds(), image.NewUniform(color.RGBA{0, 0, 0, 255}), image.Point{}, draw.Src)
	samples := t.mono()
	n := len(samples)
	if n == 0 {
		return picture
	}

	// The wave: in each column, from the lowest sample to the highest of its
	// moment, in any channel.
	middle := float64(waveHeight-1) / 2
	for x := range soundWidth {
		from := x * n / soundWidth
		to := min(n, max(from+1, (x+1)*n/soundWidth))
		lowest, highest := 0.0, 0.0
		for _, channel := range t.channels {
			for _, sample := range channel[from:to] {
				lowest, highest = min(lowest, sample), max(highest, sample)
			}
		}
		ink := waveColor
		if highest >= 32767.0/32768 || lowest <= -32767.0/32768 {
			ink = flatColor
		}
		for y := int(math.Round(middle - highest*middle)); y <= int(math.Round(middle-lowest*middle)); y++ {
			picture.SetRGBA(x, y, ink)
		}
	}

	// The spectrum: a column a moment, each row the strongest frequency it
	// covers, the rows an equal share of an octave each, as an ear and a
	// piano have them.
	size := spectrumSize(n)
	for x := range soundWidth {
		powers := spectrum(samples, (2*x+1)*n/(2*soundWidth)-size/2, size)
		for y := range spectrumHeight {
			bin := func(row int) float64 { return rowFrequency(row) * float64(size) / float64(t.rate) }
			low, high := bin(y+1), bin(y)
			power := 0.0
			if int(high) > int(low) {
				for i := int(low) + 1; i <= int(high) && i < len(powers); i++ {
					power = max(power, powers[i])
				}
			} else if i := int(low); i+1 < len(powers) { // several rows between two frequencies
				part := low - float64(i)
				power = powers[i]*(1-part) + powers[i+1]*part
			}
			if power > 0 {
				picture.SetRGBA(x, waveHeight+y, heat(1-10*math.Log10(power)/spectrumFloor))
			}
		}
	}

	// A line and its number at 100, 1000 and 10000 Hz, and at each step of
	// time.
	for _, hz := range []int{100, 1000, 10000} {
		y := waveHeight + int(float64(spectrumHeight)*math.Log(spectrumHighest/float64(hz))/math.Log(spectrumHighest/spectrumLowest))
		draw.Draw(picture, image.Rect(0, y, soundWidth, y+1), image.NewUniform(gridColor), image.Point{}, draw.Over)
		drawDigits(picture, soundScale, y-6*soundScale, soundScale, strconv.Itoa(hz))
	}
	seconds := float64(n) / float64(t.rate)
	step := timeStep(seconds)
	for i := 1; float64(i)*step < seconds; i++ {
		x := int(float64(i) * step / seconds * soundWidth)
		draw.Draw(picture, image.Rect(x, 0, x+1, waveHeight+spectrumHeight), image.NewUniform(gridColor), image.Point{}, draw.Over)
		drawDigits(picture, x+soundScale, waveHeight+spectrumHeight+soundScale, soundScale, strconv.FormatFloat(float64(i)*step, 'g', 4, 64))
	}
	return picture
}

// rowFrequency returns the frequency, in Hz, at the top of a row of the
// spectrum.
func rowFrequency(row int) float64 {
	return spectrumHighest * math.Pow(spectrumLowest/spectrumHighest, float64(row)/spectrumHeight)
}

// timeStep returns how many seconds apart the lines over a sound this long
// are: a round number that gives at most ten.
func timeStep(seconds float64) float64 {
	for step := 0.01; ; step *= 10 {
		for _, times := range []float64{1, 2, 5} {
			if seconds <= 10*step*times {
				return step * times
			}
		}
	}
}

// heat returns the color of a power from 0, black, through blue, red and
// yellow to 1, white.
func heat(power float64) color.RGBA {
	stops := [...][3]float64{{0, 0, 0}, {40, 20, 120}, {190, 30, 110}, {250, 150, 30}, {255, 255, 220}}
	at := max(0, min(power, 1)) * float64(len(stops)-1)
	i := min(int(at), len(stops)-2)
	part := at - float64(i)
	mix := func(c int) uint8 { return uint8(stops[i][c]*(1-part) + stops[i+1][c]*part) }
	return color.RGBA{mix(0), mix(1), mix(2), 255}
}

// drawDigits writes a number in the label's color with its top left corner at
// x, y, each pixel of a digit scale pixels wide.
func drawDigits(picture *image.RGBA, x, y, scale int, number string) {
	ink := image.NewUniform(labelColor)
	dot := func(column, row int) {
		px, py := x+column*scale, y+row*scale
		draw.Draw(picture, image.Rect(px, py, px+scale, py+scale).Intersect(picture.Bounds()), ink, image.Point{}, draw.Src)
	}
	column := 0
	for _, digit := range number {
		if digit < '0' || digit > '9' { // a decimal point
			dot(column, 4)
			column += 2
			continue
		}
		for row, line := range sheetDigits[digit-'0'] {
			for i, pixel := range line {
				if pixel == '#' {
					dot(column+i, row)
				}
			}
		}
		column += 4
	}
}
