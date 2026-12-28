package golib

import (
	"errors"
	"math"
	"slices"

	"golib/internal/device"
)

// PhysicsWorld is the solid part of a 3D world, as triangles: a level from
// Blender, the boxes and ramps a game makes, anything that stops a
// character or a ray. Make one in a scene, add what is solid once, and ask
// it where a ray hits or move a CharacterController through it:
//
//	s.physics = golib.NewPhysicsWorld()
//	s.physics.AddModel(level, golib.Transform{})
//
//	// What the mouse points at:
//	origin, direction := s.camera.Ray(input.MousePosition())
//	if hit, ok := s.physics.Raycast(origin, direction, 100); ok {
//		s.marker = hit.Position
//	}
//
// It holds still things, things the game moves itself, such as a lift, with
// SetTransform, and rigid bodies, which fall, roll and topple on their own,
// simulated by Jolt Physics: see AddRigidBody.
type PhysicsWorld struct {
	// Gravity pulls the rigid bodies, in meters per second per second:
	// Earth's, 9.81 down, when zero. Characters fall as the game makes them.
	Gravity Vector3

	bodies map[int]*physicsBody
	next   int
	// What AddMesh added and never moved, in squares of the ground,
	// cellSize meters a side, by where the middle of each body's box is:
	// each square has a tree of its own, made again only when a body comes
	// into it or leaves it, so the many small solids of a level streamed
	// around the player come and go a square at a time.
	cells      map[[2]int32]*stillCell
	cellOrder  []*stillCell // the same order every time, so questions answer alike
	cellsDirty bool         // a square was made or emptied
	// What AddModel added, still, by number: each has a tree of its own,
	// made in the background from when it is added, so a level added or
	// taken out piece by piece, as a city streamed around the player is,
	// doesn't make the others' trees again.
	own      []int
	ownDirty bool // a body with its own tree was added or taken out
	// What moves, lifts and rigid bodies, by number: each has its own box,
	// and its own tree, made again when a question reaches it after it
	// moved, so bodies at rest cost nothing.
	moving      []int
	movingDirty bool // a body began or stopped moving since moving was listed

	rigid      []*RigidBody // in the order they were added
	jolt       device.Physics
	joltFailed bool
	gravity    Vector3 // as Jolt last had it

	// The characters moved through the world, as capsules in Jolt, and how
	// many times Update has run, which says which have stopped moving.
	characters []*joltCharacter
	updates    int
}

// cellSize is how many meters a side the squares of a PhysicsWorld's still
// bodies are.
const cellSize = 64

// stillCell is one square of a PhysicsWorld's still bodies: their numbers,
// and their triangles in a tree. A body taken out leaves its triangles in
// the tree, marked gone with body 0, which questions pass over: making the
// tree again for each block a game knocks out of a wall of thousands took
// tens of milliseconds a time. The tree is made again once half its
// triangles are gone.
type stillCell struct {
	key   [2]int32
	ids   []int
	tree  bvh
	gone  int             // triangles in the tree marked gone
	where map[int][]int32 // each body's triangles in the tree, made when one is first taken out
}

// bvh is a tree of boxes the triangles of some of the world's bodies are
// sorted into, so a question looks at the few triangles near it rather than
// all of them.
type bvh struct {
	triangles []physicsTriangle
	nodes     []bvhNode
	dirty     bool // the triangles or the tree are out of date
}

// physicsBody is one thing added to a PhysicsWorld: its triangles, three
// corners each, in its own space, and where it is.
type physicsBody struct {
	corners   []Vector3
	place     matrix
	transform Transform // as given, for Jolt
	previous  matrix    // where SetTransform moved it from
	moves     int       // how many times it moved
	moving    bool      // moved since it was added: in the moving tree
	rigid     *RigidBody
	joltID    uint32 // its body in Jolt, or device.NoBody
	joltMoved bool   // a kinematic body in Jolt, which SetTransform moves
	joltTo    bool   // SetTransform moved it since the last Update

	// A moving body's triangles where it is, in a tree of their own, and
	// its box there; ok while it hasn't moved since they were made.
	placed          bvh
	lo, hi          Vector3
	placedOK, boxOK bool
	cornersLo       Vector3 // the box around corners, in its own space
	cornersHi       Vector3
	cornersBoxed    bool

	cell *stillCell // the square a still body AddMesh added is in, or nil

	// A still body AddModel added has its own tree, placed, made in the
	// background: ready closes when corners, placed and the box around
	// corners are made, and nothing else reads them before. Until then its
	// box is the model's bounds, placed.
	own   bool
	ready chan struct{}
}

// wait waits until the background work on b, if any, is done, so its
// corners and its tree can be read.
func (b *physicsBody) wait() {
	if b.ready == nil {
		return
	}
	<-b.ready
	b.ready = nil
	b.placedOK, b.boxOK = true, false
}

