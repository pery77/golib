package golib

import (
	"math"
	"testing"

	"golib/internal/device"
)

// OpenURL opens web pages and mails to write, and refuses anything else,
// which a game could otherwise run by mistake.
func TestOpenURLOpensOnlyLinks(t *testing.T) {
	for url, ok := range map[string]bool{
		"https://example.com/page":     true,
		"http://example.com":           true,
		"mailto:someone@example.com":   true,
		"MAILTO:someone@example.com":   true,
		"https://":                     false,
		"file:///etc/passwd":           false,
		"calc.exe":                     false,
		"https://example.com/a b":      false,
		`https://example.com/"; rm -r`: false,
		"":                             false,
	} {
		if err := OpenURL(url); (err == nil) != ok {
			t.Errorf("OpenURL(%q): %v, want it to open: %v", url, err, ok)
		}
	}
}

// A window moved to another monitor sits in its middle, no larger than it.
func TestAWindowSitsCenteredOnItsMonitor(t *testing.T) {
	if x, y, w, h := centered(1280, 720, 1920, 0, 2560, 1440); x != 1920+640 || y != 360 || w != 1280 || h != 720 {
		t.Errorf("a 1280 by 720 window on a 2560 by 1440 monitor at 1920, 0: %d, %d, %d by %d", x, y, w, h)
	}
	if x, y, w, h := centered(4000, 3000, 0, 0, 1920, 1080); x != 0 || y != 0 || w != 1920 || h != 1080 {
		t.Errorf("a window larger than its monitor: %d, %d, %d by %d, want the monitor", x, y, w, h)
	}
}

// FPS counts the frames of the last second.
func TestFPSCountsTheFramesOfTheLastSecond(t *testing.T) {
	framesPerSecond.Store(0)
	var c frameCounter
	for i := range 91 {
		c.count(10 + float64(i)/90)
	}
	if got := FPS(); got != 90 {
		t.Errorf("90 frames in a second: FPS %d", got)
	}
}

// The window's requests keep within their limits, and are ignored when they
// make no sense.
func TestTheWindowsRequestsKeepWithinLimits(t *testing.T) {
	SetFrameRate(1000)
	if got := frameRateWanted.Swap(0); got != maxFrameRate {
		t.Errorf("SetFrameRate(1000) asks for %d", got)
	}
	SetFrameRate(5)
	if got := frameRateWanted.Swap(0); got != minFrameRate {
		t.Errorf("SetFrameRate(5) asks for %d", got)
	}
	SetWindowSize(0, 600)
	SetMonitor(-1)
	if windowSizeWanted.Load() != 0 || monitorWanted.Load() != 0 {
		t.Error("a window 0 wide or monitor -1 was asked for")
	}
	SetWindowSize(1280, 720)
	if size := windowSizeWanted.Swap(0); size>>32 != 1280 || uint32(size) != 720 {
		t.Errorf("SetWindowSize(1280, 720) asks for %d by %d", size>>32, uint32(size))
	}
	if Monitors() != nil && len(Monitors()) > 0 && !windowOpen.Load() {
		t.Error("monitors without a window")
	}
}

// WindowSize keeps the window's size out of fullscreen, for a game to
// remember: neither fullscreen nor a minimized window changes it.
func TestWindowSizeKeepsTheWindowOutOfFullscreen(t *testing.T) {
	defer windowSizeSeen.Store(windowSizeSeen.Load())
	windowSizeSeen.Store(0) // as before Run: other tests run games
	if w, h := WindowSize(); w != 0 || h != 0 {
		t.Errorf("WindowSize() is %d by %d before Run, want 0 by 0", w, h)
	}
	noteWindowSize(false, 1600, 900)
	noteWindowSize(true, 2560, 1440) // fullscreen on a 2560 by 1440 monitor
	noteWindowSize(false, 0, 0)      // minimized
	if w, h := WindowSize(); w != 1600 || h != 900 {
		t.Errorf("WindowSize() is %d by %d, want the window's 1600 by 900", w, h)
	}
}

