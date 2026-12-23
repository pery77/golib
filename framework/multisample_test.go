package golib

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"testing"

	"golib/internal/gltf"
)

func TestMultisampleSamples(t *testing.T) {
	if got := (Environment{}).uniforms().samples; got != 1 {
		t.Errorf("without Multisample a pass takes %d samples a pixel, want 1", got)
	}
	if got := (Environment{Multisample: true}).uniforms().samples; got != multisamples {
		t.Errorf("with Multisample a pass takes %d samples a pixel, want %d", got, multisamples)
	}
}

// blends counts the pixels of picture whose red is between black and white,
// at least margin from either: the white's edge blended into the black.
func blends(picture *image.NRGBA, white uint8, margin uint8) int {
	n := 0
	for y := range picture.Bounds().Dy() {
		for x := range picture.Bounds().Dx() {
			if r := picture.NRGBAAt(x, y).R; r > margin && r < white-margin {
				n++
			}
		}
	}
	return n
}

// With Multisample, the edges of a turned square blend into what is around
// it; without, and with the compose shader's edge smoothing off, every pixel
// is in or out. A copy of the pass, as haze reads, works from the samples.
func TestMultisampleSmoothsEdgesInAWindow(t *testing.T) {
	screen, capture := openTestWindow(t, 64, 64)
	takeError()
	smooth := smoothEdges3D
	smoothEdges3D = false
	t.Cleanup(func() { smoothEdges3D = smooth })
	camera := NewCamera3D(64, 64)
	camera.Position, camera.Target = Vector3{Z: -4}, Vector3{}
	box := NewBoxMesh()
	white := &Material{Color: White, Unlit: true}
	draw := func(env Environment) *image.NRGBA {
		return capture(func() {
			screen.Clear(Black)
			screen.Begin3D(camera)
			env.NoBloom, env.NoShadows = true, true
			screen.SetEnvironment(env)
			screen.DrawMeshWith(box, Transform{Rotation: Rotation{Roll: 25}, Scale: Vector3{X: 1.6, Y: 1.6, Z: 0.1}}, white)
			screen.End3D()
		})
	}
	stepped := draw(Environment{})
	multisampled := draw(Environment{Multisample: true})
	hazed := draw(Environment{Multisample: true, Haze: 0.001})
	if err := takeError(); err != nil {
		t.Fatal(err)
	}
	middle := multisampled.NRGBAAt(32, 32).R
	if middle < 200 || multisampled.NRGBAAt(1, 1).R != 0 {
		t.Fatalf("with Multisample the square's middle is %d red and the corner %d, want white on black", middle, multisampled.NRGBAAt(1, 1).R)
	}
	if n := blends(stepped, middle, 20); n != 0 {
		t.Errorf("without Multisample %d pixels are blends, want none", n)
	}
	if n := blends(multisampled, middle, 20); n < 40 {
		t.Errorf("with Multisample %d pixels are blends, want the square's edges", n)
	}
	if hazed.NRGBAAt(32, 32).R < 150 || blends(hazed, hazed.NRGBAAt(32, 32).R, 20) < 40 {
		t.Errorf("with Multisample and haze the square's middle is %d red and %d pixels are blends, want it white and smoothed",
			hazed.NRGBAAt(32, 32).R, blends(hazed, hazed.NRGBAAt(32, 32).R, 20))
	}
}

