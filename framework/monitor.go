package golib

import (
	"errors"
	"math"
	"runtime"
	"strings"
	"sync/atomic"

	"golib/internal/device"
)

// The window's place and pace, for a game's graphics settings: which monitor
// it is on, how many of the screen's pixels its units are, its size, how many frames a second it draws, how many it does,
// and opening a link. Like SetFullscreen, what a game asks for is applied at
// the start of the next frame.

// Monitor is a monitor connected to the machine: its name, as the system
// gives it, its size in pixels, and how many times a second it refreshes.
type Monitor struct {
	Name        string
	Width       int
	Height      int
	RefreshRate int // 0 where the system doesn't say, such as in a browser
}

// What the game asked for, and what Run last saw, kept in step at the start of
// every frame.
var (
	monitorWanted    atomic.Int32           // the monitor SetMonitor asked for, plus one; 0 for none
	windowSizeWanted atomic.Uint64          // the width and height SetWindowSize asked for, packed; 0 for none
	windowSizeSeen   atomic.Uint64          // the window's size out of fullscreen, as Run last saw it, packed; 0 before
	positionWanted   atomic.Pointer[[2]int] // where SetWindowPosition asked for, from the monitor's corner; nil for none
	frameHidden      atomic.Bool            // SetWindowFrame(false) asked for a window without its frame
	onTopWanted      atomic.Bool            // SetWindowOnTop(true) asked for a window over other programs'
	workAreaSeen     atomic.Pointer[[4]int] // the monitor's free part, as Run last looked; nil before
	frameRateWanted  atomic.Int32           // the frames a second SetFrameRate asked for; 0 for no change
	monitorsSeen     atomic.Pointer[[]Monitor]
	monitorNow       atomic.Int32
	displayScale     atomic.Uint32 // math.Float32bits of DisplayScale's answer; 0 before Run looks
	framesPerSecond  atomic.Int32
)

// The frame rates SetFrameRate takes, and the one a game starts at.
const (
	minFrameRate = 15
	maxFrameRate = 360
)

// Monitors returns the monitors connected to the machine, as Run last looked,
// once a second. A game shows them in its settings, to choose one with
// SetMonitor. In a browser there is one, the screen the page is on. Under golib
// shot and in tests there is none.
func Monitors() []Monitor {
	if seen := monitorsSeen.Load(); seen != nil {
		return append([]Monitor(nil), (*seen)...)
	}
	return nil
}

// CurrentMonitor returns the monitor the game's window is on, as an index into
// Monitors: 0 with one monitor, in a browser, and where there is none.
func CurrentMonitor() int {
	return int(monitorNow.Load())
}

// DisplayScale returns how many of the screen's own pixels, across, one unit
// of Monitors' sizes, SetWindowSize and the window's size is, on the monitor
// the window is on, as Run last looked, once a second: 2 on a Mac's Retina
// screen, where macOS measures in points two pixels wide, and 1 on other
// Macs, on Windows and on Linux, which measure in pixels; in a browser, its
// devicePixelRatio. A game's settings multiply by it to show a window's size
// in the screen's pixels:
//
//	scale := golib.DisplayScale()
//	label := fmt.Sprintf("%d × %d", int(1920*scale), int(1080*scale)) // "3840 × 2160" on a Retina Mac
//
// The screen a game draws on keeps its size either way. It is 1 under golib
// shot and in tests.
func DisplayScale() float32 {
	if bits := displayScale.Load(); bits != 0 {
		return math.Float32frombits(bits)
	}
	return 1
}

// SetMonitor moves the game's window to monitor i of Monitors, from the next
// frame, or from the first one when called before Run: in a window, centered
// on it at the size it has; in fullscreen, covering it. On macOS, whose fullscreen is the system's own, a game in
// fullscreen leaves it, moves, and enters it again on that monitor. An index
// no monitor has is ignored, and so is the call in a browser, where the page
// stays where it is.
func SetMonitor(i int) {
	if i >= 0 {
		monitorWanted.Store(int32(i) + 1)
	}
}

// SetWindowSize makes the game's window width by height pixels, the area it
// draws in, from the next frame, or from the first one when called before
// Run, centered on its monitor and no larger than it. In fullscreen it is the size the window comes back to. The screen the
// game draws on keeps its size, and Run scales it to fit the window, unless
// Config.WindowScale makes it this size divided by the scale, the way to offer
// resolutions, or Config.FillWindow gives it the window's shape.
// A size below 1 is ignored, and so is the call in a browser, where the canvas
// follows the page.
//
// The system may make the window smaller than asked, to fit it between its
// menu bar, its taskbar or Dock, and the window's own title bar: on a 2560 by
// 1440 Mac, a window asked 1440 high gets 1296. With Config.PixelArt, the
// screen then drops to the next whole size, with black borders around it. A
// game that offers window sizes keeps them to about four fifths of the
// monitor, as Run's first window is.
func SetWindowSize(width, height int) {
	if width >= 1 && height >= 1 {
		windowSizeWanted.Store(uint64(width)<<32 | uint64(uint32(height)))
	}
}

