package golib

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"golib/internal/device"
)

// The 3D a Draw asks for is gathered between Screen.Begin3D and Screen.End3D
// and drawn at End3D, all at once. What the camera can't see is left out.
// What is solid is drawn first, every copy of the same mesh with the same
// material in one instanced draw; then the outlines and lines; then what is
// see-through, farthest first, so that it blends over whatever is behind it.

// material3D is how a surface looks: its colors, its textures and how it
// lets light and what is behind it through. Colors are linear.
type material3D struct {
	name              string // the material's name in a model
	baseColor         [4]float32
	values            [4]float32 // a game's own, for its surface shader
	baseTexture       *texture3D // nil for none
	emissive          [3]float32
	emissiveTexture   *texture3D
	metallic          float32    // 0 for paint, wood or stone; 1 for bare metal
	roughness         float32    // 0 for a mirror, 1 for chalk
	metalRoughTexture *texture3D // roughness in green, metallic in blue, multiplying the two
	normalTexture     *texture3D // the surface's small bumps
	normalScale       float32
	occlusionTexture  *texture3D // where the soft light doesn't reach, in red
	occlusionStrength float32
	alpha             alphaMode
	alphaCutoff       float32
	twoSided          bool       // its back faces are drawn too
	unlit             bool       // its color shows as it is, without the sun
	tiling            [2]float32 // how many times textures repeat across and down; zero is once
	surface           string     // a game's own surface function, in GLSL, or ""
	toon              int        // bands it is lit in, as a cartoon, or 0
	outline           [4]float32 // the line round it, linear, and its opacity 0 for none
	outlineWidth      float32    // in pixels
}

// setOutline gives the material a line of color, width pixels wide; the
// zero Color is none.
func (m *material3D) setOutline(color Color, width float32) {
	m.outline = [4]float32{}
	if color != (Color{}) {
		m.outline = linearColor(color)
	}
	m.outlineWidth = width
	if width <= 0 {
		m.outlineWidth = 2
	}
}

type alphaMode int

const (
	alphaOpaque alphaMode = iota // opacity ignored
	alphaMask                    // cut out where opacity is below alphaCutoff
	alphaBlend                   // see-through by its opacity
	// alphaCoverage is alphaMask in a multisampled pass: the opacity
	// around alphaCutoff becomes how many of a pixel's samples are covered,
	// so what is cut out of a texture is smoothed as triangle edges are.
	// Only the shader knows it, never a material. The shader knows the
	// others by number too: keep it last.
	alphaCoverage
)

// plainRoughness is how rough the meshes GoLib makes are: painted wood or
// plastic, with a soft highlight.
const plainRoughness = 0.6

// The materials of the meshes GoLib makes: white, so DrawMesh's color is the
// color.
var (
	plainMaterial         = &material3D{baseColor: [4]float32{1, 1, 1, 1}, roughness: plainRoughness}
	plainTwoSidedMaterial = &material3D{baseColor: [4]float32{1, 1, 1, 1}, roughness: plainRoughness, twoSided: true}
)

// texture3D is a picture a material shows, put on the graphics card the
// first time something with it is drawn.
type texture3D struct {
	data    []byte // the PNG or JPEG file, until it is on the graphics card
	options device.TextureOptions
	decoded device.DecodedImage
	err     error
	gpu     device.Texture3D

	// A lightmap is a picture brighter than white, decoded already: its
	// texels in half floats, RGBA, the top row first.
	hdr                 []uint16
	hdrWidth, hdrHeight int
}

// item3D is one mesh drawn in a 3D pass.
type item3D struct {
	gpu      device.Mesh
	material *material3D
	model    matrix
	tint     Color
	center   Vector3 // the middle of its bounds, in the world
	radius   float32 // how far its bounds reach from center, in the world
	wire     *Mesh   // for DrawWireframe: the mesh whose edges are drawn
	anim     itemAnimation
	lightmap *texture3D // the light baked for a model's mesh in Blender, or nil
}

// itemAnimation is how an item's vertices are bent: by the joints of a skin
// and by shape keys, from its block of the pass's animation numbers. A zero
// one isn't bent.
type itemAnimation struct {
	at, floats   int // its block in pass3D.animation: 16 numbers a joint, then the shape keys' weights, in fours
	joints       int
	morphs       int
	vertices     int // its mesh's, to find each vertex's shape keys
	morphTexture device.DataTexture
}

// pass3D is what a Screen gathers between Begin3D and End3D.
type pass3D struct {
	open        bool
	camera      *Camera3D
	items       []item3D
	lines       []float32 // device.LayoutColored
	lineIndices []uint32
	animation   []float32 // the blocks of the animated items, see itemAnimation
	environment Environment
	lights      []Light
	particles   []particleDraw
	decals      []decalDraw
	waters      []waterDraw
	probes      *lightProbes // the light probes of a level drawn in the pass, or nil
	probesPlace matrix       // where that level is drawn
	width       int          // the size of the target the pass draws over, in its texels
	height      int
	time        float32 // seconds of game time, for a game's own surfaces
}

// Begin3D starts drawing the 3D world seen through camera, over what Draw
// has drawn so far: call it after Screen.Clear, draw meshes with
// [Screen.DrawMesh] and the other 3D methods, and call [Screen.End3D] before
// drawing the score and the menus over the 3D:
//
//	screen.Clear(golib.SkyBlue)
//	screen.Begin3D(s.camera)
//	screen.DrawMesh(s.ground, golib.Transform{Scale: golib.Vector3{X: 40, Z: 40}}, golib.DarkGreen)
//	screen.DrawMesh(s.ball, golib.Transform{Position: s.ball.Position}, golib.Orange)
//	screen.End3D()
//	screen.DrawText(score, 10, 10, 20, golib.White)
//
// The 3D is drawn at End3D, so 2D drawn between Begin3D and End3D ends up
// under it. A Draw can have several 3D passes, each with its own camera; each
// starts with nothing in front of it. A sun from above and a soft light from
// the sky light every mesh.
func (s *Screen) Begin3D(camera *Camera3D) {
	if s.pass.open {
		s.End3D()
	}
	if camera == nil {
		reportError(errors.New("golib: Screen.Begin3D got a nil camera: make one with golib.NewCamera3D"))
		return
	}
	if s.fills {
		camera.width, camera.height = s.width, s.height // the screen changes with the window
	} else if camera.width != s.width || camera.height != s.height {
		reportError(fmt.Errorf("golib: Screen.Begin3D got a camera for a %g by %g screen, but the screen is %g by %g: pass the screen's size to NewCamera3D", camera.width, camera.height, s.width, s.height))
	}
	s.pass = pass3D{
		open:        true,
		camera:      camera,
		items:       s.pass.items[:0],
		lines:       s.pass.lines[:0],
		lineIndices: s.pass.lineIndices[:0],
		animation:   s.pass.animation[:0],
		lights:      s.pass.lights[:0],
		time:        s.time,
		width:       max(1, int(s.width*textScale)),
		height:      max(1, int(s.height*textScale)),
	}
}

// smoothEdges3D says whether the 3D smooths its edges as it goes over the
// 2D: not in a pixel art game, whose edges should stay sharp, nor with
// Config.Antialias, which smooths them already. Run sets it.
var smoothEdges3D = true

// in3D says whether a 3D pass is open, and reports the mistake when it isn't.
func (s *Screen) in3D(call string) bool {
	if !s.pass.open {
		reportError(fmt.Errorf("golib: Screen.%s was called outside a 3D pass: call screen.Begin3D(camera) first, and screen.End3D() after the 3D", call))
		return false
	}
	return true
}

// DrawMesh draws mesh placed by transform, in color, lit by the sun and the
// sky. A color that is partly see-through, with A below 255, lets what is
// behind the mesh show through.
func (s *Screen) DrawMesh(mesh *Mesh, transform Transform, color Color) {
	if !s.in3D("DrawMesh") {
		return
	}
	if mesh == nil {
		reportError(errors.New("golib: Screen.DrawMesh got a nil mesh: make one with golib.NewBoxMesh or another New...Mesh"))
		return
	}
	material := plainMaterial
	if mesh.twoSided {
		material = plainTwoSidedMaterial
	}
	s.addItem(mesh, material, transform.matrix(), color)
}

// addItem adds mesh, drawn with material, placed by model.
func (s *Screen) addItem(mesh *Mesh, material *material3D, model matrix, tint Color) {
	gpu := mesh.upload()
	if gpu.ID == 0 {
		return // no triangles
	}
	mesh.bounds()
	// The material's textures go to the graphics card now, before the pass
	// draws anything.
	for _, t := range []*texture3D{material.baseTexture, material.emissiveTexture, material.metalRoughTexture, material.normalTexture, material.occlusionTexture} {
		t.upload()
	}
	s.pass.items = append(s.pass.items, item3D{
		gpu: gpu, material: material, model: model, tint: tint,
		center: model.transformPoint(mesh.center), radius: mesh.radius * model.largestScale(),
	})
}

// addAnimated adds mesh, bent as anim says, drawn with material, placed by
// model, inside the sphere at center, radius across, in the world.
func (s *Screen) addAnimated(mesh *Mesh, material *material3D, model matrix, tint Color, anim itemAnimation, center Vector3, radius float32) {
	gpu := mesh.upload()
	if gpu.ID == 0 {
		return
	}
	for _, t := range []*texture3D{material.baseTexture, material.emissiveTexture, material.metalRoughTexture, material.normalTexture, material.occlusionTexture} {
		t.upload()
	}
	if anim.morphs > 0 {
		anim.morphTexture = mesh.uploadMorphs()
		anim.vertices = int(mesh.vertexCount())
	}
	s.pass.items = append(s.pass.items, item3D{
		gpu: gpu, material: material, model: model, tint: tint,
		center: center, radius: radius, anim: anim,
	})
}

// DrawWireframe draws the edges of mesh, placed by transform, as lines one
// pixel wide, unlit: to see where something is, such as the box a game
// checks collisions with. Edges inside a flat side, such as the diagonals of
// a box's faces, are left out.
func (s *Screen) DrawWireframe(mesh *Mesh, transform Transform, color Color) {
	if !s.in3D("DrawWireframe") {
		return
	}
	if mesh == nil {
		reportError(errors.New("golib: Screen.DrawWireframe got a nil mesh: make one with golib.NewBoxMesh or another New...Mesh"))
		return
	}
	mesh.bounds()
	model := transform.matrix()
	s.pass.items = append(s.pass.items, item3D{
		wire: mesh, model: model, tint: color,
		center: model.transformPoint(mesh.center), radius: mesh.radius * model.largestScale(),
	})
}

// DrawLine3D draws a line one pixel wide from one point of the world to
// another, unlit, hidden by what is in front of it: a laser, a path, or a
// direction seen while testing.
func (s *Screen) DrawLine3D(from, to Vector3, color Color) {
	if !s.in3D("DrawLine3D") {
		return
	}
	s.line(from, to, color)
}

func (s *Screen) line(from, to Vector3, color Color) {
	r, g, b, a := float32(color.R)/255, float32(color.G)/255, float32(color.B)/255, float32(color.A)/255
	first := uint32(len(s.pass.lines) / device.LayoutFloats[device.LayoutColored])
	s.pass.lines = append(s.pass.lines, from.X, from.Y, from.Z, r, g, b, a, to.X, to.Y, to.Z, r, g, b, a)
	s.pass.lineIndices = append(s.pass.lineIndices, first, first+1)
}

// DrawGrid draws a square grid of lines on the ground, centered on 0, 0, 0,
// with slices squares along each side, spacing meters apart: a floor to see
// where things are while a game has none.
//
//	screen.DrawGrid(20, 1, golib.Gray) // 20 by 20 meters, a line every meter
func (s *Screen) DrawGrid(slices int, spacing float32, color Color) {
	if !s.in3D("DrawGrid") {
		return
	}
	slices = max(1, slices)
	half := float32(slices) * spacing / 2
	for i := 0; i <= slices; i++ {
		at := -half + float32(i)*spacing
		s.line(Vector3{X: at, Z: -half}, Vector3{X: at, Z: half}, color)
		s.line(Vector3{X: -half, Z: at}, Vector3{X: half, Z: at}, color)
	}
}

// DrawAxes draws the world's three axes from position, length meters long:
// X in red, Y in green and Z in blue. Put them at 0, 0, 0, or at a model, to
// see which way is which.
func (s *Screen) DrawAxes(position Vector3, length float32) {
	if !s.in3D("DrawAxes") {
		return
	}
	s.line(position, position.Add(Vector3{X: length}), Red)
	s.line(position, position.Add(Vector3{Y: length}), Green)
	s.line(position, position.Add(Vector3{Z: length}), Blue)
}

// End3D draws the 3D gathered since Begin3D, and goes back to 2D: what is
// drawn after it goes over the 3D. Run ends a 3D pass the game left open at
// the end of Draw.
func (s *Screen) End3D() {
	if !s.pass.open {
		return
	}
	s.pass.open = false
	if err := renderer3D.load(); err != nil {
		reportError(err)
		return
	}
	// The 3D blends see-through things normally; the 2D's own mode comes
	// back after it.
	if s.blend != BlendNormal {
		device.EndBlend()
	}
	renderer3D.draw(&s.pass)
	if s.blend == BlendAdd {
		device.BeginBlendAdd()
	}
}

