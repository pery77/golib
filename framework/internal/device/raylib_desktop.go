//go:build !js && !android

package device

import rl "github.com/gen2brain/raylib-go/raylib"

// What the raylib backend does on Windows, Linux and macOS, where Android does
// otherwise in raylib_android.go.

// EscapeIsBack reports whether KeyEscape is also a phone's back button, which
// on the desktop it isn't.
const EscapeIsBack = false

// IsKeyDown reports whether a key is held down now.
func IsKeyDown(key int32) bool {
	return rl.IsKeyDown(key)
}

// IsKeyPressed reports whether a key went down since the last frame.
func IsKeyPressed(key int32) bool {
	return rl.IsKeyPressed(key)
}

// IsMouseDown reports whether a mouse button is held down now.
func IsMouseDown(button int32) bool {
	return rl.IsMouseButtonDown(rl.MouseButton(button))
}

// IsMousePressed reports whether a mouse button went down since the last frame.
func IsMousePressed(button int32) bool {
	return rl.IsMouseButtonPressed(rl.MouseButton(button))
}

// MousePosition returns where the mouse pointer is, in window pixels.
func MousePosition() (x, y float32) {
	position := rl.GetMousePosition()
	return position.X, position.Y
}

// MouseMovement returns how far the mouse moved since the last frame, in the
// window's units, before any scaling: locked or not, at an edge or not.
func MouseMovement() (x, y float32) {
	delta := rl.GetMouseDelta()
	return delta.X, delta.Y
}

// MouseInWindow reports whether the mouse pointer is over the window.
func MouseInWindow() bool {
	return rl.IsCursorOnScreen()
}

// MouseWheel returns how far the wheel turned since the last frame.
func MouseWheel() float32 {
	return rl.GetMouseWheelMove()
}

// TouchPoints is always empty on the desktop, and TouchScreen always false.
// raylib reads the desktop through GLFW, which reports no touch, and raylib
// fills its own touch point 0 from the mouse instead: passing that on would
// make every click a finger, and a game that draws its on-screen controls only
// where there is a touch screen would draw them on every computer. A touch
// screen on Windows moves the mouse pointer anyway, so those games are played
// with the mouse there. Games in a browser get the real thing from the web
// backend, and on a phone from the Android one.
func TouchPoints() []TouchPoint {
	return nil
}

// TouchScreen reports whether a finger is how this machine is pointed at,
// which on the desktop it never is: see TouchPoints above.
func TouchScreen() bool {
	return false
}

// Tilt returns the pull of gravity along the screen and whether the machine
// has an accelerometer, which a computer hasn't: 0, 0 and false.
func Tilt() (x, y float32, ok bool) {
	return 0, 0, false
}

// windowRequest returns the size OpenWindow asks raylib for, which on the
// desktop is the size the game asked for.
func windowRequest(width, height int) (int, int) {
	return width, height
}

// platformShader returns a shader's source as this machine's OpenGL compiles
// it, which on the desktop is as games write it, in GLSL 3.30.
func platformShader(source string) string {
	return source
}

// attachLowPass gives a sound's stream its filter, run by raylib on the sound
// device's thread.
func attachLowPass(stream rl.AudioStream, filter *lowPass) {
	rl.AttachAudioStreamProcessor(stream, filter.process)
}

// SaveFolder is the folder this machine gives a game for its saved data, or
// "" where package golib picks one itself, as it does on the desktop.
func SaveFolder() string {
	return ""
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

// inputRead is nothing on the desktop: raylib's input is all there is.
func inputRead() {}

// OpenURL opens url, a web page or a mail to write, in the program the
// player's system opens such links with.
func OpenURL(url string) {
	rl.OpenURL(url)
}

// SetWindowSize resizes the window.
func SetWindowSize(width, height int) {
	rl.SetWindowSize(width, height)
}

// SetWindowPosition moves the window's top-left corner on the desktop.
func SetWindowPosition(x, y int) {
	rl.SetWindowPosition(x, y)
}

// gpuShader returns a 3D shader's source as the desktop's OpenGL 3.3
// compiles it: as written.
func gpuShader(source string) string { return source }

// reportGLErrors does nothing on the desktop, whose OpenGL runs every call
// GoLib makes.
func reportGLErrors(after string) {}

// checkFramebuffer does nothing on the desktop, where every framebuffer
// GoLib makes is complete.
func checkFramebuffer(what string) {}

// phoneWindow is for Android, where raylib doesn't follow the window as it
// turns: on the desktop raylib's sizes are the window's.
func phoneWindow() (width, height int, ok bool) {
	return 0, 0, false
}

// followPhoneWindow is nothing on the desktop: see phoneWindow.
func followPhoneWindow() {}
