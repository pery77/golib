package golib

import (
	"sync/atomic"

	"golib/internal/device"
)

// mouseAreas is what SetMouseAreas asked for: nil for the whole window.
var mouseAreas atomic.Pointer[[]Rectangle]

// SetMouseAreas says which parts of the screen take the mouse, in screen
// pixels, from the next frame: over the rest of the window, clicks, the
// wheel and the pointer go through it to the program under it, as if the
// window weren't there. It is for a game with Config.Transparent that floats
// panels over the desktop: its areas are its panels, and the player goes on
// using what shows between them. Call it again whenever they change, such as
// when a panel opens or closes, every update if that is simpler; with no
// areas, the whole window takes the mouse again, as it does until the first
// call:
//
//	golib.SetMouseAreas(strip, balloon) // two golib.Rectangle
//	golib.SetMouseAreas()               // the whole window
//
// [Input.MousePosition] goes on saying where the pointer is while the mouse
// goes through, so a game sees it come over a panel, or near one, and can
// open a balloon there; [Input.MousePressed], [Input.MouseDown] and
// [Input.MouseWheel] only tell of what happens over an area. A button that
// went down over an area keeps the mouse until it is released, so a drag
// that leaves the area goes on.
//
// In fullscreen, and while SetMouseLocked holds the pointer, the whole
// window takes the mouse. Ignored in a browser, under golib shot, and on
// Linux, where the whole window takes the mouse, clear parts included.
func SetMouseAreas(areas ...Rectangle) {
	if len(areas) == 0 {
		mouseAreas.Store(nil)
		return
	}
	kept := append([]Rectangle(nil), areas...)
	mouseAreas.Store(&kept)
}

// shareMouse lets the mouse through the window unless the pointer is over
// one of SetMouseAreas' areas, and returns where the pointer is, in window
// pixels, as the system says: the window hears nothing of a mouse that goes
// through it. ok is false when the whole window takes the mouse, and the
// window's own word stands. fit is where the screen, screenWidth by
// screenHeight pixels, is in the window.
func (w *window) shareMouse(fit device.Rectangle, screenWidth, screenHeight float32) (x, y float32, ok bool) {
	areas := mouseAreas.Load()
	if areas == nil || w.fullscreen || fullscreenWanted.Load() || w.mouseLocked {
		w.letMouseThrough(false)
		return 0, 0, false
	}
	x, y, ok = device.PointerPosition()
	if !ok {
		w.letMouseThrough(false)
		return 0, 0, false
	}
	screenX, screenY := toScreen(x, y, fit, screenWidth, screenHeight)
	w.letMouseThrough(!takesMouse(*areas, screenX, screenY, !w.mouseThrough && mouseHeld()))
	return x, y, true
}

// takesMouse reports whether the window takes the mouse with the pointer at
// x, y in screen pixels: over one of areas, or anywhere while held says a
// button that went down over one is still down.
func takesMouse(areas []Rectangle, x, y float32, held bool) bool {
	if held {
		return true
	}
	for _, area := range areas {
		if area.Contains(x, y) {
			return true
		}
	}
	return false
}

// mouseHeld reports whether a mouse button is down.
func mouseHeld() bool {
	return deviceMouseDown(MouseLeft) || deviceMouseDown(MouseRight) || deviceMouseDown(MouseMiddle)
}

// letMouseThrough lets the mouse through the window, or takes it again.
func (w *window) letMouseThrough(on bool) {
	if on != w.mouseThrough {
		device.SetMousePassthrough(on)
		w.mouseThrough = on
	}
}