// The shaders of the 3D, in GLSL 3.30; the web backend turns them into GLSL
// ES. Each instance brings its matrix and its tint; the tint comes in sRGB,
// as games give colors. Everything is lit in linear light, physically, and
// written into the pass's own picture, which can be brighter than white; the
// compose shader brings it back to the screen's colors.
const (
	litVertexShader = `#version 330
layout(location = 0) in vec3 vertexPosition;
layout(location = 1) in vec3 vertexNormal;
layout(location = 2) in vec2 vertexTexcoord;
layout(location = 3) in vec4 vertexColor;
layout(location = 4) in mat4 instanceModel;
layout(location = 8) in vec4 instanceTint;
uniform mat4 viewProjection;
out vec3 worldPosition;
out vec3 normal;
out vec2 texcoord;
out vec4 color;
#ifdef LIGHTMAPPED
layout(location = 11) in vec2 vertexLightcoord;
out vec2 lightcoord;
#endif
#ifdef CUSTOM_SURFACE
out vec3 meshPosition;
out vec3 meshNormal;
out mat3 normalTurn;
#endif

// ANIMATION

void main()
{
    vec3 position = vertexPosition;
    vec3 shapeNormal = vertexNormal;
#ifdef ANIMATED
    animate(position, shapeNormal);
#endif
    mat3 turn = mat3(instanceModel);
    normal = transpose(inverse(turn)) * shapeNormal;
#ifdef CUSTOM_SURFACE
    meshPosition = position;
    meshNormal = shapeNormal;
    normalTurn = transpose(inverse(turn));
#endif
    texcoord = vertexTexcoord;
#ifdef LIGHTMAPPED
    lightcoord = vertexLightcoord;
#endif
    color = vertexColor * vec4(pow(instanceTint.rgb, vec3(2.2)), instanceTint.a);
    vec4 world = instanceModel * vec4(position, 1.0);
    worldPosition = world.xyz;
    gl_Position = viewProjection * world;
}
`
	litFragmentShader = `#version 330
#ifdef HAZE
vec3 worldPosition; // where the haze is sampled
#else
in vec3 worldPosition;
in vec3 normal;
in vec4 color;
#endif
in vec2 texcoord;

uniform vec3 eye;
uniform vec4 baseColor;
uniform sampler2D baseTexture;
uniform int hasBaseTexture;
uniform vec3 emissive;
uniform sampler2D emissiveTexture;
uniform int hasEmissiveTexture;
uniform float metallic;
uniform float roughness;
uniform sampler2D metalRoughTexture;
uniform int hasMetalRoughTexture;
uniform sampler2D normalTexture;
uniform int hasNormalTexture;
uniform float normalScale;
uniform sampler2D occlusionTexture;
uniform int hasOcclusionTexture;
uniform float occlusionStrength;
uniform int alphaMode;
uniform float alphaCutoff;
uniform int unlit;
uniform vec2 tiling;
uniform float time;

uniform vec3 sunDirection;
uniform vec3 sunColor;
uniform vec3 skyColor;
uniform vec3 groundColor;
uniform vec4 fog;
uniform sampler2D environmentMap;
uniform int hasEnvironment;
uniform float environmentLevels;
uniform vec2 environmentTurn;
uniform vec4 irradiance[9];
uniform sampler2DShadow shadowMap;
uniform int hasShadows;
uniform mat4 shadowMatrix0;
uniform mat4 shadowMatrix1;
uniform mat4 shadowMatrix2;
uniform vec4 shadowSplits;
uniform vec4 shadowTexels;
uniform float shadowRows;
uniform int hasLampShadows;
uniform vec4 lampShadows[8];
uniform vec4 spotShadowViews[16];
uniform vec3 viewForward;
uniform int lightCount;
uniform vec4 lightPositions[8];
uniform vec4 lightColors[8];
uniform vec4 lightDirections[8];
uniform sampler2D cookies;
uniform int hasCookies;
uniform vec4 lightCookies[8];
uniform vec4 lightExtras[8];   // its cookie's corner in their picture, then HazeNear squared
uniform int hasProbes;
uniform highp sampler2D probes;
uniform mat4 probeGrid;
uniform vec3 probeSize;
uniform int reflectionCount;
uniform mat4 levelFromWorld;
uniform vec4 reflectionCenters[4];
uniform vec4 reflectionLows[4];
uniform vec4 reflectionHighs[4];
uniform sampler2D reflection0;
uniform sampler2D reflection1;
uniform sampler2D reflection2;
uniform sampler2D reflection3;
#ifdef LIGHTMAPPED
in vec2 lightcoord;
uniform sampler2D lightmap;
#endif

out vec4 fragColor;

const float PI = 3.14159265;

// The surface's frame from how its position and texture coordinates change
// across the screen, so normal maps need no tangents in the mesh. V grows
// down the picture, where a normal map's green points up.
mat3 surfaceFrame(vec3 n, vec3 p, vec2 uv)
{
    vec3 dp1 = dFdx(p);
    vec3 dp2 = dFdy(p);
    vec2 duv1 = dFdx(uv);
    vec2 duv2 = dFdy(uv);
    vec3 dp2perp = cross(dp2, n);
    vec3 dp1perp = cross(n, dp1);
    vec3 t = dp2perp * duv1.x + dp1perp * duv2.x;
    vec3 b = dp2perp * duv1.y + dp1perp * duv2.y;
    float scale = inversesqrt(max(max(dot(t, t), dot(b, b)), 1e-20));
    return mat3(t * scale, -b * scale, n);
}

// A color that is a number, for what comes after it: a shiny thing right
// under a strong lamp can overflow, and graphics cards differ on what they then
// write. No light goes above 256 times white, where the tonemapper has long
// made it white.
vec3 finiteLight(vec3 c)
{
    float sum = c.r + c.g + c.b;
    if (!(sum < 1e30)) return sum > 1e30 ? vec3(256.0) : vec3(0.0);
    return clamp(c, vec3(0.0), vec3(256.0));
}

uniform float toonBands;

// A cartoon's light: x in toonBands flat steps, each edge smoothed over a
// pixel.
float toonStep(float x)
{
    float s = x * toonBands;
    float w = max(fwidth(s), 1e-4);
    return (floor(s) + smoothstep(0.0, w, fract(s))) / toonBands;
}

// Light that reaches the eye from one light: Lambert's diffuse and GGX's
// highlight, or, for a cartoon, flat bands and a sharp spot.
vec3 shade(vec3 n, vec3 v, vec3 l, vec3 radiance, vec3 albedo, float metal, float rough, vec3 f0)
{
    float nl = max(dot(n, l), 0.0);
    if (nl <= 0.0) return vec3(0.0);
    if (toonBands > 0.0) {
        float nh = max(dot(n, normalize(v + l)), 0.0);
        float edge = mix(0.995, 0.93, rough);
        float w = max(fwidth(nh), 1e-4);
        vec3 spot = smoothstep(edge - w, edge + w, nh) * (1.0 - rough) * mix(vec3(0.6), albedo, metal);
        return ((1.0 - metal) * albedo + spot) * radiance * toonStep(nl);
    }
    vec3 h = normalize(v + l);
    float nv = max(dot(n, v), 1e-4);
    float nh = max(dot(n, h), 0.0);
    float a = rough * rough;
    float a2 = a * a;
    float d = a2 / (PI * pow(nh * nh * (a2 - 1.0) + 1.0, 2.0));
    float k = (rough + 1.0) * (rough + 1.0) / 8.0;
    float g = nv / (nv * (1.0 - k) + k) * nl / (nl * (1.0 - k) + k);
    vec3 f = f0 + (1.0 - f0) * pow(1.0 - max(dot(h, v), 0.0), 5.0);
    vec3 specular = d * g * f / (4.0 * nv * nl + 1e-4);
    vec3 diffuse = (1.0 - f) * (1.0 - metal) * albedo;
    return (diffuse + specular * PI) * radiance * nl;
}

// Where a direction of the world is on the HDRI's equirectangular
// panorama, turned back by HDRITurn, its cosine and sine.
vec2 panorama(vec3 d)
{
    d = vec3(d.x * environmentTurn.x - d.z * environmentTurn.y, d.y, d.x * environmentTurn.y + d.z * environmentTurn.x);
    return vec2(0.5 - atan(d.x, d.z) / 6.2831853, acos(clamp(d.y, -1.0, 1.0)) / 3.14159265);
}

// The soft light a surface facing n gets from the HDRI, from its spherical
// harmonics.
vec3 surrounding(vec3 n)
{
    n = vec3(n.x * environmentTurn.x - n.z * environmentTurn.y, n.y, n.x * environmentTurn.y + n.z * environmentTurn.x);
    return max(irradiance[0].rgb * 0.282095
        + irradiance[1].rgb * 0.488603 * n.y + irradiance[2].rgb * 0.488603 * n.z + irradiance[3].rgb * 0.488603 * n.x
        + irradiance[4].rgb * 1.092548 * n.x * n.y + irradiance[5].rgb * 1.092548 * n.y * n.z
        + irradiance[6].rgb * 0.315392 * (3.0 * n.z * n.z - 1.0) + irradiance[7].rgb * 1.092548 * n.x * n.z
        + irradiance[8].rgb * 0.546274 * (n.x * n.x - n.y * n.y), vec3(0.0));
}

// How much of the sun reaches the surface: 1 in full sun, 0 in shadow,
// smoothed over 3 by 3 texels. sunShadowFade says how much of it to keep
// where the shadows end.
float sunShadowAt(vec3 p, int slice, int radius);

// Which of the sun's slices holds a point at depth, a slice's matrix and the
// size of its texels. With one slice there is nothing to choose, which a
// phone's graphics card notices, asked at each pixel.
#ifdef ONE_SLICE
#define sunSlice(depth) 0
#define sunMatrix(slice) shadowMatrix0
#define sunTexel(slice) shadowTexels.x
#else
int sunSlice(float depth) { return depth < shadowSplits.x ? 0 : (depth < shadowSplits.y ? 1 : 2); }
mat4 sunMatrix(int slice) { return slice == 0 ? shadowMatrix0 : (slice == 1 ? shadowMatrix1 : shadowMatrix2); }
float sunTexel(int slice) { return slice == 0 ? shadowTexels.x : (slice == 1 ? shadowTexels.y : shadowTexels.z); }
#endif

float sunShadow(vec3 n)
{
    if (hasShadows == 0) return 1.0;
    float depth = dot(worldPosition - eye, viewForward);
    if (depth > shadowSplits.z) return 1.0;
    int slice = sunSlice(depth);
    float texel = sunTexel(slice);
    // Moved off the surface along its normal, more where the sun grazes it,
    // so a surface doesn't shade itself.
    float facing = clamp(dot(n, -sunDirection), 0.0, 1.0);
    vec3 p = worldPosition + n * texel * (1.0 + 2.0 * (1.0 - facing));
    return sunShadowAt(p, slice, 1);
}

// How much shadow is left as the shadows end: 1 up to 0.85 of
// ShadowDistance, fading to 0 at it. It goes by the distance from the
// camera, not by depth along its view, so the edge is a sphere around the
// camera that stays where it is as the camera turns, and doesn't cut across
// a tall wall as a camera looking down sees it.
float sunShadowFade()
{
    if (hasShadows == 0) return 0.0;
    return 1.0 - smoothstep(shadowSplits.z * 0.85, shadowSplits.z, distance(worldPosition, eye));
}

// How much of the sun reaches p, from the shadow map's slice: the average
// of (2 radius + 1) squared texels around it.
float sunShadowAt(vec3 p, int slice, int radius)
{
    float rows = max(shadowRows, 1.0);
    vec4 s = sunMatrix(slice) * vec4(p, 1.0);
    vec3 uvz = s.xyz / s.w * 0.5 + 0.5;
    if (uvz.x < 0.0 || uvz.x > 1.0 || uvz.y < 0.0 || uvz.y > 1.0 || uvz.z > 1.0) return 1.0;
    vec2 step = vec2(1.0 / (3.0 * shadowTexels.w), 1.0 / (rows * shadowTexels.w));
    float left = (float(slice) + 0.5 / shadowTexels.w) / 3.0;
    float right = (float(slice) + 1.0 - 0.5 / shadowTexels.w) / 3.0;
    float lit = 0.0;
    for (int x = -radius; x <= radius; x++) {
        for (int y = -radius; y <= radius; y++) {
            vec2 uv = vec2((uvz.x + float(slice)) / 3.0, uvz.y / rows) + vec2(float(x), float(y)) * step;
            uv.x = clamp(uv.x, left, right);
            uv.y = clamp(uv.y, step.y * 0.5, 1.0 / rows - step.y * 0.5);
            lit += texture(shadowMap, vec3(uv, uvz.z - 0.0003));
        }
    }
    float side = float(2 * radius + 1);
    return lit / (side * side);
}

// The soft light the level's probes give a surface at p facing n, blended
// from the eight around it, leaving out those inside walls, and how much it
// counts: 1 inside the grid, fading to 0 a probe's spacing outside it.
vec4 probeTexel(int k)
{
    return texelFetch(probes, ivec2(k % DATA_WIDTH, k / DATA_WIDTH), 0);
}

vec4 probeLight(vec3 p, vec3 n)
{
    vec3 g = (probeGrid * vec4(p, 1.0)).xyz;
    vec3 inside = clamp(g, vec3(0.0), probeSize - 1.0);
    float reach = clamp(1.0 - length(g - inside), 0.0, 1.0);
    if (reach <= 0.0) return vec4(0.0);
    vec3 m = normalize(mat3(probeGrid) * n);
    vec3 base = min(floor(inside), max(probeSize - 2.0, vec3(0.0)));
    vec3 f = clamp(inside - base, 0.0, 1.0);
    vec3 light = vec3(0.0);
    float weight = 0.0;
    for (int c = 0; c < 8; c++) {
        vec3 corner = base + vec3(float(c & 1), float((c >> 1) & 1), float((c >> 2) & 1));
        if (any(greaterThan(corner, probeSize - 1.0))) continue;
        vec3 w3 = mix(vec3(1.0) - f, f, vec3(float(c & 1), float((c >> 1) & 1), float((c >> 2) & 1)));
        float w = w3.x * w3.y * w3.z;
        int k = int(corner.x + probeSize.x * (corner.y + probeSize.y * corner.z)) * PROBE_TEXELS;
        vec4 t0 = probeTexel(k);
        if (t0.w < 0.5 || w <= 0.0) continue;
        vec3 sh = t0.rgb * 0.282095
            + probeTexel(k + 1).rgb * 0.488603 * m.y
            + probeTexel(k + 2).rgb * 0.488603 * m.z
            + probeTexel(k + 3).rgb * 0.488603 * m.x;
        light += max(sh, vec3(0.0)) * w;
        weight += w;
    }
    if (weight <= 0.0) return vec4(0.0);
    return vec4(light / weight, reach);
}

// The ways a point light's six shadow tiles look, and which way is up in
// each, as GoLib draws them.
const vec3 cubeForward[6] = vec3[6](vec3(1.0, 0.0, 0.0), vec3(-1.0, 0.0, 0.0), vec3(0.0, 1.0, 0.0), vec3(0.0, -1.0, 0.0), vec3(0.0, 0.0, 1.0), vec3(0.0, 0.0, -1.0));
const vec3 cubeUp[6] = vec3[6](vec3(0.0, 1.0, 0.0), vec3(0.0, 1.0, 0.0), vec3(0.0, 0.0, 1.0), vec3(0.0, 0.0, -1.0), vec3(0.0, 1.0, 0.0), vec3(0.0, 1.0, 0.0));

// How much of lamp i reaches the surface, from its shadow tiles below the
// sun's slices: 1 lit, 0 in shadow, smoothed over 3 by 3 texels.
float lampShadowAt(int i, vec3 p, int radius);

float lampShadow(int i, vec3 n, vec3 l, float distance)
{
    if (lampShadows[i].x < 0.0) return 1.0;
    // Moved off the surface by about a texel's width there, more where the
    // light grazes it, so a surface doesn't shade itself.
    float texel = 2.0 * distance / LAMP_TILE;
    float facing = clamp(dot(n, l), 0.0, 1.0);
    vec3 p = worldPosition + n * texel * (1.5 + 2.0 * (1.0 - facing)) * (1.0 + lampShadows[i].z * 0.5) + l * texel;
    return lampShadowAt(i, p, 1);
}

// How much of lamp i reaches p, from its tiles: the average of
// (2 radius + 1) squared texels around it, or, when radius isn't 0 and the
// lamp's shadows are soft, of 12 places in a disk its softness wide, the
// disk turned from pixel to pixel, so what steps are left show as fine
// noise.
float lampShadowAt(int i, vec3 p, int radius)
{
    vec4 s = lampShadows[i];
    if (s.x < 0.0) return 1.0;
    float tile = s.x;
    vec3 uvz;
    if (s.y >= 0.0) {
        int k = int(s.y) * 4;
        mat4 view = mat4(spotShadowViews[k], spotShadowViews[k + 1], spotShadowViews[k + 2], spotShadowViews[k + 3]);
        vec4 c = view * vec4(p, 1.0);
        uvz = c.xyz / c.w * 0.5 + 0.5;
        if (c.w <= 0.0 || any(lessThan(uvz.xy, vec2(0.0))) || any(greaterThan(uvz.xy, vec2(1.0)))) return 1.0;
    } else {
        vec3 v = p - lightPositions[i].xyz;
        vec3 a = abs(v);
        int face = a.x >= a.y && a.x >= a.z ? (v.x > 0.0 ? 0 : 1) : (a.y >= a.z ? (v.y > 0.0 ? 2 : 3) : (v.z > 0.0 ? 4 : 5));
        vec3 f = cubeForward[face];
        vec3 across = normalize(cross(f, cubeUp[face]));
        vec3 up = cross(across, f);
        float d = dot(v, f);
        float depth = (s.w + LAMP_NEAR) / (s.w - LAMP_NEAR) - 2.0 * s.w * LAMP_NEAR / ((s.w - LAMP_NEAR) * d);
        uvz = vec3(dot(v, across) / d, dot(v, up) / d, depth) * 0.5 + 0.5;
        tile += float(face);
    }
    if (uvz.z >= 1.0) return 1.0;
    float rows = max(shadowRows, 1.0);
    vec2 size = vec2(3.0 * shadowTexels.w, rows * shadowTexels.w);
    vec2 corner = vec2(mod(tile, LAMP_ACROSS), floor(tile / LAMP_ACROSS)) * LAMP_TILE + vec2(0.0, shadowTexels.w);
    vec2 inside = clamp(uvz.xy * LAMP_TILE, vec2(1.5), vec2(LAMP_TILE - 1.5));
    float lit = 0.0;
    if (radius > 0 && s.z > 0.0) {
        float turn = 6.2831853 * fract(52.9829189 * fract(dot(gl_FragCoord.xy, vec2(0.06711056, 0.00583715))));
        for (int k = 0; k < 12; k++) {
            float far = s.z * sqrt((float(k) + 0.5) / 12.0);
            float angle = float(k) * 2.3999632 + turn;
            vec2 at = clamp(inside + far * vec2(cos(angle), sin(angle)), vec2(1.5), vec2(LAMP_TILE - 1.5));
            lit += texture(shadowMap, vec3((corner + at) / size, uvz.z - 0.00005));
        }
        return lit / 12.0;
    }
    for (int x = -radius; x <= radius; x++) {
        for (int y = -radius; y <= radius; y++) {
            vec2 uv = (corner + inside + vec2(float(x), float(y))) / size;
            lit += texture(shadowMap, vec3(uv, uvz.z - 0.00005));
        }
    }
    float side = float(2 * radius + 1);
    return lit / (side * side);
}

// What lamp i's cookie lets through towards p: white without one.
vec3 cookieAt(int i, vec3 p)
{
    vec4 c = lightCookies[i];
    if (c.w <= 0.0) return vec3(1.0);
    vec3 v = p - lightPositions[i].xyz;
    vec3 d = lightDirections[i].xyz;
    float along = dot(v, d);
    if (along <= 0.0) return vec3(0.0);
    vec2 uv = vec2(dot(v, c.xyz), dot(v, cross(c.xyz, d))) / (along * c.w) * 0.5 + 0.5;
    // A picture's first row, its top, is where its coordinates start.
    uv = clamp(vec2(uv.x, 1.0 - uv.y), vec2(0.002), vec2(0.998));
    return textureLod(cookies, lightExtras[i].xy + uv * 0.5, 0.0).rgb;
}

// What a level's reflection probe shows along r from p, roughened by rough,
// and 1, or 0 outside every probe's box: the panorama seen from the probe,
// looked up where r leaves the box, so the walls it reflects are where they
// are. The smallest box p is in counts.
vec4 reflectionAt(vec3 p, vec3 r, float rough)
{
    if (reflectionCount == 0) return vec4(0.0);
    vec3 lp = (levelFromWorld * vec4(p, 1.0)).xyz;
    vec3 lr = normalize(mat3(levelFromWorld) * r);
    for (int i = 0; i < 4; i++) {
        if (i >= reflectionCount) break;
        vec3 lo = reflectionLows[i].xyz, hi = reflectionHighs[i].xyz;
        if (any(lessThan(lp, lo)) || any(greaterThan(lp, hi))) continue;
        vec3 leave = max((hi - lp) / lr, (lo - lp) / lr);
        float t = min(min(leave.x, leave.y), leave.z);
        vec3 d = normalize(lp + lr * t - reflectionCenters[i].xyz);
        vec2 uv = vec2(0.5 - atan(d.x, d.z) / 6.2831853, acos(clamp(d.y, -1.0, 1.0)) / 3.14159265);
        float lod = rough * reflectionCenters[i].w;
        vec3 c;
        if (i == 0) c = textureLod(reflection0, uv, lod).rgb;
        else if (i == 1) c = textureLod(reflection1, uv, lod).rgb;
        else if (i == 2) c = textureLod(reflection2, uv, lod).rgb;
        else c = textureLod(reflection3, uv, lod).rgb;
        return vec4(c, 1.0);
    }
    return vec4(0.0);
}

#if defined(WATER) || defined(MIRROR)
uniform mat4 viewProjection;
uniform sampler2D colorCopy;
uniform sampler2D depthCopy;
uniform mat4 inverseViewProjection;
uniform vec2 viewSize;

// Where the solid thing seen at screen point uv is, from the pass's depth.
vec3 behind(vec2 uv)
{
    float d = texture(depthCopy, uv).r;
    vec4 w = inverseViewProjection * vec4(uv * 2.0 - 1.0, d * 2.0 - 1.0, 1.0);
    return w.xyz / w.w;
}

// What the pass shows along the reflection r from p, marched through its
// depth in growing steps (screen-space reflections), blurred as a surface
// rough rough blurs it, and how much it counts: 0 where the reflection
// leaves the screen, goes behind something or meets nothing, fading
// towards the screen's edges and with the distance marched.
vec4 screenReflection(vec3 p, vec3 r, float rough)
{
    vec3 start = p;
    float stride = 0.25;
    for (int i = 0; i < 40; i++) {
        p += r * stride;
        stride *= 1.08;
        vec4 c = viewProjection * vec4(p, 1.0);
        if (c.w <= 0.0) break;
        vec3 ndc = c.xyz / c.w;
        vec2 uv = ndc.xy * 0.5 + 0.5;
        if (any(lessThan(uv, vec2(0.0))) || any(greaterThan(uv, vec2(1.0)))) break;
        float scene = texture(depthCopy, uv).r;
        float here = ndc.z * 0.5 + 0.5;
        if (here > scene && scene < 1.0) {
            vec3 hit = behind(uv);
            if (length(hit - p) < stride * 2.0) {
                vec2 edge = smoothstep(vec2(0.0), vec2(0.1), uv) * (1.0 - smoothstep(vec2(0.9), vec2(1.0), uv));
                // Blurred over the patch a cone as wide as the roughness
                // covers where it meets the thing reflected.
                vec3 across = normalize(cross(r, abs(r.y) < 0.99 ? vec3(0.0, 1.0, 0.0) : vec3(1.0, 0.0, 0.0)));
                vec4 side = viewProjection * vec4(hit + across * rough * 0.5 * length(hit - start), 1.0);
                float radius = side.w > 0.0 ? length(side.xy / side.w * 0.5 + 0.5 - uv) : 0.0;
                vec3 seen = vec3(0.0);
                for (int x = -1; x <= 1; x++) {
                    for (int y = -1; y <= 1; y++) {
                        seen += texture(colorCopy, clamp(uv + vec2(float(x), float(y)) * radius * 0.5, vec2(0.0), vec2(1.0))).rgb;
                    }
                }
                return vec4(seen / 9.0, edge.x * edge.y * (1.0 - float(i) / 40.0));
            }
            break;
        }
    }
    return vec4(0.0);
}
#endif

#ifdef WATER
uniform vec3 waterColor;
uniform float waterClarity;
uniform float waterWaves;
uniform int waterFoam;

// The water's surface turned by its waves: long ones in four directions,
// and ripples on them, moving with time.
vec3 waterNormal(vec2 p, vec3 up)
{
    const vec4 waves[6] = vec4[6](
        vec4(1.0, 0.3, 9.0, 0.6), vec4(-0.6, 1.0, 6.0, 0.45), vec4(0.2, -1.0, 4.0, 0.35),
        vec4(-1.0, -0.4, 2.6, 0.25), vec4(0.7, 0.8, 1.1, 0.12), vec4(-0.3, 0.9, 0.7, 0.08));
    vec2 slope = vec2(0.0);
    for (int i = 0; i < 6; i++) {
        vec2 d = normalize(waves[i].xy);
        float k = 6.2831853 / waves[i].z;
        float speed = sqrt(9.81 / k);
        slope += d * k * waves[i].w * 0.04 * cos(dot(d, p) * k - time * speed * k);
    }
    slope *= waterWaves;
    return normalize(up + vec3(-slope.x, 0.0, -slope.y));
}

// What the water shows: through it, the bottom bent by its waves and
// fading into its color with depth, foam where it is shallow; on it, the
// sun's glints and what it reflects, the pass itself where the reflection
// is on the screen (screen-space reflections), the probes and the sky
// elsewhere.
vec3 waterLight(vec3 light, vec3 n, vec3 v, vec3 fresnel, vec3 mirrored)
{
    vec2 screen = gl_FragCoord.xy / viewSize;
    vec3 surface = worldPosition;
    // Through: bent by the waves, and not past something in front of the
    // water.
    vec2 bent = clamp(screen + n.xz * 0.04 * waterWaves, vec2(0.001), vec2(0.999));
    vec3 bottom = behind(bent);
    if (dot(bottom - eye, normalize(surface - eye)) < length(surface - eye)) {
        bent = screen;
        bottom = behind(bent);
    }
    vec3 seen = texture(colorCopy, bent).rgb;
    float depth = length(bottom - surface);
    float murk = 1.0 - exp(-depth / max(waterClarity, 0.01));
    // The light the water scatters back: the sky's and the sun's.
    vec3 lit = skyColor + groundColor + sunColor * max(-sunDirection.y, 0.0);
    vec3 through = mix(seen, waterColor * lit, murk);
    if (waterFoam == 1) {
        float edge = 1.0 - smoothstep(0.0, 0.35, depth);
        float bubbles = 0.5 + 0.5 * sin(surface.x * 7.0 + time * 1.3) * sin(surface.z * 6.0 - time * 1.1);
        through = mix(through, vec3(0.85) * lit, clamp(edge * (0.6 + 0.4 * bubbles), 0.0, 1.0));
    }

    // Reflected: marched along the reflection through the pass's depth.
    vec4 found = screenReflection(surface, reflect(-v, n), 0.0);
    vec3 reflected = mix(mirrored, found.rgb, found.a);
    // light holds the glints and fresnel times mirrored; the reflection
    // found on the screen takes mirrored's place, and what shows through
    // fills the rest.
    return light + fresnel * (reflected - mirrored) + (1.0 - fresnel) * through;
}
#endif

// What a material's surface is at one point, which a game's own shader,
// Material.Shader, changes before GoLib lights it.
struct Surface {
    vec4 color;        // linear, with its opacity
    vec3 emission;     // linear light it gives off
    float metallic;
    float roughness;
    vec3 normal;       // length 1, in the world
    vec3 position;     // in the world
    vec2 texcoord;     // tiled
    float time;        // seconds of game time
    vec3 meshPosition; // in the mesh's own space, before its Transform
    vec3 meshNormal;   // length 1, in the mesh's own space
    vec4 vertexColor;  // the mesh's, tinted, linear, before the material's color and texture
    vec4 values;       // the Material's Values, as the game set them
};

#ifdef CUSTOM_SURFACE
uniform vec4 materialValues;
in vec3 meshPosition;
in vec3 meshNormal;
in mat3 normalTurn;

// The material's texture, for a shader that wraps it its own way.
#define materialTexture baseTexture

// meshToWorld turns a normal worked out in the mesh's own space, such as
// a wave's on a planet that turns, into the world's, for s.normal.
vec3 meshToWorld(vec3 n)
{
    return normalize(normalTurn * n);
}
#endif

// HAZE

#ifdef SIMPLE
// The sun's shadow for the simple light: four samples half a texel apart,
// each blending the four texels around it, instead of nine.
float sunShadowQuick(vec3 n)
{
    if (hasShadows == 0) return 1.0;
    float depth = dot(worldPosition - eye, viewForward);
    if (depth > shadowSplits.z) return 1.0;
    int slice = sunSlice(depth);
    float texel = sunTexel(slice);
    float facing = clamp(dot(n, -sunDirection), 0.0, 1.0);
    vec3 p = worldPosition + n * texel * (1.0 + 2.0 * (1.0 - facing));
    float rows = max(shadowRows, 1.0);
    vec4 s = sunMatrix(slice) * vec4(p, 1.0);
    vec3 uvz = s.xyz / s.w * 0.5 + 0.5;
    if (uvz.x < 0.0 || uvz.x > 1.0 || uvz.y < 0.0 || uvz.y > 1.0 || uvz.z > 1.0) return 1.0;
    vec2 step = vec2(1.0 / (3.0 * shadowTexels.w), 1.0 / (rows * shadowTexels.w));
    vec2 at = vec2((uvz.x + float(slice)) / 3.0, uvz.y / rows);
    vec2 low = vec2((float(slice) + 0.5 / shadowTexels.w) / 3.0, step.y * 0.5);
    vec2 high = vec2((float(slice) + 1.0 - 0.5 / shadowTexels.w) / 3.0, 1.0 / rows - step.y * 0.5);
    float z = uvz.z - 0.0003;
    float lit = texture(shadowMap, vec3(clamp(at + vec2(-0.5, -0.5) * step, low, high), z))
        + texture(shadowMap, vec3(clamp(at + vec2(0.5, -0.5) * step, low, high), z))
        + texture(shadowMap, vec3(clamp(at + vec2(-0.5, 0.5) * step, low, high), z))
        + texture(shadowMap, vec3(clamp(at + vec2(0.5, 0.5) * step, low, high), z));
    return lit * 0.25;
}
#endif

#ifndef HAZE
// SURFACE

void main()
{
    vec2 uv = texcoord * tiling;
    vec4 albedo = baseColor * color;
    if (hasBaseTexture == 1) albedo *= texture(baseTexture, uv);
    vec3 glow = emissive;
    if (hasEmissiveTexture == 1) glow *= texture(emissiveTexture, uv).rgb;
    float metal = metallic;
    float rough = roughness;
    if (hasMetalRoughTexture == 1) {
        vec4 mr = texture(metalRoughTexture, uv);
        rough *= mr.g;
        metal *= mr.b;
    }
    vec3 n = normalize(normal);
    if (!gl_FrontFacing) n = -n;
    if (hasNormalTexture == 1) {
        vec3 bump = texture(normalTexture, uv).xyz * 2.0 - 1.0;
        bump.xy *= normalScale;
        n = normalize(surfaceFrame(n, worldPosition, uv) * bump);
    }
    float occlusion = 1.0;
    if (hasOcclusionTexture == 1) occlusion = mix(1.0, texture(occlusionTexture, uv).r, occlusionStrength);
#ifdef CUSTOM_SURFACE
    Surface s = Surface(albedo, glow, metal, rough, n, worldPosition, uv, time, meshPosition, normalize(meshNormal), color, materialValues);
    surface(s);
    albedo = s.color;
    glow = s.emission;
    metal = s.metallic;
    rough = s.roughness;
    n = normalize(s.normal);
#endif
#ifdef WATER
    // Water: its waves bend the light, and what comes back from it is what
    // it reflects and what shows through it, worked out below.
    n = waterNormal(worldPosition.xz, n);
    albedo = vec4(0.0, 0.0, 0.0, 1.0);
    glow = vec3(0.0);
    metal = 0.0;
    rough = 0.02;
    occlusion = 1.0;
#endif

    float alpha = alphaMode == 2 ? albedo.a : 1.0;
    float coverage = 1.0;
#ifdef CUTOUT
    // Only what is cut out has a program with discard in it: a phone's
    // graphics card draws all of what is hidden behind something else when
    // the program could discard, whether it does or not.
    if (alphaMode == 1 && albedo.a < alphaCutoff) discard;
    // Cut out by coverage: the opacity, sharpened to a pixel's width around
    // the cutoff, says how many samples the pixel covers.
    if (alphaMode == 3) {
        float a = albedo.a;
        if (hasBaseTexture == 1) {
            // Far away the texture is read from a smaller mipmap, whose
            // opacity is averaged down with the clear around it: a railing
            // would fade out. A quarter more for each level down keeps it.
            vec2 texels = uv * vec2(textureSize(baseTexture, 0));
            float level = 0.5 * log2(max(dot(dFdx(texels), dFdx(texels)), dot(dFdy(texels), dFdy(texels))));
            a *= 1.0 + max(level, 0.0) * 0.25;
        }
        coverage = clamp((a - alphaCutoff) / max(fwidth(a), 0.0001) + 0.5, 0.0, 1.0);
        if (coverage <= 0.0) discard;
    }
#endif
    if (unlit == 1) {
        fragColor = vec4(finiteLight(albedo.rgb + glow) * alpha, alpha * coverage);
        return;
    }
#ifdef SIMPLE
    // Environment.SimpleLight: the sun, with its shadow, and the light all
    // around, worked out as below, but no lamps, probes or reflections,
    // whose sky a rough surface hardly shows.
    rough = clamp(rough, 0.04, 1.0);
    metal = clamp(metal, 0.0, 1.0);
    vec3 v = normalize(eye - worldPosition);
    vec3 f0 = mix(vec3(0.04), albedo.rgb, metal);
    float sunLit = sunShadowQuick(n);
    if (toonBands > 0.0) sunLit = smoothstep(0.4, 0.6, sunLit);
    sunLit = mix(1.0, sunLit, sunShadowFade());
    vec3 light = shade(n, v, -sunDirection, sunColor * sunLit, albedo.rgb, metal, rough, f0);
    vec3 around = hasEnvironment == 1 ? surrounding(n) : mix(groundColor, skyColor, n.y * 0.5 + 0.5);
#ifdef LIGHTMAPPED
    around = texture(lightmap, lightcoord).rgb;
#endif
    float nv = max(dot(n, v), 0.0);
    vec3 fresnel = f0 + (max(vec3(1.0 - rough), f0) - f0) * pow(1.0 - nv, 5.0);
    light += ((1.0 - fresnel) * (1.0 - metal) * albedo.rgb + fresnel) * around * occlusion + glow;
#else
    rough = clamp(rough, 0.04, 1.0);
    metal = clamp(metal, 0.0, 1.0);
    vec3 v = normalize(eye - worldPosition);
    vec3 f0 = mix(vec3(0.04), albedo.rgb, metal);

    float sunLit = sunShadow(n);
    if (toonBands > 0.0) sunLit = smoothstep(0.4, 0.6, sunLit);
    // Faded after a cartoon's sharp edge, so the shadows thin out over the
    // last meters rather than end in a line.
    sunLit = mix(1.0, sunLit, sunShadowFade());
    vec3 light = shade(n, v, -sunDirection, sunColor * sunLit, albedo.rgb, metal, rough, f0);
    for (int i = 0; i < 8; i++) {
        if (i >= lightCount) break;
        vec3 toLight = lightPositions[i].xyz - worldPosition;
        float distance = length(toLight);
        vec3 l = toLight / max(distance, 1e-4);
        float reach = distance / lightPositions[i].w;
        float fade = clamp(1.0 - reach * reach * reach * reach, 0.0, 1.0);
        float strength = fade * fade / max(distance * distance, 0.01);
        float inner = lightDirections[i].w, outer = lightColors[i].w;
        if (outer > -1.5) {
            float along = dot(-l, lightDirections[i].xyz);
            strength *= smoothstep(outer, inner, along);
        }
        if (hasLampShadows == 1 && strength > 0.0) strength *= lampShadow(i, n, l, distance);
        vec3 lamp = lightColors[i].rgb * strength;
        if (hasCookies == 1 && strength > 0.0) lamp *= cookieAt(i, worldPosition);
        light += shade(n, v, l, lamp, albedo.rgb, metal, rough, f0);
    }

    // The soft light of the sky and the ground, diffuse and reflected, the
    // reflection fading as the surface roughens.
    vec3 r = reflect(-v, n);
    vec3 around;
    vec3 mirrored;
    if (hasEnvironment == 1) {
        around = surrounding(n);
        mirrored = textureLod(environmentMap, panorama(r), rough * environmentLevels).rgb;
    } else {
        around = mix(groundColor, skyColor, n.y * 0.5 + 0.5);
        // A rough surface blurs its reflection into the light all around it.
        mirrored = mix(mix(groundColor, skyColor, smoothstep(-0.2, 0.2, r.y)), around, rough);
    }
#ifndef LIGHTMAPPED
    if (hasProbes == 1) {
        // The light baked in the level's probes in place of the sky's and
        // the ground's, and reflections dimmed where less of the sky reaches.
        vec4 probe = probeLight(worldPosition, n);
        if (probe.a > 0.0) {
            const vec3 luma = vec3(0.2126, 0.7152, 0.0722);
            float open = clamp(dot(probe.rgb, luma) / max(dot(around, luma), 1e-4), 0.0, 1.0);
            mirrored *= mix(1.0, open, probe.a);
            around = mix(around, probe.rgb, probe.a);
        }
    }
#endif
#ifdef LIGHTMAPPED
    // The light baked in Blender in place of the sky's and the ground's:
    // the sky's as much of it as reaches here, and what the sun, the lamps
    // and the sky bounced off everything around. Reflections of the sky
    // dim where less of it reaches, as in a room.
    vec3 baked = texture(lightmap, lightcoord).rgb;
    const vec3 luma = vec3(0.2126, 0.7152, 0.0722);
    mirrored *= clamp(dot(baked, luma) / max(dot(around, luma), 1e-4), 0.0, 1.0);
    around = baked;
#endif
    // Inside a reflection probe's box, the level reflects itself.
    vec4 boxed = reflectionAt(worldPosition, r, rough);
    if (boxed.a > 0.0) mirrored = boxed.rgb;
#ifdef MIRROR
    // A smooth surface reflects what the pass shows, where it can see it,
    // fading out as the surface roughens, since it isn't blurred.
    vec4 onScreen = screenReflection(worldPosition, r, rough);
    mirrored = mix(mirrored, onScreen.rgb, onScreen.a * (1.0 - smoothstep(0.1, MIRROR_ROUGHNESS, rough)));
#endif
    float nv = max(dot(n, v), 0.0);
    vec3 fresnel = f0 + (max(vec3(1.0 - rough), f0) - f0) * pow(1.0 - nv, 5.0);
    vec3 ambient = (1.0 - fresnel) * (1.0 - metal) * albedo.rgb * around + fresnel * mirrored;
    light += ambient * occlusion + glow;
#ifdef WATER
    light = waterLight(light, n, v, fresnel, mirrored);
#endif
#endif

    if (fog.w > 0.0) {
        float distance = length(eye - worldPosition);
        float amount = clamp((distance - fog.w * 0.1) / (fog.w * 0.9), 0.0, 1.0);
        light = mix(light, fog.rgb, amount);
    }
    fragColor = vec4(finiteLight(light) * alpha, alpha * coverage);
}
#endif
`
	// fullscreenVertexShader covers the view with one triangle, its corners
	// worked out from gl_VertexID, for the sky and the composing.
	fullscreenVertexShader = `#version 330
out vec2 texcoord;

void main()
{
    vec2 corner = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));
    texcoord = corner;
    gl_Position = vec4(corner * 2.0 - 1.0, 1.0, 1.0);
}
`
	skyFragmentShader = `#version 330
in vec2 texcoord;
uniform mat4 inverseViewProjection;
uniform vec3 eye;
uniform vec3 skyTop;
uniform vec3 horizon;
uniform vec3 skyBottom;
uniform vec4 fog;
uniform sampler2D environmentMap;
uniform int hasEnvironment;
uniform vec2 environmentTurn;
out vec4 fragColor;

void main()
{
    vec4 far = inverseViewProjection * vec4(texcoord * 2.0 - 1.0, 1.0, 1.0);
    vec3 direction = normalize(far.xyz / far.w - eye);
    vec3 color = direction.y > 0.0
        ? mix(horizon, skyTop, pow(direction.y, 0.6))
        : mix(horizon, skyBottom, pow(-direction.y, 0.4));
    if (hasEnvironment == 1) {
        vec3 d = direction;
        d = vec3(d.x * environmentTurn.x - d.z * environmentTurn.y, d.y, d.x * environmentTurn.y + d.z * environmentTurn.x);
        vec2 uv = vec2(0.5 - atan(d.x, d.z) / 6.2831853, acos(clamp(d.y, -1.0, 1.0)) / 3.14159265);
        color = textureLod(environmentMap, uv, 0.0).rgb;
    }
    if (fog.w > 0.0) color = mix(color, fog.rgb, 1.0 - smoothstep(0.0, 0.25, abs(direction.y)));
    fragColor = vec4(color, 1.0);
}
`
	// composeFragmentShader brings the pass's picture, in linear light that
	// can be brighter than white, back to the screen's sRGB colors with
	// Khronos' PBR Neutral tonemapper, which leaves a color as it is up to
	// 0.76 and softens only what is brighter, so golib.Red lit by the sun is
	// still golib.Red. It gives colors premultiplied by their opacity, to go
	// over the 2D under the pass.
	composeFragmentShader = `#version 330
in vec2 texcoord;
uniform sampler2D picture;
uniform sampler2D glow;
uniform float glowStrength;
uniform float exposure;
uniform vec2 texel;
uniform int smoothEdges;
uniform sampler2D blurred;
uniform int useBlur;
out vec4 fragColor;

vec3 neutral(vec3 color)
{
    const float startCompression = 0.8 - 0.04;
    const float desaturation = 0.15;
    float x = min(color.r, min(color.g, color.b));
    float offset = x < 0.08 ? x - 6.25 * x * x : 0.04;
    color -= offset;
    float peak = max(color.r, max(color.g, color.b));
    if (peak < startCompression) return color;
    const float d = 1.0 - startCompression;
    float newPeak = 1.0 - d * d / (peak + d - startCompression);
    color *= newPeak / peak;
    float g = 1.0 - 1.0 / (desaturation * (peak - newPeak) + 1.0);
    return mix(color, vec3(newPeak), g);
}

// The finished color at uv, glow added, tonemapped, in sRGB, premultiplied
// by its opacity.
vec4 finished(vec2 uv)
{
    vec4 c = useBlur == 1 ? texture(blurred, uv) : texture(picture, uv);
    vec3 light = c.rgb;
    float a = c.a;
    // What isn't a number, from whatever drew it, shows as nothing.
    if (!(light.r + light.g + light.b + a < 1e30)) return vec4(0.0);
    if (glowStrength > 0.0) {
        vec3 g = texture(glow, uv).rgb * glowStrength;
        light += g;
        a = clamp(a + max(g.r, max(g.g, g.b)), 0.0, 1.0);
    }
    if (a <= 0.0) return vec4(0.0);
    vec3 color = neutral(max(light / a * exposure, vec3(0.0)));
    return vec4(pow(color, vec3(1.0 / 2.2)) * a, a);
}

float luma(vec4 c)
{
    return dot(c.rgb, vec3(0.299, 0.587, 0.114));
}

void main()
{
    vec4 middle = finished(texcoord);
    if (smoothEdges == 0) {
        fragColor = middle;
        return;
    }
    // FXAA: where the colors around differ, blend along the edge they make.
    vec4 nw = finished(texcoord + vec2(-1.0, -1.0) * texel);
    vec4 ne = finished(texcoord + vec2(1.0, -1.0) * texel);
    vec4 sw = finished(texcoord + vec2(-1.0, 1.0) * texel);
    vec4 se = finished(texcoord + vec2(1.0, 1.0) * texel);
    float lm = luma(middle), lnw = luma(nw), lne = luma(ne), lsw = luma(sw), lse = luma(se);
    float lowest = min(lm, min(min(lnw, lne), min(lsw, lse)));
    float highest = max(lm, max(max(lnw, lne), max(lsw, lse)));
    if (highest - lowest < max(0.0312, highest * 0.125)) {
        fragColor = middle;
        return;
    }
    vec2 dir = vec2(-((lnw + lne) - (lsw + lse)), (lnw + lsw) - (lne + lse));
    float reduce = max((lnw + lne + lsw + lse) * 0.25 * 0.125, 1.0 / 128.0);
    dir = clamp(dir / (min(abs(dir.x), abs(dir.y)) + reduce), vec2(-8.0), vec2(8.0)) * texel;
    vec4 a = 0.5 * (finished(texcoord + dir * (1.0 / 3.0 - 0.5)) + finished(texcoord + dir * (2.0 / 3.0 - 0.5)));
    vec4 b = a * 0.5 + 0.25 * (finished(texcoord - dir * 0.5) + finished(texcoord + dir * 0.5));
    float lb = luma(b);
    fragColor = (lb < lowest || lb > highest) ? a : b;
}
`
	lineVertexShader = `#version 330
layout(location = 0) in vec3 vertexPosition;
layout(location = 3) in vec4 vertexColor;
uniform mat4 model;
uniform mat4 viewProjection;
out vec4 tint;

void main()
{
    tint = vertexColor;
    gl_Position = viewProjection * model * vec4(vertexPosition, 1.0);
    // A hair nearer the camera, so a line on a surface, such as the grid on
    // the ground or a wireframe over its mesh, isn't half hidden by it.
    gl_Position.z -= 0.0001 * gl_Position.w;
}
`
	lineFragmentShader = `#version 330
in vec4 tint;
uniform vec4 color;
out vec4 fragColor;

void main()
{
    vec4 c = tint * color;
    fragColor = vec4(pow(c.rgb, vec3(2.2)) * c.a, c.a);
}
`
)

