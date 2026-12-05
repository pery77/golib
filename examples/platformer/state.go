package main

import (
	"fmt"

	"golib"
)

// shotState is the game's state as golib shot writes it beside each
// screenshot, frame-000060.json beside frame-000060.png: the scene, and in a
// level where the player is and what is left to do.
func shotState(scene golib.Game) any {
	switch s := scene.(type) {
	case *titleScene:
		return map[string]any{"scene": "title", "selected": s.buttons[s.selected].label}
	case *playScene:
		return map[string]any{"scene": "play", "level": worldState(&s.world)}
	case *pauseScene:
		return map[string]any{"scene": "pause", "level": worldState(&s.paused.world)}
	case *wonScene:
		return map[string]any{"scene": "won", "level": worldState(&s.finished.world)}
	}
	return map[string]any{"scene": fmt.Sprintf("%T", scene)}
}

// worldState is what a level's state says about it.
func worldState(w *world) map[string]any {
	snakes := 0
	for _, s := range w.snakes {
		if !s.defeated {
			snakes++
		}
	}
	return map[string]any{
		"player":       map[string]any{"x": w.player.x, "y": w.player.y, "onGround": w.player.onGround},
		"chestsOpened": w.chestsOpened(),
		"chests":       len(w.chests),
		"snakesLeft":   snakes,
		"won":          w.won,
	}
}
