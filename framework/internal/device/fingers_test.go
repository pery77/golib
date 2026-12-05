package device

import (
	"slices"
	"testing"
)

func TestFingerTrackerNumbersFingers(t *testing.T) {
	var tracker fingerTracker
	frame := func(down, landed []rawFinger) []TouchPoint {
		return slices.Clone(tracker.frame(down, landed))
	}

	// A finger lands, stays and moves: one number, new only at first.
	got := frame([]rawFinger{{0, 10, 20}}, []rawFinger{{0, 10, 20}})
	want := []TouchPoint{{ID: 1, X: 10, Y: 20, New: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("landing: got %v, want %v", got, want)
	}
	got = frame([]rawFinger{{0, 12, 22}}, nil)
	want = []TouchPoint{{ID: 1, X: 12, Y: 22}}
	if !slices.Equal(got, want) {
		t.Fatalf("held: got %v, want %v", got, want)
	}

	// A second finger gets pointer 1 and lands at a smaller index: the oldest
	// still comes first.
	got = frame([]rawFinger{{1, 50, 60}, {0, 12, 22}}, []rawFinger{{1, 50, 60}})
	want = []TouchPoint{{ID: 1, X: 12, Y: 22}, {ID: 2, X: 50, Y: 60, New: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("second finger: got %v, want %v", got, want)
	}

	// The first lifts, and a third lands with the first one's pointer number:
	// a new number, never used before.
	got = frame([]rawFinger{{1, 50, 60}}, nil)
	want = []TouchPoint{{ID: 2, X: 50, Y: 60}}
	if !slices.Equal(got, want) {
		t.Fatalf("first lifted: got %v, want %v", got, want)
	}
	got = frame([]rawFinger{{0, 5, 5}, {1, 50, 60}}, []rawFinger{{0, 5, 5}})
	want = []TouchPoint{{ID: 2, X: 50, Y: 60}, {ID: 3, X: 5, Y: 5, New: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("pointer reused: got %v, want %v", got, want)
	}

	// A tap that lands and lifts between two frames is reported once, where
	// it landed, and then is gone.
	got = frame([]rawFinger{{0, 5, 5}, {1, 50, 60}}, []rawFinger{{2, 90, 90}})
	want = []TouchPoint{{ID: 2, X: 50, Y: 60}, {ID: 3, X: 5, Y: 5}, {ID: 4, X: 90, Y: 90, New: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("quick tap: got %v, want %v", got, want)
	}
	got = frame(nil, nil)
	if len(got) != 0 {
		t.Fatalf("all lifted: got %v, want none", got)
	}

	// Two taps with the same pointer between two frames, the second still
	// down: the first is a tap, the second the finger.
	got = frame([]rawFinger{{0, 30, 30}}, []rawFinger{{0, 20, 20}, {0, 30, 30}})
	want = []TouchPoint{{ID: 5, X: 20, Y: 20, New: true}, {ID: 6, X: 30, Y: 30, New: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("double tap: got %v, want %v", got, want)
	}

	// A finger down whose landing nobody saw is new once.
	tracker = fingerTracker{}
	got = frame([]rawFinger{{3, 1, 1}}, nil)
	want = []TouchPoint{{ID: 1, X: 1, Y: 1, New: true}}
	if !slices.Equal(got, want) {
		t.Fatalf("unseen landing: got %v, want %v", got, want)
	}
	got = frame([]rawFinger{{3, 1, 1}}, nil)
	want = []TouchPoint{{ID: 1, X: 1, Y: 1}}
	if !slices.Equal(got, want) {
		t.Fatalf("unseen landing, next frame: got %v, want %v", got, want)
	}
}