// done reports whether the background work on b, if any, is done, and
// takes its results if so.
func (b *physicsBody) done() bool {
	if b.ready == nil {
		return true
	}
	select {
	case <-b.ready:
		b.wait()
		return true
	default:
		return false
	}
}

// moveTo puts the body at place, remembering where it was.
func (b *physicsBody) moveTo(place matrix) {
	b.previous, b.place = b.place, place
	b.placedOK, b.boxOK = false, false
}

// physicsTriangle is a triangle of a body, placed in the world.
type physicsTriangle struct {
	a, b, c Vector3
	normal  Vector3 // length 1, the side its corners go counterclockwise around
	body    int
}

// bvhNode is a node of the tree of boxes the world's triangles are sorted
// into, so a question looks at the few triangles near it rather than all of
// them: a leaf holds triangles from first, count of them; an inner node has
// its two children at left and left+1.
type bvhNode struct {
	lo, hi       Vector3
	left         int32
	first, count int32
}

// RayHit is where a ray, or a sphere swept along one, first meets the world.
type RayHit struct {
	// Position is where it hits: on the surface for a ray, and for a
	// sphere, the sphere's center when it touches.
	Position Vector3

	// Normal is the way the surface it hits faces, length 1.
	Normal Vector3

	// Distance is how far along the ray it hits, in meters.
	Distance float32

	// Body is what it hits: the number the Add method that added it
	// returned.
	Body int
}

// NewPhysicsWorld returns an empty PhysicsWorld.
func NewPhysicsWorld() *PhysicsWorld {
	return &PhysicsWorld{bodies: map[int]*physicsBody{}, next: 1}
}

// AddMesh adds mesh, placed by transform, as solid, and returns its number:
// what RayHit.Body says, and what Remove and SetTransform take. Meshes are
// kept in squares of the ground 64 meters a side, each with a tree of its
// own, so adding one makes only its square's tree again: the many small
// solids of a level streamed in pieces come and go cheaply. Removing one
// makes no tree again until half a square's triangles are gone, so a game
// can knock a building of thousands of blocks down block by block.
func (w *PhysicsWorld) AddMesh(mesh *Mesh, transform Transform) int {
	if mesh == nil {
		reportError(errors.New("golib: PhysicsWorld.AddMesh got a nil mesh: make one with golib.NewBoxMesh or another New...Mesh"))
		return 0
	}
	return w.add(meshCorners(mesh, identityMatrix(), nil), transform)
}

// AddModel adds every mesh of model, at rest and placed by transform, as
// solid, and returns its number. A mesh whose object has the custom
// property collide set to false in Blender is left out: water, grass, the
// leaves of a tree.
//
// The model gets a tree of its own, made in the background, so adding and
// removing models, such as the pieces of a large level streamed in and out
// around the player, doesn't hold the game up: a question that reaches the
// model before its tree is made waits for it. Load the model first, with
// Err in a goroutine, for AddModel itself to take no time. A world with
// rigid bodies waits for the tree in AddModel, as Jolt gets a copy of it.
func (w *PhysicsWorld) AddModel(model *Model, transform Transform) int {
	if model == nil {
		reportError(errors.New("golib: PhysicsWorld.AddModel got a nil model: make one with golib.NewModel"))
		return 0
	}
	type piece struct {
		mesh   *Mesh
		place  matrix
		joints []float32
	}
	model.mu.Lock()
	err := model.prepare()
	var pieces []piece
	var modelLo, modelHi Vector3
	if err == nil {
		modelLo, modelHi = model.lowest, model.upmost
		for _, part := range model.parts {
			if model.nodes[part.node].extras["collide"] == "false" {
				continue
			}
			if part.skin >= 0 {
				pieces = append(pieces, piece{part.mesh, identityMatrix(), model.rest.joints[part.skin]})
			} else {
				pieces = append(pieces, piece{part.mesh, model.rest.globals[part.node], nil})
			}
		}
	}
	model.mu.Unlock()
	if err != nil {
		reportError(err)
		return 0
	}
	id := w.next
	w.next++
	b := &physicsBody{place: transform.matrix(), transform: transform, joltID: device.NoBody, own: true, ready: make(chan struct{})}
	// Until its tree is made, the model's bounds, placed, are its box: what
	// a question passes it by.
	b.lo, b.hi = placedBox(b.place, modelLo, modelHi)
	b.boxOK = true
	w.bodies[id] = b
	w.ownDirty = true
	go func() {
		// A model's meshes don't change once it is read, and the body's
		// place doesn't until wait, so this reads them alone.
		var corners []Vector3
		for _, p := range pieces {
			corners = append(corners, meshCorners(p.mesh, p.place, p.joints)...)
		}
		b.corners = corners
		b.placed.triangles = b.placeTriangles(id, nil)
		b.placed.sort()
		if len(corners) > 0 {
			b.cornersLo, b.cornersHi = corners[0], corners[0]
		}
		for _, c := range corners {
			b.cornersLo, b.cornersHi = lowest(b.cornersLo, c), highest(b.cornersHi, c)
		}
		b.cornersBoxed = true
		close(b.ready)
	}()
	w.mirror(b)
	return id
}

