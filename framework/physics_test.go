package golib

import (
	"math"
	"runtime"
	"testing"

	"golib/internal/gltf"
)

// floorWorld is a world with a floor 20 meters a side, its top at 0.
func floorWorld() (*PhysicsWorld, int) {
	w := NewPhysicsWorld()
	floor := w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{Y: -0.5}, Scale: Vector3{X: 20, Y: 1, Z: 20}})
	return w, floor
}

func TestRaycastAndSphereCast(t *testing.T) {
	w, floor := floorWorld()
	hit, ok := w.Raycast(Vector3{X: 1, Y: 5, Z: 2}, Vector3{Y: -2}, 10)
	if !ok || !near3(hit.Position, Vector3{X: 1, Z: 2}) || !near3(hit.Normal, Vector3{Y: 1}) || !within(hit.Distance, 5, 1e-4) || hit.Body != floor {
		t.Errorf("a ray down onto the floor: %+v, %v", hit, ok)
	}
	if _, ok := w.Raycast(Vector3{Y: 5}, Vector3{Y: -1}, 4); ok {
		t.Error("a ray 4 meters long reached a floor 5 meters away")
	}
	if _, ok := w.Raycast(Vector3{Y: 5}, Vector3{Y: 1}, 100); ok {
		t.Error("a ray up hit the floor below it")
	}
	if hit, ok := w.Raycast(Vector3{Y: -5}, Vector3{Y: 1}, 10); !ok || !near3(hit.Position, Vector3{Y: -1}) {
		t.Errorf("a ray up from under the floor hits its bottom at %+v, %v, want at -1", hit, ok)
	}

	wall := w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{Z: 5, Y: 1}, Scale: Vector3{X: 4, Y: 2, Z: 1}})
	hit, ok = w.SphereCast(Vector3{Y: 1}, Vector3{Z: 1}, 0.5, 20)
	if !ok || hit.Body != wall || !within(hit.Position.Z, 4, 1e-3) || !near3(hit.Normal, Vector3{Z: -1}) {
		t.Errorf("a ball of radius 0.5 rolled at the wall's face at z = 4.5 stops at %+v, %v, want its center at z = 4", hit, ok)
	}
	// Past the wall's corner, a ball grazes its edge.
	hit, ok = w.SphereCast(Vector3{X: 2.3, Y: 1}, Vector3{Z: 1}, 0.5, 20)
	if !ok || hit.Body != wall || hit.Position.Z < 4 || hit.Position.Z > 4.6 {
		t.Errorf("a ball passing 0.3 m beside the wall's side touches its edge at %+v, %v", hit, ok)
	}
	if _, ok := w.SphereCast(Vector3{X: 2.6, Y: 1}, Vector3{Z: 1}, 0.5, 20); ok {
		t.Error("a ball passing 0.6 m beside the wall touched it")
	}
	if hit, ok := w.SphereCast(Vector3{Y: 0.2}, Vector3{X: 1}, 0.5, 3); !ok || hit.Distance != 0 {
		t.Errorf("a ball already in the floor hits it at %+v, want at once", hit)
	}

	// A body removed or moved is where the world says.
	w.Remove(wall)
	if _, ok := w.SphereCast(Vector3{Y: 1}, Vector3{Z: 1}, 0.5, 20); ok {
		t.Error("the removed wall is still hit")
	}
	lift := w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: 5, Y: 0.5}})
	w.SetTransform(lift, Transform{Position: Vector3{X: 5, Y: 3}})
	if hit, ok := w.Raycast(Vector3{X: 5, Y: 10}, Vector3{Y: -1}, 20); !ok || hit.Body != lift || !within(hit.Position.Y, 3.5, 1e-4) {
		t.Errorf("the lift, moved up 2.5 m, is hit at %+v", hit)
	}
}

func TestCharacterStandsWalksAndSteps(t *testing.T) {
	w, _ := floorWorld()
	c := &CharacterController{Position: Vector3{Y: 2}}
	var velocity Vector3
	for range 120 {
		velocity.Y -= 20.0 / 60
		c.Move(w, velocity.Scale(1.0/60))
		if c.OnGround {
			velocity.Y = 0
		}
	}
	if !c.OnGround || !within(c.Position.Y, 0, 0.01) || !near3(c.GroundNormal, Vector3{Y: 1}) {
		t.Fatalf("after falling, the character stands at %v, on ground %v, want on the floor", c.Position, c.OnGround)
	}

	// A wall stops it, and it slides along the wall.
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{Z: 3, Y: 1}, Scale: Vector3{X: 10, Y: 2, Z: 1}})
	for range 120 {
		c.Move(w, Vector3{X: 1, Z: 3}.Scale(1.0/60))
	}
	if !within(c.Position.Z, 2.5-0.3, 0.02) || c.Position.X < 1.5 || !c.OnWall || !c.OnGround {
		t.Errorf("walking into the wall at z = 2.5, the character is at %v (wall %v, ground %v), want stopped 0.3 m from it, slid along", c.Position, c.OnWall, c.OnGround)
	}

	// A low step it walks up; a high one stops it.
	c.Position = Vector3{X: -5, Z: -5}
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: -5, Y: 0.1, Z: -3}, Scale: Vector3{X: 2, Y: 0.2, Z: 2}})
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: 5, Y: 0.4, Z: -3}, Scale: Vector3{X: 2, Y: 0.8, Z: 2}})
	for range 90 {
		c.Move(w, Vector3{Z: 2.0 / 60, Y: -0.05})
	}
	if !within(c.Position.Y, 0.2, 0.02) || !c.OnGround {
		t.Errorf("walking onto a 0.2 m step, the character is at %v, on ground %v, want up on it", c.Position, c.OnGround)
	}
	c.Position = Vector3{X: 5, Z: -5}
	for range 90 {
		c.Move(w, Vector3{Z: 2.0 / 60, Y: -0.05})
	}
	if c.Position.Y > 0.01 || c.Position.Z > -4.3+0.01 {
		t.Errorf("walking into a 0.8 m block, the character is at %v, want stopped before it, on the floor", c.Position)
	}
}