// animationShader bends a vertex by its skin's joints and its shape keys,
// for the vertex shaders of animated meshes: the joints' matrices and the
// shape keys' weights of each instance are a block of texels in the pass's
// animation texture, animationStride texels apart, and the shape keys' moves
// are in the mesh's own, two texels for each vertex of each.
const animationShader = `layout(location = 9) in vec4 vertexJoints;
layout(location = 10) in vec4 vertexWeights;
uniform highp sampler2D animation;
uniform highp sampler2D morphTargets;
uniform int animationBase;
uniform int animationStride;
uniform int jointCount;
uniform int morphCount;
uniform int morphVertices;

vec4 animationTexel(int k)
{
    return texelFetch(animation, ivec2(k % DATA_WIDTH, k / DATA_WIDTH), 0);
}

vec4 morphTexel(int k)
{
    return texelFetch(morphTargets, ivec2(k % DATA_WIDTH, k / DATA_WIDTH), 0);
}

mat4 jointMatrix(int block, float joint)
{
    int k = block + int(joint) * 4;
    return mat4(animationTexel(k), animationTexel(k + 1), animationTexel(k + 2), animationTexel(k + 3));
}

void animate(inout vec3 position, inout vec3 n)
{
    int block = animationBase + gl_InstanceID * animationStride;
    if (morphCount > 0) {
        int weights = block + jointCount * 4;
        for (int t = 0; t < morphCount; t++) {
            float w = animationTexel(weights + t / 4)[t % 4];
            if (w != 0.0) {
                int k = (t * morphVertices + gl_VertexID) * 2;
                position += w * morphTexel(k).xyz;
                n += w * morphTexel(k + 1).xyz;
            }
        }
    }
    if (jointCount > 0) {
        mat4 skin = vertexWeights.x * jointMatrix(block, vertexJoints.x)
            + vertexWeights.y * jointMatrix(block, vertexJoints.y)
            + vertexWeights.z * jointMatrix(block, vertexJoints.z)
            + vertexWeights.w * jointMatrix(block, vertexJoints.w);
        position = (skin * vec4(position, 1.0)).xyz;
        n = mat3(skin) * n;
    }
}
`

