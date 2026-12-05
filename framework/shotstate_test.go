package golib

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveShotState(t *testing.T) {
	dir := t.TempDir()
	defer SetShotState(nil)

	// Without a state, nothing is written.
	if err := saveShotState(dir, 60, nil); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Fatalf("wrote %v with no state", files)
	}

	type hidden struct{ secret int }
	score := 0
	SetShotState(func(scene Game) any {
		score += 10
		return map[string]any{"score": score, "scene": fmt.Sprintf("%T", scene), "hidden": hidden{1}}
	})
	if err := saveShotState(dir, 60, &recorder{}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "frame-000060.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"score": 10`, `"scene": "*golib.recorder"`, `"hidden": {}`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("frame-000060.json is\n%s\nwant it to hold %s", data, want)
		}
	}

	// A value JSON can't hold says which frame.
	SetShotState(func(Game) any { return map[string]any{"f": func() {}} })
	if err := saveShotState(dir, 61, nil); err == nil || !strings.Contains(err.Error(), "frame 61") {
		t.Errorf("a function in the state: %v", err)
	}
	SetShotState(nil)
	if err := saveShotState(dir, 62, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "frame-000062.json")); err == nil {
		t.Error("SetShotState(nil) still wrote a state")
	}
}
