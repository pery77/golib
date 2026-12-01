package golib

import (
	"testing"
	"time"
)

// recorder is a game that remembers what it was given.
type recorder struct {
	jumps, steps int
	typed        string
	clicks       []Vector2
	gamepad      []bool // PlayingWithGamepad in each update
	touch        []bool
	next         Game // the scene Space switches to
	quitOn       Key
	times        []time.Time
}

func (r *recorder) Update(in *Input, dt float32) {
	if in.KeyPressed(KeyUp) {
		r.jumps++
	}
	if in.KeyDown(KeyRight) {
		r.steps++
	}
	r.typed += in.TypedText()
	if in.MousePressed(MouseLeft) {
		x, y := in.MousePosition()
		r.clicks = append(r.clicks, Vector2{x, y})
	}
	r.gamepad = append(r.gamepad, PlayingWithGamepad())
	r.touch = append(r.touch, PlayingWithTouch())
	r.times = append(r.times, Now())
	if r.next != nil && in.KeyPressed(KeySpace) {
		SwitchScene(r.next)
	}
	if r.quitOn != 0 && in.KeyPressed(r.quitOn) {
		Quit()
	}
}

func (r *recorder) Draw(*Screen) {}

func TestPlaythroughPlaysAScript(t *testing.T) {
	game := &recorder{}
	play := NewPlaythrough(game)
	if err := play.Play("Up@1 Right@2-11 Up@5 Mouse@20:640,360 MouseLeft@21 Type@22:LDA\\s#1"); err != nil {
		t.Fatal(err)
	}
	if err := play.Run(30); err != nil {
		t.Fatal(err)
	}
	if game.jumps != 2 || game.steps != 10 || game.typed != "LDA #1" {
		t.Errorf("jumps %d, steps %d, typed %q: want 2, 10 and %q", game.jumps, game.steps, game.typed, "LDA #1")
	}
	if len(game.clicks) != 1 || game.clicks[0] != (Vector2{640, 360}) {
		t.Errorf("clicks %v, want one at 640, 360", game.clicks)
	}
	if play.Updates() != 30 || play.Scene() != Game(game) || play.Quit() {
		t.Errorf("updates %d, scene %T, quit %v", play.Updates(), play.Scene(), play.Quit())
	}
	// 30 updates are half a second on Now's clock.
	if d := game.times[29].Sub(game.times[0]); d < 29*time.Second/60-time.Microsecond || d > 29*time.Second/60+time.Microsecond {
		t.Errorf("Now moved %v over 30 updates, want %v", d, 29*time.Second/60)
	}
}

func TestPlaythroughCountsFromTheNextUpdate(t *testing.T) {
	game := &recorder{}
	play := NewPlaythrough(game)
	play.Run(50)
	// @1 is the next update: the 51st.
	if err := play.Play("Up@1 Right@1-5"); err != nil {
		t.Fatal(err)
	}
	play.Run(1)
	if game.jumps != 1 || game.steps != 1 || !play.LastInput().KeyPressed(KeyUp) {
		t.Errorf("after one update: jumps %d, steps %d", game.jumps, game.steps)
	}
	// What an earlier script holds stays held; a later one adds to it.
	if err := play.Play("Up@2"); err != nil {
		t.Fatal(err)
	}
	play.Run(10)
	if game.jumps != 2 || game.steps != 5 {
		t.Errorf("jumps %d, steps %d: want 2 and 5", game.jumps, game.steps)
	}
	if err := play.Play("Jump@1"); err == nil {
		t.Error("a script with a key that isn't one was taken")
	}
}

func TestPlaythroughFollowsTheDevice(t *testing.T) {
	game := &recorder{}
	play := NewPlaythrough(game)
	if err := play.Play("Right@1 GamepadA@5 Touch@10:100,100 Mouse@15:10,10"); err != nil {
		t.Fatal(err)
	}
	play.Run(16)
	want := func(name string, got []bool, from, to int, value bool) {
		t.Helper()
		for u := from; u <= to; u++ {
			if got[u-1] != value {
				t.Errorf("%s in update %d: %v, want %v", name, u, got[u-1], value)
			}
		}
	}
	want("gamepad", game.gamepad, 1, 4, false)
	want("gamepad", game.gamepad, 5, 9, true)
	want("gamepad", game.gamepad, 10, 16, false)
	want("touch", game.touch, 1, 9, false)
	want("touch", game.touch, 10, 14, true)
	want("touch", game.touch, 15, 16, false)
}

func TestPlaythroughSwitchesAndQuits(t *testing.T) {
	second := &recorder{quitOn: KeyEscape}
	first := &recorder{next: second}
	play := NewPlaythrough(first)
	if err := play.Play("Space@3 Escape@6"); err != nil {
		t.Fatal(err)
	}
	if err := play.Run(100); err != nil {
		t.Fatal(err)
	}
	if play.Scene() != Game(second) || !play.Quit() || play.Updates() != 6 {
		t.Errorf("scene %p (second %p), quit %v, updates %d: want the second, quit after 6", play.Scene(), second, play.Quit(), play.Updates())
	}
	play.Run(10)
	if play.Updates() != 6 {
		t.Errorf("Run went on after Quit: %d updates", play.Updates())
	}
	// A new playthrough starts afresh.
	again := NewPlaythrough(&recorder{})
	again.Run(3)
	if again.Quit() || again.Updates() != 3 {
		t.Errorf("a new playthrough: quit %v, updates %d", again.Quit(), again.Updates())
	}
}