func TestCharacterOnSlopesAndUnderCeilings(t *testing.T) {
	// A ramp of 30 degrees it walks up, and one of 60 it can't.
	for _, c := range []struct {
		degrees float32
		climbs  bool
	}{{30, true}, {60, false}} {
		w, _ := floorWorld()
		w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{Z: 3}, Rotation: Rotation{Pitch: c.degrees}, Scale: Vector3{X: 4, Y: 0.1, Z: 6}})
		body := &CharacterController{Position: Vector3{Z: -1}, OnGround: true}
		for range 180 {
			body.Move(w, Vector3{Z: 2.0 / 60, Y: -0.1})
		}
		if climbed := body.Position.Y > 1; climbed != c.climbs {
			t.Errorf("a %v° ramp: the character reached %v, climbing it is %v, want %v", c.degrees, body.Position, climbed, c.climbs)
		}
		if c.climbs {
			slope := float32(math.Cos(float64(c.degrees) * math.Pi / 180))
			if !body.OnGround || !within(body.GroundNormal.Y, slope, 0.01) {
				t.Errorf("on the %v° ramp: ground %v, normal %v", c.degrees, body.OnGround, body.GroundNormal)
			}
			// Down again, it keeps to the ramp rather than leaving it.
			for range 30 {
				body.Move(w, Vector3{Z: -3.0 / 60})
				if !body.OnGround {
					t.Fatalf("walking down the %v° ramp the character left the ground at %v", c.degrees, body.Position)
				}
			}
		}
	}

	w, _ := floorWorld()
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{Y: 2.5}, Scale: Vector3{X: 4, Y: 1, Z: 4}})
	body := &CharacterController{Height: 1.8}
	body.Move(w, Vector3{Y: 0.5})
	if !body.OnCeiling || !within(body.Position.Y, 0.2, 0.01) {
		t.Errorf("jumping under a ceiling at 2 m, the character is at %v, ceiling %v, want its head stopped against it", body.Position, body.OnCeiling)
	}
}

func TestPhysicsFromAModel(t *testing.T) {
	// A floor, and a pond marked collide = false in Blender.
	b := gltf.NewBuilder()
	square := b.Add("meshes", map[string]any{"primitives": []any{map[string]any{
		"attributes": map[string]any{
			"POSITION": b.Floats([]float32{-1, 0, 1, 1, 0, 1, 1, 0, -1, -1, 0, -1}, 3),
			"NORMAL":   b.Floats([]float32{0, 1, 0, 0, 1, 0, 0, 1, 0, 0, 1, 0}, 3),
		},
		"indices": b.Indices([]uint16{0, 1, 2, 0, 2, 3}),
	}}})
	floor := b.Add("nodes", map[string]any{"name": "Floor", "mesh": square})
	pond := b.Add("nodes", map[string]any{"name": "Pond", "mesh": square, "translation": []float32{0, 1, 0},
		"extras": map[string]any{"collide": false}})
	b.Root(b.Add("nodes", map[string]any{"name": "Level", "children": []any{floor, pond}}))
	useAssets(t, map[string][]byte{"models/level.glb": b.GLB()})

	w := NewPhysicsWorld()
	level := w.AddModel(NewModel("models/level.glb"), Transform{Position: Vector3{Y: 2}})
	hit, ok := w.Raycast(Vector3{Y: 10}, Vector3{Y: -1}, 20)
	if !ok || hit.Body != level || !within(hit.Position.Y, 2, 1e-4) {
		t.Errorf("a ray down onto the level hits %+v, %v, want its floor at 2, through the pond", hit, ok)
	}
}

