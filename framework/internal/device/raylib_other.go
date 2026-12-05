//go:build !js && !darwin && !android

package device

import (
	"os"
	"runtime"
)

// On Windows and Linux the window needs none of what macOS needs in
// raylib_darwin.go.

// MeasureWindow is nothing here: raylib measures the window right.
func MeasureWindow() {}

// HasSystemFullscreen reports false: fullscreen here is a borderless window
// that golib sizes to cover the monitor, which keeps its resolution.
func HasSystemFullscreen() bool {
	return false
}

// SetSystemFullscreen is never called here: see HasSystemFullscreen.
func SetSystemFullscreen(on bool) {}

// SetAppIcon is nothing here: golib puts the icon inside Windows
// executables, and Linux builds don't carry one yet.
func SetAppIcon(png []byte) {}

// DisplayScale is 1 here: Windows and Linux measure windows and monitors in
// the screen's own pixels.
func DisplayScale() float32 {
	return 1
}

// FullscreenExtraHeight is how many rows taller than the monitor a fullscreen
// window is. On Windows, a window without borders that exactly covers the
// monitor makes the graphics driver change how frames reach the screen, and
// for some seconds the old, smaller frame stays there, in a corner of black,
// however many new ones the game presents. One row more, below the monitor's
// edge, and it stays an ordinary window. GoLib draws nothing in that row.
func FullscreenExtraHeight() int {
	if runtime.GOOS == "windows" {
		return 1
	}
	return 0
}

// FullscreenLost is always false here: fullscreen is a window GoLib sizes
// itself, and nothing but the game takes it away again. A browser is where a
// player leaves fullscreen on their own, with Esc or a phone's gesture, and
// macOS, with the window's green button.
func FullscreenLost() bool {
	return false
}

// AskForPowerfulGraphicsCard asks for the NVIDIA card of a laptop that has two,
// for the OpenGL context of the window opened next, and returns what to call
// once it is open. Windows otherwise picks the card built into the processor.
// NVIDIA's driver reads this variable as it opens the context; it isn't one of
// its documented settings. Afterwards it goes away, so that a program the game
// starts, such as the browser golib.OpenURL opens, doesn't get it. A value the
// player set stays as it is, and so does the card they chose.
func AskForPowerfulGraphicsCard() (opened func()) {
	const name, nvidia = "SHIM_MCCOMPAT", "0x800000001"
	if _, set := os.LookupEnv(name); set || runtime.GOOS != "windows" {
		return func() {}
	}
	os.Setenv(name, nvidia)
	return func() { os.Unsetenv(name) }
}

// InSystemFullscreen is always false here: see HasSystemFullscreen.
func InSystemFullscreen() bool {
	return false
}

// joinEveryDesktop is nothing here: Windows and Linux leave a window on the
// desktop it is on.
func joinEveryDesktop(on bool) {}

// dropWindowShadow is nothing here: Windows and Linux draw no shadow around
// a window without a frame.
func dropWindowShadow() {}