// litFragment fills in the sizes the lit fragment shader reads its probes
// with.
func litFragment(fragment string) string {
	fragment = strings.ReplaceAll(fragment, "DATA_WIDTH", strconv.Itoa(device.DataTextureWidth))
	fragment = strings.ReplaceAll(fragment, "LAMP_TILE", strconv.Itoa(lampTile)+".0")
	fragment = strings.ReplaceAll(fragment, "LAMP_ACROSS", strconv.Itoa(lampTilesAcross)+".0")
	fragment = strings.ReplaceAll(fragment, "LAMP_NEAR", strconv.FormatFloat(lampShadowNear, 'f', 2, 32))
	fragment = strings.ReplaceAll(fragment, "MIRROR_ROUGHNESS", strconv.FormatFloat(mirrorRoughness, 'f', 2, 32))
	return strings.ReplaceAll(fragment, "PROBE_TEXELS", strconv.Itoa(probeTexels))
}

// animated3D returns a vertex shader made to bend what it draws by bones and
// shape keys.
func animated3D(vertex string) string {
	code := strings.ReplaceAll(animationShader, "DATA_WIDTH", strconv.Itoa(device.DataTextureWidth))
	vertex = strings.Replace(vertex, "// ANIMATION", code, 1)
	return strings.Replace(vertex, "#version 330\n", "#version 330\n#define ANIMATED\n", 1)
}

