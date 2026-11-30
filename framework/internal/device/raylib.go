//go:build !js

package device

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"

	rl "github.com/gen2brain/raylib-go/raylib"
)

// The value types the backend passes around. On raylib they are raylib's own,
// so nothing is converted; another backend defines structs with the same
// fields.
type (
	// Color is an RGBA color with 8 bits per channel.
	Color = rl.Color

	// Vector2 is a point or a direction on the screen.
	Vector2 = rl.Vector2

	// Rectangle is an area of the screen, from its top-left corner.
	Rectangle = rl.Rectangle

	// Texture is a picture on the graphics card. Portable fields: ID, Width
	// and Height.
	Texture = rl.Texture2D

	// Target is a texture the game can draw into.
	Target = rl.RenderTexture2D

	// Shader is a compiled post-processing shader. Portable field: ID.
	Shader = rl.Shader

	// Font is a font drawn at one size, with the letters it was asked for.
	Font = rl.Font

	// Wave is the samples of a sound effect, before it is ready to play.
	Wave = rl.Wave

	// Sound is a sound effect ready to play. Portable field: FrameCount.
	Sound = rl.Sound

	// Music is a stream of sound the backend feeds while it plays.
	Music = rl.Music
)

// ShowsErrors says that this backend leaves error messages to the console and
// to golib/internal/startup, which shows them in a message box on Windows
// when nobody would see the console.
const ShowsErrors = false

// ShowError has nothing to show: see ShowsErrors.
func ShowError(title, message string) {}

// WritesFiles says that a game here can write files where it runs, which is
// how golib shot saves its screenshots.
const WritesFiles = true

// HasSaveStore says that this backend keeps no saved data of its own: a game
// here has a folder to write its high scores, settings and progress in.
const HasSaveStore = false

// SaveToStore, LoadFromStore and DeleteFromStore are never called on this
// backend: see HasSaveStore.
func SaveToStore(name string, data []byte) error { return nil }

func LoadFromStore(name string) ([]byte, bool, error) { return nil, false, nil }

func DeleteFromStore(name string) error { return nil }

// OpenWindow opens the game window, hidden when hidden is true, and
// otherwise one the player can resize by its edges when resizable is true,
// and reports whether it opened. No key closes it: Run decides when
// the game ends.
//
// A window the player sees shows each frame when the monitor refreshes
// (V-Sync). Without it, the monitor can show the top of one frame and the
// bottom of the next, cut along a line across the screen that flickers while
// the picture moves, most of all in fullscreen. A hidden window, for golib
// shot, has no monitor to wait for.
//
// With transparent, the window's background is see-through: where the frame
// leaves an opacity below 1, the desktop shows through it. A window is made
// so when it opens and stays so. A hidden one has no desktop behind it.
func OpenWindow(width, height int, title string, hidden, resizable, highDPI, transparent bool) bool {
	rl.SetTraceLogLevel(rl.LogWarning)
	windowHighDPI = highDPI
	var flags uint32
	switch {
	case hidden:
		flags = rl.FlagWindowHidden
	case resizable:
		flags = rl.FlagWindowResizable | rl.FlagVsyncHint
	default:
		flags = rl.FlagVsyncHint
	}
	if highDPI {
		flags |= rl.FlagWindowHighdpi
	}
	if transparent && !hidden {
		flags |= rl.FlagWindowTransparent
	}
	rl.SetConfigFlags(flags)
	rl.InitWindow(int32(width), int32(height), title)
	if !rl.IsWindowReady() {
		return false
	}
	// raylib closes the window when Esc is pressed. GoLib leaves every key to
	// the game, which calls Quit to end.
	rl.SetExitKey(rl.KeyNull)
	mousePassesThrough = false
	if transparent && !hidden {
		dropWindowShadow()
	}
	return true
}

// TransparentWindows says that this backend can open a window with a
// see-through background: see OpenWindow.
const TransparentWindows = true

// mousePassesThrough is whether the window lets the mouse through now.
var mousePassesThrough bool

