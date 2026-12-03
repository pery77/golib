package main

import (
	"testing"

	"golib"
)

// The tests here play the scenes as a player would, with golib.Playthrough,
// from the title, with progress saved at the great hall's checkpoint, and
// check what is saved after a grab, a game over and a quit. Tests save in
// memory, so they start each from the save they want.

// savedAtGreatHall is the progress saved on reaching the great hall's
// checkpoint, the first key used on the first door.
var savedAtGreatHall = progress{Checkpoint: 1, KeysFound: 1, Hearts: startHearts, Time: 40,
	Opened: []string{"Door1"}, Broken: []string{"Crate.A2"}, Taken: []string{"Crate.A2"}}

// carryOn starts on the title with p saved, and carries on from it with C.
func carryOn(t *testing.T, p progress) (*golib.Playthrough, *playScene) {
	t.Helper()
	golib.SetRandomSeed(1)
	golib.DeleteData(recordName)
	if err := golib.SaveData(progressName, p); err != nil {
		t.Fatal(err)
	}
	play := golib.NewPlaythrough(newTitleScene())
	playKeys(t, play, "C@1", 2)
	s, ok := play.Scene().(*playScene)
	if !ok {
		t.Fatalf("C on the title: the scene is %T, want the game", play.Scene())
	}
	return play, s
}

// playKeys plays script and runs updates updates.
func playKeys(t *testing.T, play *golib.Playthrough, script string, updates int) {
	t.Helper()
	if script != "" {
		if err := play.Play(script); err != nil {
			t.Fatal(err)
		}
	}
	if err := play.Run(updates); err != nil {
		t.Fatal(err)
	}
}

// runIntoTheHall runs from the great hall's checkpoint into the hall, in front
// of its guard, and waits there until a grab has taken a heart, or the scene
// changes.
func runIntoTheHall(t *testing.T, play *golib.Playthrough, s *playScene) {
	t.Helper()
	hearts := s.world.hearts
	playKeys(t, play, "Up@1-90", 0)
	grabbed, err := play.RunUntil(func() bool {
		_, playing := play.Scene().(*playScene)
		return !playing || s.world.hearts < hearts
	}, 15*60)
	if err != nil || !grabbed {
		t.Fatalf("no guard grabbed the astronaut in 15 s (%v); it is at %v", err, s.world.player.body.Position)
	}
}

// saved is the progress saved now.
func saved(t *testing.T) progress {
	t.Helper()
	var p progress
	found, err := golib.LoadData(progressName, &p)
	if !found || err != nil {
		t.Fatalf("no progress saved (%v)", err)
	}
	return p
}

// A game over keeps the checkpoint, with the hearts full again, as the game
// over screen and the pause's "checkpoints are kept" promise: back on the
// title, C carries on from it.
func TestAGameOverKeepsTheCheckpoint(t *testing.T) {
	last := savedAtGreatHall
	last.Hearts = 1
	play, s := carryOn(t, last)
	runIntoTheHall(t, play, s)
	if over, _ := play.RunUntil(func() bool { _, ok := play.Scene().(*gameOverScene); return ok }, 3*60); !over {
		t.Fatalf("the last heart lost: the scene is %T, want game over", play.Scene())
	}
	if p := saved(t); p.Checkpoint != 1 || p.Hearts != startHearts {
		t.Errorf("saved on game over: checkpoint %d with %d hearts, want 1 with %d", p.Checkpoint, p.Hearts, startHearts)
	}
	playKeys(t, play, "Escape@1", 2)
	title, ok := play.Scene().(*titleScene)
	if !ok || !title.canGoOn || title.saved.Checkpoint != 1 {
		t.Fatalf("Esc on the game over screen: scene %T, carry on %v", play.Scene(), ok && title.canGoOn)
	}
}

// A grab takes one heart, in play and in the save, and quitting from the
// pause and carrying on gives back neither the heart nor the time.
func TestQuittingKeepsWhatAGrabCost(t *testing.T) {
	play, s := carryOn(t, savedAtGreatHall)
	runIntoTheHall(t, play, s)
	playKeys(t, play, "", 2*60) // back at the checkpoint
	if s.world.hearts != startHearts-1 {
		t.Fatalf("after a grab: %d hearts, want %d", s.world.hearts, startHearts-1)
	}
	before := s.world.time
	playKeys(t, play, "Escape@1 Q@3 C@5", 6)
	back, ok := play.Scene().(*playScene)
	if !ok {
		t.Fatalf("pause, Q and C: the scene is %T, want the game", play.Scene())
	}
	if back.world.hearts != startHearts-1 || back.world.time < before {
		t.Errorf("carrying on: %d hearts at %.1f s, want %d at %.1f s or later", back.world.hearts, back.world.time, startHearts-1, before)
	}
}

// The last grab happens once: when its time on the floor is up, the guard
// that grabbed the astronaut doesn't grab it again.
func TestTheLastGrabHappensOnce(t *testing.T) {
	golib.SetRandomSeed(1)
	w := freshWorld(t)
	w.hearts = 1
	g := newGuard(w.level.guards[0])
	g.body.Position, g.yaw = golib.Vector3{Z: 20}, 180
	w.guards = []*guard{g}
	w.placePlayer(golib.Vector3{Z: 19.5}, 0)
	grabs, overs := 0, 0
	for range int((caughtTime + 0.5) / dt) {
		e := w.step(noIntent, dt)
		if e.caught {
			grabs++
		}
		if e.gameOver {
			overs++
		}
	}
	if grabs != 1 || overs != 1 || w.hearts != 0 {
		t.Errorf("the last grab: %d grabs, %d game overs, %d hearts; want 1, 1 and 0", grabs, overs, w.hearts)
	}
}

// The gamepad's Start pauses; on the title it doesn't start a new game over
// the saved one.
func TestStartDoesntStartANewGame(t *testing.T) {
	golib.SetRandomSeed(1)
	if err := golib.SaveData(progressName, savedAtGreatHall); err != nil {
		t.Fatal(err)
	}
	play := golib.NewPlaythrough(newTitleScene())
	playKeys(t, play, "GamepadStart@1", 2)
	if _, ok := play.Scene().(*titleScene); !ok {
		t.Errorf("Start on the title: the scene is %T, want the title still", play.Scene())
	}
	if p := saved(t); p.Checkpoint != 1 {
		t.Errorf("after Start on the title the save is at checkpoint %d, want 1", p.Checkpoint)
	}
}

// Standing still at any checkpoint for a minute is safe: no guard's round
// sees it.
func TestEveryCheckpointIsOutOfSight(t *testing.T) {
	golib.SetRandomSeed(1)
	for i, cp := range theLevel.checkpoints {
		w := newWorld(theLevel, &progress{Checkpoint: i, Hearts: startHearts})
		for range 60 * 60 {
			e := w.step(noIntent, dt)
			if len(e.spotted) > 0 || e.caught {
				t.Errorf("checkpoint %d, %s: a guard saw the astronaut standing there", i, cp.room)
				break
			}
		}
	}
}
