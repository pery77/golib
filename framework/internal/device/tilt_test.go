package device

import (
	"math"
	"testing"
)

// The accelerometer's readings of a phone held in known ways come out as the
// pull of gravity along the screen the game draws, however the display is
// turned.
func TestScreenTilt(t *testing.T) {
	g := float32(standardGravity)
	cases := []struct {
		name         string
		ax, ay       float32
		rotation     int
		wantX, wantY float32
	}{
		{"flat on a table", 0, 0, 0, 0, 0},
		{"upright, portrait", 0, g, 0, 0, 1},
		{"upside down, portrait", 0, -g, 0, 0, -1},
		{"on its right edge, portrait", -g, 0, 0, 1, 0},
		{"on its left edge, portrait", g, 0, 0, -1, 0},
		// Turned a quarter counterclockwise, the device's left edge is the
		// screen's bottom: upright for the game, it reads +g along its x.
		{"upright, landscape turned left", g, 0, 1, 0, 1},
		{"on the game's right edge, landscape turned left", 0, g, 1, 1, 0},
		{"upright, landscape turned right", -g, 0, 3, 0, 1},
		{"on the game's right edge, landscape turned right", 0, -g, 3, 1, 0},
		{"upright, portrait upside down", 0, -g, 2, 0, 1},
		{"shaken hard", 0, 3 * g, 0, 0, 1},
	}
	for _, c := range cases {
		x, y := screenTilt(c.ax, c.ay, c.rotation)
		if math.Abs(float64(x-c.wantX)) > 1e-5 || math.Abs(float64(y-c.wantY)) > 1e-5 {
			t.Errorf("%s: tilt %v, %v, want %v, %v", c.name, x, y, c.wantX, c.wantY)
		}
	}
}