func TestModelsComeAndGoWithoutMakingTheOthersAgain(t *testing.T) {
	// Pieces of a level, each a floor 2 m a side, added and taken out as a
	// city streamed around the player is.
	b := gltf.NewBuilder()
	square := b.Add("meshes", map[string]any{"primitives": []any{map[string]any{
		"attributes": map[string]any{
			"POSITION": b.Floats([]float32{-1, 0, 1, 1, 0, 1, 1, 0, -1, -1, 0, -1}, 3),
			"NORMAL":   b.Floats([]float32{0, 1, 0, 0, 1, 0, 0, 1, 0, 0, 1, 0}, 3),
		},
		"indices": b.Indices([]uint16{0, 1, 2, 0, 2, 3}),
	}}})
	b.Root(b.Add("nodes", map[string]any{"name": "Piece", "mesh": square}))
	useAssets(t, map[string][]byte{"models/piece.glb": b.GLB()})
	piece := NewModel("models/piece.glb")

	w := NewPhysicsWorld()
	box := w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: 10}})
	first := w.AddModel(piece, Transform{})
	second := w.AddModel(piece, Transform{Position: Vector3{X: 4, Y: 1}})
	down := func(x float32) (RayHit, bool) { return w.Raycast(Vector3{X: x, Y: 10}, Vector3{Y: -1}, 20) }
	if hit, ok := down(0); !ok || hit.Body != first || !within(hit.Position.Y, 0, 1e-4) {
		t.Errorf("a ray onto the first piece hits %+v, %v, want it at 0", hit, ok)
	}
	if hit, ok := down(4); !ok || hit.Body != second || !within(hit.Position.Y, 1, 1e-4) {
		t.Errorf("a ray onto the second piece hits %+v, %v, want it at 1", hit, ok)
	}
	if hit, ok := down(10); !ok || hit.Body != box {
		t.Errorf("a ray onto the box hits %+v, %v, want the box", hit, ok)
	}
	shared := 0
	for _, c := range w.cellOrder {
		shared += len(c.tree.triangles)
	}
	if shared != 12 {
		t.Errorf("the squares of still bodies hold %d triangles, want the box's 12 alone: models have trees of their own", shared)
	}

	// Taking one out and adding another leaves the first's tree as it was.
	tree := &w.bodies[first].placed.nodes[0]
	w.Remove(second)
	third := w.AddModel(piece, Transform{Position: Vector3{X: -4, Y: 2}})
	if _, ok := down(4); ok {
		t.Errorf("a ray onto the piece taken out still hits")
	}
	if hit, ok := down(-4); !ok || hit.Body != third || !within(hit.Position.Y, 2, 1e-4) {
		t.Errorf("a ray onto the third piece hits %+v, %v, want it at 2", hit, ok)
	}
	if &w.bodies[first].placed.nodes[0] != tree {
		t.Errorf("the first piece's tree was made again when another piece came and went")
	}

	// A piece moved, as a lift is, moves with its triangles.
	w.SetTransform(third, Transform{Position: Vector3{X: -4, Y: 3}})
	if hit, ok := down(-4); !ok || hit.Body != third || !within(hit.Position.Y, 3, 1e-4) {
		t.Errorf("a ray onto the moved piece hits %+v, %v, want it at 3", hit, ok)
	}
	if lo, hi, ok := w.bounds(); !ok || !within(lo.X, -5, 1e-4) || !within(hi.X, 10.5, 1e-4) {
		t.Errorf("the world's bounds are %v to %v, %v, want X from -5 to 10.5", lo, hi, ok)
	}
}

func TestSmallSolidsComeAndGoASquareAtATime(t *testing.T) {
	w := NewPhysicsWorld()
	// Posts along a street 400 m long, a box each, as a level's trunks and
	// lampposts are.
	var posts []int
	for x := float32(0); x < 400; x += 10 {
		posts = append(posts, w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: x, Y: 1}, Scale: Vector3{X: 0.3, Y: 2, Z: 0.3}}))
	}
	if hit, ok := w.Raycast(Vector3{X: 200, Y: 10}, Vector3{Y: -1}, 20); !ok || hit.Body != posts[20] || !within(hit.Position.Y, 2, 1e-4) {
		t.Fatalf("a ray onto the post at 200 m hits %+v, %v, want its top", hit, ok)
	}
	far := w.cells[[2]int32{0, 0}]
	farTree := &far.tree.nodes[0]
	// Posts taken out and added far away make their own squares again, not
	// the others.
	for _, id := range posts[30:] {
		w.Remove(id)
	}
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: 1000, Y: 1}})
	if _, ok := w.Raycast(Vector3{X: 350, Y: 10}, Vector3{Y: -1}, 20); ok {
		t.Error("a ray onto a post taken out still hits")
	}
	if hit, ok := w.Raycast(Vector3{X: 1000, Y: 10}, Vector3{Y: -1}, 20); !ok || !within(hit.Position.Y, 1.5, 1e-4) {
		t.Errorf("a ray onto the box added far away hits %+v, %v", hit, ok)
	}
	if &w.cells[[2]int32{0, 0}].tree.nodes[0] != farTree {
		t.Error("the first square's tree was made again when posts elsewhere came and went")
	}
	if _, ok := w.cells[[2]int32{5, 0}]; ok {
		t.Error("a square whose posts were all taken out is still there")
	}
	// A post moved, as a door is, leaves its square.
	w.SetTransform(posts[0], Transform{Position: Vector3{Y: 1, Z: 5}, Scale: Vector3{X: 0.3, Y: 2, Z: 0.3}})
	if hit, ok := w.Raycast(Vector3{Y: 10, Z: 5}, Vector3{Y: -1}, 20); !ok || hit.Body != posts[0] {
		t.Errorf("a ray onto the moved post hits %+v, %v", hit, ok)
	}
	if _, ok := w.Raycast(Vector3{Y: 10}, Vector3{Y: -1}, 20); ok {
		t.Error("a ray where the moved post was still hits")
	}
}

