//go:build !js && !darwin && !windows

package device

// WorkArea returns the whole monitor the window is on, from its top-left
// corner: GoLib doesn't ask Linux's desktops which part their panels leave
// free yet.
func WorkArea() (x, y, width, height int) {
	_, _, width, height = MonitorBounds()
	return 0, 0, width, height
}