// SetMousePassthrough lets clicks, the wheel and the pointer go through the
// window to whatever is under it, as if the window weren't there, or takes
// them again. While they go through, the window hears nothing of the mouse:
// PointerPosition still says where the pointer is.
func SetMousePassthrough(on bool) {
	if on == mousePassesThrough {
		return
	}
	mousePassesThrough = on
	if on {
		rl.SetWindowState(rl.FlagWindowMousePassthrough)
	} else {
		rl.ClearWindowState(rl.FlagWindowMousePassthrough)
	}
}

// CloseWindow closes the game window. Its OpenGL context goes with it, and
// what the 3D found and made in that context is forgotten: the next window
// has a context of its own, where the old buffer names mean nothing.
func CloseWindow() {
	rl.CloseWindow()
	forgetGL()
}

// WindowShouldClose reports whether the player closed the window.
func WindowShouldClose() bool {
	return rl.WindowShouldClose()
}

// WindowFocused reports whether the window has the player's attention.
func WindowFocused() bool {
	return rl.IsWindowFocused()
}

// SetTargetFPS asks the backend to draw fps frames per second at most.
func SetTargetFPS(fps int) {
	rl.SetTargetFPS(int32(fps))
}

// Time returns the seconds since the window opened.
func Time() float64 {
	return rl.GetTime()
}

// WindowSize returns the size of the window's drawing area, in pixels.
func WindowSize() (width, height int) {
	return rl.GetScreenWidth(), rl.GetScreenHeight()
}

// FramebufferSize is the drawing surface in physical pixels, which can be
// larger than WindowSize on a high-density desktop display.
func FramebufferSize() (width, height int) {
	return rl.GetRenderWidth(), rl.GetRenderHeight()
}

var windowHighDPI bool

// WindowPosition returns the window's top-left corner on the desktop.
func WindowPosition() (x, y int) {
	position := rl.GetWindowPosition()
	return int(position.X), int(position.Y)
}

// SetWindowSize resizes the window.
func SetWindowSize(width, height int) {
	rl.SetWindowSize(width, height)
}

// SetWindowPosition moves the window's top-left corner on the desktop.
func SetWindowPosition(x, y int) {
	rl.SetWindowPosition(x, y)
}

// SetWindowMinSize sets the smallest size the player can drag the window to.
func SetWindowMinSize(width, height int) {
	rl.SetWindowMinSize(width, height)
}

// SetWindowBorder shows or hides the window's title bar and border:
// fullscreen on Windows and Linux is a borderless window covering the
// monitor. MeasureWindow, HasSystemFullscreen, SetSystemFullscreen and
// FullscreenLost differ between macOS, in raylib_darwin.go, and the others,
// in raylib_other.go.
func SetWindowBorder(on bool) {
	if on {
		rl.ClearWindowState(rl.FlagWindowUndecorated)
	} else {
		rl.SetWindowState(rl.FlagWindowUndecorated)
	}
}

// SetWindowFrame shows or hides the window's title bar and edges while the
// game is in a window, for one that sits on the desktop as a panel does.
func SetWindowFrame(on bool) {
	SetWindowBorder(on)
}

// SetWindowOnTop keeps the window over other programs' windows, or lets them
// cover it again. On macOS it also shows on every desktop (see
// joinEveryDesktop in raylib_darwin.go).
func SetWindowOnTop(on bool) {
	if on {
		rl.SetWindowState(rl.FlagWindowTopmost)
	} else {
		rl.ClearWindowState(rl.FlagWindowTopmost)
	}
	joinEveryDesktop(on)
}

// MonitorBounds returns the position and size of the monitor the window is on.
func MonitorBounds() (x, y, width, height int) {
	monitor := rl.GetCurrentMonitor()
	corner := rl.GetMonitorPosition(monitor)
	return int(corner.X), int(corner.Y), rl.GetMonitorWidth(monitor), rl.GetMonitorHeight(monitor)
}

// MonitorCount returns how many monitors are connected.
func MonitorCount() int {
	return rl.GetMonitorCount()
}

// Monitor returns monitor i's name, the position of its top-left corner on
// the desktop, its size and its refresh rate, in frames per second.
func Monitor(i int) (name string, x, y, width, height, refresh int) {
	corner := rl.GetMonitorPosition(i)
	return rl.GetMonitorName(i), int(corner.X), int(corner.Y), rl.GetMonitorWidth(i), rl.GetMonitorHeight(i), rl.GetMonitorRefreshRate(i)
}

