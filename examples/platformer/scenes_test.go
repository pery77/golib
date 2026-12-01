package main

import (
	"testing"

	"golib"
)

func TestButtonAt(t *testing.T) {
	buttons := []menuButton{
		{label: "Play", bounds: golib.Rectangle{X: 10, Y: 10, Width: 100, Height: 40}},
		{label: "Quit", bounds: golib.Rectangle{X: 10, Y: 60, Width: 100, Height: 40}},
	}
	tests := []struct {
		name string
		x, y float32
		want int
	}{
		{name: "on the first button", x: 50, y: 30, want: 0},
		{name: "on the second button", x: 50, y: 80, want: 1},
		{name: "between the buttons", x: 50, y: 55, want: -1},
		{name: "just right of a button", x: 110, y: 30, want: -1},
	}
	for _, tt := range tests {
		if got := buttonAt(buttons, tt.x, tt.y); got != tt.want {
			t.Errorf("%s: buttonAt(%v, %v) = %d, want %d", tt.name, tt.x, tt.y, got, tt.want)
		}
	}
}

func TestNewCloudsRepeatWithTheSameSeed(t *testing.T) {
	golib.SetRandomSeed(1)
	first := newClouds()
	golib.SetRandomSeed(1)
	second := newClouds()
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("cloud %d differs with the same seed: %+v, then %+v", i, first[i], second[i])
		}
	}
}

func TestMoveSelection(t *testing.T) {
	tests := []struct {
		selected, step, want int
	}{
		{selected: 0, step: 1, want: 1},
		{selected: 1, step: 1, want: 1},
		{selected: 1, step: -1, want: 0},
		{selected: 0, step: -1, want: 0},
		{selected: 1, step: 0, want: 1},
	}
	for _, tt := range tests {
		if got := moveSelection(tt.selected, tt.step, 2); got != tt.want {
			t.Errorf("moveSelection(%d, %d, 2) = %d, want %d", tt.selected, tt.step, got, tt.want)
		}
	}
}

// The title's Play button starts the level, Escape pauses it and, from the
// pause, Q goes back to the title: the scenes, played with golib.Playthrough
// as a player would, keys and all.
func TestScenesPlayedThrough(t *testing.T) {
	play := golib.NewPlaythrough(newTitleScene())
	if err := play.Play("Enter@1"); err != nil {
		t.Fatal(err)
	}
	play.Run(2)
	level, ok := play.Scene().(*playScene)
	if !ok {
		t.Fatalf("Enter on the title: the scene is %T, want the level", play.Scene())
	}
	x := level.world.player.x
	play.Play("Right@1-60")
	play.Run(60)
	if level.world.player.x <= x {
		t.Errorf("a second of Right moved the player from %v to %v", x, level.world.player.x)
	}
	play.Play("Escape@1")
	play.Run(2)
	if _, ok := play.Scene().(*pauseScene); !ok {
		t.Fatalf("Escape in the level: the scene is %T, want the pause", play.Scene())
	}
	play.Play("Q@1")
	play.Run(2)
	if _, ok := play.Scene().(*titleScene); !ok {
		t.Errorf("Q in the pause: the scene is %T, want the title", play.Scene())
	}
	if state := shotState(play.Scene()).(map[string]any); state["scene"] != "title" {
		t.Errorf("the title's state is %v", state)
	}
}

// A jump from the highest ledge keeps the whole hero in view: the camera may
// rise above the level's top, where there is only sky.
func TestTheHighestJumpStaysInView(t *testing.T) {
	golib.SetRandomSeed(1)
	play := golib.NewPlaythrough(newTitleScene())
	// From the title onto chest 2's ledge, the highest, then a jump from it.
	if err := play.Play("Enter@1 Space@5 Space@130 Space@185 Space@242 Right@2-298"); err != nil {
		t.Fatal(err)
	}
	play.Run(300)
	s, ok := play.Scene().(*playScene)
	if !ok || !s.world.player.onGround || s.world.player.y != 26 {
		t.Fatalf("not on the highest ledge: %T, hero at y %v", play.Scene(), s.world.player.y)
	}
	play.Play("Space@1")
	for range 60 {
		play.Run(1)
		p := s.world.player
		// The hero's frame, as drawHero places it.
		top := p.y + playerHeight - frameSize
		if view := s.camera.View(); top < view.Y {
			t.Fatalf("update %d: the hero's frame starts at y %v, above the view's top, %v", play.Updates(), top, view.Y)
		}
	}
}
