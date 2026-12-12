//go:build !js

package device

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

// determinismRandom is a generator of whole numbers that gives the same ones
// on every machine, for a scene that owes nothing to this processor's
// arithmetic.
type determinismRandom uint64

// next returns a number from 0 to n-1.
func (r *determinismRandom) next(n int) int {
	*r = *r*6364136223846793005 + 1442695040888963407
	return int(uint64(*r)>>33) % n
}

// eighths returns a number from lo to hi in steps of an eighth, which a
// float32 holds exactly.
func (r *determinismRandom) eighths(lo, hi int) float32 {
	return float32(lo*8+r.next((hi-lo)*8+1)) / 8
}

// The turns bodies start with, as quaternions written out, so no
// trigonometry of Go's is in the scene.
var determinismTurns = [][4]float32{
	{0, 0, 0, 1},
	{0, 0.70710677, 0, 0.70710677},
	{0.1, 0.2, 0.3, 0.9273618},
	{0.5, 0.5, 0.5, 0.5},
	{0.38268343, 0, 0, 0.9238795},
}

// NativeLibraryForLog says which native library a test loads and its
// SHA-256, for a result that can't be read off the wrong library.
func nativeLibraryForLog() string {
	path := os.Getenv("GOLIB_NATIVE_LIBRARY")
	if path == "" {
		path = filepath.Join("..", "..", "..", ".tools", "native", nativeName())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return path + " (unread: " + err.Error() + ")"
	}
	sum := sha256.Sum256(data)
	return path + " sha256 " + hex.EncodeToString(sum[:8])
}

