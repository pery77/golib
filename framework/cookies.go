package golib

import "golib/internal/device"

// Cookies, Light.Cookie: the pictures spotlights shine through. A fragment
// shader in WebGL reads 16 pictures at most, and the lit program has only
// one left, so a pass's cookies lie side by side in one picture, a work
// target made again only when the pass's pictures change.

const (
	maxCookies       = 4
	cookieResolution = 512 // texels each way, for each picture
)

// cookieShader lays up to four pictures out in a square, two by two, each
// the same way up as it reads in its own coordinates.
const cookieShader = `#version 330
in vec2 texcoord;
uniform sampler2D picture0;
uniform sampler2D picture1;
uniform sampler2D picture2;
uniform sampler2D picture3;
out vec4 fragColor;

void main()
{
    vec2 at = fract(texcoord * 2.0);
    bool right = texcoord.x >= 0.5, top = texcoord.y >= 0.5;
    vec3 c = top
        ? (right ? texture(picture3, at).rgb : texture(picture2, at).rgb)
        : (right ? texture(picture1, at).rgb : texture(picture0, at).rgb);
    fragColor = vec4(c, 1.0);
}
`

// cookieProgram lays cookies out in their picture.
type cookieProgram struct {
	program  device.Program
	pictures [maxCookies]int32
}

// cookiesFor makes sure the lights' cookies are in the cookies' picture, and
// returns where each light's lies in it, a vec4 for each light with its
// HazeNear squared after that, and whether any is there. A cookie that doesn't load, or past the pass's four, has its
// light's frame zeroed in frames, so the light shines through nothing.
func (r *state3D) cookiesFor(lights []Light, frames []float32) (tiles []float32, some bool) {
	var pictures [maxCookies]*Texture
	count := 0
	tiles = make([]float32, 4*len(lights))
	for i, l := range lights {
		tiles[4*i+2] = l.HazeNear * l.HazeNear
		if frames[4*i+3] == 0 {
			continue
		}
		tile := -1
		for k := range count {
			if pictures[k] == l.Cookie {
				tile = k
			}
		}
		if tile < 0 && count < maxCookies {
			if err := l.Cookie.prepare(); err != nil {
				reportError(err)
			} else {
				tile = count
				pictures[count] = l.Cookie
				count++
			}
		}
		if tile < 0 {
			frames[4*i+3] = 0
			continue
		}
		tiles[4*i] = float32(tile%2) * 0.5
		tiles[4*i+1] = float32(tile/2) * 0.5
		some = true
	}
	if !some {
		return tiles, false
	}
	if pictures != r.cookiePictures || r.cookieTarget.ID == 0 {
		if !r.drawCookies(pictures, count) {
			for i := range lights {
				frames[4*i+3] = 0
			}
			return tiles, false
		}
	}
	return tiles, true
}

// drawCookies draws the pictures into the cookies' picture, and reports
// whether it could.
func (r *state3D) drawCookies(pictures [maxCookies]*Texture, count int) bool {
	if r.cookieMaker == nil {
		program, err := compile3D("cookie", fullscreenVertexShader, cookieShader)
		if err != nil {
			reportError(err)
			r.cookieMaker = &cookieProgram{}
		} else {
			r.cookieMaker = &cookieProgram{program: program}
			for k, name := range []string{"picture0", "picture1", "picture2", "picture3"} {
				r.cookieMaker.pictures[k] = device.UniformLocation(program, name)
			}
		}
	}
	if r.cookieMaker.program.ID == 0 {
		return false
	}
	if r.cookieTarget.ID == 0 {
		r.cookieTarget = device.NewWorkTarget(2*cookieResolution, 2*cookieResolution)
	}
	device.SetCulling(false)
	device.BeginWork(r.cookieTarget, true)
	device.UseProgram(r.cookieMaker.program)
	for k := range maxCookies {
		// The empty places read the first picture, which they never show.
		device.SetUniformInt(r.cookieMaker.pictures[k], int32(min(k, count-1)))
		if k < count {
			device.BindTexture3D(k, pictures[k].texture.upload())
		}
	}
	device.DrawFullscreen()
	device.EndWork()
	device.SetCulling(true)
	r.cookiePictures = pictures
	return true
}

// unloadCookies frees the cookies' picture and program.
func (r *state3D) unloadCookies() {
	device.UnloadWorkTarget(r.cookieTarget)
	if r.cookieMaker != nil && r.cookieMaker.program.ID != 0 {
		device.UnloadProgram(r.cookieMaker.program)
	}
	r.cookieTarget, r.cookieMaker, r.cookiePictures = device.WorkTarget{}, nil, [maxCookies]*Texture{}
}
