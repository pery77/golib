package golib

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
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
