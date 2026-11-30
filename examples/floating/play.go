package main

import (
	"fmt"

	"golib"
)

// playScene is the game itself. Update places the window, reads the mouse and
// tells GoLib which parts of the screen are the game's; Draw draws them.
type playScene struct {
	world world
	area  [4]int // the golib.WorkArea the window was placed in
}

func newPlayScene() *playScene {
	return &playScene{world: newWorld()}
}

// place puts the window along the bottom of the part of the monitor that is
// free for windows, as wide as it and high enough for the strip and the
// balloons over it. Under golib shot there is no monitor, and nothing to do.
func (s *playScene) place() {
	x, y, width, height := golib.WorkArea()
	if area := [4]int{x, y, width, height}; area != s.area && width > 0 {
		s.area = area
		golib.SetWindowSize(width, screenHeight)
		golib.SetWindowPosition(x, y+height-screenHeight)
	}
}

// Update reads the input and advances the world. golib.Run calls it 60 times
// per second, always with dt = 1/60.
func (s *playScene) Update(input *golib.Input, dt float32) {
	s.place()
	// The pointer is reported over the clear parts too, where its clicks go
	// to the desktop: that is how a balloon opens as it comes near.
	x, y := input.MousePosition()
	s.world.point(x, y)
	if input.MousePressed(golib.MouseLeft) && s.world.click(x, y) || input.KeyPressed(golib.KeyEscape) {
		golib.Quit()
		return
	}
	// What the game draws takes the mouse; the rest of the window lets it
	// through. The areas change as balloons open and close, so they are told
	// again every update.
	golib.SetMouseAreas(s.world.areas()...)
}

// Draw draws the world. It reads the state and never changes it.
func (s *playScene) Draw(screen *golib.Screen) {
	w := &s.world
	w.resize(screen.Width(), screen.Height())
	// A clear screen: the desktop shows wherever nothing is drawn over it.
	screen.Clear(golib.Blank)

	strip := w.strip()
	screen.DrawRectangle(strip, stripColor)
	screen.DrawText("floating", 24, strip.Y+strip.Height/2-12, 24, lightColor)
	for i := range jarCount {
		jar := w.jar(i)
		color := jarColor
		if i == w.open {
			color = jarLitColor
		}
		screen.DrawRectangle(jar, color)
		screen.DrawText(fmt.Sprintf("Jar %d: %d", i+1, w.beans[i]), jar.X+jar.Width/2, jar.Y+jar.Height/2-10, 20, lightColor, golib.TextOptions{Align: golib.AlignCenter})
	}
	quit := w.quit()
	screen.DrawRectangle(quit, jarColor)
	screen.DrawText("x", quit.X+quit.Width/2, quit.Y+8, 24, lightColor, golib.TextOptions{Align: golib.AlignCenter})

	if w.open == noJar {
		return
	}
	// The balloon, with a shadow that lets the desktop show through it.
	b, jar := w.balloon(w.open), w.jar(w.open)
	screen.DrawRectangle(golib.Rectangle{X: b.X + 6, Y: b.Y + 8, Width: b.Width, Height: b.Height}, shadowColor)
	screen.DrawRectangle(b, balloonColor)
	tip := jar.X + jar.Width/2
	screen.DrawTriangle(tip-14, b.Y+b.Height, tip+14, b.Y+b.Height, tip, b.Y+b.Height+balloonLift-4, balloonColor)
	screen.DrawText(fmt.Sprintf("Jar %d", w.open+1), b.X+20, b.Y+18, 26, inkColor)
	screen.DrawText(fmt.Sprintf("%d beans", w.beans[w.open]), b.X+20, b.Y+54, 20, inkColor)
	add := w.add(w.open)
	screen.DrawRectangle(add, buttonColor)
	screen.DrawText("Drop a bean", add.X+add.Width/2, add.Y+12, 20, lightColor, golib.TextOptions{Align: golib.AlignCenter})
}
