package golib

import (
	"image/color"
	"testing"

	"golib/internal/device"
)

// channelNear reports whether two channel values are within 2 of each other, the
// room rounding takes.
func channelNear(a, b uint8) bool {
	return a <= b+2 && b <= a+2
}

// A game with Config.Transparent keeps in what it presents the opacity it
// drew with: none where it left the screen clear, all of it under what is
// opaque, and a see-through shape's own, with its colors multiplied by it,
// as a see-through window shows them over the desktop.
func TestATransparentGameKeepsItsOpacity(t *testing.T) {
	if !device.TransparentWindows {
		t.Skip("no see-through windows here")
	}
	for _, antialias := range []bool{false, true} {
		picture := drawFrame(t, Config{Width: 64, Height: 48, Transparent: true, Antialias: antialias}, func(screen *Screen) {
			screen.Clear(Blank)
			screen.DrawRectangle(Rectangle{X: 0, Y: 24, Width: 64, Height: 24}, Color{R: 200, G: 100, B: 50, A: 255})
			screen.DrawRectangle(Rectangle{X: 32, Y: 0, Width: 32, Height: 24}, Color{R: 200, G: 100, B: 50, A: 128})
		})
		if c := picture.NRGBAAt(8, 8); c != (color.NRGBA{}) {
			t.Errorf("antialias %v: the clear corner is %v, want nothing at all", antialias, c)
		}
		if c := picture.NRGBAAt(8, 40); c != (color.NRGBA{R: 200, G: 100, B: 50, A: 255}) {
			t.Errorf("antialias %v: the opaque strip is %v, want its color, opaque", antialias, c)
		}
		// Half see-through over nothing: half the opacity, not a quarter,
		// and half the color.
		if c := picture.NRGBAAt(48, 8); !channelNear(c.A, 128) || !channelNear(c.R, 100) || !channelNear(c.G, 50) || !channelNear(c.B, 25) {
			t.Errorf("antialias %v: the half see-through shape is %v, want about {100 50 25 128}", antialias, c)
		}
	}
}

// Without Config.Transparent the same drawing reaches the window opaque, on
// black where the game left the screen clear.
func TestAGameThatIsNotTransparentStaysOpaque(t *testing.T) {
	picture := drawFrame(t, Config{Width: 64, Height: 48}, func(screen *Screen) {
		screen.Clear(Blank)
		screen.DrawRectangle(Rectangle{X: 32, Y: 0, Width: 32, Height: 24}, Color{R: 200, G: 100, B: 50, A: 128})
	})
	if c := picture.NRGBAAt(8, 8); c != (color.NRGBA{A: 255}) {
		t.Errorf("the clear corner is %v, want opaque black", c)
	}
	if c := picture.NRGBAAt(48, 8); c.A != 255 {
		t.Errorf("the see-through shape is %v, want it opaque", c)
	}
}

// The window takes the mouse over the game's areas, and anywhere while a
// button that went down over one is still held; the rest lets it through.
func TestTheWindowTakesTheMouseOverItsAreas(t *testing.T) {
	areas := []Rectangle{{X: 0, Y: 200, Width: 640, Height: 100}, {X: 300, Y: 40, Width: 120, Height: 160}}
	for _, c := range []struct {
		x, y float32
		held bool
		want bool
	}{
		{10, 250, false, true},  // the strip
		{350, 100, false, true}, // the balloon
		{10, 100, false, false}, // the desktop
		{-50, -50, false, false},
		{10, 100, true, true}, // a drag that left the strip
	} {
		if got := takesMouse(areas, c.x, c.y, c.held); got != c.want {
			t.Errorf("takesMouse at %v, %v, held %v: %v, want %v", c.x, c.y, c.held, got, c.want)
		}
	}
}

// SetMouseAreas keeps its own copy of the areas, and gives the whole window
// back with none.
func TestSetMouseAreas(t *testing.T) {
	t.Cleanup(func() { SetMouseAreas() })
	areas := []Rectangle{{Width: 10, Height: 10}}
	SetMouseAreas(areas...)
	areas[0].Width = 500
	if kept := mouseAreas.Load(); kept == nil || len(*kept) != 1 || (*kept)[0].Width != 10 {
		t.Errorf("SetMouseAreas kept %v, want its own copy of the one area", kept)
	}
	SetMouseAreas()
	if kept := mouseAreas.Load(); kept != nil {
		t.Errorf("SetMouseAreas with no areas kept %v, want the whole window", *kept)
	}
}

// A window lets the mouse through only where the system can still say where
// the pointer is, and never while it is hidden behind fullscreen or a locked
// pointer.
func TestTheMouseStaysWithAFullscreenWindow(t *testing.T) {
	openTestWindow(t, 64, 64)
	t.Cleanup(func() { SetMouseAreas() })
	SetMouseAreas(Rectangle{Width: 1, Height: 1})
	display := window{fullscreen: true}
	onMainThread(func() {
		if _, _, ok := display.shareMouse(device.Rectangle{Width: 64, Height: 64}, 64, 64); ok || display.mouseThrough {
			t.Error("a fullscreen window let the mouse through")
		}
		display = window{mouseLocked: true}
		if _, _, ok := display.shareMouse(device.Rectangle{Width: 64, Height: 64}, 64, 64); ok || display.mouseThrough {
			t.Error("a window holding the pointer let the mouse through")
		}
	})
}