// The texture units of the animation texture and of a mesh's shape keys,
// past the ones the materials, the shadows and the HDRI use, and the one
// the backends make textures on.
const (
	animationUnit = 8
	morphUnit     = 9
)

// litProgram is the program meshes are drawn with, and where its uniforms
// sit.
type litProgram struct {
	program                                     device.Program
	viewProjection, eye                         int32
	baseColor, baseTexture, hasBaseTexture      int32
	emissive, emissiveTexture, hasEmissive      int32
	metallic, roughness                         int32
	metalRoughTexture, hasMetalRoughTexture     int32
	normalTexture, hasNormalTexture             int32
	normalScale                                 int32
	occlusionTexture, hasOcclusionTexture       int32
	occlusionStrength                           int32
	alphaMode, alphaCutoff, unlit               int32
	tiling, time                                int32
	sunDirection, sunColor, skyColor, ground    int32
	fog, lightCount                             int32
	lightPositions, lightColors, lightDirection int32
	shadowMap, hasShadows                       int32
	environmentMap, hasEnvironment              int32
	environmentLevels, irradiance               int32
	environmentTurn                             int32
	shadowMatrices                              [shadowCascades]int32
	shadowSplits, shadowTexels, viewForward     int32
	lightmap                                    int32
	hasProbes, probes, probeGrid, probeSize     int32
	reflectionCount, levelFromWorld             int32
	reflectionCenters, reflectionLows           int32
	reflectionHighs                             int32
	reflections                                 [maxReflections]int32
	shadowRows, hasLampShadows                  int32
	toonBands                                   int32
	lampShadows, spotShadowViews                int32
	colorCopy, depthCopy                        int32
	inverseViewProjection, viewSize             int32
	waterColor, waterClarity                    int32
	waterWaves, waterFoam                       int32
	haze, hazeHeight, hazeReach                 int32
	hazeNoise, hazeNoiseSize                    int32
	cookies, hasCookies                         int32
	lightCookies, lightExtras                   int32
	materialValues                              int32
	bending                                     bendingUniforms
}

// bendingUniforms are where an animated program's uniforms sit.
type bendingUniforms struct {
	animation, morphTargets        int32
	animationBase, animationStride int32
	jointCount, morphCount         int32
	morphVertices                  int32
}

func locateBending(program device.Program) bendingUniforms {
	at := func(name string) int32 { return device.UniformLocation(program, name) }
	return bendingUniforms{
		animation: at("animation"), morphTargets: at("morphTargets"),
		animationBase: at("animationBase"), animationStride: at("animationStride"),
		jointCount: at("jointCount"), morphCount: at("morphCount"), morphVertices: at("morphVertices"),
	}
}

// set gives an animated program what a group of instances is bent by.
func (b bendingUniforms) set(g groupAnimation) {
	device.SetUniformInt(b.animation, animationUnit)
	device.SetUniformInt(b.morphTargets, morphUnit)
	device.SetUniformInt(b.animationBase, int32(g.base))
	device.SetUniformInt(b.animationStride, int32(g.stride))
	device.SetUniformInt(b.jointCount, int32(g.joints))
	device.SetUniformInt(b.morphCount, int32(g.morphs))
	device.SetUniformInt(b.morphVertices, int32(g.vertices))
	if g.morphs > 0 {
		device.BindDataTexture(morphUnit, g.morphTexture)
	}
}

// groupAnimation is how the instances of one draw are bent: where their
// blocks start in the animation texture, how many texels each takes, and
// what they hold. The zero one isn't bent.
type groupAnimation struct {
	base, stride   int // in texels
	joints, morphs int
	vertices       int
	morphTexture   device.DataTexture
}

// groupAnimationOf returns the bending of a draw whose first instance is
// item, its blocks starting at texel base.
func groupAnimationOf(item *item3D, base int) groupAnimation {
	a := item.anim
	if a.floats == 0 {
		return groupAnimation{}
	}
	return groupAnimation{
		base: base, stride: a.floats / 4, joints: a.joints, morphs: a.morphs,
		vertices: a.vertices, morphTexture: a.morphTexture,
	}
}

// lineProgram is the program lines and wireframes are drawn with.
type lineProgram struct {
	program                      device.Program
	model, viewProjection, color int32
}

// skyProgram draws the sky behind everything.
type skyProgram struct {
	program                         device.Program
	inverseViewProjection, eye      int32
	skyTop, horizon, skyBottom, fog int32
	environmentMap, hasEnvironment  int32
	environmentTurn                 int32
}

// composeProgram puts a pass over the 2D.
type composeProgram struct {
	program            device.Program
	picture, exposure  int32
	glow, glowStrength int32
	texel, smoothEdges int32
	blurred, useBlur   int32
}

// state3D is what every 3D pass draws with: made when the first one ends,
// and freed with the window.
type state3D struct {
	loaded    bool
	lit       litProgram
	lines     lineProgram
	sky       skyProgram
	compose   composeProgram
	shadow    shadowProgram
	shadowMap device.ShadowMap
	bloomDown bloomProgram
	bloomUp   bloomProgram
	bloom     bloomChain
	blurDown  blurProgram
	blurUp    blurProgram
	blur      blurChain
	surfaces  map[programKind]*litProgram // programs with a game's own surface, bending or a lightmap, nil for one that didn't compile
	lineMesh  device.Mesh
	instances []float32 // the instances of the draw being built

	lampInstances []float32     // the instances a lamp's shadow tile sees, for the tile being drawn
	lampGroups    []shadowGroup // their groups

	shadows        map[shadowKind]*shadowProgram // the shadow programs that bend or cut out, once a pass needs them, nil for one that didn't compile
	decals         *decalProgram                 // the program that presses decals, once a pass has one
	outline        *outlineProgram               // the programs that draw outlines, once a pass has one
	outlineBent    *outlineProgram
	hazeBlender    *hazeBlendProgram // the program that lays haze over the pass, once a pass has haze
	hazeTarget     device.WorkTarget // the picture haze is walked into
	cookieTarget   device.WorkTarget // the pictures spotlights shine through
	cookieMaker    *cookieProgram
	cookiePictures [maxCookies]*Texture // what is in cookieTarget
	animation      []float32            // the animated items' blocks, as the animation texture gets them
	animationData  device.DataTexture   // the animation texture
	resolution     float32              // the pass being drawn's share of the screen's pixels across
}

// programKind says which lit program a draw needs: with a game's own
// surface, bending what it draws by bones and shape keys, lit by a
// lightmap, cut out of its texture.
type programKind struct {
	surface     string
	animated    bool
	lightmapped bool
	water       bool
	haze        bool
	mirror      bool // reflecting the pass's copy, for a smooth surface
	simple      bool // Environment.SimpleLight
	cutout      bool // alphaMask or alphaCoverage: the only ones that discard
	oneSlice    bool // the sun's shadows are in one slice
}