// WindowSize returns the size of the game's window, the area it draws in, in
// the units SetWindowSize takes, as Run saw it at the start of the last frame.
// In fullscreen it is the size the window had before, which it comes back to.
// A minimized window keeps the size it had. It is 0, 0 before Run opens the
// window and under golib shot, and keeps its last value after Run returns, so
// a game can keep the player's window in its settings when the window closes:
//
//	err := golib.Run(game, config)
//	width, height := golib.WindowSize()
//	golib.SaveData("window", window{width, height, golib.CurrentMonitor(), golib.IsFullscreen()})
//
// and open it so at the next start, with SetWindowSize, SetMonitor and
// Config.Fullscreen before Run, which applies them from the first frame. In a
// browser it is the canvas's size, which follows the page.
func WindowSize() (width, height int) {
	size := windowSizeSeen.Load()
	return int(size >> 32), int(uint32(size))
}

// SetWindowPosition moves the game's window so that its top-left corner is x,
// y pixels from the top-left corner of the monitor it is on, in the units
// SetWindowSize takes, from the next frame, or from the first one when called
// before Run. SetWindowSize centers the window, so a game that wants both
// asks for both, in any order: the size comes first. With WorkArea it puts a
// window against an edge of the screen:
//
//	x, y, width, height := golib.WorkArea()
//	golib.SetWindowSize(width, 120)
//	golib.SetWindowPosition(x, y+height-120) // along the bottom, above the taskbar or the Dock
//
// A game in fullscreen is moved once it leaves it. The call is ignored in a
// browser, where the page stays where it is, and under golib shot.
func SetWindowPosition(x, y int) {
	positionWanted.Store(&[2]int{x, y})
}

// WorkArea returns the part of the monitor the game's window is on that the
// system leaves free for windows, without the menu bar and the Dock on macOS
// or the taskbar on Windows, as Run last looked, once a second: its top-left
// corner, counted from the monitor's, and its size, in the units
// SetWindowSize and SetWindowPosition take. On Linux it is the whole monitor,
// whatever panels the desktop has. In a browser it is the canvas. It is all
// zeros before Run opens the window, under golib shot and in tests.
func WorkArea() (x, y, width, height int) {
	if seen := workAreaSeen.Load(); seen != nil {
		return seen[0], seen[1], seen[2], seen[3]
	}
	return 0, 0, 0, 0
}

// SetWindowFrame takes away the title bar and the edges the system draws
// around the game's window, or brings them back, from the next frame, or
// from the first one when called before Run. Without them the player can't
// move the window, resize it or close it with the mouse: the game places it,
// with SetWindowSize and SetWindowPosition, and gives the player a way to
// quit or to get the frame back. With SetWindowOnTop it makes a game that
// sits at an edge of the screen while the player uses other programs:
//
//	func (g *game) dock(on bool) {
//		golib.SetWindowFrame(!on)
//		golib.SetWindowOnTop(on)
//		if on {
//			x, y, width, height := golib.WorkArea()
//			golib.SetWindowSize(width, 120)
//			golib.SetWindowPosition(x, y+height-120)
//		} else {
//			golib.SetWindowSize(1280, 720)
//		}
//	}
//
// Fullscreen has no frame either way; a game without its frame gets it back
// to enter macOS's fullscreen, and loses it again when it leaves. Ignored in
// a browser and under golib shot.
func SetWindowFrame(on bool) {
	frameHidden.Store(!on)
}

// SetWindowOnTop keeps the game's window over the windows of other programs,
// also while the player works in them, or lets them cover it again, from the
// next frame, or from the first one when called before Run. The game goes on
// updating there unless Config.PauseUnfocused stops it. On macOS the window
// also follows the player from one desktop to the next; another program's
// fullscreen still covers it. Ignored in a browser and under golib shot. See
// SetWindowFrame.
func SetWindowOnTop(on bool) {
	onTopWanted.Store(on)
}

// noteWindowSize keeps a window's size for WindowSize, unless it is in
// fullscreen or minimized, with no room to draw in.
func noteWindowSize(fullscreen bool, width, height int) {
	if !fullscreen && width > 0 && height > 0 {
		windowSizeSeen.Store(uint64(width)<<32 | uint64(uint32(height)))
	}
}

// SetFrameRate draws fps frames a second at most, from the next frame, from
// 15 to 360; a game starts at 60. Updates stay at 60 a second of game time
// whatever the frame rate: at 30, every frame runs two updates; above 60,
// some frames run none and draw the same state again. Each frame waits for
// the monitor to refresh (V-Sync), so a frame rate higher than the monitor's
// draws no more often than it refreshes.
func SetFrameRate(fps int) {
	frameRateWanted.Store(int32(max(minFrameRate, min(maxFrameRate, fps))))
}

