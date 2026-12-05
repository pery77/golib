// floating is a GoLib example: a strip of jars along the bottom of the
// screen, over the desktop, with balloons that float above it. DESIGN.md says
// what it is.
//
// It shows a game that isn't a rectangle: a see-through window
// (golib.Config.Transparent) without a frame and over other programs
// (golib.SetWindowFrame, golib.SetWindowOnTop), placed against the bottom of
// the screen (golib.WorkArea, golib.SetWindowPosition), that takes the mouse
// only over what it draws (golib.SetMouseAreas) and lets it through to the
// desktop everywhere else.
//
// Read it in this order:
//
//   - main.go (this file) starts the game: the window's options are here.
//   - play.go is the one scene: Update places the window, reads the mouse and
//     says which parts of the screen are the game's, and Draw draws them over
//     a clear screen.
//   - world.go holds the rules and the layout as plain Go, with no input or
//     drawing, so that world_test.go can test them.
package main

import (
	"log"

	"golib"
)

// The window's size when the monitor isn't known, as under golib shot. On a
// desktop the window is as wide as the monitor's free part (see play.go).
const (
	screenWidth  = 1280
	screenHeight = stripHeight + roomAbove
)

// The game's colors, in one place so the look is easy to change.
var (
	stripColor   = golib.Color{R: 28, G: 30, B: 44, A: 255}
	jarColor     = golib.Color{R: 60, G: 66, B: 96, A: 255}
	jarLitColor  = golib.Color{R: 92, G: 104, B: 160, A: 255}
	balloonColor = golib.Color{R: 246, G: 240, B: 222, A: 255}
	shadowColor  = golib.Color{R: 0, G: 0, B: 0, A: 70}
	inkColor     = golib.Color{R: 34, G: 32, B: 52, A: 255}
	lightColor   = golib.Color{R: 236, G: 236, B: 244, A: 255}
	buttonColor  = golib.Color{R: 230, G: 126, B: 34, A: 255}
)

func main() {
	config := golib.Config{
		Title: "floating", Width: screenWidth, Height: screenHeight,
		// The screen is the window's size, so the layout follows the monitor.
		WindowScale: 1,
		// Where the game clears the screen with golib.Blank, the desktop shows.
		Transparent: true,
		Antialias:   true,
	}
	// A frame would stay around the clear parts, and the strip is there to be
	// seen while the player uses other programs.
	golib.SetWindowFrame(false)
	golib.SetWindowOnTop(true)
	if err := golib.Run(newPlayScene(), config); err != nil {
		log.Fatal(err)
	}
}