// mirrorRoughness is the roughness below which a surface reflects what the
// pass shows, fading out towards it.
const mirrorRoughness = 0.35

var renderer3D state3D

func compile3D(name, vertex, fragment string) (device.Program, error) {
	program, err := device.NewProgram(vertex, fragment)
	if err != nil {
		return program, fmt.Errorf("golib: the 3D's %s shader doesn't compile on this graphics card: %w", name, err)
	}
	return program, nil
}

// load makes the 3D's programs, the first time a 3D pass ends.
func (r *state3D) load() error {
	if r.loaded {
		return nil
	}
	var made []device.Program
	build := func(name, vertex, fragment string) (device.Program, error) {
		p, err := compile3D(name, vertex, fragment)
		if err != nil {
			for _, m := range made {
				device.UnloadProgram(m)
			}
			return p, err
		}
		made = append(made, p)
		return p, nil
	}
	lit, err := build("lit", litVertexShader, litFragment(litFragmentShader))
	if err != nil {
		return err
	}
	lines, err := build("line", lineVertexShader, lineFragmentShader)
	if err != nil {
		return err
	}
	sky, err := build("sky", fullscreenVertexShader, skyFragmentShader)
	if err != nil {
		return err
	}
	compose, err := build("compose", fullscreenVertexShader, composeFragmentShader)
	if err != nil {
		return err
	}
	shadow, err := build("shadow", shadowVertexShader, shadowFragmentShader)
	if err != nil {
		return err
	}
	bloomDown, err := build("bloom", fullscreenVertexShader, bloomDownShader)
	if err != nil {
		return err
	}
	bloomUp, err := build("bloom", fullscreenVertexShader, bloomUpShader)
	if err != nil {
		return err
	}
	blurDown, err := build("blur", fullscreenVertexShader, blurDownShader)
	if err != nil {
		return err
	}
	blurUp, err := build("blur", fullscreenVertexShader, blurUpShader)
	if err != nil {
		return err
	}
	at := func(p device.Program, name string) int32 { return device.UniformLocation(p, name) }
	r.lit = locateLit(lit)
	r.lines = lineProgram{program: lines, model: at(lines, "model"), viewProjection: at(lines, "viewProjection"), color: at(lines, "color")}
	r.sky = skyProgram{
		program: sky, inverseViewProjection: at(sky, "inverseViewProjection"), eye: at(sky, "eye"),
		skyTop: at(sky, "skyTop"), horizon: at(sky, "horizon"), skyBottom: at(sky, "skyBottom"), fog: at(sky, "fog"),
	}
	r.compose = composeProgram{
		program: compose, picture: at(compose, "picture"), exposure: at(compose, "exposure"),
		glow: at(compose, "glow"), glowStrength: at(compose, "glowStrength"),
		texel: at(compose, "texel"), smoothEdges: at(compose, "smoothEdges"),
		blurred: at(compose, "blurred"), useBlur: at(compose, "useBlur"),
	}
	r.blurDown = blurProgram{program: blurDown, source: at(blurDown, "source"), texel: at(blurDown, "texel")}
	r.blurUp = blurProgram{program: blurUp, source: at(blurUp, "source"), texel: at(blurUp, "texel")}
	r.bloomDown = bloomProgram{program: bloomDown, source: at(bloomDown, "source"), texel: at(bloomDown, "texel"), first: at(bloomDown, "first")}
	r.bloomUp = bloomProgram{program: bloomUp, source: at(bloomUp, "source"), texel: at(bloomUp, "texel")}
	r.shadow = locateShadow(shadow)
	r.sky.environmentMap, r.sky.hasEnvironment = at(sky, "environmentMap"), at(sky, "hasEnvironment")
	r.sky.environmentTurn = at(sky, "environmentTurn")
	r.loaded = true
	return nil
}

// water says whether p is the water program: only it reads the pass's
// copy.
func (p *litProgram) water() bool { return p != nil && p.waterColor >= 0 }

// locateLit finds where the lit shader's uniforms sit in program, the
// plain one or one with a game's own surface, bending what it draws or not.
func locateLit(program device.Program) litProgram {
	at := func(name string) int32 { return device.UniformLocation(program, name) }
	p := litProgram{
		program: program, viewProjection: at("viewProjection"), eye: at("eye"),
		baseColor: at("baseColor"), baseTexture: at("baseTexture"), hasBaseTexture: at("hasBaseTexture"),
		emissive: at("emissive"), emissiveTexture: at("emissiveTexture"), hasEmissive: at("hasEmissiveTexture"),
		metallic: at("metallic"), roughness: at("roughness"),
		metalRoughTexture: at("metalRoughTexture"), hasMetalRoughTexture: at("hasMetalRoughTexture"),
		normalTexture: at("normalTexture"), hasNormalTexture: at("hasNormalTexture"), normalScale: at("normalScale"),
		occlusionTexture: at("occlusionTexture"), hasOcclusionTexture: at("hasOcclusionTexture"),
		occlusionStrength: at("occlusionStrength"),
		alphaMode:         at("alphaMode"), alphaCutoff: at("alphaCutoff"), unlit: at("unlit"),
		tiling: at("tiling"), time: at("time"),
		sunDirection: at("sunDirection"), sunColor: at("sunColor"), skyColor: at("skyColor"), ground: at("groundColor"),
		fog: at("fog"), lightCount: at("lightCount"),
		lightPositions: at("lightPositions"), lightColors: at("lightColors"), lightDirection: at("lightDirections"),
		shadowMap: at("shadowMap"), hasShadows: at("hasShadows"),
		environmentMap: at("environmentMap"), hasEnvironment: at("hasEnvironment"),
		environmentLevels: at("environmentLevels"), irradiance: at("irradiance"), environmentTurn: at("environmentTurn"),
		shadowSplits: at("shadowSplits"), shadowTexels: at("shadowTexels"), viewForward: at("viewForward"),
		lightmap:  at("lightmap"),
		hasProbes: at("hasProbes"), probes: at("probes"), probeGrid: at("probeGrid"), probeSize: at("probeSize"),
		reflectionCount: at("reflectionCount"), levelFromWorld: at("levelFromWorld"),
		shadowRows: at("shadowRows"), hasLampShadows: at("hasLampShadows"),
		toonBands:   at("toonBands"),
		lampShadows: at("lampShadows"), spotShadowViews: at("spotShadowViews"),
		colorCopy: at("colorCopy"), depthCopy: at("depthCopy"),
		inverseViewProjection: at("inverseViewProjection"), viewSize: at("viewSize"),
		waterColor: at("waterColor"), waterClarity: at("waterClarity"),
		waterWaves: at("waterWaves"), waterFoam: at("waterFoam"),
		haze: at("haze"), hazeHeight: at("hazeHeight"), hazeReach: at("hazeReach"),
		hazeNoise: at("hazeNoise"), hazeNoiseSize: at("hazeNoiseSize"),
		cookies: at("cookies"), hasCookies: at("hasCookies"),
		lightCookies: at("lightCookies"), lightExtras: at("lightExtras"),
		materialValues:    at("materialValues"),
		reflectionCenters: at("reflectionCenters"), reflectionLows: at("reflectionLows"), reflectionHighs: at("reflectionHighs"),
	}
	for k := range maxReflections {
		p.reflections[k] = at(fmt.Sprintf("reflection%d", k))
	}
	for k := range shadowCascades {
		p.shadowMatrices[k] = at(fmt.Sprintf("shadowMatrix%d", k))
	}
	p.bending = locateBending(program) // all -1 in a program that doesn't bend
	return p
}

// surfaceProgram returns the lit program for a material: the plain one, or,
// for one with a shader of the game's own, that shader's, compiled the first
// time a material uses it, one that bends what it draws for animated
// meshes, one lit by a lightmap, and one that cuts out. A shader that
// doesn't compile is reported, and the material drawn with the plain
// program, or the plain one that cuts out.
func (r *state3D) surfaceProgram(m *material3D, kind programKind) *litProgram {
	kind.surface = m.surface
	animated, lightmapped, water := kind.animated, kind.lightmapped, kind.water
	if kind == (programKind{}) {
		return &r.lit
	}
	plain := func() *litProgram {
		if cut := (programKind{cutout: true}); kind.cutout && kind != cut {
			return r.surfaceProgram(&material3D{}, cut)
		}
		return &r.lit
	}
	if p, ok := r.surfaces[kind]; ok {
		if p == nil {
			return plain()
		}
		return p
	}
	vertex, fragment := litVertexShader, litFragment(litFragmentShader)
	if animated {
		vertex = animated3D(vertex)
	}
	if m.surface != "" {
		fragment = strings.Replace(fragment, "// SURFACE", m.surface, 1)
		fragment = strings.Replace(fragment, "#version 330\n", "#version 330\n#define CUSTOM_SURFACE\n", 1)
		vertex = strings.Replace(vertex, "#version 330\n", "#version 330\n#define CUSTOM_SURFACE\n", 1)
	}
	if lightmapped {
		vertex = strings.Replace(vertex, "#version 330\n", "#version 330\n#define LIGHTMAPPED\n", 1)
		fragment = strings.Replace(fragment, "#version 330\n", "#version 330\n#define LIGHTMAPPED\n", 1)
	}
	if water {
		fragment = strings.Replace(fragment, "#version 330\n", "#version 330\n#define WATER\n", 1)
	}
	if kind.mirror {
		fragment = strings.Replace(fragment, "#version 330\n", "#version 330\n#define MIRROR\n", 1)
	}
	if kind.simple {
		fragment = strings.Replace(fragment, "#version 330\n", "#version 330\n#define SIMPLE\n", 1)
	}
	if kind.cutout {
		fragment = strings.Replace(fragment, "#version 330\n", "#version 330\n#define CUTOUT\n", 1)
	}
	if kind.oneSlice {
		fragment = strings.Replace(fragment, "#version 330\n", "#version 330\n#define ONE_SLICE\n", 1)
	}
	program, err := device.NewProgram(vertex, fragment)
	if r.surfaces == nil {
		r.surfaces = map[programKind]*litProgram{}
	}
	if err != nil {
		if m.surface != "" {
			reportError(fmt.Errorf("golib: a Material's Shader doesn't compile: %w", err))
		} else {
			reportError(fmt.Errorf("golib: the 3D's animated, lightmapped, water or reflecting shader doesn't compile on this graphics card: %w", err))
		}
		r.surfaces[kind] = nil
		return plain()
	}
	p := locateLit(program)
	r.surfaces[kind] = &p
	return &p
}

// unload frees the programs and the lines' mesh. The window must still be
// open.
func (r *state3D) unload() {
	if !r.loaded {
		return
	}
	for _, p := range []device.Program{r.lit.program, r.lines.program, r.sky.program, r.compose.program, r.shadow.program, r.bloomDown.program, r.bloomUp.program, r.blurDown.program, r.blurUp.program} {
		device.UnloadProgram(p)
	}
	for _, p := range r.surfaces {
		if p != nil {
			device.UnloadProgram(p.program)
		}
	}
	for _, p := range r.shadows {
		if p != nil {
			device.UnloadProgram(p.program)
		}
	}
	if r.decals != nil && r.decals.program.ID != 0 {
		device.UnloadProgram(r.decals.program)
	}
	for _, o := range []*outlineProgram{r.outline, r.outlineBent} {
		if o != nil && o.program.ID != 0 {
			device.UnloadProgram(o.program)
		}
	}
	if r.hazeBlender != nil && r.hazeBlender.program.ID != 0 {
		device.UnloadProgram(r.hazeBlender.program)
	}
	device.UnloadWorkTarget(r.hazeTarget)
	r.unloadCookies()
	device.UnloadDataTexture(r.animationData)
	r.unloadBloom()
	r.unloadBlur()
	device.UnloadShadowMap(r.shadowMap)
	device.UnloadMesh(r.lineMesh)
	*r = state3D{}
}

// shadowUnit is the texture unit the sun's shadow map is bound to, past the
// five a material uses, and environmentUnit the HDRI's.
const (
	shadowUnit      = 5
	environmentUnit = 6
	lightmapUnit    = 10 // past the animation's and the shape keys'
	probesUnit      = 11
	reflectionUnit  = 12 // and the three after it
	cookieUnit      = 18 // past the pass's copy

	// maxReflections is how many reflection probes a pass uses: the nearest
	// to the camera.
	maxReflections = 4
)

// colorFloats returns c as four numbers from 0 to 1, as it is: sRGB.
func colorFloats(c Color) [4]float32 {
	return [4]float32{float32(c.R) / 255, float32(c.G) / 255, float32(c.B) / 255, float32(c.A) / 255}
}

// frustum is the six planes around what a camera sees, each as a normal
// pointing inwards and a distance: a point p is inside a plane when
// normal.Dot(p) + distance >= 0.
type frustum [6]struct {
	normal   Vector3
	distance float32
}

// frustumOf takes the planes out of a view-projection matrix.
func frustumOf(m matrix) frustum {
	row := func(i int) [4]float32 { return [4]float32{m[i], m[4+i], m[8+i], m[12+i]} }
	r0, r1, r2, r3 := row(0), row(1), row(2), row(3)
	var f frustum
	for i, p := range [6][4]float32{
		{r3[0] + r0[0], r3[1] + r0[1], r3[2] + r0[2], r3[3] + r0[3]},
		{r3[0] - r0[0], r3[1] - r0[1], r3[2] - r0[2], r3[3] - r0[3]},
		{r3[0] + r1[0], r3[1] + r1[1], r3[2] + r1[2], r3[3] + r1[3]},
		{r3[0] - r1[0], r3[1] - r1[1], r3[2] - r1[2], r3[3] - r1[3]},
		{r3[0] + r2[0], r3[1] + r2[1], r3[2] + r2[2], r3[3] + r2[3]},
		{r3[0] - r2[0], r3[1] - r2[1], r3[2] - r2[2], r3[3] - r2[3]},
	} {
		normal := Vector3{X: p[0], Y: p[1], Z: p[2]}
		length := normal.Length()
		if length > 0 {
			f[i].normal, f[i].distance = normal.Scale(1/length), p[3]/length
		}
	}
	return f
}

