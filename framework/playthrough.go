package golib

import "slices"

// Playthrough plays a game in a test, update by update, with the input of a
// script written as golib shot's --input is, and no window. It is how a test
// presses Enter on a menu, walks a character for a second or clicks a button
// and then checks the game's state, for a game whose rules are in its scenes
// and not in types of their own:
//
//	func TestPauseStopsTheClock(t *testing.T) {
//		golib.SetRandomSeed(1)
//		game := newGame()
//		play := golib.NewPlaythrough(game)
//		if err := play.Play("Enter@1 Right@10-70"); err != nil {
//			t.Fatal(err)
//		}
//		play.Run(90) // ninety updates: a second and a half
//		play.Play("Escape@1")
//		play.Run(1)
//		if _, paused := play.Scene().(*pauseScene); !paused {
//			t.Fatalf("Escape didn't pause: the scene is %T", play.Scene())
//		}
//	}
//
// Each Update gets the script's input for that update and dt 1/60, as under
// Run. A script's updates count from the next update to run: Play("Space@1")
// presses Space in the next one, whenever it is called, so a test can look at
// the game and then decide what to press. Scripts add up: what an earlier one
// holds down stays down. golib.SwitchScene moves the playthrough to the next
// scene, as Run does, and golib.Quit stops it.
//
// PlayingWithGamepad and PlayingWithTouch follow the script as they follow a
// player: true from the first update a gamepad button or stick, or a finger,
// is used, and false again once a key or the mouse is. They start false. Now
// reads 1/60 of a second later for every update run, as under golib shot.
// What Draw does isn't run: check pictures with golib shot. A playthrough
// changes GoLib's state for the whole test program, so tests that use one
// don't run in parallel.
type Playthrough struct {
	scene   Game
	script  inputScript
	updates int // updates run so far
	quit    bool
	input   Input
}

// NewPlaythrough starts a playthrough of game, which takes its first update at
// the next Run.
func NewPlaythrough(game Game) *Playthrough {
	quitRequested.Store(false)
	takeSceneRequest()
	takeError()
	playingWithGamepad.Store(false)
	playingWithTouch.Store(false)
	runShotClock()
	return &Playthrough{scene: game}
}

// Play adds input, a script as golib shot's --input takes it, such as
// "Enter@1 Right@10-70 Mouse@80:640,360 MouseLeft@81 GamepadA@90", whose
// update numbers count from the next update Run runs: @1 is that update. It
// returns an error, and adds nothing, when the script has a mistake.
func (p *Playthrough) Play(script string) error {
	add, err := parseInputScript(script)
	if err != nil {
		return err
	}
	shift := p.updates
	for _, h := range add.keys {
		p.script.keys = append(p.script.keys, hold[Key]{h.of, h.first + shift, h.last + shift})
	}
	for _, h := range add.buttons {
		p.script.buttons = append(p.script.buttons, hold[MouseButton]{h.of, h.first + shift, h.last + shift})
	}
	for _, h := range add.gamepadButtons {
		p.script.gamepadButtons = append(p.script.gamepadButtons, hold[GamepadButton]{h.of, h.first + shift, h.last + shift})
	}
	for _, m := range add.moves {
		m.update += shift
		p.script.moves = append(p.script.moves, m)
	}
	for _, s := range add.sticks {
		s.update += shift
		p.script.sticks = append(p.script.sticks, s)
	}
	for _, w := range add.wheel {
		w.update += shift
		p.script.wheel = append(p.script.wheel, w)
	}
	for _, touch := range add.touches {
		touch.first += shift
		touch.last += shift
		p.script.touches = append(p.script.touches, touch)
	}
	for _, text := range add.texts {
		text.update += shift
		p.script.texts = append(p.script.texts, text)
	}
	for _, name := range add.gamepadNames {
		name.update += shift
		p.script.gamepadNames = append(p.script.gamepadNames, name)
	}
	for _, tilt := range add.tilts {
		tilt.update += shift
		p.script.tilts = append(p.script.tilts, tilt)
	}
	// The script reads moves and sticks in update order.
	slices.SortStableFunc(p.script.moves, func(a, b mouseMove) int { return a.update - b.update })
	slices.SortStableFunc(p.script.sticks, func(a, b stickMove) int { return a.update - b.update })
	slices.SortStableFunc(p.script.gamepadNames, func(a, b typing) int { return a.update - b.update })
	slices.SortStableFunc(p.script.tilts, func(a, b tiltMove) int { return a.update - b.update })
	return nil
}

