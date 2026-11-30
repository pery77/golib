package main

import "testing"

// A jar under the pointer opens its balloon, which stays open on the way up
// to it and closes when the pointer leaves both.
func TestABalloonOpensOverItsJarAndClosesAway(t *testing.T) {
	w := newWorld()
	jar := w.jar(1)
	w.point(jar.X+10, jar.Y+10)
	if w.open != 1 {
		t.Fatalf("pointing at jar 1 opened %d", w.open)
	}
	b := w.balloon(1)
	w.point(jar.X+jar.Width/2, b.Y+b.Height+5) // the gap between them
	if w.open != 1 {
		t.Error("the balloon closed on the way up to it")
	}
	w.point(b.X+10, b.Y+10)
	if w.open != 1 {
		t.Error("the balloon closed with the pointer over it")
	}
	w.point(5, 5)
	if w.open != noJar {
		t.Error("the balloon stayed open with the pointer far away")
	}
}

// The game's parts of the screen are the strip, and the open balloon's reach.
func TestTheGamesAreasFollowTheOpenBalloon(t *testing.T) {
	w := newWorld()
	if areas := w.areas(); len(areas) != 1 || areas[0] != w.strip() {
		t.Fatalf("with no balloon open the areas are %v, want the strip alone", areas)
	}
	jar := w.jar(0)
	w.point(jar.X+10, jar.Y+10)
	areas := w.areas()
	if len(areas) != 2 {
		t.Fatalf("with a balloon open there are %d areas, want 2", len(areas))
	}
	add := w.add(0)
	if !areas[1].Contains(add.X+5, add.Y+5) {
		t.Error("the open balloon's button is outside the game's areas, so a click on it would go to the desktop")
	}
	if areas[1].Contains(5, 5) {
		t.Error("the far corner of the screen is in the game's areas")
	}
}

// A click on the balloon's button drops a bean in its jar, and one on the
// quit button says so.
func TestClicks(t *testing.T) {
	w := newWorld()
	jar := w.jar(2)
	w.point(jar.X+10, jar.Y+10)
	add := w.add(2)
	if w.click(add.X+5, add.Y+5) {
		t.Error("dropping a bean quit the game")
	}
	if w.beans != [jarCount]int{0, 0, 1} {
		t.Errorf("the jars hold %v, want a bean in the last", w.beans)
	}
	quit := w.quit()
	if !w.click(quit.X+5, quit.Y+5) {
		t.Error("a click on the quit button didn't quit")
	}
}