// sees says whether any of the sphere at center, radius across, is inside.
func (f *frustum) sees(center Vector3, radius float32) bool {
	for _, p := range f {
		if p.normal.Dot(center)+p.distance < -radius {
			return false
		}
	}
	return true
}

// vec3 returns v as the first three of four uniform values.
func vec3(v Vector3) [4]float32 {
	return [4]float32{v.X, v.Y, v.Z}
}

// draw draws a pass.
func (r *state3D) draw(pass *pass3D) {
	view, projection := pass.camera.matrices()
	viewProjectionMatrix := projection.mul(view)
	viewProjection := [16]float32(viewProjectionMatrix)
	sight := frustumOf(viewProjectionMatrix)
	eye, _ := pass.camera.view()
	env := pass.environment.uniforms()
	lights := lightsFor(pass.lights, eye)
	// At a lower Resolution the pass is drawn smaller, and End3D enlarges it.
	if env.resolution < 1 {
		pass.width = max(1, int(float32(pass.width)*env.resolution+0.5))
		pass.height = max(1, int(float32(pass.height)*env.resolution+0.5))
	}
	r.resolution = env.resolution

	// What is solid, grouped by mesh and material in the order first drawn,
	// so every copy of a mesh is one draw; what is see-through, one by one.
	type groupKey struct {
		mesh     uint32
		material *material3D
		floats   int // an animated item's block: items bent alike go together
		lightmap *texture3D
	}
	type group struct {
		gpu      device.Mesh
		material *material3D
		lightmap *texture3D
		items    []int
	}
	var groups []group
	byKey := map[groupKey]int{}
	var wires, seeThrough []int
	for i := range pass.items {
		item := &pass.items[i]
		if !sight.sees(item.center, item.radius) {
			continue
		}
		switch {
		case item.wire != nil:
			wires = append(wires, i)
		case item.material.alpha == alphaBlend || item.tint.A < 255:
			seeThrough = append(seeThrough, i)
		default:
			key := groupKey{item.gpu.ID, item.material, item.anim.floats, item.lightmap}
			at, ok := byKey[key]
			if !ok {
				at = len(groups)
				byKey[key] = at
				groups = append(groups, group{gpu: item.gpu, material: item.material, lightmap: item.lightmap})
			}
			groups[at].items = append(groups[at].items, i)
		}
	}

	distance := func(i int) float32 { return pass.items[i].center.Distance(eye) }
	slices.SortStableFunc(seeThrough, func(a, b int) int {
		return cmp.Compare(distance(b), distance(a)) // farthest first
	})

	device.Begin3D(pass.width, pass.height, env.samples)

	// Each group's instances, built once for the shadows and the picture,
	// and the blocks of the animated ones, each draw's together, for the
	// animation texture.
	r.animation = r.animation[:0]
	built := make([]shadowGroup, len(groups))
	for k, g := range groups {
		var data, spheres []float32
		bending := groupAnimationOf(&pass.items[g.items[0]], len(r.animation)/4)
		for _, i := range g.items {
			item := &pass.items[i]
			tint := colorFloats(item.tint)
			data = append(data, item.model[:]...)
			data = append(data, tint[:]...)
			spheres = append(spheres, item.center.X, item.center.Y, item.center.Z, item.radius)
			r.animation = append(r.animation, pass.animation[item.anim.at:item.anim.at+item.anim.floats]...)
		}
		built[k] = shadowGroup{gpu: g.gpu, material: g.material, instances: data, spheres: spheres, animation: bending, lightmap: g.lightmap}
	}
	seeThroughBending := make([]groupAnimation, len(seeThrough))
	for k, i := range seeThrough {
		item := &pass.items[i]
		seeThroughBending[k] = groupAnimationOf(item, len(r.animation)/4)
		r.animation = append(r.animation, pass.animation[item.anim.at:item.anim.at+item.anim.floats]...)
	}
	if len(r.animation) > 0 {
		if r.animationData.ID == 0 {
			r.animationData = device.NewDataTexture(r.animation)
		} else {
			device.UpdateDataTexture(&r.animationData, r.animation)
		}
		device.BindDataTexture(animationUnit, r.animationData)
	}
	shadows := env.shadows && len(built) > 0
	lamps := lampShadowsFor(lights.chosen)
	lampShadowing := lamps.count > 0 && len(built) > 0
	rows := 1
	if shadows || lampShadowing {
		rows = r.shadowMapFor(lampShadowing)
	}
	var sunViews cascades
	if shadows {
		sunViews = cascadesFor(pass.camera, env.sunDirection, env.shadowDistance, env.shadowSlices)
		r.drawShadows(&sunViews, built)
	}
	if lampShadowing {
		r.drawLampShadows(&lamps, built, !shadows)
	}
	lightExtras, hasCookies := r.cookiesFor(lights.chosen, lights.cookies)
	if hasCookies {
		device.BindWorkTarget(cookieUnit, r.cookieTarget)
	}

	// The HDRI, when there is one, lights the pass in place of Sky and
	// Ground.
	var environment device.Texture3D
	if env.hdri != nil {
		texture, err := env.hdri.upload()
		if err != nil {
			reportError(err)
		}
		environment = texture
	}
	hasEnvironment := environment.ID != 0
	if hasEnvironment {
		device.BindTexture3D(environmentUnit, environment)
	}
	if shadows || lampShadowing {
		device.BindShadowMap(shadowUnit, r.shadowMap)
	}
	// A level's light probes light what has no lightmap, and its
	// reflection probes are reflected inside their boxes.
	var probeGrid, levelFromWorld [16]float32
	hasProbes := pass.probes != nil && pass.probes.hasGrid()
	if hasProbes {
		device.BindDataTexture(probesUnit, pass.probes.upload())
		probeGrid = [16]float32(pass.probes.fromWorld(pass.probesPlace))
	}
	var reflections []reflectionProbe
	var reflectionCenters, reflectionLows, reflectionHighs []float32
	if pass.probes != nil && len(pass.probes.reflections) > 0 {
		levelFromWorld = [16]float32(pass.probesPlace.inverse())
		reflections = nearestReflections(pass.probes.reflections, pass.probesPlace.inverse().transformPoint(eye))
		for k, r := range reflections {
			texture, err := r.hdri.upload()
			if err != nil {
				reportError(err)
			}
			device.BindTexture3D(reflectionUnit+k, texture)
			reflectionCenters = append(reflectionCenters, r.position.X, r.position.Y, r.position.Z, float32(len(r.hdri.levels)-1))
			reflectionLows = append(reflectionLows, r.lo.X, r.lo.Y, r.lo.Z, 0)
			reflectionHighs = append(reflectionHighs, r.hi.X, r.hi.Y, r.hi.Z, 0)
		}
	}
	var irradiance []float32
	if hasEnvironment {
		for _, c := range env.hdri.irradiance {
			irradiance = append(irradiance, c[:]...)
		}
	}
	// What every lit program reads the same this pass, given to each the
	// first time the pass uses it.
	framed := map[*litProgram]bool{}
	frame := func(lit *litProgram) {
		device.UseProgram(lit.program)
		if framed[lit] {
			return
		}
		framed[lit] = true
		device.SetUniformMatrix(lit.viewProjection, &viewProjection)
		device.SetUniform(lit.eye, 3, vec3(eye))
		device.SetUniform(lit.time, 1, [4]float32{pass.time})
		device.SetUniform(lit.sunDirection, 3, vec3(env.sunDirection))
		device.SetUniform(lit.sunColor, 3, env.sun)
		device.SetUniform(lit.skyColor, 3, env.sky)
		device.SetUniform(lit.ground, 3, env.ground)
		device.SetUniform(lit.fog, 4, env.fog)
		device.SetUniformInt(lit.lightCount, lights.count)
		if lights.count > 0 {
			device.SetUniformVec4s(lit.lightPositions, lights.positions)
			device.SetUniformVec4s(lit.lightColors, lights.colors)
			device.SetUniformVec4s(lit.lightDirection, lights.directions)
		}
		device.SetUniformInt(lit.cookies, cookieUnit)
		device.SetUniformInt(lit.hasCookies, boolInt(hasCookies))
		if lights.count > 0 {
			device.SetUniformVec4s(lit.lightCookies, lights.cookies)
			device.SetUniformVec4s(lit.lightExtras, lightExtras)
		}
		for unit, at := range []int32{lit.baseTexture, lit.emissiveTexture, lit.metalRoughTexture, lit.normalTexture, lit.occlusionTexture} {
			device.SetUniformInt(at, int32(unit))
		}
		// The shadow and environment samplers keep units of their own
		// even when unused: two kinds of sampler on one unit stop the draw.
		device.SetUniformInt(lit.environmentMap, environmentUnit)
		device.SetUniformInt(lit.hasEnvironment, boolInt(hasEnvironment))
		if hasEnvironment {
			device.SetUniform(lit.environmentLevels, 1, [4]float32{float32(len(env.hdri.levels) - 1)})
			device.SetUniformVec4s(lit.irradiance, irradiance)
			device.SetUniform(lit.environmentTurn, 2, env.hdriTurn)
		}
		device.SetUniformInt(lit.shadowMap, shadowUnit)
		device.SetUniformInt(lit.lightmap, lightmapUnit)
		device.SetUniformInt(lit.probes, probesUnit)
		for k := range maxReflections {
			device.SetUniformInt(lit.reflections[k], int32(reflectionUnit+k))
		}
		device.SetUniformInt(lit.reflectionCount, int32(len(reflections)))
		if len(reflections) > 0 {
			device.SetUniformMatrix(lit.levelFromWorld, &levelFromWorld)
			device.SetUniformVec4s(lit.reflectionCenters, reflectionCenters)
			device.SetUniformVec4s(lit.reflectionLows, reflectionLows)
			device.SetUniformVec4s(lit.reflectionHighs, reflectionHighs)
		}
		device.SetUniformInt(lit.hasProbes, boolInt(hasProbes))
		if hasProbes {
			device.SetUniformMatrix(lit.probeGrid, &probeGrid)
			size := pass.probes.size
			device.SetUniform(lit.probeSize, 3, [4]float32{float32(size[0]), float32(size[1]), float32(size[2])})
		}
		device.SetUniformInt(lit.hasShadows, boolInt(shadows))
		device.SetUniformInt(lit.hasLampShadows, boolInt(lampShadowing))
		device.SetUniform(lit.shadowRows, 1, [4]float32{float32(rows)})
		if lampShadowing {
			device.SetUniformVec4s(lit.lampShadows, lamps.uniforms)
			if len(lamps.spots) > 0 {
				device.SetUniformVec4s(lit.spotShadowViews, lamps.spots)
			}
			texels := [4]float32{0, 0, 0, shadowResolution}
			if shadows {
				texels = sunViews.texels
				texels[3] = shadowResolution
			}
			device.SetUniform(lit.shadowTexels, 4, texels)
		}
		if shadows {
			for k := range shadowCascades {
				m := [16]float32(sunViews.viewProjections[k])
				device.SetUniformMatrix(lit.shadowMatrices[k], &m)
			}
			device.SetUniform(lit.shadowSplits, 4, sunViews.splits)
			texels := sunViews.texels
			texels[3] = shadowResolution
			device.SetUniform(lit.shadowTexels, 4, texels)
			device.SetUniform(lit.viewForward, 3, vec3(pass.camera.Forward()))
		}
	}
	var current *material3D
	var currentBent, currentLightmapped, currentWater, currentMirror bool
	var program *litProgram
	var boundLightmap *texture3D
	culling := true
	water := false     // whether use gives the water program
	mirroring := false // whether use gives programs that reflect the pass's copy
	use := func(m *material3D, bent bool, lightmap *texture3D) {
		if lightmap != nil && lightmap != boundLightmap {
			if gpu := lightmap.upload(); gpu.ID != 0 {
				device.BindTexture3D(lightmapUnit, gpu)
				boundLightmap = lightmap
			} else {
				lightmap = nil
			}
		}
		lightmapped := lightmap != nil
		if m == current && bent == currentBent && lightmapped == currentLightmapped && water == currentWater && mirroring == currentMirror {
			return
		}
		current, currentBent, currentLightmapped, currentWater, currentMirror = m, bent, lightmapped, water, mirroring
		kind := programKind{animated: bent, lightmapped: lightmapped, water: water, mirror: mirroring, simple: env.simpleLight && !water,
			cutout: m.alpha == alphaMask, oneSlice: shadows && env.shadowSlices == 1}
		if p := r.surfaceProgram(m, kind); p != program {
			program = p
			frame(p)
		}
		lit := program
		device.SetUniform(lit.baseColor, 4, m.baseColor)
		device.SetUniform(lit.emissive, 3, [4]float32{m.emissive[0], m.emissive[1], m.emissive[2]})
		device.SetUniform(lit.metallic, 1, [4]float32{m.metallic})
		device.SetUniform(lit.roughness, 1, [4]float32{m.roughness})
		device.SetUniform(lit.normalScale, 1, [4]float32{m.normalScale})
		device.SetUniform(lit.occlusionStrength, 1, [4]float32{m.occlusionStrength})
		device.SetUniformInt(lit.alphaMode, int32(m.alpha))
		device.SetUniform(lit.alphaCutoff, 1, [4]float32{m.alphaCutoff})
		device.SetUniformInt(lit.unlit, boolInt(m.unlit))
		device.SetUniform(lit.toonBands, 1, [4]float32{float32(m.toon)})
		device.SetUniform(lit.materialValues, 4, m.values)
		tiling := m.tiling
		if tiling == [2]float32{} {
			tiling = [2]float32{1, 1}
		}
		device.SetUniform(lit.tiling, 2, [4]float32{tiling[0], tiling[1]})
		bind := func(unit int, texture *texture3D, has int32) {
			if gpu := texture.upload(); gpu.ID != 0 {
				device.BindTexture3D(unit, gpu)
				device.SetUniformInt(has, 1)
			} else {
				device.SetUniformInt(has, 0)
			}
		}
		bind(0, m.baseTexture, lit.hasBaseTexture)
		bind(1, m.emissiveTexture, lit.hasEmissive)
		bind(2, m.metalRoughTexture, lit.hasMetalRoughTexture)
		bind(3, m.normalTexture, lit.hasNormalTexture)
		bind(4, m.occlusionTexture, lit.hasOcclusionTexture)
		if m.twoSided == culling {
			culling = !m.twoSided
			device.SetCulling(culling)
		}
	}
	instance := func(item *item3D) {
		r.instances = append(r.instances, item.model[:]...)
		tint := colorFloats(item.tint)
		r.instances = append(r.instances, tint[:]...)
	}
	// What is rough first; then, from a copy of it, what is smooth enough
	// to reflect it.
	smooth := func(m *material3D) bool {
		return env.screenReflections && !m.unlit && m.roughness < mirrorRoughness
	}
	// In a multisampled pass, what is cut out of a texture is smoothed by
	// coverage (alphaCoverage): cover sets it for each solid group.
	covering := false
	cover := func(m *material3D) {
		on := env.samples > 1 && m.alpha == alphaMask
		if on {
			device.SetUniformInt(program.alphaMode, int32(alphaCoverage))
		}
		if on != covering {
			device.SetAlphaToCoverage(on)
			covering = on
		}
	}
	uncover := func() {
		if covering {
			device.SetAlphaToCoverage(false)
			covering = false
			// The uniform may say alphaCoverage: use sets it again.
			current, program = nil, nil
		}
	}
	reflecting := false
	for _, g := range built {
		if smooth(g.material) {
			reflecting = true
			continue
		}
		bent := g.animation.stride > 0
		use(g.material, bent, g.lightmap)
		cover(g.material)
		if bent {
			program.bending.set(g.animation)
		}
		device.DrawMeshInstanced(g.gpu, g.instances)
	}
	uncover()
	if reflecting {
		device.CopyPass()
		device.BindPassCopy(colorCopyUnit, depthCopyUnit)
		inverse := [16]float32(viewProjectionMatrix.inverse())
		mirroring = true
		for _, g := range built {
			if !smooth(g.material) {
				continue
			}
			bent := g.animation.stride > 0
			use(g.material, bent, g.lightmap)
			cover(g.material)
			device.SetUniformInt(program.colorCopy, colorCopyUnit)
			device.SetUniformInt(program.depthCopy, depthCopyUnit)
			device.SetUniformMatrix(program.inverseViewProjection, &inverse)
			device.SetUniform(program.viewSize, 2, [4]float32{float32(pass.width), float32(pass.height)})
			if bent {
				program.bending.set(g.animation)
			}
			device.DrawMeshInstanced(g.gpu, g.instances)
		}
		uncover()
		mirroring = false
		current, program = nil, nil
	}

	// The outlines round what has them.
	for _, g := range built {
		if g.material.outline[3] > 0 {
			r.drawOutlines(built, &viewProjection, pass.width, pass.height, eye, env.fog)
			culling = true
			current, program = nil, nil
			if len(r.animation) > 0 {
				device.BindDataTexture(animationUnit, r.animationData)
			}
			break
		}
	}

	if env.background {
		// Behind everything: drawn at the far plane, only where nothing is.
		if !culling {
			device.SetCulling(true)
			culling = true
		}
		sky := r.sky
		inverse := [16]float32(viewProjectionMatrix.inverse())
		device.UseProgram(sky.program)
		device.SetUniformMatrix(sky.inverseViewProjection, &inverse)
		device.SetUniform(sky.eye, 3, vec3(eye))
		device.SetUniform(sky.skyTop, 3, env.skyTop)
		device.SetUniform(sky.horizon, 3, env.horizon)
		device.SetUniform(sky.skyBottom, 3, env.skyBottom)
		device.SetUniform(sky.fog, 4, env.fog)
		device.SetUniformInt(sky.environmentMap, environmentUnit)
		device.SetUniformInt(sky.hasEnvironment, boolInt(hasEnvironment))
		device.SetUniform(sky.environmentTurn, 2, env.hdriTurn)
		device.SetCulling(false)
		device.DrawFullscreen()
		device.SetCulling(true)
	}

	// Decals pressed onto what is solid, read back from a copy of it.
	if len(pass.decals) > 0 {
		inverse := [16]float32(viewProjectionMatrix.inverse())
		device.CopyPass()
		r.drawDecals(pass, &viewProjection, &inverse)
		culling = true
		current, program = nil, nil
	}

	// Water, over what is under it, read back from a copy of the pass.
	if len(pass.waters) > 0 {
		device.CopyPass()
		device.BindPassCopy(colorCopyUnit, depthCopyUnit)
		inverse := [16]float32(viewProjectionMatrix.inverse())
		plane := waterPlane.upload()
		water = true
		current, program = nil, nil
		for _, w := range pass.waters {
			use(waterMaterial, false, nil)
			if !program.water() {
				break // the water program didn't compile, as reported
			}
			device.SetUniformInt(program.colorCopy, colorCopyUnit)
			device.SetUniformInt(program.depthCopy, depthCopyUnit)
			device.SetUniformMatrix(program.inverseViewProjection, &inverse)
			device.SetUniform(program.viewSize, 2, [4]float32{float32(pass.width), float32(pass.height)})
			device.SetUniform(program.waterColor, 3, w.color)
			device.SetUniform(program.waterClarity, 1, [4]float32{w.clarity})
			device.SetUniform(program.waterWaves, 1, [4]float32{w.waves})
			device.SetUniformInt(program.waterFoam, boolInt(w.foam))
			r.instances = append(r.instances[:0], w.place[:]...)
			r.instances = append(r.instances, 1, 1, 1, 1)
			device.DrawMeshInstanced(plane, r.instances)
		}
		water = false
		current, program = nil, nil
	}

	// Haze over all of it, read back from a copy of the pass.
	if env.haze[3] > 0 {
		p, blend := r.hazeProgram(), r.hazeBlend()
		if p != nil && blend != nil {
			device.CopyPass()
			device.BindPassCopy(colorCopyUnit, depthCopyUnit)
			inverse := [16]float32(viewProjectionMatrix.inverse())
			target := r.hazeTargetFor(pass.width, pass.height)
			device.SetCulling(false)
			device.BeginWork(target, false)
			frame(p)
			device.SetUniformInt(p.depthCopy, depthCopyUnit)
			device.SetUniformMatrix(p.inverseViewProjection, &inverse)
			device.SetUniform(p.viewSize, 2, [4]float32{float32(target.Width), float32(target.Height)})
			device.SetUniform(p.haze, 4, env.haze)
			device.SetUniform(p.hazeHeight, 1, [4]float32{env.hazeHeight})
			drifted := env.hazeDrift.Scale(pass.time)
			device.SetUniform(p.hazeNoise, 4, [4]float32{drifted.X, drifted.Y, drifted.Z, env.hazeNoise})
			device.SetUniform(p.hazeNoiseSize, 1, [4]float32{env.hazeNoiseSize})
			device.SetUniform(p.hazeReach, 1, [4]float32{env.shadowDistance})
			device.DrawFullscreen()
			device.EndWork()

			device.UseProgram(blend.program)
			device.BindWorkTarget(0, target)
			device.SetUniformInt(blend.hazed, 0)
			device.SetUniformInt(blend.colorCopy, colorCopyUnit)
			device.SetUniformInt(blend.depthCopy, depthCopyUnit)
			device.SetUniformMatrix(blend.inverseViewProjection, &inverse)
			device.SetUniform(blend.eye, 3, vec3(eye))
			device.SetUniform(blend.hazeTexel, 2, [4]float32{1 / float32(target.Width), 1 / float32(target.Height)})
			device.SetDepthTest(false)
			device.SetDepthWrite(false)
			device.DrawFullscreen()
			device.SetDepthTest(true)
			device.SetDepthWrite(true)
			device.SetCulling(true)
			culling = true
			current, program = nil, nil
		}
	}

	if len(wires) > 0 || len(pass.lines) > 0 {
		lines := r.lines
		device.UseProgram(lines.program)
		device.SetUniformMatrix(lines.viewProjection, &viewProjection)
		for _, i := range wires {
			item := &pass.items[i]
			model := [16]float32(item.model)
			device.SetUniformMatrix(lines.model, &model)
			device.SetUniform(lines.color, 4, colorFloats(item.tint))
			device.DrawMesh(item.wire.uploadWire())
		}
		if len(pass.lines) > 0 {
			if r.lineMesh.ID == 0 {
				r.lineMesh = device.NewMesh(device.LayoutColored, pass.lines, pass.lineIndices, true)
			} else {
				device.UpdateMesh(&r.lineMesh, pass.lines, pass.lineIndices)
			}
			identity := [16]float32(identityMatrix())
			device.SetUniformMatrix(lines.model, &identity)
			device.SetUniform(lines.color, 4, [4]float32{1, 1, 1, 1})
			device.DrawMesh(r.lineMesh)
		}
	}

	if len(seeThrough) > 0 {
		current, program = nil, nil
		device.SetDepthWrite(false)
		device.SetBlend3D(true)
		for k, i := range seeThrough {
			item := &pass.items[i]
			material := item.material
			if material.alpha != alphaBlend {
				// A solid material drawn see-through by its tint.
				see := *material
				see.alpha = alphaBlend
				material = &see
			}
			bending := seeThroughBending[k]
			use(material, bending.stride > 0, item.lightmap)
			if bending.stride > 0 {
				program.bending.set(bending)
			}
			r.instances = r.instances[:0]
			instance(item)
			if item.material.alpha != alphaBlend {
				// A solid model fading out: its depth first, so that only
				// its front shows, not the faces inside it.
				device.SetColorWrite(false)
				device.SetDepthWrite(true)
				device.DrawMeshInstanced(item.gpu, r.instances)
				device.SetDepthWrite(false)
				device.SetColorWrite(true)
			}
			device.DrawMeshInstanced(item.gpu, r.instances)
		}
		device.SetDepthWrite(true)
		device.SetBlend3D(false)
	}

	// Particles last, over everything, behind what is nearer: those that
	// glow add their light, the rest cover what is behind them.
	if len(pass.particles) > 0 {
		quad := particleQuad.upload()
		device.SetDepthWrite(false)
		for _, d := range pass.particles {
			current, program = nil, nil
			use(d.material, false, nil)
			if d.glow {
				device.SetAdditive3D(true)
			} else {
				device.SetBlend3D(true)
			}
			device.DrawMeshInstanced(quad, d.instances)
		}
		device.SetBlend3D(false)
		device.SetDepthWrite(true)
	}

	// What comes after reads the picture, its samples blended.
	device.ResolvePass()
	width, height := pass.width, pass.height
	if env.bloom > 0 {
		r.glow(width, height, env.lightBloom)
	}
	if env.blur > 0 {
		r.soften(width, height, env.blur)
	}
	compose := r.compose
	device.UseProgram(compose.program)
	device.SetUniformInt(compose.picture, 0)
	device.SetUniformInt(compose.glow, 1)
	device.SetUniform(compose.glowStrength, 1, [4]float32{env.bloom})
	if env.bloom > 0 {
		device.BindWorkTarget(1, r.bloom.levels[0])
	}
	device.SetUniform(compose.exposure, 1, [4]float32{env.exposure})
	device.SetUniform(compose.texel, 2, [4]float32{1 / float32(width), 1 / float32(height)})
	device.SetUniformInt(compose.blurred, 2)
	device.SetUniformInt(compose.useBlur, boolInt(env.blur > 0))
	if env.blur > 0 {
		device.BindWorkTarget(2, r.blur.levels[0])
	}
	// A softened picture has no hard edges to smooth, nor has a
	// multisampled one.
	device.SetUniformInt(compose.smoothEdges, boolInt(smoothEdges3D && env.blur == 0 && env.samples == 1 && !env.noSmoothEdges))
	device.End3D(compose.program)
}

