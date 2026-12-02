package golib

import (
	"testing"

	"golib/internal/device"
)

// A spotlight's shadow tile draws only the instances its view holds: the
// cost of a lamp's shadow follows what it lights, not the whole world. An
// animated group stays whole when any of it is inside, as its instances
// find their bones by their place in it.
func TestLampShadowTilesDrawOnlyWhatTheySee(t *testing.T) {
	lamp := Light{Position: Vector3{Y: 1.5}, Direction: Vector3{Z: 1, Y: -0.2}, Cone: 40, Range: 10, Shadows: true}
	lamps := lampShadowsFor([]Light{lamp})
	if len(lamps.tiles) != 1 {
		t.Fatalf("a spotlight with Shadows has %d tiles, want 1", len(lamps.tiles))
	}
	// Boxes at these places, each half a meter across.
	group := func(animated bool, places ...Vector3) shadowGroup {
		var g shadowGroup
		for i, p := range places {
			instance := make([]float32, device.InstanceFloats)
			instance[0] = float32(i) // to tell them apart
			g.instances = append(g.instances, instance...)
			g.spheres = append(g.spheres, p.X, p.Y, p.Z, 0.5)
		}
		if animated {
			g.animation.stride = 4
		}
		return g
	}
	ahead, behind, past := Vector3{Z: 5}, Vector3{Z: -5}, Vector3{Z: 30} // in the cone, behind the lamp, past its Range
	aside := Vector3{X: 8, Z: 3}                                         // outside the cone
	groups := []shadowGroup{
		group(false, behind, ahead, aside, past, ahead.Add(Vector3{X: 1})),
		group(false, behind, aside),
		group(true, behind, ahead),
		group(true, behind, aside),
	}
	var r state3D
	seen := r.seenBy(frustumOf(lamps.tiles[0]), groups)
	if len(seen) != 2 {
		t.Fatalf("the tile draws %d groups, want 2: the static one with instances ahead, and the animated one with one ahead", len(seen))
	}
	if got := len(seen[0].instances) / device.InstanceFloats; got != 2 {
		t.Errorf("the tile draws %d of the static group's 5 instances, want the 2 ahead", got)
	}
	if first, second := seen[0].instances[0], seen[0].instances[device.InstanceFloats]; first != 1 || second != 4 {
		t.Errorf("the tile draws instances %v and %v, want 1 and 4, the ones ahead", first, second)
	}
	if len(seen[1].instances) != len(groups[2].instances) {
		t.Errorf("the animated group lost instances: %d floats, want all %d", len(seen[1].instances), len(groups[2].instances))
	}
	// The groups given aren't changed: the picture and the sun still draw
	// all of them.
	if len(groups[0].instances) != 5*device.InstanceFloats || groups[0].instances[0] != 0 {
		t.Error("seenBy changed the groups it was given")
	}
}