// FPS returns how many frames Run drew in the last second, for a game to show:
//
//	if showFPS {
//		screen.DrawText(fmt.Sprint(golib.FPS(), " FPS"), 4, 4, 10, golib.White)
//	}
//
// It is 0 under golib shot and in tests, and during the game's first second.
func FPS() int {
	return int(framesPerSecond.Load())
}

// errBadURL is why OpenURL refuses a link.
var errBadURL = errors.New("golib.OpenURL: only links that start with https://, http:// or mailto: open, with no spaces or quotes")

// OpenURL opens url in the program the player's system opens such links
// with: a web page in the browser, or a mail to write, for a mailto: link,
// such as a game's contact in its About screen:
//
//	golib.OpenURL("mailto:someone@example.com")
//
// Only links that start with https://, http:// or mailto: open, and with no
// spaces or quotes, so a game can't run anything else by mistake: it returns
// an error for any other. In a browser, a web page opens in a new tab. Under
// golib shot and in tests, nothing opens.
func OpenURL(url string) error {
	if !validURL(url) {
		return errBadURL
	}
	if !windowOpen.Load() {
		return nil
	}
	device.OpenURL(url)
	return nil
}

// validURL reports whether url is a link OpenURL opens.
func validURL(url string) bool {
	ok := false
	for _, scheme := range []string{"https://", "http://", "mailto:"} {
		if strings.HasPrefix(strings.ToLower(url), scheme) && len(url) > len(scheme) {
			ok = true
		}
	}
	return ok && !strings.ContainsAny(url, " \t\n\"'`\\")
}

// windowOpen is whether Run has a window open for the game, where OpenURL
// can open a link.
var windowOpen atomic.Bool

// frameCounter counts the frames Run draws, for FPS.
type frameCounter struct {
	since  float64 // when the second being counted began
	frames int
}

// count counts a frame drawn at now, in seconds, and every second hands what
// it counted to FPS.
func (c *frameCounter) count(now float64) {
	if c.since == 0 {
		c.since = now // the frame that starts the count
		return
	}
	c.frames++
	if elapsed := now - c.since; elapsed >= 1 {
		framesPerSecond.Store(int32(float64(c.frames)/elapsed + 0.5))
		c.since, c.frames = now, 0
	}
}

// lookAtMonitors notes the monitors connected and the one the window is on,
// for Monitors and CurrentMonitor.
func lookAtMonitors() {
	count := device.MonitorCount()
	monitors := make([]Monitor, 0, count)
	for i := range count {
		name, _, _, width, height, refresh := device.Monitor(i)
		monitors = append(monitors, Monitor{Name: name, Width: width, Height: height, RefreshRate: refresh})
	}
	monitorsSeen.Store(&monitors)
	monitorNow.Store(int32(max(0, min(device.CurrentMonitor(), count-1))))
	if scale := device.DisplayScale(); scale > 0 {
		displayScale.Store(math.Float32bits(scale))
	}
	x, y, width, height := device.WorkArea()
	workAreaSeen.Store(&[4]int{x, y, width, height})
}

// centered returns where a window of width by height pixels goes on a monitor
// whose top-left corner is at x, y and whose size is monitorWidth by
// monitorHeight: in its middle, no larger than it.
func centered(width, height, x, y, monitorWidth, monitorHeight int) (int, int, int, int) {
	width, height = min(width, monitorWidth), min(height, monitorHeight)
	return x + (monitorWidth-width)/2, y + (monitorHeight-height)/2, width, height
}