// nearestReflections returns the reflection probes a pass uses, the nearest
// to eye, in the level's space, keeping the smallest box first.
func nearestReflections(all []reflectionProbe, eye Vector3) []reflectionProbe {
	if len(all) <= maxReflections {
		return all
	}
	order := make([]int, len(all))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		return cmp.Compare(all[a].position.Distance(eye), all[b].position.Distance(eye))
	})
	order = order[:maxReflections]
	slices.Sort(order)
	chosen := make([]reflectionProbe, len(order))
	for k, i := range order {
		chosen[k] = all[i]
	}
	return chosen
}

func boolInt(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

// largestScale returns how much m stretches lengths at most, along any of
// its axes: what a bounding sphere's radius grows by.
func (m matrix) largestScale() float32 {
	x := Vector3{X: m[0], Y: m[1], Z: m[2]}.Length()
	y := Vector3{X: m[4], Y: m[5], Z: m[6]}.Length()
	z := Vector3{X: m[8], Y: m[9], Z: m[10]}.Length()
	return float32(math.Max(float64(x), math.Max(float64(y), float64(z))))
}

// upload puts the texture on the graphics card, decoding it first if it
// hasn't been, the first time something with it is drawn. A nil texture, or
// one that didn't decode, gives none.
func (t *texture3D) upload() device.Texture3D {
	if t == nil || t.err != nil {
		return device.Texture3D{}
	}
	if t.gpu.ID == 0 && t.hdr != nil {
		t.gpu = device.NewHDRTexture(t.hdrWidth, t.hdrHeight, [][]uint16{t.hdr}, false)
		loadedTextures.add(t)
	}
	if t.gpu.ID == 0 {
		if t.decoded.Width == 0 {
			if t.decoded, t.err = device.DecodeImage(t.data); t.err != nil {
				return device.Texture3D{}
			}
		}
		t.gpu = device.NewTexture3D(t.decoded, t.options)
		t.decoded = device.DecodedImage{}
		loadedTextures.add(t)
	}
	return t.gpu
}

// unload frees the texture on the graphics card; the file stays, to decode
// it again if a game runs again.
func (t *texture3D) unload() {
	device.UnloadTexture3D(t.gpu)
	t.gpu = device.Texture3D{}
}

// loadedTextures are the 3D textures on the graphics card, for Run to free
// when it ends.
var loadedTextures textureList

type textureList struct {
	textures []*texture3D
}

func (l *textureList) add(t *texture3D) { l.textures = append(l.textures, t) }

func (l *textureList) unloadAll() {
	for _, t := range l.textures {
		t.unload()
	}
	l.textures = nil
}