// TestDeterminismOfJolt simulates a busy scene with Jolt alone, from numbers
// that are the same bits everywhere, and logs a hash of every body's state
// every 300 steps. Run on two machines, the same hashes mean the same
// simulation, bit for bit; the first that differs says when they parted.
// It runs only with GOLIB_DETERMINISM set, and GOLIB_NATIVE_LIBRARY chooses
// the library.
func TestDeterminismOfJolt(t *testing.T) {
	if os.Getenv("GOLIB_DETERMINISM") == "" {
		t.Skip("set GOLIB_DETERMINISM=1 to run it")
	}
	if path := os.Getenv("GOLIB_NATIVE_LIBRARY"); runtime.GOOS == "darwin" && filepath.Base(path) == nativeName() {
		t.Fatalf("GOLIB_NATIVE_LIBRARY is a file named %s, and macOS would load the release's from the library search path in its place: give it another name", nativeName())
	}
	t.Logf("determinism A: %s/%s, %d processors, library %s", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), nativeLibraryForLog())
	p, err := NewPhysics(65536)
	if err != nil {
		t.Fatal(err)
	}
	defer FreePhysics(p)

	inputs := fnv.New64a()
	add := func(d []float32) uint32 {
		binary.Write(inputs, binary.LittleEndian, d)
		id := AddPhysicsBody(p, d)
		if id == NoBody {
			t.Fatalf("a body of the scene wasn't made: %v", d)
		}
		return id
	}
	body := func(shape int, size [3]float32, at [3]float32, turn [4]float32, mass float32) []float32 {
		d := make([]float32, BodyFloats)
		d[BodyShape] = float32(shape)
		d[BodySizeX], d[BodySizeY], d[BodySizeZ] = size[0], size[1], size[2]
		d[BodyPositionX], d[BodyPositionY], d[BodyPositionZ] = at[0], at[1], at[2]
		d[BodyRotationX], d[BodyRotationY], d[BodyRotationZ], d[BodyRotationW] = turn[0], turn[1], turn[2], turn[3]
		d[BodyMotion], d[BodyMass], d[BodyFriction], d[BodyRestitution] = MotionFree, mass, 0.5, 0.25
		d[BodyLinearDamping], d[BodyAngularDamping], d[BodyGravity] = 0.0625, 0.0625, 1
		return d
	}
	hull := func(at [3]float32, turn [4]float32) []float32 {
		d := body(ShapeHull, [3]float32{}, at, turn, 300)
		points := []float32{-0.5, -0.5, -0.5, 0.75, -0.5, -0.25, 0, -0.5, 0.75, -0.25, 0.5, 0, 0.5, 0.25, 0.25, 0, 0.75, -0.5, -0.75, 0, 0.5}
		d[BodyPoints] = float32(len(points) / 3)
		return append(d, points...)
	}

	// The ground, which never moves.
	ground := body(ShapeBox, [3]float32{64, 0.5, 64}, [3]float32{0, -0.5, 0}, determinismTurns[0], 0)
	ground[BodyMotion] = MotionStill
	add(ground)

	// Towers on a grid: thin ones that fall over by themselves, wide ones
	// that stand and sleep until something hits them.
	var live []uint32
	random := determinismRandom(20261211)
	for i := range 12 {
		for j := range 12 {
			x, z := float32(i*4-22), float32(j*4-22)
			switch (i + j) % 3 {
			case 0: // a thin tower of crates, each turned a little from the last
				for k := range 14 {
					turn := determinismTurns[0]
					if k%4 == 3 {
						turn = determinismTurns[1]
					}
					live = append(live, add(body(ShapeBox, [3]float32{0.5, 0.5, 0.5}, [3]float32{x + float32(k%3)/8, 0.5 + float32(k), z}, turn, 250)))
				}
			case 1: // a wall of bricks, two wide
				for k := range 10 {
					for s := range 2 {
						live = append(live, add(body(ShapeBox, [3]float32{0.5, 0.25, 0.25}, [3]float32{x + float32(s) + float32(k%2)/2, 0.25 + float32(k)/2, z}, determinismTurns[0], 120)))
					}
				}
			case 2: // barrels, balls and odd stones dropped in a heap
				for k := range 8 {
					at := [3]float32{x + random.eighths(-1, 1), 2 + float32(k)*1.5, z + random.eighths(-1, 1)}
					turn := determinismTurns[random.next(len(determinismTurns))]
					switch k % 4 {
					case 0:
						live = append(live, add(body(ShapeCylinder, [3]float32{0.375, 0.5, 0}, at, turn, 150)))
					case 1:
						live = append(live, add(body(ShapeSphere, [3]float32{0.375, 0, 0}, at, turn, 80)))
					case 2:
						live = append(live, add(body(ShapeCapsule, [3]float32{0.25, 0.5, 0}, at, turn, 90)))
					case 3:
						live = append(live, add(hull(at, turn)))
					}
				}
			}
		}
	}
	started := len(live)

	states := []float32{}
	hashNow := func() (string, int) {
		states = slices.Grow(states[:0], len(live)*BodyStateFloats)[:len(live)*BodyStateFloats]
		ReadPhysicsBodies(p, live, states)
		h := fnv.New64a()
		awake := 0
		var four [4]byte
		for i, v := range states {
			binary.LittleEndian.PutUint32(four[:], math.Float32bits(v))
			h.Write(four[:])
			if i%BodyStateFloats == BodyStateFloats-1 && v != 0 {
				awake++
			}
		}
		return hex.EncodeToString(h.Sum(nil)), awake
	}

	const steps = 3600
	var took []time.Duration
	for step := 1; step <= steps; step++ {
		// A fast, heavy ball thrown into the towers every 15 steps.
		if step%15 == 0 {
			side := float32(1 - 2*(random.next(2)))
			at := [3]float32{-40 * side, random.eighths(2, 10), random.eighths(-20, 20)}
			ball := body(ShapeSphere, [3]float32{0.5, 0, 0}, at, determinismTurns[0], 800)
			ball[BodyFast] = 1
			id := add(ball)
			live = append(live, id)
			velocity := []float32{side * random.eighths(30, 60), random.eighths(0, 6), random.eighths(-6, 6), 0, 0, 0}
			binary.Write(inputs, binary.LittleEndian, velocity)
			SetPhysicsBody(p, id, SetVelocity, velocity)
		}
		// A body taken away every 40 steps, as a block a player breaks, and
		// a crate dropped in from above every 60.
		if step%40 == 0 {
			i := random.next(len(live))
			RemovePhysicsBody(p, live[i])
			live = slices.Delete(live, i, i+1)
		}
		if step%60 == 0 {
			at := [3]float32{random.eighths(-20, 20), 20, random.eighths(-20, 20)}
			live = append(live, add(body(ShapeBox, [3]float32{0.5, 0.5, 0.5}, at, determinismTurns[random.next(len(determinismTurns))], 250)))
		}
		// A blow on some body every 90 steps, off its middle, so it spins.
		if step%90 == 0 {
			id := live[random.next(len(live))]
			one := make([]float32, BodyStateFloats)
			ReadPhysicsBodies(p, []uint32{id}, one)
			blow := []float32{random.eighths(-900, 900), random.eighths(200, 900), random.eighths(-900, 900), one[0] + 0.25, one[1], one[2] - 0.125}
			SetPhysicsBody(p, id, SetImpulse, blow)
		}
		before := time.Now()
		StepPhysics(p, 1.0/60, 1)
		took = append(took, time.Since(before))
		if step%300 == 0 {
			hash, awake := hashNow()
			t.Logf("determinism A: step %4d  hash %s  bodies %d  awake %d", step, hash, len(live), awake)
		}
	}
	slices.Sort(took)
	t.Logf("determinism A: inputs %s, %d bodies at the start", hex.EncodeToString(inputs.Sum(nil)), started)
	t.Logf("determinism A: a step took %.2f ms (median), %.2f ms (95%%), %.2f ms at worst",
		ms(took[len(took)/2]), ms(took[len(took)*95/100]), ms(took[len(took)-1]))
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
