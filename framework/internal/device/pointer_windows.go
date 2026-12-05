//go:build !js

package device

import (
	"syscall"
	"unsafe"

	rl "github.com/gen2brain/raylib-go/raylib"
)

var (
	getCursorPos   = syscall.NewLazyDLL("user32.dll").NewProc("GetCursorPos")
	screenToClient = syscall.NewLazyDLL("user32.dll").NewProc("ScreenToClient")
)

// PointerPosition returns where the mouse pointer is, in window pixels as
// MousePosition gives it, asking Windows instead of the window: a window
// that lets the mouse through (SetMousePassthrough) hears nothing of it.
func PointerPosition() (x, y float32, ok bool) {
	var at struct{ X, Y int32 }
	if found, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&at))); found == 0 {
		return 0, 0, false
	}
	if found, _, _ := screenToClient.Call(uintptr(rl.GetWindowHandle()), uintptr(unsafe.Pointer(&at))); found == 0 {
		return 0, 0, false
	}
	return float32(at.X), float32(at.Y), true
}
