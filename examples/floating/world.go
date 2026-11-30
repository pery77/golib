package main

import "golib"

// The layout's sizes, in screen pixels.
const (
	stripHeight   = 96  // the strip along the bottom
	roomAbove     = 220 // the room over the strip that balloons float in
	jarCount      = 3
	jarWidth      = 150
	jarGap        = 24
	balloonWidth  = 230
	balloonHeight = 170
	balloonLift   = 22 // the gap between a balloon and the strip, where its tail is
	quitSize      = 40
)

// noJar is world.open with no balloon open.
const noJar = -1

// world is the game's state and its layout: how many beans each jar holds,
// which jar's balloon is open, and where everything is on a screen of width
// by height pixels.
type world struct {
	width, height float32
	beans         [jarCount]int
	open          int // the jar whose balloon is open, or noJar
}

func newWorld() world {
	return world{width: screenWidth, height: screenHeight, open: noJar}
}

// resize lays the world out on a screen of width by height pixels.
func (w *world) resize(width, height float32) {
	w.width, w.height = width, height
}

// strip is the bar along the bottom of the screen.
func (w *world) strip() golib.Rectangle {
	return golib.Rectangle{X: 0, Y: w.height - stripHeight, Width: w.width, Height: stripHeight}
}

// jar is jar i's button on the strip. The jars sit in its middle.
func (w *world) jar(i int) golib.Rectangle {
	all := float32(jarCount*jarWidth + (jarCount-1)*jarGap)
	x := (w.width-all)/2 + float32(i)*(jarWidth+jarGap)
	return golib.Rectangle{X: x, Y: w.height - stripHeight + 14, Width: jarWidth, Height: stripHeight - 28}
}

// balloon is the panel that floats over jar i, kept on the screen.
func (w *world) balloon(i int) golib.Rectangle {
	jar := w.jar(i)
	x := golib.Clamp(jar.X+jar.Width/2-balloonWidth/2, 8, max(8, w.width-balloonWidth-8))
	return golib.Rectangle{X: x, Y: w.height - stripHeight - balloonLift - balloonHeight, Width: balloonWidth, Height: balloonHeight}
}

// add is the button in jar i's balloon that drops a bean in.
func (w *world) add(i int) golib.Rectangle {
	b := w.balloon(i)
	return golib.Rectangle{X: b.X + 20, Y: b.Y + b.Height - 62, Width: b.Width - 40, Height: 44}
}

// quit is the button at the strip's right end that closes the game.
func (w *world) quit() golib.Rectangle {
	return golib.Rectangle{X: w.width - quitSize - 20, Y: w.height - stripHeight/2 - quitSize/2, Width: quitSize, Height: quitSize}
}

// reach is where the pointer keeps jar i's balloon open: the jar, the
// balloon, and the gap between them, so the balloon doesn't close on the way
// up to it.
func (w *world) reach(i int) golib.Rectangle {
	jar, b := w.jar(i), w.balloon(i)
	left, right := min(jar.X, b.X), max(jar.X+jar.Width, b.X+b.Width)
	return golib.Rectangle{X: left, Y: b.Y, Width: right - left, Height: jar.Y + jar.Height - b.Y}
}

// point moves the pointer to x, y: a jar under it opens its balloon, which
// stays open while the pointer is over the jar, the balloon or between them.
func (w *world) point(x, y float32) {
	for i := range jarCount {
		if w.jar(i).Contains(x, y) {
			w.open = i
			return
		}
	}
	if w.open != noJar && !w.reach(w.open).Contains(x, y) {
		w.open = noJar
	}
}

// click presses what is at x, y, and reports whether it was the quit button.
func (w *world) click(x, y float32) (quit bool) {
	if w.open != noJar && w.add(w.open).Contains(x, y) {
		w.beans[w.open]++
	}
	return w.quit().Contains(x, y)
}

// areas are the parts of the screen that are the game's: the strip and the
// open balloon with the gap under it. The rest is the desktop's.
func (w *world) areas() []golib.Rectangle {
	areas := []golib.Rectangle{w.strip()}
	if w.open != noJar {
		areas = append(areas, w.reach(w.open))
	}
	return areas
}
