package golib

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// shotState is what SetShotState was given, or nil.
var shotState atomic.Pointer[func(scene Game) any]

// SetShotState tells golib shot what the game's state is, so that each
// screenshot comes with it: beside frame-000060.png, frame-000060.json holds
// what state returns right after update 60, as JSON. A test or an agent reads
// the score, the level or which window is open from it instead of guessing
// them from the picture. state gets the scene the game is in, the one
// golib.SwitchScene last moved it to:
//
//	golib.SetShotState(func(scene golib.Game) any {
//		switch s := scene.(type) {
//		case *playScene:
//			return map[string]any{"scene": "play", "score": s.score, "lives": s.lives}
//		}
//		return map[string]any{"scene": fmt.Sprintf("%T", scene)}
//	})
//	golib.Run(newTitleScene(), config)
//
// state is called only for the frames golib shot saves, so it costs nothing
// when the game is played, and it may build a fresh value each time. Only
// exported fields of a struct get into JSON, so a map or a struct of its own
// with exported fields says the most. Call it before Run, or again to change
// it; nil stops it. golib shot --web saves no state: a page writes no files.
func SetShotState(state func(scene Game) any) {
	if state == nil {
		shotState.Store(nil)
		return
	}
	shotState.Store(&state)
}

// saveShotState writes the game's state, in scene, beside the screenshot of
// frame, when the game set one.
func saveShotState(dir string, frame int, scene Game) error {
	state := shotState.Load()
	if state == nil {
		return nil
	}
	data, err := json.MarshalIndent((*state)(scene), "", "  ")
	if err != nil {
		return fmt.Errorf("golib.SetShotState: the state of frame %d can't be written as JSON: %w", frame, err)
	}
	name := strings.TrimSuffix(shotFileName(frame), ".png") + ".json"
	if err := os.WriteFile(filepath.Join(dir, name), append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("golib.Run: could not save the state of frame %d: %w", frame, err)
	}
	return nil
}