// Run runs up to updates updates, fewer when the game calls golib.Quit. It
// returns the first error GoLib reports on the way, such as golib.SwitchScene
// given nil, and then stops.
func (p *Playthrough) Run(updates int) error {
	for ; updates > 0 && !p.quit; updates-- {
		update := p.updates + 1
		in := p.script.at(update)
		p.follow(&in, update)
		p.input = in
		shotClock.updates.Store(int64(update))
		scene, quit, err := runUpdates(p.scene, &p.input, func(*Input) {}, 1)
		p.updates = update
		p.scene, p.quit = scene, quit
		if err != nil {
			return err
		}
	}
	if p.quit {
		quitRequested.Store(false)
	}
	return nil
}

// follow moves PlayingWithGamepad and PlayingWithTouch to what in, the input
// of update, uses, as Run does with what the player uses. The mouse is used by
// a Mouse item in this update, the wheel or a button: a finger lifted leaves
// the pointer where the mouse had it, which isn't the mouse moving.
func (p *Playthrough) follow(in *Input, update int) {
	mouse := in.MouseWheel() != 0 ||
		in.MouseDown(MouseLeft) || in.MouseDown(MouseRight) || in.MouseDown(MouseMiddle)
	for _, m := range p.script.moves {
		if m.update == update {
			mouse = true
		}
	}
	keyboard := in.TypedText() != "" || slices.Contains(in.down[:], true)
	pad := &in.gamepads[0]
	gamepad := pad.connected && (slices.Contains(pad.down[:], true) ||
		pad.leftX != 0 || pad.leftY != 0 || pad.rightX != 0 || pad.rightY != 0)
	fingers := in.touchCount > 0
	if fingers {
		mouse = false // a finger holds the left button, as in a window
	}
	followTouchPlaying(fingers, keyboard, mouse, gamepad)
	followGamepadPlaying(fingers, keyboard, mouse, gamepad)
}

// Scene returns the scene the playthrough is in: the game it started with,
// or the last one golib.SwitchScene moved it to.
func (p *Playthrough) Scene() Game {
	return p.scene
}

// Updates returns how many updates have run.
func (p *Playthrough) Updates() int {
	return p.updates
}

// Quit reports whether the game called golib.Quit. Run runs nothing after it.
func (p *Playthrough) Quit() bool {
	return p.quit
}

// LastInput returns the input the last update got, to check a script.
func (p *Playthrough) LastInput() *Input {
	in := p.input
	return &in
}

// RunUntil runs updates, one at a time, until done reports true after one of
// them, at most max of them, or until the game calls golib.Quit. It reports
// whether done came true, so a test waits for a scene, a grab or a game over
// without counting updates:
//
//	over, err := play.RunUntil(func() bool { _, ok := play.Scene().(*gameOverScene); return ok }, 600)
func (p *Playthrough) RunUntil(done func() bool, max int) (bool, error) {
	for range max {
		if p.quit {
			return false, nil
		}
		if err := p.Run(1); err != nil {
			return false, err
		}
		if done() {
			return true, nil
		}
	}
	return false, nil
}

// Script returns all the input played so far and queued, as one script with
// update numbers counted from the first update, which golib shot --input
// plays the same way: a test that finds a bug, by hand or from random input,
// prints it, and the shot of the same run is one command away.
func (p *Playthrough) Script() string {
	return p.script.String()
}