// CurrentMonitor returns the monitor the window is on, as an index for
// Monitor.
func CurrentMonitor() int {
	return rl.GetCurrentMonitor()
}

// OpenURL opens url, a web page or a mail to write, in the program the
// player's system opens such links with.
func OpenURL(url string) {
	rl.OpenURL(url)
}

// SetCursorVisible shows or hides the mouse pointer over the window.
func SetCursorVisible(visible bool) {
	if visible {
		rl.ShowCursor()
	} else {
		rl.HideCursor()
	}
}

// SetCursorLocked hides the mouse pointer and holds it in the window, where
// MouseMovement goes on reporting how the mouse moves, or gives it back,
// shown. Showing or hiding the pointer gives it back too.
func SetCursorLocked(locked bool) {
	if locked {
		rl.DisableCursor()
	} else {
		rl.EnableCursor()
	}
}

// SavePicture writes what was drawn into target to a PNG file, scaled by whole
// numbers when scale is above 1, and reports whether it was written. It is how
// golib shot saves a frame.
//
// With opacity, the picture keeps the opacity of its pixels, for a game with
// a see-through window, whose pixels hold their colors multiplied by it: the
// file gets the colors back as they were, as a PNG wants them.
func SavePicture(target Target, path string, scale int, opacity bool) bool {
	if opacity {
		return saveWithOpacity(ReadTarget(target), path, scale)
	}
	picture := rl.LoadImageFromTexture(target.Texture)
	defer rl.UnloadImage(picture)
	rl.ImageFlipVertical(picture) // render textures are stored bottom row first
	if scale > 1 {
		rl.ImageResizeNN(picture, picture.Width*int32(scale), picture.Height*int32(scale))
	}
	// Drop alpha, which blending leaves below 255 at soft edges.
	rl.ImageFormat(picture, rl.UncompressedR8g8b8)
	return rl.ExportImage(*picture, path)
}

// saveWithOpacity writes picture, whose colors are multiplied by their
// opacity, to a PNG file at path, scale times as large.
func saveWithOpacity(picture *image.NRGBA, path string, scale int) bool {
	scale = max(scale, 1)
	size := picture.Bounds().Size()
	larger := image.NewNRGBA(image.Rect(0, 0, size.X*scale, size.Y*scale))
	for y := range larger.Rect.Dy() {
		for x := range larger.Rect.Dx() {
			c := picture.NRGBAAt(x/scale, y/scale)
			if c.A > 0 && c.A < 255 {
				a := uint32(c.A)
				c.R = uint8(min(255, (uint32(c.R)*255+a/2)/a))
				c.G = uint8(min(255, (uint32(c.G)*255+a/2)/a))
				c.B = uint8(min(255, (uint32(c.B)*255+a/2)/a))
			}
			larger.SetNRGBA(x, y, c)
		}
	}
	var file bytes.Buffer
	if err := png.Encode(&file, larger); err != nil {
		return false
	}
	return os.WriteFile(path, file.Bytes(), 0o644) == nil
}

// CursorVisible reports whether the mouse pointer shows over the window.
func CursorVisible() bool {
	return !rl.IsCursorHidden()
}

// ReadTarget returns what was drawn into target as a picture, its top row
// first. It is how screenshots and the framework's own tests look at what a
// game drew.
func ReadTarget(target Target) *image.NRGBA {
	picture := rl.LoadImageFromTexture(target.Texture)
	defer rl.UnloadImage(picture)
	rl.ImageFlipVertical(picture) // render textures are stored bottom row first
	width, height := int(picture.Width), int(picture.Height)
	result := image.NewNRGBA(image.Rect(0, 0, width, height))
	colors := rl.LoadImageColors(picture)
	defer rl.UnloadImageColors(colors)
	for y := range height {
		for x := range width {
			c := colors[y*width+x]
			result.SetNRGBA(x, y, color.NRGBA{R: c.R, G: c.G, B: c.B, A: c.A})
		}
	}
	return result
}
