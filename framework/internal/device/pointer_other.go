//go:build !js && !darwin && !windows

package device

// PointerPosition has no answer here: GoLib doesn't ask Linux's desktops
// where the pointer is yet, so a window there never lets the mouse through.
func PointerPosition() (x, y float32, ok bool) {
	return 0, 0, false
}