// meshCorners returns the corners of mesh's triangles, placed by place, or
// bent at rest by joints for a skinned mesh.
func meshCorners(mesh *Mesh, place matrix, joints []float32) []Vector3 {
	stride := 12
	corner := func(i uint32) Vector3 {
		v := mesh.vertices[int(i)*stride:]
		p := Vector3{X: v[0], Y: v[1], Z: v[2]}
		if joints == nil || mesh.skin == nil {
			return place.transformPoint(p)
		}
		var bent Vector3
		for k := range 4 {
			weight := mesh.skin[int(i)*8+4+k]
			if weight > 0 {
				j := matrix(joints[int(mesh.skin[int(i)*8+k])*16:])
				bent = bent.Add(j.transformPoint(p).Scale(weight))
			}
		}
		return bent
	}
	out := make([]Vector3, 0, len(mesh.indices))
	for _, i := range mesh.indices {
		out = append(out, corner(i))
	}
	return out
}

func (w *PhysicsWorld) add(corners []Vector3, transform Transform) int {
	id := w.next
	w.next++
	b := &physicsBody{corners: corners, place: transform.matrix(), transform: transform, joltID: device.NoBody}
	w.bodies[id] = b
	w.enter(id, b)
	w.mirror(b)
	return id
}

// enter puts the still body b, numbered id, into the square its box's
// middle is in.
func (w *PhysicsWorld) enter(id int, b *physicsBody) {
	lo, hi := b.box()
	middle := lo.Add(hi).Scale(0.5)
	key := [2]int32{int32(math.Floor(float64(middle.X / cellSize))), int32(math.Floor(float64(middle.Z / cellSize)))}
	if w.cells == nil {
		w.cells = map[[2]int32]*stillCell{}
	}
	c := w.cells[key]
	if c == nil {
		c = &stillCell{key: key}
		w.cells[key] = c
		w.cellsDirty = true
	}
	c.ids = append(c.ids, id)
	c.tree.dirty = true
	b.cell = c
}

// leave takes the still body b, numbered id, out of its square.
func (w *PhysicsWorld) leave(id int, b *physicsBody) {
	c := b.cell
	if c == nil {
		return
	}
	b.cell = nil
	c.ids = slices.DeleteFunc(c.ids, func(i int) bool { return i == id })
	if len(c.ids) == 0 {
		delete(w.cells, c.key)
		w.cellsDirty = true
		return
	}
	if !c.tree.dirty {
		c.forget(id)
	}
}

// forget marks the triangles of the body numbered id gone from c's tree,
// and has the tree made again once half of them are.
func (c *stillCell) forget(id int) {
	if c.where == nil {
		c.where = map[int][]int32{}
		for i := range c.tree.triangles {
			body := c.tree.triangles[i].body
			c.where[body] = append(c.where[body], int32(i))
		}
	}
	for _, i := range c.where[id] {
		c.tree.triangles[i].body = 0
		c.gone++
	}
	delete(c.where, id)
	if c.gone*2 > len(c.tree.triangles) {
		c.tree.dirty = true
	}
}

// Remove takes the body numbered id out of the world: a door opened, a
// wall broken, a rigid body as RigidBody.Remove takes it. Rigid bodies at
// rest on it or against it wake, and fall.
func (w *PhysicsWorld) Remove(id int) {
	b := w.bodies[id]
	if b == nil {
		return
	}
	if b.rigid != nil {
		b.rigid.Remove()
		return
	}
	if b.joltID != device.NoBody && w.jolt.ID != 0 {
		device.RemovePhysicsBody(w.jolt, b.joltID)
		w.wake(b.box())
	}
	delete(w.bodies, id)
	switch {
	case b.moving || b.rigid != nil:
		w.movingDirty = true
	case b.own:
		w.ownDirty = true
	default:
		w.leave(id, b)
	}
}

// SetTransform moves the body numbered id to transform, as a lift or a
// drawbridge moves: what is added with a transform is moved by this one in
// its place. A CharacterController standing on it is carried along at its
// next Move, and rigid bodies are pushed by it at the next Update: move a
// lift once each update, before the characters and Update.
func (w *PhysicsWorld) SetTransform(id int, transform Transform) {
	b := w.bodies[id]
	if b == nil || b.rigid != nil {
		return
	}
	if !b.moving {
		b.wait()
		b.moving = true
		if b.own {
			b.own = false
			w.ownDirty, w.movingDirty = true, true
		} else {
			w.leave(id, b)
			w.movingDirty = true
		}
		if b.joltID != device.NoBody && w.jolt.ID != 0 {
			// Still in Jolt until now: moved by the game from here on.
			device.RemovePhysicsBody(w.jolt, b.joltID)
			b.joltID = device.NoBody
			w.mirror(b)
		}
	}
	b.moveTo(transform.matrix())
	b.transform = transform
	b.moves++
	b.joltTo = true
}

