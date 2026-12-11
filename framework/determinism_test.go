package golib

import (
	"encoding/binary"
	"encoding/hex"
	"hash/fnv"
	"math"
	"os"
	"runtime"
	"testing"
)

// TestDeterminismOfPhysicsWorld simulates a scene through GoLib's own
// calls, PhysicsWorld, RigidBody and CharacterController, whose arithmetic
// in Go comes before and after Jolt's, and logs a hash of every body's
// state every 300 updates, as the device's TestDeterminismOfJolt does for
// Jolt alone: where that one matches between two machines and this one
// doesn't, the difference is in GoLib's Go. The first line's hash is of
// arithmetic in Go alone, the turns the scene starts from. It runs only
// with GOLIB_DETERMINISM set.
func TestDeterminismOfPhysicsWorld(t *testing.T) {
	if os.Getenv("GOLIB_DETERMINISM") == "" {
		t.Skip("set GOLIB_DETERMINISM=1 to run it")
	}
	hashOf := func(values ...float32) []byte {
		var four [4]byte
		h := fnv.New64a()
		for _, v := range values {
			binary.LittleEndian.PutUint32(four[:], math.Float32bits(v))
			h.Write(four[:])
		}
		return h.Sum(nil)
	}
	var turns []float32
	for i := range 360 {
		q := turnOf(Rotation{Yaw: float32(i), Pitch: float32(i*7%180 - 90), Roll: float32(i * 13 % 360)})
		turns = append(turns, q[:]...)
	}
	t.Logf("determinism B: %s/%s, arithmetic in Go %s", runtime.GOOS, runtime.GOARCH, hex.EncodeToString(hashOf(turns...)))

	w := NewPhysicsWorld()
	w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{Y: -0.5}, Scale: Vector3{X: 80, Y: 1, Z: 80}})
	needJolt(t, w)
	seed := uint64(20261211)
	next := func(n int) int {
		seed = seed*6364136223846793005 + 1442695040888963407
		return int(seed>>33) % n
	}
	var live []*RigidBody
	crate := BoxShape(Vector3{X: 1, Y: 1, Z: 1})
	shapes := []BodyShape{crate, SphereShape(0.4), CapsuleShape(1.5, 0.3), CylinderShape(1, 0.4), MeshShape(NewConeMesh()), BoxShape(Vector3{X: 2, Y: 0.5, Z: 0.5})}
	for i := range 8 {
		for j := range 8 {
			x, z := float32(i*4-14), float32(j*4-14)
			if (i+j)%2 == 0 {
				for k := range 10 {
					live = append(live, w.AddRigidBody(crate, Transform{Position: Vector3{X: x, Y: 0.5 + float32(k), Z: z}, Rotation: Rotation{Yaw: float32(k * 7)}}, RigidBodyOptions{}))
				}
				continue
			}
			for k := range 6 {
				turn := Rotation{Yaw: float32(next(360)), Pitch: float32(next(180) - 90), Roll: float32(next(360))}
				at := Vector3{X: x + float32(next(17)-8)/8, Y: 2 + float32(k)*1.5, Z: z + float32(next(17)-8)/8}
				live = append(live, w.AddRigidBody(shapes[next(len(shapes))], Transform{Position: at, Rotation: turn}, RigidBodyOptions{Bounce: 0.3}))
			}
		}
	}
	// Two characters walk round through the towers, pushing what they meet.
	walkers := []*CharacterController{{Position: Vector3{X: -12}}, {Position: Vector3{X: 10, Z: 6}}}
	lift := w.AddMesh(NewBoxMesh(), Transform{Position: Vector3{X: 2, Y: 0.25, Z: 2}, Scale: Vector3{X: 3, Y: 0.5, Z: 3}})

	for step := 1; step <= 1800; step++ {
		if step%20 == 0 {
			ball := w.AddRigidBody(SphereShape(0.5), Transform{Position: Vector3{X: -30, Y: float32(2 + next(8)), Z: float32(next(29) - 14)}}, RigidBodyOptions{Mass: 600, Fast: true})
			ball.SetVelocity(Vector3{X: float32(25 + next(30)), Y: float32(next(5)), Z: float32(next(9) - 4)})
			live = append(live, ball)
		}
		if step%45 == 0 {
			i := next(len(live))
			live[i].Remove()
			live = append(live[:i], live[i+1:]...)
		}
		if step%70 == 0 {
			b := live[next(len(live))]
			b.PushAt(Vector3{X: float32(next(801) - 400), Y: float32(200 + next(600)), Z: float32(next(801) - 400)}, b.Position().Add(Vector3{X: 0.25, Z: -0.125}))
		}
		angle := float64(step) * math.Pi / 300
		w.SetTransform(lift, Transform{Position: Vector3{X: 2, Y: 0.25 + 2*float32(1-math.Cos(angle)), Z: 2}, Scale: Vector3{X: 3, Y: 0.5, Z: 3}})
		w.Update(1.0 / 60)
		for i, c := range walkers {
			turn := angle * float64(1+i)
			c.Move(w, Vector3{X: float32(math.Cos(turn)) * 4 / 60, Y: -0.1, Z: float32(math.Sin(turn)) * 4 / 60})
		}
		if step%300 == 0 {
			var all []float32
			awake := 0
			for _, b := range live {
				all = append(all, b.state[:]...)
				if !b.Resting() {
					awake++
				}
			}
			for _, c := range walkers {
				all = append(all, c.Position.X, c.Position.Y, c.Position.Z)
			}
			t.Logf("determinism B: step %4d  hash %s  bodies %d  awake %d", step, hex.EncodeToString(hashOf(all...)), len(live), awake)
		}
	}
}