func TestDisplayScaleIsOneUntilRunLooks(t *testing.T) {
	if got := DisplayScale(); got != 1 {
		t.Errorf("DisplayScale() is %v with no window, want 1", got)
	}
	displayScale.Store(math.Float32bits(2))
	defer displayScale.Store(0)
	if got := DisplayScale(); got != 2 {
		t.Errorf("DisplayScale() is %v after a Retina screen was seen, want 2", got)
	}
}

// WorkArea has nothing to say until Run looks at the monitor.
func TestWorkAreaIsZerosUntilRunLooks(t *testing.T) {
	workAreaSeen.Store(nil)
	if x, y, w, h := WorkArea(); x != 0 || y != 0 || w != 0 || h != 0 {
		t.Errorf("WorkArea before Run looked: %d, %d, %d by %d, want zeros", x, y, w, h)
	}
	workAreaSeen.Store(&[4]int{0, 30, 2560, 1330})
	t.Cleanup(func() { workAreaSeen.Store(nil) })
	if x, y, w, h := WorkArea(); x != 0 || y != 30 || w != 2560 || h != 1330 {
		t.Errorf("WorkArea: %d, %d, %d by %d, want what Run saw: 0, 30, 2560 by 1330", x, y, w, h)
	}
}

// A game that docks its window, without a frame, over other programs' and at
// a place of its choosing, gets all of it in the next frame, with the place
// standing over the centering of the new size.
func TestAWindowDocksWhereTheGameAsks(t *testing.T) {
	openTestWindow(t, 64, 64)
	t.Cleanup(func() {
		SetWindowFrame(true)
		SetWindowOnTop(false)
		positionWanted.Store(nil)
	})
	var display window
	frame := func() { onMainThread(func() { display.apply(false) }) }
	place := func() (x, y, width, height int) {
		onMainThread(func() {
			monitorX, monitorY, _, _ := device.MonitorBounds()
			x, y = device.WindowPosition()
			x, y = x-monitorX, y-monitorY
			width, height = device.WindowSize()
		})
		return
	}

	SetWindowFrame(false)
	SetWindowOnTop(true)
	SetWindowPosition(40, 50)
	SetWindowSize(200, 100)
	frame()
	if !display.frameHidden || !display.onTop {
		t.Errorf("after the frame: frame hidden %v, on top %v, want both", display.frameHidden, display.onTop)
	}
	if x, y, width, height := place(); x != 40 || y != 50 || width != 200 || height != 100 {
		t.Errorf("the window is at %d, %d, %d by %d, want 40, 50, 200 by 100", x, y, width, height)
	}

	// The frame comes back around the same drawing area.
	SetWindowFrame(true)
	SetWindowOnTop(false)
	frame()
	if display.frameHidden || display.onTop {
		t.Errorf("after asking for the frame back: frame hidden %v, on top %v, want neither", display.frameHidden, display.onTop)
	}
	if _, _, width, height := place(); width != 200 || height != 100 {
		t.Errorf("the window with its frame back draws in %d by %d, want 200 by 100", width, height)
	}
}

// Fullscreen keeps the window as it is: what a game asks of its frame and
// its place waits until it is a window again.
func TestAWindowsFrameAndPlaceWaitForFullscreenToEnd(t *testing.T) {
	openTestWindow(t, 64, 64)
	t.Cleanup(func() {
		SetFullscreen(false)
		SetWindowFrame(true)
		positionWanted.Store(nil)
	})
	var display window
	frame := func() { onMainThread(func() { display.apply(false) }) }

	SetFullscreen(true)
	frame()
	SetWindowFrame(false)
	SetWindowPosition(30, 20)
	frame()
	if display.frameHidden {
		t.Error("the frame was taken away in fullscreen")
	}
	if positionWanted.Load() == nil {
		t.Error("the place asked for in fullscreen was dropped, and should wait")
	}

	SetFullscreen(false)
	frame() // leaves fullscreen
	frame() // and dresses the window
	if !display.frameHidden {
		t.Error("out of fullscreen, the window kept its frame")
	}
	if positionWanted.Load() != nil {
		t.Error("out of fullscreen, the window didn't move where the game asked")
	}
}
