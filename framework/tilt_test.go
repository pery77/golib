package golib

import "testing"

// The device's tilt reaches the next update as it was last read.
func TestTiltReachesTheUpdate(t *testing.T) {
	var queue inputQueue
	var in Input
	queue.next(&in)
	if _, _, ok := in.Tilt(); ok {
		t.Fatal("an update before any reading has an accelerometer")
	}
	queue.readTilt(func() (float32, float32, bool) { return 0.25, -0.5, true })
	queue.next(&in)
	if x, y, ok := in.Tilt(); x != 0.25 || y != -0.5 || !ok {
		t.Errorf("Tilt() = %v, %v, %v, want 0.25, -0.5, true", x, y, ok)
	}
}

// golib shot's Tilt items tilt the device from their update on, and a script
// with them has an accelerometer from its start.
func TestTiltScript(t *testing.T) {
	s, err := parseInputScript("Tilt@20:0,1 Tilt@10:0.5,-0.25")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		update int
		x, y   float32
	}{{1, 0, 0}, {10, 0.5, -0.25}, {19, 0.5, -0.25}, {25, 0, 1}} {
		in := s.at(c.update)
		if x, y, ok := in.Tilt(); x != c.x || y != c.y || !ok {
			t.Errorf("update %d: Tilt() = %v, %v, %v, want %v, %v, true", c.update, x, y, ok, c.x, c.y)
		}
	}
	if got, want := s.String(), "Tilt@10:0.5,-0.25 Tilt@20:0,1"; got != want {
		t.Errorf("the script written back is %q, want %q", got, want)
	}
	plain, _ := parseInputScript("Enter@1")
	in := plain.at(1)
	if _, _, ok := in.Tilt(); ok {
		t.Error("a script without Tilt items has an accelerometer")
	}
	if _, err := parseInputScript("Tilt@1:2,0"); err == nil {
		t.Error("Tilt@1:2,0, beyond -1 to 1, is taken")
	}
}
