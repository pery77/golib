package device

import "slices"

// rawFinger is a finger as Android reports it: its pointer number, which
// Android gives to another finger once this one lifts, and where it is.
type rawFinger struct {
	pointer int32
	x, y    float32
}

// fingerTracker turns Android's fingers into the TouchPoints a backend
// reports: a number never used before for each finger that lands, oldest
// first, and a finger that landed and lifted between two frames reported
// once, so a quick tap is never lost. Only the Android backend uses it; it is
// plain Go so that tests on any machine can check it.
type fingerTracker struct {
	next    int           // the last number given
	numbers map[int32]int // the fingers down, by pointer number
	before  map[int32]int // scratch: numbers as the last frame left them
	latest  map[int32]int // scratch: each pointer's last landing this frame
	points  []TouchPoint  // the last frame's, reused
}

// frame returns the fingers of one frame, given those down now and the
// landings since the last frame, in the order they happened. The slice is
// the tracker's until the next call.
func (t *fingerTracker) frame(down, landed []rawFinger) []TouchPoint {
	if t.numbers == nil {
		t.numbers, t.before, t.latest = map[int32]int{}, map[int32]int{}, map[int32]int{}
	}
	t.numbers, t.before = t.before, t.numbers
	clear(t.numbers)
	clear(t.latest)
	for i, f := range landed {
		t.latest[f.pointer] = i
	}

	// Fingers down that landed in an earlier frame keep their numbers, and
	// come first, oldest first, which is the order of their numbers.
	points := t.points[:0]
	for _, f := range down {
		number, known := t.before[f.pointer]
		if _, again := t.latest[f.pointer]; known && !again {
			points = append(points, TouchPoint{ID: number, X: f.x, Y: f.y})
			t.numbers[f.pointer] = number
		}
	}
	slices.SortFunc(points, func(a, b TouchPoint) int { return a.ID - b.ID })

	// This frame's landings follow, in the order they happened: a finger
	// still down where it is now, a finger already lifted where it landed.
	for i, f := range landed {
		t.next++
		at := slices.IndexFunc(down, func(d rawFinger) bool { return d.pointer == f.pointer })
		if at >= 0 && t.latest[f.pointer] == i {
			points = append(points, TouchPoint{ID: t.next, X: down[at].x, Y: down[at].y, New: true})
			t.numbers[f.pointer] = t.next
			continue
		}
		points = append(points, TouchPoint{ID: t.next, X: f.x, Y: f.y, New: true})
	}

	// A finger down whose landing nobody saw, such as one already down when
	// the game began to listen, is new now.
	for _, f := range down {
		if _, ok := t.numbers[f.pointer]; !ok {
			t.next++
			points = append(points, TouchPoint{ID: t.next, X: f.x, Y: f.y, New: true})
			t.numbers[f.pointer] = t.next
		}
	}
	t.points = points
	if len(points) > MaxTouches {
		return points[:MaxTouches]
	}
	return points
}