// build sorts the still bodies' triangles into their tree, and lists the
// moving bodies, when something changed since the last question.
func (w *PhysicsWorld) build() {
	if w.movingDirty {
		w.movingDirty = false
		w.moving = w.moving[:0]
		for id, b := range w.bodies {
			if b.moving || b.rigid != nil {
				w.moving = append(w.moving, id)
			}
		}
		slices.Sort(w.moving) // the same order every time, so questions answer alike
	}
	if w.ownDirty {
		w.ownDirty = false
		w.own = w.own[:0]
		for id, b := range w.bodies {
			if b.own && !b.moving && b.rigid == nil {
				w.own = append(w.own, id)
			}
		}
		slices.Sort(w.own)
	}
	if w.cellsDirty {
		w.cellsDirty = false
		w.cellOrder = w.cellOrder[:0]
		for _, c := range w.cells {
			w.cellOrder = append(w.cellOrder, c)
		}
		slices.SortFunc(w.cellOrder, func(p, q *stillCell) int {
			if p.key[0] != q.key[0] {
				return int(p.key[0]) - int(q.key[0])
			}
			return int(p.key[1]) - int(q.key[1])
		})
	}
	for _, c := range w.cellOrder {
		if !c.tree.dirty {
			continue
		}
		c.tree.dirty = false
		c.gone, c.where = 0, nil
		slices.Sort(c.ids)
		c.tree.triangles = c.tree.triangles[:0]
		for _, id := range c.ids {
			c.tree.triangles = w.bodies[id].placeTriangles(id, c.tree.triangles)
		}
		c.tree.sort()
	}
}

// placeTriangles appends b's triangles, where it is, to triangles.
func (b *physicsBody) placeTriangles(id int, triangles []physicsTriangle) []physicsTriangle {
	for i := 0; i+2 < len(b.corners); i += 3 {
		tri := physicsTriangle{
			a: b.place.transformPoint(b.corners[i]), b: b.place.transformPoint(b.corners[i+1]),
			c: b.place.transformPoint(b.corners[i+2]), body: id,
		}
		n := tri.b.Sub(tri.a).Cross(tri.c.Sub(tri.a))
		if n.Length() < 1e-12 {
			continue // no area: nothing to hit
		}
		tri.normal = n.Normalize()
		triangles = append(triangles, tri)
	}
	return triangles
}

// sort makes the tree over the triangles.
func (t *bvh) sort() {
	t.nodes = t.nodes[:0]
	if len(t.triangles) > 0 {
		t.nodes = append(t.nodes, bvhNode{})
		t.split(0, 0, len(t.triangles))
	}
}

// box returns the box around a moving body where it is: the box around its
// corners in its own space, placed, which is all a question needs to pass
// it by.
func (b *physicsBody) box() (lo, hi Vector3) {
	if !b.done() || b.boxOK {
		return b.lo, b.hi
	}
	if !b.cornersBoxed {
		b.cornersBoxed = true
		if len(b.corners) > 0 {
			b.cornersLo, b.cornersHi = b.corners[0], b.corners[0]
		}
		for _, c := range b.corners {
			b.cornersLo, b.cornersHi = lowest(b.cornersLo, c), highest(b.cornersHi, c)
		}
	}
	b.lo, b.hi = placedBox(b.place, b.cornersLo, b.cornersHi)
	b.boxOK = true
	return b.lo, b.hi
}

// placedBox returns the box around the box from l to h placed by place.
func placedBox(place matrix, l, h Vector3) (lo, hi Vector3) {
	for i := range 8 {
		corner := Vector3{X: l.X, Y: l.Y, Z: l.Z}
		if i&1 != 0 {
			corner.X = h.X
		}
		if i&2 != 0 {
			corner.Y = h.Y
		}
		if i&4 != 0 {
			corner.Z = h.Z
		}
		p := place.transformPoint(corner)
		if i == 0 {
			lo, hi = p, p
		}
		lo, hi = lowest(lo, p), highest(hi, p)
	}
	return lo, hi
}

// bounds returns the box around everything in the world, and false when it
// is empty.
func (w *PhysicsWorld) bounds() (lo, hi Vector3, ok bool) {
	w.build()
	for _, c := range w.cellOrder {
		if len(c.tree.nodes) == 0 {
			continue
		}
		l, h := c.tree.nodes[0].lo, c.tree.nodes[0].hi
		if !ok {
			lo, hi, ok = l, h, true
			continue
		}
		lo, hi = lowest(lo, l), highest(hi, h)
	}
	for _, id := range slices.Concat(w.own, w.moving) {
		b := w.bodies[id]
		b.wait() // its exact box
		if len(b.corners) == 0 {
			continue
		}
		l, h := b.box()
		if !ok {
			lo, hi, ok = l, h, true
			continue
		}
		lo, hi = lowest(lo, l), highest(hi, h)
	}
	return lo, hi, ok
}