func TestBlocksKnockedOutOfAWallLeaveItsTreeAlone(t *testing.T) {
	w := NewPhysicsWorld()
	// A wall of 20 by 20 blocks, all in one square, knocked out block by
	// block, as a game that breaks buildings does.
	block := map[[2]int]int{}
	for x := range 20 {
		for y := range 20 {
			block[[2]int{x, y}] = w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: float32(x) + 0.5, Y: float32(y) + 0.5}})
		}
	}
	at := func(x, y int) (RayHit, bool) {
		return w.Raycast(Vector3{X: float32(x) + 0.5, Y: float32(y) + 0.5, Z: -5}, Vector3{Z: 1}, 10)
	}
	if hit, ok := at(3, 3); !ok || hit.Body != block[[2]int{3, 3}] {
		t.Fatalf("a ray onto the wall hits %+v, %v", hit, ok)
	}
	tree := &w.cells[[2]int32{0, 0}].tree.nodes[0]
	// Fewer than half out: the tree stays as it was, and rays pass where
	// they were.
	for x := range 9 {
		for y := range 20 {
			w.Remove(block[[2]int{x, y}])
		}
	}
	if _, ok := at(4, 7); ok {
		t.Error("a ray onto a block knocked out still hits")
	}
	if hit, ok := at(9, 7); !ok || hit.Body != block[[2]int{9, 7}] {
		t.Errorf("a ray onto a block still there hits %+v, %v", hit, ok)
	}
	if &w.cells[[2]int32{0, 0}].tree.nodes[0] != tree {
		t.Error("the wall's tree was made again with fewer than half its blocks out")
	}
	// More than half out: it is made again, without them.
	for x := 9; x < 12; x++ {
		for y := range 20 {
			w.Remove(block[[2]int{x, y}])
		}
	}
	if _, ok := at(11, 0); ok {
		t.Error("a ray onto a block knocked out still hits, past half")
	}
	if hit, ok := at(12, 19); !ok || hit.Body != block[[2]int{12, 19}] {
		t.Errorf("a ray onto a block still there hits %+v, %v, past half", hit, ok)
	}
	if c := w.cells[[2]int32{0, 0}]; c.gone != 0 || len(c.tree.triangles) != 8*20*12 {
		t.Errorf("the tree has %d triangles, %d gone, want 1920 and none gone once made again", len(c.tree.triangles), c.gone)
	}
}

func TestCameraAvoidsWalls(t *testing.T) {
	w, _ := floorWorld()
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{Y: 1, Z: -3}, Scale: Vector3{X: 10, Y: 4, Z: 0.5}})
	camera := NewCamera3D(800, 600)
	camera.Orbit(Vector3{Y: 1}, 0, -10, 6) // behind the target, past the wall at z = -3, 3 m high
	camera.AvoidWalls(w)
	if _, hidden := w.Raycast(camera.Target, camera.Position.Sub(camera.Target), camera.Position.Distance(camera.Target)); hidden || camera.Position.Distance(camera.Target) < 2.9 {
		t.Errorf("the camera behind a 3 m wall is at %v, want risen over it, at least half its 6 m away, with nothing between it and its target", camera.Position)
	}
	// Under a ceiling it can't rise: it comes in front of the wall.
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{Y: 3.5}, Scale: Vector3{X: 20, Y: 1, Z: 20}})
	camera.Orbit(Vector3{Y: 1}, 0, -10, 6)
	camera.AvoidWalls(w)
	if camera.Position.Z < -2.75 || camera.Position.Z > -2 {
		t.Errorf("the camera behind a wall under a ceiling is at %v, want in front of the wall's face at z = -2.75", camera.Position)
	}
	camera.Orbit(Vector3{Y: 1}, 180, -10, 2)
	before := camera.Position
	camera.AvoidWalls(w)
	if camera.Position != before {
		t.Errorf("a camera with nothing in the way moved from %v to %v", before, camera.Position)
	}
}

func TestSoundsAreHeardFromTheCamera(t *testing.T) {
	camera := NewCamera3D(800, 600)
	camera.Orbit(Vector3{}, 0, 0, 5) // looking towards +Z: the screen's right is -X
	for _, c := range []struct {
		at          Vector3
		volume, pan float32
	}{
		{Vector3{Z: 1}, 1, 0},
		{Vector3{X: -10}, 0.2, 0.8},
		{Vector3{X: 10}, 0.2, -0.8},
		{Vector3{Z: 60}, 0, 0},
	} {
		volume, pan := heardFrom(c.at, camera)
		if !within(volume, c.volume, 0.01) || !within(pan, c.pan, 0.01) {
			t.Errorf("a sound at %v is heard at volume %v from %v, want %v from %v", c.at, volume, pan, c.volume, c.pan)
		}
	}
}

func TestNavMeshFindsTheWayRound(t *testing.T) {
	// A floor with a wall across it, a gap at its east end, and a pit to the
	// west; a raised platform reached by a ramp.
	w, _ := floorWorld()
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: -2, Y: 1}, Scale: Vector3{X: 14, Y: 2, Z: 0.5}}) // from x = -9 to 5
	nav := NewNavMesh(w, CharacterController{Height: 1.8, Radius: 0.4})
	from, to := Vector3{Z: -4}, Vector3{Z: 4}
	path, ok := nav.Path(from, to)
	if !ok {
		t.Fatal("found no way round the wall")
	}
	if path[0] != from || path[len(path)-1] != to {
		t.Errorf("the path runs from %v to %v, want from %v to %v", path[0], path[len(path)-1], from, to)
	}
	east := false
	for _, p := range path {
		east = east || p.X > 5
	}
	if !east || len(path) > 6 {
		t.Errorf("the path %v should go round the wall's east end, past x = 5, in a few straight lines", path)
	}
	// Each leg is walkable: nothing solid in the way.
	for i := 1; i < len(path); i++ {
		a, b := path[i-1].Add(Vector3{Y: 1}), path[i].Add(Vector3{Y: 1})
		if _, hit := w.Raycast(a, b.Sub(a), b.Sub(a).Length()); hit {
			t.Errorf("the leg from %v to %v goes through the wall", path[i-1], path[i])
		}
	}

	// Closed off, there is no way.
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: 7.5, Y: 1}, Scale: Vector3{X: 6, Y: 2, Z: 0.5}})
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: -9.5, Y: 1}, Scale: Vector3{X: 2, Y: 2, Z: 0.5}})
	if path, ok := NewNavMesh(w, CharacterController{Radius: 0.4}).Path(from, to); ok {
		t.Errorf("found a way %v through a wall from side to side", path)
	}
}