// placeWindow applies what SetFrameRate, SetWindowFrame, SetWindowOnTop,
// SetWindowSize, SetMonitor and SetWindowPosition asked for since the last
// frame, to the window w.
func (w *window) placeWindow(held bool) {
	width, height := device.WindowSize()
	noteWindowSize(w.fullscreen, width, height)
	if fps := frameRateWanted.Swap(0); fps > 0 {
		device.SetTargetFPS(int(fps))
	}
	// While macOS slides the window out of its fullscreen, the window's
	// size, place and frame are AppKit's: what the game asked for waits.
	if !w.fullscreen && device.InSystemFullscreen() {
		w.sliding = true
		return
	}
	if w.sliding {
		w.sliding = false
		w.settleUntil = device.Time() + settleSeconds
		w.asked = nil
	}
	// The desktop the window is back on gets its menu bar and its Dock back
	// a moment later, when WorkArea changes, and macOS then resizes a window
	// without a frame: for that moment golib looks every frame, and puts the
	// window back as the game asked.
	settling := device.Time() < w.settleUntil
	if settling {
		lookAtMonitors()
	}
	w.dress()
	if size := windowSizeWanted.Load(); size != 0 {
		width, height := int(size>>32), int(uint32(size))
		switch {
		case w.fullscreen && device.HasSystemFullscreen():
			// macOS puts the window back as it was before its fullscreen:
			// the size waits until then.
		case w.fullscreen:
			windowSizeWanted.CompareAndSwap(size, 0)
			w.width, w.height = width, height // for when it leaves fullscreen
		default:
			windowSizeWanted.CompareAndSwap(size, 0)
			x, y, monitorWidth, monitorHeight := device.MonitorBounds()
			x, y, width, height = centered(width, height, x, y, monitorWidth, monitorHeight)
			device.SetWindowSize(width, height)
			device.SetWindowPosition(x, y)
			w.asked = &[4]int{x, y, width, height}
		}
		// The size to come back to, even when fullscreen starts before the
		// window is seen at it, as Config.Fullscreen's first frame does.
		noteWindowSize(false, width, height)
	}
	if wanted := int(monitorWanted.Swap(0)) - 1; wanted >= 0 && wanted < device.MonitorCount() && wanted != device.CurrentMonitor() {
		w.moveTo = wanted + 1
	}
	w.changeMonitor(held)
	// Last, so the place a game asks for stands over the centering of a new
	// size and of a new monitor. It waits for a window out of fullscreen.
	if w.moveTo == 0 && !w.fullscreen && !fullscreenWanted.Load() {
		if at := positionWanted.Swap(nil); at != nil {
			x, y, _, _ := device.MonitorBounds()
			device.SetWindowPosition(x+at[0], y+at[1])
			if w.asked != nil {
				w.asked[0], w.asked[1] = x+at[0], y+at[1]
			}
		}
	}
	if settling && w.frameHidden && w.asked != nil && !w.fullscreen && w.moveTo == 0 {
		if width, height := device.WindowSize(); width != w.asked[2] || height != w.asked[3] {
			device.SetWindowSize(w.asked[2], w.asked[3])
			device.SetWindowPosition(w.asked[0], w.asked[1])
		}
	}
}

// settleSeconds is how long after macOS's fullscreen golib keeps the window
// as the game asked (see placeWindow).
const settleSeconds = 1.5

// dress gives the window the frame and the place over other windows that
// SetWindowFrame and SetWindowOnTop asked for, while it is a window: in
// fullscreen, and on its way there, it keeps what it has.
func (w *window) dress() {
	if w.fullscreen || fullscreenWanted.Load() {
		return
	}
	if hide := frameHidden.Load(); hide != w.frameHidden {
		// Without its title bar the drawing area would take its room on
		// macOS, and give it back with it: the area keeps its size.
		width, height := device.WindowSize()
		device.SetWindowFrame(!hide)
		device.SetWindowSize(width, height)
		w.frameHidden = hide
	}
	if top := onTopWanted.Load(); top != w.onTop {
		device.SetWindowOnTop(top)
		w.onTop = top
	}
}

// changeMonitor moves the window to the monitor SetMonitor asked for, if it
// asked for one.
func (w *window) changeMonitor(held bool) {
	if w.moveTo == 0 {
		return
	}
	// macOS's own fullscreen can't move: leave it first, and move once the
	// window is back, after which apply enters it again.
	if w.fullscreen && device.HasSystemFullscreen() {
		if !held {
			device.SetSystemFullscreen(false)
			w.fullscreen = false
		}
		return
	}
	_, x, y, monitorWidth, monitorHeight, _ := device.Monitor(w.moveTo - 1)
	if w.fullscreen {
		device.SetWindowPosition(x, y)
		device.SetWindowSize(monitorWidth, monitorHeight+device.FullscreenExtraHeight())
		// Leaving fullscreen puts the window back on this monitor.
		w.x, w.y, w.width, w.height = centered(w.width, w.height, x, y, monitorWidth, monitorHeight)
	} else {
		width, height := device.WindowSize()
		x, y, width, height = centered(width, height, x, y, monitorWidth, monitorHeight)
		device.SetWindowPosition(x, y)
		device.SetWindowSize(width, height)
	}
	w.moveTo = 0
}

// OnAndroid reports whether the game runs as an Android app, built by golib
// android or golib dist --android, on a phone or a tablet. A phone's graphics
// card draws far less than a computer's, so a 3D game asks it to choose
// lighter settings there, such as a lower Environment.Resolution and no
// Environment.Haze:
//
//	if golib.OnAndroid() {
//		env.Resolution, env.Haze = 0.5, 0
//	}
//
// It is false in a browser, even on a phone, where PlayingWithTouch says how
// the player plays, and false under golib shot and in tests.
func OnAndroid() bool {
	return runtime.GOOS == "android"
}