// split makes node the box around triangles first to first+count, and,
// when there are more than a few, splits them in two along the box's
// longest side: the half nearer its low end and the half nearer its high
// end, by the triangles' centers.
func (w *bvh) split(node, first, count int) {
	lo, hi := w.triangles[first].bounds()
	for _, t := range w.triangles[first+1 : first+count] {
		l, h := t.bounds()
		lo, hi = lowest(lo, l), highest(hi, h)
	}
	w.nodes[node] = bvhNode{lo: lo, hi: hi, first: int32(first), count: int32(count)}
	if count <= 4 {
		return
	}
	size := hi.Sub(lo)
	axis := 0
	if size.Y > size.X && size.Y >= size.Z {
		axis = 1
	} else if size.Z > size.X && size.Z > size.Y {
		axis = 2
	}
	half := count / 2
	selectHalf(w.triangles[first:first+count], half, axis)
	left := len(w.nodes)
	w.nodes = append(w.nodes, bvhNode{}, bvhNode{})
	w.nodes[node].left, w.nodes[node].count = int32(left), 0
	w.split(left, first, half)
	w.split(left+1, first+half, count-half)
}

// center is three times a triangle's center along axis, 0 for X, 1 for Y
// and 2 for Z: enough to put triangles in order.
func (t *physicsTriangle) center(axis int) float32 {
	switch axis {
	case 1:
		return t.a.Y + t.b.Y + t.c.Y
	case 2:
		return t.a.Z + t.b.Z + t.c.Z
	}
	return t.a.X + t.b.X + t.c.X
}

// selectHalf reorders part so its first k triangles have centers along
// axis no further than any of the rest's: a quickselect, which takes time in
// proportion to len(part), where sorting it would take more than that, which
// a city of millions of triangles waits seconds for. It moves triangles the
// same way for the same part, so the tree, and the answers to questions, are
// the same every time.
func selectHalf(part []physicsTriangle, k, axis int) {
	lo, hi := 0, len(part)-1
	for rounds := 0; hi > lo; rounds++ {
		if rounds > 64 {
			// Pivots that keep splitting badly: sorting what is left is slower
			// but always finishes.
			rest := part[lo : hi+1]
			slices.SortFunc(rest, func(p, q physicsTriangle) int {
				a, b := p.center(axis), q.center(axis)
				switch {
				case a < b:
					return -1
				case a > b:
					return 1
				}
				return 0
			})
			return
		}
		// The median of the first, middle and last centers as the pivot.
		mid := lo + (hi-lo)/2
		a, b, c := part[lo].center(axis), part[mid].center(axis), part[hi].center(axis)
		pivot := max(min(a, b), min(max(a, b), c))
		// Hoare's partition: lo..j at most pivot, j+1..hi at least pivot.
		i, j := lo-1, hi+1
		for {
			for i++; part[i].center(axis) < pivot; i++ {
			}
			for j--; part[j].center(axis) > pivot; j-- {
			}
			if i >= j {
				break
			}
			part[i], part[j] = part[j], part[i]
		}
		if k <= j {
			hi = j
		} else {
			lo = j + 1
		}
	}
}

func (t *physicsTriangle) bounds() (lo, hi Vector3) {
	return lowest(lowest(t.a, t.b), t.c), highest(highest(t.a, t.b), t.c)
}

func lowest(a, b Vector3) Vector3 {
	return Vector3{X: min(a.X, b.X), Y: min(a.Y, b.Y), Z: min(a.Z, b.Z)}
}

func highest(a, b Vector3) Vector3 {
	return Vector3{X: max(a.X, b.X), Y: max(a.Y, b.Y), Z: max(a.Z, b.Z)}
}

// near calls visit with every triangle whose box overlaps the box from lo
// to hi.
func (w *PhysicsWorld) near(lo, hi Vector3, visit func(t *physicsTriangle)) {
	w.build()
	for _, c := range w.cellOrder {
		c.tree.near(lo, hi, visit)
	}
	for _, id := range w.own {
		b := w.bodies[id]
		if l, h := b.box(); h.X < lo.X || l.X > hi.X || h.Y < lo.Y || l.Y > hi.Y || h.Z < lo.Z || l.Z > hi.Z {
			continue
		}
		b.wait()
		b.placed.near(lo, hi, visit)
	}
	for _, id := range w.moving {
		b := w.bodies[id]
		if len(b.corners) == 0 {
			continue
		}
		if l, h := b.box(); h.X < lo.X || l.X > hi.X || h.Y < lo.Y || l.Y > hi.Y || h.Z < lo.Z || l.Z > hi.Z {
			continue
		}
		if !b.placedOK {
			b.placedOK = true
			b.placed.triangles = b.placeTriangles(id, b.placed.triangles[:0])
			b.placed.sort()
		}
		b.placed.near(lo, hi, visit)
	}
}