func TestCharacterStepsNoHigherThanStepHeight(t *testing.T) {
	for _, c := range []struct {
		ledge  float32
		climbs bool
	}{{0.25, true}, {0.35, false}, {0.5, false}} {
		w, _ := floorWorld()
		w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{Y: c.ledge / 2, Z: 6}, Scale: Vector3{X: 4, Y: c.ledge, Z: 10}})
		body := &CharacterController{Radius: 0.4, StepHeight: 0.3, OnGround: true}
		for range 120 {
			body.Move(w, Vector3{Z: 2.0 / 60, Y: -0.05})
		}
		if climbed := body.Position.Y > c.ledge-0.01; climbed != c.climbs {
			t.Errorf("a %v m ledge, step height 0.3, radius 0.4: the character ended at %v, climbing it is %v, want %v", c.ledge, body.Position, climbed, c.climbs)
		}
	}
}

func TestCharacterRidesALift(t *testing.T) {
	w, _ := floorWorld()
	lift := w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: 3, Y: 0.25}, Scale: Vector3{X: 2, Y: 0.5, Z: 2}})
	body := &CharacterController{Position: Vector3{X: 3, Y: 0.5}}
	body.Move(w, Vector3{Y: -0.05})
	if !body.OnGround || body.GroundBody != lift {
		t.Fatalf("on the lift, ground %v on body %d, want body %d", body.OnGround, body.GroundBody, lift)
	}
	for frame := 1; frame <= 60; frame++ {
		w.SetTransform(lift, Transform{Position: Vector3{X: 3, Y: 0.25 + float32(frame)*0.05}, Scale: Vector3{X: 2, Y: 0.5, Z: 2}})
		body.Move(w, Vector3{Y: -0.05})
	}
	if !body.OnGround || !within(body.Position.Y, 3.5, 0.02) {
		t.Errorf("after the lift rose 3 m the character is at %v, on ground %v, want carried up on it, at 3.5", body.Position, body.OnGround)
	}
	if !within(body.Moved.Y, 0.05, 0.01) {
		t.Errorf("Moved = %v, want the lift's 5 cm a frame", body.Moved)
	}
}

func TestNavMeshPathToAPointInTheAir(t *testing.T) {
	w, _ := floorWorld()
	nav := NewNavMesh(w, CharacterController{Radius: 0.4})
	path, ok := nav.Path(Vector3{X: -3}, Vector3{X: 3, Y: 4})
	if !ok || !within(path[len(path)-1].Y, 0, 0.01) || !within(path[len(path)-1].X, 3, 0.3) {
		t.Errorf("a path to a point 4 m up ends at %v, %v, want on the floor under it", path, ok)
	}
}

// needJolt skips a test when this machine has no native library yet.
func needJolt(t *testing.T, w *PhysicsWorld) {
	t.Helper()
	if !w.startJolt() {
		takeError()
		t.Skip("no golibnative here: run golib setup")
	}
}

func TestRigidBodiesFallStackAndArePushed(t *testing.T) {
	w, _ := floorWorld()
	needJolt(t, w)
	box := BoxShape(Vector3{X: 1, Y: 1, Z: 1})
	bottom := w.AddRigidBody(box, Transform{Position: Vector3{Y: 2}}, RigidBodyOptions{})
	top := w.AddRigidBody(box, Transform{Position: Vector3{Y: 4}, Rotation: Rotation{Yaw: 20}}, RigidBodyOptions{})
	ball := w.AddRigidBody(SphereShape(0.25), Transform{Position: Vector3{X: 3, Y: 3}}, RigidBodyOptions{Bounce: 0.8})
	highest := float32(0)
	for frame := range 240 {
		w.Update(1.0 / 60)
		if frame > 60 {
			highest = max(highest, ball.Position().Y)
		}
	}
	if !within(bottom.Position().Y, 0.5, 0.03) || !within(top.Position().Y, 1.5, 0.05) {
		t.Errorf("two crates dropped on each other rest at %v and %v, want stacked at 0.5 and 1.5", bottom.Position(), top.Position())
	}
	if !bottom.Resting() {
		t.Error("the bottom crate is still moving after four seconds")
	}
	if highest < 0.6 {
		t.Errorf("a bouncy ball dropped from 3 m bounced up to %v, want back above 0.6", highest)
	}
	if bottom.Mass() != 250 {
		t.Errorf("a meter-wide crate weighs %v, want 250 kg of light wood", bottom.Mass())
	}

	// A ray hits the top crate; the triangles follow the body.
	hit, ok := w.Raycast(Vector3{Y: 10}, Vector3{Y: -1}, 20)
	if !ok || hit.Body != top.ID() || !within(hit.Position.Y, 2, 0.05) {
		t.Errorf("a ray down onto the stack hits %+v, %v, want the top crate's top at 2", hit, ok)
	}

	// A character walking into the ball pushes it ahead.
	ball.Teleport(Transform{Position: Vector3{X: 3, Y: 0.25, Z: 1}})
	ball.SetVelocity(Vector3{})
	walker := &CharacterController{Position: Vector3{X: 3, Z: -1}, OnGround: true}
	for range 60 {
		walker.Move(w, Vector3{Z: 3.0 / 60, Y: -0.05})
		w.Update(1.0 / 60)
	}
	if ball.Position().Z < 2 {
		t.Errorf("the character walked into the ball at z = 1, and it is now at %v, want pushed ahead", ball.Position())
	}

	// A character stands on a crate.
	stander := &CharacterController{Position: Vector3{Y: 2.2}}
	for range 30 {
		stander.Move(w, Vector3{Y: -0.1})
	}
	if !stander.OnGround || stander.GroundBody != top.ID() {
		t.Errorf("dropped on the stack the character stands on body %d (ground %v), want the top crate, %d", stander.GroundBody, stander.OnGround, top.ID())
	}
	top.Remove()
	if _, ok := w.Raycast(Vector3{Y: 10}, Vector3{Y: -1}, 8.6); ok {
		t.Error("the removed crate is still hit")
	}
}

