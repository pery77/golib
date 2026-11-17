package golib

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// quartersPNG is a picture of four colors: red top left, green top right,
// blue bottom left and white bottom right.
func quartersPNG(t *testing.T) []byte {
	t.Helper()
	picture := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := range 16 {
		for x := range 16 {
			c := color.NRGBA{A: 255}
			switch {
			case y < 8 && x < 8:
				c.R = 255
			case y < 8:
				c.G = 255
			case x < 8:
				c.B = 255
			default:
				c.R, c.G, c.B = 255, 255, 255
			}
			picture.SetNRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// A spotlight shines through its cookie, the picture's top up and its left
// on the left as the light looks, and two lights shine through two pictures.
func TestLightCookieInAWindow(t *testing.T) {
	useAssets(t, map[string][]byte{
		"quarters.png": quartersPNG(t),
		"red.png":      onePixelPNG(t, color.NRGBA{R: 255, A: 255}),
		"green.png":    onePixelPNG(t, color.NRGBA{G: 255, A: 255}),
	})
	screen, capture := openTestWindow(t, 64, 64)
	takeError()
	camera := NewCamera3D(64, 64)
	camera.Position, camera.Target = Vector3{Z: -5}, Vector3{}
	camera.Snap()
	box := NewBoxMesh()
	night := Environment{NoBloom: true, SunColor: Black, Sky: Black, Ground: Black}
	shine := func(lights ...Light) *image.NRGBA {
		return capture(func() {
			screen.Clear(Black)
			screen.Begin3D(camera)
			screen.SetEnvironment(night)
			for _, l := range lights {
				screen.AddLight(l)
			}
			screen.DrawMesh(box, Transform{Position: Vector3{Z: 1}, Scale: Vector3{X: 20, Y: 20, Z: 0.1}}, White)
			screen.End3D()
		})
	}
	spot := Light{Position: Vector3{Z: -5}, Direction: Vector3{Z: 1}, Cone: 40, Intensity: 40, Range: 20}

	plain := shine(spot).NRGBAAt(24, 24)
	if plain.R < 100 || plain.G < 100 || plain.B < 100 {
		t.Fatalf("the wall in a spotlight without a cookie is %v, too dark to see a cookie on", plain)
	}
	spot.Cookie = NewTexture("quarters.png")
	picture := shine(spot)
	for _, want := range []struct {
		name          string
		x, y          int
		red, gre, blu bool
	}{
		{"top left", 24, 24, true, false, false},
		{"top right", 40, 24, false, true, false},
		{"bottom left", 24, 40, false, false, true},
		{"bottom right", 40, 40, true, true, true},
	} {
		c := picture.NRGBAAt(want.x, want.y)
		if (c.R > 60) != want.red || (c.G > 60) != want.gre || (c.B > 60) != want.blu {
			t.Errorf("%s of the cookie is %v on the wall, want red %v, green %v, blue %v", want.name, c, want.red, want.gre, want.blu)
		}
	}

	left := Light{Position: Vector3{X: 3, Z: -5}, Direction: Vector3{Z: 1}, Cone: 20, Intensity: 60, Range: 20, Cookie: NewTexture("red.png")}
	right := left
	right.Position.X, right.Cookie = -3, NewTexture("green.png")
	picture = shine(left, right)
	if c := picture.NRGBAAt(4, 32); int(c.R) < int(c.G)+60 {
		t.Errorf("the light through the red picture is %v on the wall, want red", c)
	}
	if c := picture.NRGBAAt(59, 32); int(c.G) < int(c.R)+60 {
		t.Errorf("the light through the green picture is %v on the wall, want green", c)
	}

	// A point light has no cone to shine a picture through.
	point := Light{Position: Vector3{Z: -2}, Intensity: 6, Range: 20, Cookie: NewTexture("red.png")}
	if c := shine(point).NRGBAAt(32, 32); c.G < 60 {
		t.Errorf("a point light with a cookie is %v on the wall, want it as white as without", c)
	}

	if err := takeError(); err != nil {
		t.Fatal(err)
	}
	spot.Cookie = NewTexture("missing.png")
	shine(spot)
	if err := takeError(); err == nil {
		t.Error("a cookie that isn't there reports no mistake")
	}
}

// A soft shadow's edge is wider than a sharp one's.
func TestLampShadowSoftnessInAWindow(t *testing.T) {
	screen, capture := openTestWindow(t, 256, 256)
	takeError()
	camera := NewCamera3D(256, 256)
	camera.Position, camera.Target = Vector3{Y: 1.5, Z: -0.01}, Vector3{}
	camera.Snap()
	ground, box := NewPlaneMesh(), NewBoxMesh()
	night := Environment{NoBloom: true, SunColor: Black, Sky: Black, Ground: Black}
	row := func(softness float32) (lit, seen int) {
		// A slab under the lamp, over the camera, covers half of its light on
		// the ground.
		drawn := func(slab bool) *image.NRGBA {
			return capture(func() {
				screen.Clear(Black)
				screen.Begin3D(camera)
				screen.SetEnvironment(night)
				screen.AddLight(Light{Position: Vector3{Y: 5}, Direction: Vector3{Y: -1}, Cone: 90, Intensity: 60, Range: 20, Shadows: true, ShadowSoftness: softness})
				screen.DrawMesh(ground, Transform{Scale: Vector3{X: 20, Z: 20}}, White)
				if slab {
					screen.DrawMesh(box, Transform{Position: Vector3{X: 5.02, Y: 2.5}, Scale: Vector3{X: 10, Y: 0.05, Z: 10}}, White)
				}
				screen.End3D()
			})
		}
		open, shaded := drawn(false), drawn(true)
		for x := range 256 {
			a, b := float32(open.NRGBAAt(x, 128).G), float32(shaded.NRGBAAt(x, 128).G)
			if a < 40 {
				continue
			}
			seen++
			if b > a*0.1 && b < a*0.9 {
				lit++
			}
		}
		return lit, seen
	}
	sharp, seen := row(0)
	soft, _ := row(8)
	if seen < 100 {
		t.Fatalf("only %d pixels of the row are lit, too few to see a shadow's edge", seen)
	}
	if soft < sharp+4 {
		t.Errorf("a shadow's edge is %d pixels wide with a softness of 8 and %d with none, want it wider", soft, sharp)
	}
	if err := takeError(); err != nil {
		t.Fatal(err)
	}
}

// Patchy haze has thick and thin places, and they drift.
func TestHazeNoiseInAWindow(t *testing.T) {
	screen, capture := openTestWindow(t, 64, 64)
	takeError()
	camera := NewCamera3D(64, 64)
	camera.Position, camera.Target = Vector3{Y: 1, Z: -5}, Vector3{Y: 1}
	camera.Snap()
	sunny := Environment{NoBloom: true, SunDirection: Vector3{Y: -1}, Sky: Black, Ground: Black, Haze: 0.2, ShadowDistance: 20}
	box := NewBoxMesh()
	draw := func(env Environment) *image.NRGBA {
		return capture(func() {
			screen.Clear(Black)
			screen.Begin3D(camera)
			screen.SetEnvironment(env)
			screen.DrawMesh(box, Transform{Position: Vector3{Y: 1, Z: -1}, Scale: Vector3{X: 80, Y: 80, Z: 0.1}}, Black)
			screen.End3D()
		})
	}
	spread := func(picture *image.NRGBA) int {
		low, high := 255, 0
		for x := 4; x < 60; x += 4 {
			g := int(picture.NRGBAAt(x, 32).G)
			low, high = min(low, g), max(high, g)
		}
		return high - low
	}
	if even := spread(draw(sunny)); even > 6 {
		t.Errorf("even haze differs by %d across the view, want hardly at all", even)
	}
	patchy := sunny
	patchy.HazeNoise, patchy.HazeNoiseSize = 1, 3
	first := draw(patchy)
	if got := spread(first); got < 12 {
		t.Errorf("patchy haze differs by %d across the view, want it to show", got)
	}
	patchy.HazeDrift = Vector3{X: 2}
	screen.time = 3
	moved := draw(patchy)
	screen.time = 0
	if bytes.Equal(first.Pix, moved.Pix) {
		t.Error("haze with HazeDrift is the same three seconds later, want it moved")
	}
	if err := takeError(); err != nil {
		t.Fatal(err)
	}
}

// A shader reads the numbers the game gives its material, as they change.
func TestMaterialValuesInAWindow(t *testing.T) {
	screen, capture := openTestWindow(t, 16, 16)
	takeError()
	camera := NewCamera3D(16, 16)
	camera.Position, camera.Target = Vector3{Z: -3}, Vector3{}
	camera.Snap()
	box := NewBoxMesh()
	material := &Material{Unlit: true, Values: [4]float32{1, 0, 0, 0}, Shader: `
void surface(inout Surface s) {
    s.color = vec4(s.values.xyz, 1.0);
}`}
	middle := func() color.NRGBA {
		return capture(func() {
			screen.Clear(Black)
			screen.Begin3D(camera)
			screen.DrawMeshWith(box, Transform{}, material)
			screen.End3D()
		}).NRGBAAt(8, 8)
	}
	if c := middle(); int(c.R) < int(c.G)+100 {
		t.Errorf("a shader reading Values of 1, 0, 0 draws %v, want red", c)
	}
	material.Values = [4]float32{0, 1, 0, 0}
	if c := middle(); int(c.G) < int(c.R)+100 {
		t.Errorf("a shader reading Values changed to 0, 1, 0 draws %v, want green", c)
	}
	if err := takeError(); err != nil {
		t.Fatal(err)
	}
}

// HazeNear dims the air by a lamp, and leaves it as it was farther off.
func TestHazeNearInAWindow(t *testing.T) {
	screen, capture := openTestWindow(t, 64, 64)
	takeError()
	camera := NewCamera3D(64, 64)
	camera.Position, camera.Target = Vector3{Y: 1, Z: -5}, Vector3{Y: 1}
	camera.Snap()
	box := NewBoxMesh()
	night := Environment{NoBloom: true, SunColor: Black, Sky: Black, Ground: Black, Haze: 0.05}
	beam := func(hazeNear float32) (near, far int) {
		picture := capture(func() {
			screen.Clear(Black)
			screen.Begin3D(camera)
			screen.SetEnvironment(night)
			screen.AddLight(Light{Position: Vector3{X: 2, Y: 1}, Direction: Vector3{X: -1}, Cone: 30, Intensity: 12, Range: 12, HazeNear: hazeNear})
			screen.DrawMesh(box, Transform{Position: Vector3{Y: 1, Z: 8}, Scale: Vector3{X: 80, Y: 80, Z: 0.1}}, Black)
			screen.End3D()
		})
		return int(picture.NRGBAAt(16, 32).G), int(picture.NRGBAAt(58, 32).G)
	}
	near, far := beam(0)
	softNear, softFar := beam(1.5)
	if near < 30 || softNear*2 > near*3/2 {
		t.Errorf("the air by the lamp is %d bright, and %d with HazeNear, want it plainly dimmer", near, softNear)
	}
	if far < 8 || softFar*10 < far*7 {
		t.Errorf("the air far from the lamp is %d bright, and %d with HazeNear, want about the same", far, softFar)
	}
	if err := takeError(); err != nil {
		t.Fatal(err)
	}
}

// A pixel that isn't a number stays one pixel: through the glow it would blank
// the picture, in squares that grow, and graphics cards differ on what a light
// too bright to hold becomes, so neither may reach it.
func TestLightThatIsNoNumberDoesntSpread(t *testing.T) {
	screen, capture := openTestWindow(t, 320, 180)
	takeError()
	camera := NewCamera3D(320, 180)
	camera.Position, camera.Target = Vector3{Z: -4}, Vector3{}
	camera.Snap()
	sphere, box := NewSphereMesh(), NewBoxMesh()
	draw := func(shader string) *image.NRGBA {
		return capture(func() {
			screen.Clear(Black)
			screen.Begin3D(camera)
			screen.SetEnvironment(Environment{SunColor: Black, Sky: White, Ground: White, Bloom: 0.5})
			screen.DrawMesh(box, Transform{Position: Vector3{Z: 3}, Scale: Vector3{X: 30, Y: 30, Z: 0.1}}, Gray)
			if shader != "" {
				screen.DrawMeshWith(sphere, Transform{Scale: Vector3{X: 0.05, Y: 0.05, Z: 0.05}}, &Material{Shader: shader})
			}
			screen.End3D()
		})
	}
	plain := draw("")
	if plain.NRGBAAt(40, 40).G < 40 {
		t.Fatalf("the wall is %v, too dark to see it blanked", plain.NRGBAAt(40, 40))
	}
	for name, shader := range map[string]string{
		"not a number": `void surface(inout Surface s) { s.emission = vec3(sqrt(-1.0 - s.time)); }`,
		"infinite":     `void surface(inout Surface s) { s.emission = vec3(1e30) * 1e30; }`,
		"negative":     `void surface(inout Surface s) { s.emission = vec3(-1e30) * 1e30; }`,
	} {
		picture := draw(shader)
		for _, at := range [][2]int{{40, 40}, {280, 40}, {40, 140}, {280, 140}, {120, 90}} {
			got, want := picture.NRGBAAt(at[0], at[1]).G, plain.NRGBAAt(at[0], at[1]).G
			if int(got) < int(want)-6 {
				t.Errorf("%s: the wall at %v, far from the pixel, is %d bright, and %d without it", name, at, got, want)
			}
		}
	}
	if err := takeError(); err != nil {
		t.Fatal(err)
	}
}
