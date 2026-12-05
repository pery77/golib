//go:build !js

package device

import rl "github.com/gen2brain/raylib-go/raylib"

// The keys, the mouse and the fingers differ on Android: they are in
// raylib_desktop.go and raylib_android.go.

// TypedText returns the characters typed since the last frame, in order, as
// the keyboard's layout makes them: Shift, AltGr and dead keys applied.
func TypedText() string {
	var text []rune
	for r := rl.GetCharPressed(); r != 0; r = rl.GetCharPressed() {
		text = append(text, rune(r))
	}
	return string(text)
}

// GamepadConnected reports whether gamepad number pad is plugged in.
func GamepadConnected(pad int) bool {
	return rl.IsGamepadAvailable(int32(pad))
}

// GamepadName returns what gamepad number pad calls itself.
func GamepadName(pad int) string {
	return rl.GetGamepadName(int32(pad))
}

// IsGamepadDown reports whether a gamepad button is held down now.
func IsGamepadDown(pad int, button int32) bool {
	return rl.IsGamepadButtonDown(int32(pad), button)
}

// IsGamepadPressed reports whether a gamepad button went down since the
// last frame.
func IsGamepadPressed(pad int, button int32) bool {
	return rl.IsGamepadButtonPressed(int32(pad), button)
}

// GamepadSticks returns how far both sticks of a gamepad are tilted, from -1
// to 1 on each axis, as the machine reports them: the dead zone is still in.
func GamepadSticks(pad int) (leftX, leftY, rightX, rightY float32) {
	id := int32(pad)
	return rl.GetGamepadAxisMovement(id, rl.GamepadAxisLeftX),
		rl.GetGamepadAxisMovement(id, rl.GamepadAxisLeftY),
		rl.GetGamepadAxisMovement(id, rl.GamepadAxisRightX),
		rl.GetGamepadAxisMovement(id, rl.GamepadAxisRightY)
}