// A crate at rest on another, or on a still body, falls when what holds it
// is taken away, instead of hanging there asleep.
func TestRigidBodiesFallWhenWhatHoldsThemIsRemoved(t *testing.T) {
	w, _ := floorWorld()
	needJolt(t, w)
	box := BoxShape(Vector3{X: 1, Y: 1, Z: 1})
	shelf := w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{Y: 0.5}})
	bottom := w.AddRigidBody(box, Transform{Position: Vector3{Y: 1.5}}, RigidBodyOptions{})
	top := w.AddRigidBody(box, Transform{Position: Vector3{Y: 2.5}}, RigidBodyOptions{})
	far := w.AddRigidBody(box, Transform{Position: Vector3{X: 5, Y: 0.5}}, RigidBodyOptions{})
	settle := func() {
		for range 600 {
			if w.Update(1.0 / 60); (bottom.removed || bottom.Resting()) && top.Resting() && far.Resting() {
				return
			}
		}
		t.Fatalf("the crates never came to rest: the top one is at %v", top.Position())
	}
	settle()
	if !within(top.Position().Y, 2.5, 0.05) {
		t.Fatalf("the top crate rests at %v, want on the other at 2.5", top.Position())
	}
	bottom.Remove()
	if w.Update(1.0 / 60); top.Resting() {
		t.Fatal("the crate under another was removed, and the one above is still at rest")
	}
	if !far.Resting() {
		t.Error("a crate five meters away woke too")
	}
	settle()
	if !within(top.Position().Y, 1.5, 0.05) {
		t.Errorf("after the crate under it was removed, the top one rests at %v, want on the shelf at 1.5", top.Position())
	}
	w.Remove(shelf)
	w.Update(1.0 / 60)
	settle()
	if !within(top.Position().Y, 0.5, 0.05) {
		t.Errorf("after the shelf under it was removed, the crate rests at %v, want on the floor at 0.5", top.Position())
	}
}

// A character the game puts somewhere else, as when it respawns, doesn't
// sweep away what stood between the two places.
func TestACharacterPutSomewhereElsePushesNothingOnTheWay(t *testing.T) {
	w, _ := floorWorld()
	needJolt(t, w)
	crate := w.AddRigidBody(BoxShape(Vector3{X: 1, Y: 1, Z: 1}), Transform{Position: Vector3{Y: 0.5}}, RigidBodyOptions{})
	walker := &CharacterController{Position: Vector3{X: -6}}
	for range 120 {
		w.Update(1.0 / 60)
		walker.Move(w, Vector3{Y: -0.05})
	}
	before := crate.Position()
	walker.Position = Vector3{X: 6} // through the crate, were it a walk
	for range 60 {
		w.Update(1.0 / 60)
		walker.Move(w, Vector3{Y: -0.05})
	}
	if moved := crate.Position().Distance(before); moved > 0.01 {
		t.Errorf("a character was put on the other side of a crate, which moved %v m: it was swept along", moved)
	}
	if !within(walker.Position.X, 6, 0.05) {
		t.Errorf("the character put at 6 is at %v", walker.Position)
	}
}