// cutOutGLB makes a model of a square 2 meters across, facing -Z, white
// and unlit, cut out of a texture as glTF's MASK does: the texture's
// top-left half, across its diagonal, is opaque and the rest clear.
func cutOutGLB(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for y := range 4 {
		for x := range 4 {
			a := uint8(0)
			if x+y < 4 {
				a = 255
			}
			img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: a})
		}
	}
	var picture bytes.Buffer
	if err := png.Encode(&picture, img); err != nil {
		t.Fatal(err)
	}
	b := gltf.NewBuilder()
	image := b.Add("images", map[string]any{"mimeType": "image/png", "bufferView": b.View(picture.Bytes())})
	texture := b.Add("textures", map[string]any{"source": image, "sampler": b.Add("samplers", map[string]any{"magFilter": 9729})})
	material := b.Add("materials", map[string]any{
		"name":                 "Cut",
		"pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]any{"index": texture}},
		"extensions":           map[string]any{"KHR_materials_unlit": map[string]any{}},
		"alphaMode":            "MASK", "alphaCutoff": 0.5, "doubleSided": true,
	})
	mesh := b.Add("meshes", map[string]any{"primitives": []any{map[string]any{
		"attributes": map[string]any{
			"POSITION":   b.Floats([]float32{-1, -1, 0, 1, -1, 0, 1, 1, 0, -1, 1, 0}, 3),
			"NORMAL":     b.Floats([]float32{0, 0, -1, 0, 0, -1, 0, 0, -1, 0, 0, -1}, 3),
			"TEXCOORD_0": b.Floats([]float32{0, 1, 1, 1, 1, 0, 0, 0}, 2),
		},
		"indices": b.Indices([]uint16{0, 1, 2, 0, 2, 3}), "material": material,
	}}})
	b.Root(b.Add("nodes", map[string]any{"name": "Cut", "mesh": mesh}))
	return b.GLB()
}

// What is cut out of a texture is smoothed by Multisample too, as a
// balcony's railing is: the cut's edge blends with what is behind it,
// where without Multisample every pixel is in or out.
func TestMultisampleSmoothsCutOuts(t *testing.T) {
	useAssets(t, map[string][]byte{"models/cut.glb": cutOutGLB(t)})
	screen, capture := openTestWindow(t, 64, 64)
	takeError()
	smooth := smoothEdges3D
	smoothEdges3D = false
	t.Cleanup(func() { smoothEdges3D = smooth })
	cut := NewModel("models/cut.glb")
	if err := cut.Err(); err != nil {
		t.Fatal(err)
	}
	camera := NewCamera3D(64, 64)
	// Near enough that the square fills the view: its only edge is the cut.
	camera.Position, camera.Target = Vector3{Z: -0.8}, Vector3{}
	draw := func(env Environment) *image.NRGBA {
		return capture(func() {
			screen.Clear(Black)
			screen.Begin3D(camera)
			env.NoBloom, env.NoShadows = true, true
			screen.SetEnvironment(env)
			screen.DrawModel(cut, Transform{}, White)
			screen.End3D()
		})
	}
	stepped := draw(Environment{})
	multisampled := draw(Environment{Multisample: true})
	if err := takeError(); err != nil {
		t.Fatal(err)
	}
	var white uint8
	for _, p := range []*image.NRGBA{stepped, multisampled} {
		white = max(white, p.NRGBAAt(48, 16).R, p.NRGBAAt(16, 16).R, p.NRGBAAt(16, 48).R, p.NRGBAAt(48, 48).R)
	}
	if white < 200 {
		t.Fatalf("the cut-out's opaque half is at most %d red, want white", white)
	}
	if n := blends(stepped, white, 20); n != 0 {
		t.Errorf("without Multisample %d pixels of the cut-out are blends, want none", n)
	}
	if n := blends(multisampled, white, 20); n < 20 {
		t.Errorf("with Multisample %d pixels of the cut-out are blends, want its cut edge", n)
	}
	// Part of the view is cut away, with or without Multisample.
	for name, p := range map[string]*image.NRGBA{"without": stepped, "with": multisampled} {
		lit := 0
		for y := range 64 {
			for x := range 64 {
				if p.NRGBAAt(x, y).R > white/2 {
					lit++
				}
			}
		}
		if lit < 64*64/4 || lit > 64*64*7/8 {
			t.Errorf("%s Multisample %d of the view's %d pixels are lit, want part of it cut away", name, lit, 64*64)
		}
	}
}

