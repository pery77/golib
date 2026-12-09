package device

// standardGravity is the pull of the Earth, in meters per second squared,
// which an accelerometer at rest reads.
const standardGravity = 9.80665

// screenTilt turns an accelerometer's reading along the device's own axes,
// x to the right and y to the top of its natural, upright screen, in meters
// per second squared, into the pull of gravity along the screen as the game
// sees it: x to the right and y down, from -1 to 1. rotation is how far the
// display is turned from the device's natural orientation, in quarter turns
// counterclockwise, as Android's Display.getRotation says: 0, 1 (90°), 2
// (180°) or 3 (270°).
//
// An accelerometer at rest reads the opposite of gravity: lying flat it reads
// +g out of the screen, and stood upright +g towards the top.
func screenTilt(ax, ay float32, rotation int) (x, y float32) {
	// The reading along the screen's right and its top.
	right, up := ax, ay
	switch rotation {
	case 1:
		right, up = -ay, ax
	case 2:
		right, up = -ax, -ay
	case 3:
		right, up = ay, -ax
	}
	clamp := func(v float32) float32 { return min(max(v, -1), 1) }
	return clamp(-right / standardGravity), clamp(up / standardGravity)
}