// A crate dropped on a character lands on its head, or falls off beside it,
// instead of passing into it and squashing it into the ground; a rolling
// ball bounces off its legs; a heavy stack doesn't move when walked into.
func TestRigidBodiesMeetCharacters(t *testing.T) {
	w, _ := floorWorld()
	needJolt(t, w)
	box := BoxShape(Vector3{X: 1, Y: 1, Z: 1})
	crate := w.AddRigidBody(box, Transform{Position: Vector3{Y: 4}}, RigidBodyOptions{})
	ball := w.AddRigidBody(SphereShape(0.25), Transform{Position: Vector3{X: 4, Y: 0.25}}, RigidBodyOptions{})
	ball.SetVelocity(Vector3{X: -4})
	standing := &CharacterController{}
	lowest := float32(0)
	for range 180 {
		w.Update(1.0 / 60)
		standing.Move(w, Vector3{Y: -0.05})
		lowest = min(lowest, standing.Position.Y)
	}
	if lowest < -0.02 {
		t.Errorf("a crate fell on a character, which sank to %v, want it standing at 0", lowest)
	}
	if p := crate.Position(); p.Y < 0.45 || (p.Y < 1.8 && Vector3{X: p.X, Z: p.Z}.Length() < 0.75) {
		t.Errorf("a crate dropped on a character is at %v, inside it", p)
	}
	if p := ball.Position(); p.X < 0.2 {
		t.Errorf("a ball rolled at a character is at %v, through it", p)
	}

	// Two stacked crates and more stay where they are when walked into;
	// one slides.
	w, _ = floorWorld()
	needJolt(t, w)
	for i := range 3 {
		w.AddRigidBody(box, Transform{Position: Vector3{X: -3, Y: 0.5 + float32(i), Z: 2}}, RigidBodyOptions{})
	}
	single := w.AddRigidBody(box, Transform{Position: Vector3{X: 3, Y: 0.5, Z: 2}}, RigidBodyOptions{})
	for range 60 {
		w.Update(1.0 / 60)
	}
	stack := w.rigid[0]
	walkers := []*CharacterController{{Position: Vector3{X: -3, Z: 1}}, {Position: Vector3{X: 3, Z: 1}}}
	for range 120 {
		w.Update(1.0 / 60)
		for _, c := range walkers {
			c.Move(w, Vector3{Z: 4.0 / 60, Y: -0.05})
		}
	}
	if z := stack.Position().Z; z > 2.1 {
		t.Errorf("a stack of three crates walked into moved to z = %v, want it to stay at 2", z)
	}
	if z := single.Position().Z; z < 3 {
		t.Errorf("a crate walked into for two seconds is at z = %v, want pushed ahead", z)
	}
}

// Bodies at rest keep their triangles: questions after Update don't place
// them again, so a world of crates that have landed costs nothing.
func TestRigidBodiesAtRestAreNotPlacedAgain(t *testing.T) {
	w, _ := floorWorld()
	needJolt(t, w)
	crate := w.AddRigidBody(BoxShape(Vector3{X: 1, Y: 1, Z: 1}), Transform{Position: Vector3{Y: 0.5}}, RigidBodyOptions{})
	for range 120 {
		w.Update(1.0 / 60)
	}
	if !crate.Resting() {
		t.Fatal("a crate on the floor is still moving after two seconds")
	}
	if _, ok := w.Raycast(Vector3{Y: 5}, Vector3{Y: -1}, 10); !ok {
		t.Fatal("a ray down misses the crate")
	}
	w.Update(1.0 / 60)
	if b := w.bodies[crate.ID()]; !b.placedOK || !b.boxOK {
		t.Error("Update placed a crate at rest again")
	}
	crate.Push(Vector3{X: 500})
	w.Update(1.0 / 60)
	if hit, ok := w.Raycast(Vector3{Y: 5}, Vector3{Y: -1}, 10); !ok || hit.Body != crate.ID() || hit.Position.X == 0 && crate.Position().X > 0.05 {
		t.Errorf("after a push the ray hits %+v, %v; the crate is at %v", hit, ok, crate.Position())
	}
}

// A world the game keeps no longer, as when a level ends, has its Jolt
// world freed at the next Update of another.
func TestPhysicsWorldsNobodyKeepsAreFreed(t *testing.T) {
	keep, _ := floorWorld()
	needJolt(t, keep)
	count := func() int {
		joltWorlds.Lock()
		defer joltWorlds.Unlock()
		return len(joltWorlds.live)
	}
	before := count()
	var levels []*PhysicsWorld
	for range 10 {
		w, _ := floorWorld()
		w.AddRigidBody(SphereShape(0.5), Transform{Position: Vector3{Y: 1}}, RigidBodyOptions{})
		levels = append(levels, w)
	}
	if count() < 10 {
		t.Fatalf("10 worlds made and kept: %d live", count())
	}
	runtime.KeepAlive(levels)
	levels = nil
	for range 5 {
		runtime.GC()
	}
	keep.Update(1.0 / 60)
	if count() > before {
		t.Errorf("after the 10 worlds were dropped, %d are live, want %d at most", count(), before)
	}
	joltWorlds.Lock()
	_, kept := joltWorlds.live[keep.jolt.ID]
	joltWorlds.Unlock()
	if !kept {
		t.Error("the world kept was freed")
	}
	keep.Update(1.0 / 60) // the kept one still works
}

// A barrel stands on its flat end, and on its side rolls down a slope.
func TestCylinderShapeStandsAndRolls(t *testing.T) {
	w, _ := floorWorld()
	needJolt(t, w)
	barrel := CylinderShape(1, 0.4)
	standing := w.AddRigidBody(barrel, Transform{Position: Vector3{X: -3, Y: 0.6}}, RigidBodyOptions{})
	lying := w.AddRigidBody(barrel, Transform{Position: Vector3{X: 3, Y: 0.5}, Rotation: Rotation{Roll: 90}}, RigidBodyOptions{})
	lying.SetVelocity(Vector3{Z: 2})
	for range 120 {
		w.Update(1.0 / 60)
	}
	if p := standing.Position(); !within(p.Y, 0.5, 0.02) || !standing.Resting() {
		t.Errorf("a barrel on its end is at %v (resting %v), want standing at 0.5", p, standing.Resting())
	}
	if p := lying.Position(); !within(p.Y, 0.4, 0.02) || p.Z < 1.5 {
		t.Errorf("a barrel on its side, set rolling, is at %v, want rolled along Z at height 0.4", p)
	}
	if !within(standing.Mass(), 250*math.Pi*0.16, 0.5) {
		t.Errorf("a barrel weighs %v kg", standing.Mass())
	}
}