// Only the programs for what is cut out can discard: one that could makes a
// phone's graphics card draw all of what is hidden behind something else.
func TestOnlyCutOutsDiscard(t *testing.T) {
	for name, shader := range map[string]string{"lit": litFragmentShader, "shadow": shadowFragmentShader} {
		var open []string
		found := 0
		for _, line := range strings.Split(shader, "\n") {
			code, _, _ := strings.Cut(line, "//")
			switch code = strings.TrimSpace(code); {
			case strings.HasPrefix(code, "#if"):
				open = append(open, code)
			case strings.HasPrefix(code, "#endif"):
				open = open[:len(open)-1]
			case strings.HasPrefix(code, "#else"):
				open[len(open)-1] = "#else"
			case strings.Contains(code, "discard"):
				found++
				if !slices.Contains(open, "#ifdef CUTOUT") {
					t.Errorf("the %s shader discards outside #ifdef CUTOUT: %s", name, code)
				}
			}
		}
		if found == 0 {
			t.Errorf("the %s shader never discards, so nothing is cut out", name)
		}
	}
}

// What is cut out of a texture casts the shadow of what is left of it, and
// is cut out with the simple light and one slice of shadows too.
func TestCutOutsCastTheirShape(t *testing.T) {
	useAssets(t, map[string][]byte{"models/cut.glb": cutOutGLB(t)})
	screen, capture := openTestWindow(t, 64, 64)
	takeError()
	cut := NewModel("models/cut.glb")
	if err := cut.Err(); err != nil {
		t.Fatal(err)
	}
	ground, box := NewPlaneMesh(), NewBoxMesh()
	camera := NewCamera3D(64, 64)
	camera.Position, camera.Target = Vector3{Y: 5, Z: -0.01}, Vector3{} // looking down
	// The square lies flat above the ground, its shadow beside it.
	flat := Transform{Position: Vector3{X: -1.2, Y: 1.5}, Rotation: Rotation{Pitch: 90}}
	for name, env := range map[string]Environment{
		"full": {}, "simple": {SimpleLight: true}, "one slice": {SimpleLight: true, ShadowSlices: 1},
	} {
		env.NoBloom, env.SunDirection, env.ShadowDistance = true, Vector3{X: 1.6, Y: -1}, 15
		draw := func(with, shadows bool) *image.NRGBA {
			env.NoShadows = !shadows
			return capture(func() {
				screen.Begin3D(camera)
				screen.SetEnvironment(env)
				screen.DrawMesh(ground, Transform{Scale: Vector3{X: 20, Z: 20}}, Gray)
				if with {
					screen.DrawModel(cut, flat, White)
				}
				screen.End3D()
			})
		}
		empty, plain, shaded := draw(false, false), draw(true, false), draw(true, true)
		sum := func(p *image.NRGBA, x, y int) int {
			c := p.NRGBAAt(x, y)
			return int(c.R) + int(c.G) + int(c.B)
		}
		seen, shadow := 0, 0
		for y := range 64 {
			for x := range 64 {
				if sum(plain, x, y) > sum(empty, x, y)+60 {
					seen++
				} else if sum(shaded, x, y) < sum(plain, x, y)-40 {
					shadow++
				}
			}
		}
		// The same square whole, from a thin box, casts more: part of its
		// shadow falls under it, where the cut-out's shows through the cut.
		env.NoShadows = false
		whole := capture(func() {
			screen.Begin3D(camera)
			screen.SetEnvironment(env)
			screen.DrawMesh(ground, Transform{Scale: Vector3{X: 20, Z: 20}}, Gray)
			screen.DrawMesh(box, Transform{Position: flat.Position, Scale: Vector3{X: 2, Y: 0.01, Z: 2}}, White)
			screen.End3D()
		})
		uncut := 0
		for y := range 64 {
			for x := range 64 {
				if sum(whole, x, y) < sum(empty, x, y)-40 {
					uncut++
				}
			}
		}
		if seen == 0 || shadow < uncut/3 || shadow > uncut*4/5 {
			t.Errorf("%s: %d pixels of the cut-out and %d of its shadow, against %d of the whole square's: want clearly less, and not none", name, seen, shadow, uncut)
		}
		t.Logf("%s: seen %d, shadow %d, whole %d", name, seen, shadow, uncut)
	}
	if err := takeError(); err != nil {
		t.Fatal(err)
	}
}