// sweepReaches reports whether a sphere of radius, swept from origin along
// direction, length 1, for reach meters, can touch what is inside the box
// lo to hi: whether the line it follows goes through the box grown by the
// radius, and by a few centimeters more: far from the world's middle,
// sweepTriangle's arithmetic lets a ray touch an edge it passes that close
// to, and a cast must go on finding what it found.
func sweepReaches(origin, direction Vector3, radius, reach float32, lo, hi Vector3) bool {
	grow := radius + 0.05
	near, far := float32(0), reach+0.05
	for axis := range 3 {
		var o, d, l, h float32
		switch axis {
		case 0:
			o, d, l, h = origin.X, direction.X, lo.X, hi.X
		case 1:
			o, d, l, h = origin.Y, direction.Y, lo.Y, hi.Y
		default:
			o, d, l, h = origin.Z, direction.Z, lo.Z, hi.Z
		}
		l, h = l-grow, h+grow
		if d > -1e-9 && d < 1e-9 {
			if o < l || o > h {
				return false
			}
			continue
		}
		in, out := (l-o)/d, (h-o)/d
		if in > out {
			in, out = out, in
		}
		near, far = max(near, in), min(far, out)
		if near > far {
			return false
		}
	}
	return true
}

// along calls visit for each triangle a sphere of radius might touch, swept
// from origin along direction, length 1, for *reach meters. visit may
// shorten *reach as it finds hits, and what lies beyond is then passed
// over. It goes through the bodies in the order near does.
func (w *PhysicsWorld) along(origin, direction Vector3, radius float32, reach *float32, visit func(t *physicsTriangle)) {
	w.build()
	for _, c := range w.cellOrder {
		c.tree.along(origin, direction, radius, reach, visit)
	}
	for _, id := range w.own {
		b := w.bodies[id]
		if l, h := b.box(); !sweepReaches(origin, direction, radius, *reach, l, h) {
			continue
		}
		b.wait()
		b.placed.along(origin, direction, radius, reach, visit)
	}
	for _, id := range w.moving {
		b := w.bodies[id]
		if len(b.corners) == 0 {
			continue
		}
		if l, h := b.box(); !sweepReaches(origin, direction, radius, *reach, l, h) {
			continue
		}
		if !b.placedOK {
			b.placedOK = true
			b.placed.triangles = b.placeTriangles(id, b.placed.triangles[:0])
			b.placed.sort()
		}
		b.placed.along(origin, direction, radius, reach, visit)
	}
}

func (w *bvh) along(origin, direction Vector3, radius float32, reach *float32, visit func(t *physicsTriangle)) {
	if len(w.nodes) == 0 {
		return
	}
	var room [64]int32
	stack := append(room[:0], 0)
	for len(stack) > 0 {
		n := &w.nodes[stack[len(stack)-1]]
		stack = stack[:len(stack)-1]
		if !sweepReaches(origin, direction, radius, *reach, n.lo, n.hi) {
			continue
		}
		if n.count > 0 {
			for i := n.first; i < n.first+n.count; i++ {
				if w.triangles[i].body != 0 { // 0: gone, its body taken out
					visit(&w.triangles[i])
				}
			}
			continue
		}
		stack = append(stack, n.left, n.left+1)
	}
}

func (w *bvh) near(lo, hi Vector3, visit func(t *physicsTriangle)) {
	if len(w.nodes) == 0 {
		return
	}
	stack := []int32{0}
	for len(stack) > 0 {
		n := &w.nodes[stack[len(stack)-1]]
		stack = stack[:len(stack)-1]
		if n.hi.X < lo.X || n.lo.X > hi.X || n.hi.Y < lo.Y || n.lo.Y > hi.Y || n.hi.Z < lo.Z || n.lo.Z > hi.Z {
			continue
		}
		if n.count > 0 {
			for i := n.first; i < n.first+n.count; i++ {
				if w.triangles[i].body != 0 { // 0: gone, its body taken out
					visit(&w.triangles[i])
				}
			}
			continue
		}
		stack = append(stack, n.left, n.left+1)
	}
}

// Raycast returns where the ray from origin along direction first hits the
// world, within distance meters, and whether it hits anything. Triangles
// are hit from either side. direction needn't be length 1.
//
//	// The ground under the player, up to 50 meters down:
//	if hit, ok := s.physics.Raycast(p.position.Add(golib.Vector3{Y: 0.5}), golib.Vector3{Y: -1}, 50); ok {
//		shadowAt = hit.Position
//	}
func (w *PhysicsWorld) Raycast(origin, direction Vector3, distance float32) (RayHit, bool) {
	return w.SphereCast(origin, direction, 0, distance)
}