// TestSelectHalfSplitsAtTheMiddle checks that the tree's split puts the
// triangles nearer the low end first, with many equal centers among them, and
// moves them the same way every time.
func TestSelectHalfSplitsAtTheMiddle(t *testing.T) {
	made := func() []physicsTriangle {
		var tris []physicsTriangle
		seed := uint32(7)
		for i := range 5001 {
			seed = seed*1664525 + 1013904223
			x := float32(seed%97) - 40 // many triangles share a center
			tris = append(tris, physicsTriangle{a: Vector3{X: x}, b: Vector3{X: x, Y: 1}, c: Vector3{X: x, Z: 1}, body: i})
		}
		return tris
	}
	for _, k := range []int{1, 2500, 5000} {
		tris := made()
		selectHalf(tris, k, 0)
		highest := float32(math.Inf(-1))
		for _, tr := range tris[:k] {
			highest = max(highest, tr.center(0))
		}
		for _, tr := range tris[k:] {
			if tr.center(0) < highest {
				t.Fatalf("k %d: a triangle at %v after one at %v", k, tr.center(0), highest)
			}
		}
		again := made()
		selectHalf(again, k, 0)
		for i := range tris {
			if tris[i].body != again[i].body {
				t.Fatalf("k %d: a different order the second time, at %d", k, i)
			}
		}
	}
}

// A cast walks the trees along its way instead of asking for everything in
// the box around it, and must find what that found: the same hit, for rays
// and spheres, short and long, among still bodies, moved ones and holes
// where bodies were taken out.
func TestCastsAlongTheTreeFindWhatTheBoxFound(t *testing.T) {
	SetRandomSeed(7)
	w := NewPhysicsWorld()
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{Y: -0.5}, Scale: Vector3{X: 400, Y: 1, Z: 400}})
	var ids []int
	for range 1500 {
		at := Vector3{X: RandomFloat(-150, 150), Y: RandomFloat(0, 40), Z: RandomFloat(-150, 150)}
		size := Vector3{X: RandomFloat(0.5, 6), Y: RandomFloat(0.5, 12), Z: RandomFloat(0.5, 6)}
		ids = append(ids, w.AddMesh(NewBoxMesh(), Transform{Position: at, Scale: size, Rotation: Rotation{Yaw: RandomFloat(0, 360), Pitch: RandomFloat(-30, 30)}}))
	}
	for i := 0; i < len(ids); i += 7 {
		w.Remove(ids[i])
	}
	lift := w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: 3, Y: 20, Z: 3}, Scale: Vector3{X: 8, Y: 1, Z: 8}})
	w.SetTransform(lift, Transform{Position: Vector3{X: 3, Y: 22, Z: 3}, Scale: Vector3{X: 8, Y: 1, Z: 8}})

	// The cast as it was: every triangle in the box around the whole sweep.
	boxed := func(origin, direction Vector3, radius, distance float32) (RayHit, bool) {
		direction = direction.Normalize()
		end := origin.Add(direction.Scale(distance))
		pad := Vector3{X: radius, Y: radius, Z: radius}
		best, found := RayHit{Distance: distance}, false
		w.near(lowest(origin, end).Sub(pad), highest(origin, end).Add(pad), func(t *physicsTriangle) {
			if d, n, ok := sweepTriangle(origin, direction, radius, t); ok && d <= best.Distance {
				best, found = RayHit{Distance: d, Normal: n, Body: t.body}, true
			}
		})
		best.Position = origin.Add(direction.Scale(best.Distance))
		return best, found
	}
	hits := 0
	for i := range 4000 {
		origin := Vector3{X: RandomFloat(-180, 180), Y: RandomFloat(0.5, 60), Z: RandomFloat(-180, 180)}
		direction := Vector3{X: RandomFloat(-1, 1), Y: RandomFloat(-0.6, 0.3), Z: RandomFloat(-1, 1)}
		if i%10 == 0 {
			direction = Vector3{X: 1} // along an axis, where a ray runs in a box's own plane
		}
		radius := float32(0)
		if i%3 == 0 {
			radius = RandomFloat(0.1, 2)
		}
		distance := RandomFloat(1, 500)
		got, ok := w.SphereCast(origin, direction, radius, distance)
		want, wantOK := boxed(origin, direction, radius, distance)
		if ok != wantOK || ok && (got.Distance != want.Distance || got.Body != want.Body || got.Normal != want.Normal) {
			t.Fatalf("cast %d from %v along %v, radius %v, %v m: %+v, %v, and the box around it finds %+v, %v", i, origin, direction, radius, distance, got, ok, want, wantOK)
		}
		if ok {
			hits++
		}
	}
	if hits < 1000 || hits > 3900 {
		t.Errorf("%d of 4000 casts hit something: the test wants a good share of hits and of misses", hits)
	}
}