// SphereCast sweeps a sphere radius meters across from origin along
// direction, and returns where it first touches the world, within distance
// meters: Position is then the sphere's center. A sphere already touching
// something at origin hits it at once. A sphere is a fat ray: a thrown ball,
// a camera that mustn't go into a wall.
func (w *PhysicsWorld) SphereCast(origin, direction Vector3, radius, distance float32) (RayHit, bool) {
	direction = direction.Normalize()
	if direction == (Vector3{}) || distance <= 0 {
		return RayHit{}, false
	}
	radius = max(0, radius)
	best := RayHit{Distance: distance}
	found := false
	// The tree's boxes the sweep goes through, no farther than the nearest
	// hit so far, then each triangle's own test. The box around the whole
	// sweep, which this once asked for, holds half a city when a long ray
	// crosses it corner to corner.
	w.along(origin, direction, radius, &best.Distance, func(t *physicsTriangle) {
		if d, n, ok := sweepTriangle(origin, direction, radius, t); ok && d <= best.Distance {
			best = RayHit{Distance: d, Normal: n, Body: t.body}
			found = true
		}
	})
	if !found {
		return RayHit{}, false
	}
	best.Position = origin.Add(direction.Scale(best.Distance))
	return best, true
}

// sweepTriangle returns how far along direction, length 1, a sphere of
// radius from origin first touches t, and the touching surface's normal.
func sweepTriangle(origin, direction Vector3, radius float32, t *physicsTriangle) (float32, Vector3, bool) {
	n := t.normal
	if origin.Sub(t.a).Dot(n) < 0 {
		n = n.Scale(-1) // the side the sphere is on
	}
	// Touching already.
	if closest := closestOnTriangle(origin, t); closest.Distance(origin) < radius {
		away := origin.Sub(closest)
		if away.Length() > 1e-6 {
			n = away.Normalize()
		}
		return 0, n, true
	}
	best := float32(math.MaxFloat32)
	var normal Vector3
	hit := false
	// The face: where the sphere's front reaches the plane, inside the
	// triangle.
	if towards := direction.Dot(n); towards < -1e-8 {
		d := (origin.Sub(t.a).Dot(n) - radius) / -towards
		if d >= 0 {
			p := origin.Add(direction.Scale(d)).Sub(n.Scale(radius))
			if insideTriangle(p, t) {
				best, normal, hit = d, n, true
			}
		}
	}
	if hit {
		return best, normal, true
	}
	// The edges and the corners, which a sphere can graze past the face.
	for _, e := range [3][2]Vector3{{t.a, t.b}, {t.b, t.c}, {t.c, t.a}} {
		if d, ok := sweepSegment(origin, direction, radius, e[0], e[1]); ok && d < best {
			best, hit = d, true
			center := origin.Add(direction.Scale(d))
			normal = center.Sub(closestOnSegment(center, e[0], e[1])).Normalize()
		}
	}
	return best, normal, hit
}

// sweepSegment returns how far along direction a sphere from origin first
// touches the segment from a to b: its sides, a cylinder, or its ends.
func sweepSegment(origin, direction Vector3, radius float32, a, b Vector3) (float32, bool) {
	best := float32(math.MaxFloat32)
	hit := false
	edge := b.Sub(a)
	length2 := edge.Dot(edge)
	if length2 > 1e-12 {
		// The cylinder: the parts of origin and direction across the edge.
		m := origin.Sub(a)
		dd, md := direction.Dot(edge)/length2, m.Dot(edge)/length2
		da, ma := direction.Sub(edge.Scale(dd)), m.Sub(edge.Scale(md))
		qa, qb, qc := da.Dot(da), 2*da.Dot(ma), ma.Dot(ma)-radius*radius
		if qa > 1e-12 {
			if d, ok := firstRoot(qa, qb, qc); ok {
				if along := md + dd*d; along >= 0 && along <= 1 {
					best, hit = d, true
				}
			}
		}
	}
	for _, p := range []Vector3{a, b} {
		m := origin.Sub(p)
		if d, ok := firstRoot(1, 2*m.Dot(direction), m.Dot(m)-radius*radius); ok && d < best {
			best, hit = d, true
		}
	}
	return best, hit
}

// firstRoot returns the smaller root of a x² + b x + c that isn't negative.
func firstRoot(a, b, c float32) (float32, bool) {
	disc := b*b - 4*a*c
	if disc < 0 {
		return 0, false
	}
	s := float32(math.Sqrt(float64(disc)))
	d := (-b - s) / (2 * a)
	if d < 0 {
		return 0, false // behind, or already inside, which the caller checks first
	}
	return d, true
}

// insideTriangle says whether p, on t's plane, is inside it.
func insideTriangle(p Vector3, t *physicsTriangle) bool {
	n := t.normal
	return t.b.Sub(t.a).Cross(p.Sub(t.a)).Dot(n) >= 0 &&
		t.c.Sub(t.b).Cross(p.Sub(t.b)).Dot(n) >= 0 &&
		t.a.Sub(t.c).Cross(p.Sub(t.c)).Dot(n) >= 0
}

// closestOnSegment returns the point of the segment from a to b nearest p.
func closestOnSegment(p, a, b Vector3) Vector3 {
	ab := b.Sub(a)
	l := ab.Dot(ab)
	if l < 1e-12 {
		return a
	}
	return a.Add(ab.Scale(Clamp(p.Sub(a).Dot(ab)/l, 0, 1)))
}

// closestOnTriangle returns the point of t nearest p (Ericson, Real-Time
// Collision Detection, 5.1.5).
func closestOnTriangle(p Vector3, t *physicsTriangle) Vector3 {
	a, b, c := t.a, t.b, t.c
	ab, ac, ap := b.Sub(a), c.Sub(a), p.Sub(a)
	d1, d2 := ab.Dot(ap), ac.Dot(ap)
	if d1 <= 0 && d2 <= 0 {
		return a
	}
	bp := p.Sub(b)
	d3, d4 := ab.Dot(bp), ac.Dot(bp)
	if d3 >= 0 && d4 <= d3 {
		return b
	}
	if vc := d1*d4 - d3*d2; vc <= 0 && d1 >= 0 && d3 <= 0 {
		return a.Add(ab.Scale(d1 / (d1 - d3)))
	}
	cp := p.Sub(c)
	d5, d6 := ab.Dot(cp), ac.Dot(cp)
	if d6 >= 0 && d5 <= d6 {
		return c
	}
	if vb := d5*d2 - d1*d6; vb <= 0 && d2 >= 0 && d6 <= 0 {
		return a.Add(ac.Scale(d2 / (d2 - d6)))
	}
	if va := d3*d6 - d5*d4; va <= 0 && d4-d3 >= 0 && d5-d6 >= 0 {
		return b.Add(c.Sub(b).Scale((d4 - d3) / ((d4 - d3) + (d5 - d6))))
	}
	va, vb, vc := d3*d6-d5*d4, d5*d2-d1*d6, d1*d4-d3*d2
	denom := 1 / (va + vb + vc)
	return a.Add(ab.Scale(vb * denom)).Add(ac.Scale(vc * denom))
}

// closestSegmentTriangle returns the points of the segment from p to q and
// of t nearest each other.
func closestSegmentTriangle(p, q Vector3, t *physicsTriangle) (onSegment, onTriangle Vector3) {
	// Where the segment crosses the triangle, they meet.
	dp, dq := p.Sub(t.a).Dot(t.normal), q.Sub(t.a).Dot(t.normal)
	if (dp < 0) != (dq < 0) && dp != dq {
		x := p.Add(q.Sub(p).Scale(dp / (dp - dq)))
		if insideTriangle(x, t) {
			return x, x
		}
	}
	best := float32(math.MaxFloat32)
	try := func(s, tri Vector3) {
		if d := s.Sub(tri).Dot(s.Sub(tri)); d < best {
			best, onSegment, onTriangle = d, s, tri
		}
	}
	try(p, closestOnTriangle(p, t))
	try(q, closestOnTriangle(q, t))
	for _, e := range [3][2]Vector3{{t.a, t.b}, {t.b, t.c}, {t.c, t.a}} {
		s, tri := closestSegments(p, q, e[0], e[1])
		try(s, tri)
	}
	return onSegment, onTriangle
}

// closestSegments returns the points of the segments p1-q1 and p2-q2
// nearest each other (Ericson, 5.1.9).
func closestSegments(p1, q1, p2, q2 Vector3) (Vector3, Vector3) {
	d1, d2, r := q1.Sub(p1), q2.Sub(p2), p1.Sub(p2)
	a, e, f := d1.Dot(d1), d2.Dot(d2), d2.Dot(r)
	var s, t float32
	switch {
	case a <= 1e-12 && e <= 1e-12:
		return p1, p2
	case a <= 1e-12:
		t = Clamp(f/e, 0, 1)
	default:
		c := d1.Dot(r)
		if e <= 1e-12 {
			s = Clamp(-c/a, 0, 1)
		} else {
			b := d1.Dot(d2)
			denom := a*e - b*b
			if denom != 0 {
				s = Clamp((b*f-c*e)/denom, 0, 1)
			}
			t = (b*s + f) / e
			if t < 0 {
				t, s = 0, Clamp(-c/a, 0, 1)
			} else if t > 1 {
				t, s = 1, Clamp((b-c)/a, 0, 1)
			}
		}
	}
	return p1.Add(d1.Scale(s)), p2.Add(d2.Scale(t))
}
