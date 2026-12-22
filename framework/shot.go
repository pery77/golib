package golib

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golib/internal/device"
)

// golib shot starts a game with these environment variables set. See
// docs/tooling.md.
const (
	shotDirEnv    = "GOLIB_SHOT_DIR"    // folder to save screenshots in
	shotFramesEnv = "GOLIB_SHOT_FRAMES" // frames to capture, separated by commas, such as "1,60,300"
	shotInputEnv  = "GOLIB_SHOT_INPUT"  // input to play, such as "Enter@1 Right@30-90"; may be empty
	shotSaveEnv   = "GOLIB_SHOT_SAVE"   // a JSON file the game starts with saved, such as a finished level; may be empty
	shotScaleEnv  = "GOLIB_SHOT_SCALE"  // whole number the saved pictures are enlarged by; may be empty
)

// shotMaxScale is the largest --scale golib shot takes. Bigger pictures are
// slow to save and hard to open.
const shotMaxScale = 8

// scriptedGamepadName is the name of gamepad 0 when an input script uses it.
const scriptedGamepadName = "golib shot"

// shotPlan says which frames to capture, where to save them and which input
// to play.
type shotPlan struct {
	dir    string
	frames []int // ascending, no duplicates, each at least 1
	input  inputScript
	scale  int // whole number the saved pictures are enlarged by, at least 1
}

// shotPlanFromEnv reads the screenshot plan from the environment. It returns
// nil and no error for a normal run.
func shotPlanFromEnv(getenv func(string) string) (*shotPlan, error) {
	dir := getenv(shotDirEnv)
	list := getenv(shotFramesEnv)
	script := getenv(shotInputEnv)
	scaleText := getenv(shotScaleEnv)
	// save is read when the program starts, before main (see seedShotSaves);
	// it counts here so that setting it alone says what is missing instead of
	// quietly doing nothing.
	save := getenv(shotSaveEnv)
	if dir == "" && list == "" && script == "" && scaleText == "" && save == "" {
		return nil, nil
	}
	if dir == "" || list == "" {
		return nil, fmt.Errorf("golib.Run: set both %s and %s to take screenshots, or neither (golib shot sets them)", shotDirEnv, shotFramesEnv)
	}
	seen := make(map[int]bool)
	var frames []int
	for _, field := range strings.Split(list, ",") {
		frame, err := strconv.Atoi(strings.TrimSpace(field))
		if err != nil || frame < 1 {
			return nil, fmt.Errorf("golib.Run: invalid %s %q: use frame numbers from 1, separated by commas", shotFramesEnv, list)
		}
		if !seen[frame] {
			seen[frame] = true
			frames = append(frames, frame)
		}
	}
	sort.Ints(frames)
	input, err := parseInputScript(script)
	if err != nil {
		return nil, err
	}
	scale, err := shotScale(scaleText)
	if err != nil {
		return nil, err
	}
	return &shotPlan{dir: dir, frames: frames, input: input, scale: scale}, nil
}

// shotScale reads how much bigger than the screen the saved pictures are:
// 1, its default, saves them at the screen's size.
func shotScale(text string) (int, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 1, nil
	}
	scale, err := strconv.Atoi(text)
	if err != nil || scale < 1 || scale > shotMaxScale {
		return 0, fmt.Errorf("golib.Run: invalid %s %q: use a whole number from 1 to %d", shotScaleEnv, text, shotMaxScale)
	}
	return scale, nil
}

// hold holds a key or a button down from update first to update last, both
// included.
type hold[T comparable] struct {
	of          T
	first, last int
}

// heldAt reports whether holds keep of down in update number update.
func heldAt[T comparable](holds []hold[T], of T, update int) bool {
	for _, h := range holds {
		if h.of == of && h.first <= update && update <= h.last {
			return true
		}
	}
	return false
}

// mouseMove puts the mouse pointer at x, y from update number update on.
type mouseMove struct {
	update int
	x, y   float32
}

// stickMove tilts a stick of gamepad 0 to x, y from update number update on.
type stickMove struct {
	right  bool // the right stick; false for the left one
	update int
	x, y   float32
}

// tiltMove tilts the device to x, y from update number update on.
type tiltMove struct {
	update int
	x, y   float32
}

// wheelTurn turns the mouse wheel by amount notches in update number update.
type wheelTurn struct {
	update int
	amount float32
}

// touchHold is a finger on the touch screen at x, y, from update first to
// update last.
type touchHold struct {
	first, last int
	x, y        float32
}

// inputScript is the input golib shot plays. The script
// "Enter@1 Right@30-90 Mouse@100:640,360 MouseLeft@101 GamepadA@120" holds
// Enter down in update 1, which is one press, holds Right from update 30 to
// update 90, moves the mouse pointer to 640, 360 in update 100, clicks the left
// mouse button in update 101 and presses A on gamepad 0 in update 120. Fingers
// come as "Touch@40:200,600", one tap, or "Touch@40-90:200,600", a finger held,
// and text as "Type@130:LDA\s#1", which Input.TypedText gives update 130.
// "GamepadName@1:DualSense\sWireless\sController" names gamepad 0 from update
// 1 on, connected even before a button is pressed, so prompts for its type and
// long names can be tried; its name is otherwise "golib shot".
type inputScript struct {
	keys           []hold[Key]
	buttons        []hold[MouseButton]
	gamepadButtons []hold[GamepadButton]
	moves          []mouseMove // in update order
	sticks         []stickMove // in update order
	wheel          []wheelTurn
	touches        []touchHold // one finger each, in the script's order
	texts          []typing
	gamepadNames   []typing   // gamepad 0's name from an update on, in update order
	tilts          []tiltMove // in update order
}

// typing is text typed in update number update.
type typing struct {
	update int
	text   string
}

// parseInputScript parses an input script: items separated by spaces. Each is
// Name@update or Name@first-last to hold a key or a button down,
// Mouse@update:x,y to move the mouse pointer, MouseWheel@update:notches to
// turn the wheel, Tilt@update:x,y to tilt the device, as Input.Tilt reads it,
// GamepadLeftStick@update:x,y or GamepadRightStick@update:x,y
// to tilt a stick, Touch@update:x,y or Touch@first-last:x,y to put a finger
// on the touch screen, or Type@update:text to type text, where \s is a space
// and \\ a backslash, since a space ends the item. Names are those of the Key
// constants without the Key prefix, and of the MouseButton and GamepadButton
// constants, in any letter case. Gamepad items act on gamepad 0, and each Touch item is a finger of its
// own, so two that overlap are two fingers at once. An empty script plays no
// input.
func parseInputScript(script string) (inputScript, error) {
	var s inputScript
	for _, item := range strings.Fields(script) {
		name, when, found := strings.Cut(item, "@")
		if !found {
			return inputScript{}, inputScriptError(item, "write Name@update, Name@first-last or Mouse@update:x,y")
		}
		switch {
		case strings.EqualFold(name, "Mouse"):
			update, x, y, ok := parsePointAt(when)
			if !ok {
				return inputScript{}, inputScriptError(item, "Mouse@update:x,y moves the mouse pointer to pixel x, y, such as Mouse@100:640,360")
			}
			s.moves = append(s.moves, mouseMove{update: update, x: x, y: y})
			continue
		case strings.EqualFold(name, "Touch"):
			first, last, x, y, ok := parseTouchAt(when)
			if !ok {
				return inputScript{}, inputScriptError(item, "Touch@update:x,y puts a finger on pixel x, y, and Touch@first-last:x,y holds it there, such as Touch@40-90:200,600")
			}
			s.touches = append(s.touches, touchHold{first: first, last: last, x: x, y: y})
			continue
		case strings.EqualFold(name, "Type"):
			updateText, text, hasColon := strings.Cut(when, ":")
			update, err := strconv.Atoi(updateText)
			if !hasColon || err != nil || update < 1 || text == "" {
				return inputScript{}, inputScriptError(item, `Type@update:text types text in an update, with \s for a space, such as Type@130:LDA\s#1`)
			}
			text = strings.NewReplacer(`\\`, `\`, `\s`, " ").Replace(text)
			s.texts = append(s.texts, typing{update: update, text: text})
			continue
		case strings.EqualFold(name, "GamepadName"):
			updateText, text, hasColon := strings.Cut(when, ":")
			update, err := strconv.Atoi(updateText)
			if !hasColon || err != nil || update < 1 || text == "" {
				return inputScript{}, inputScriptError(item, `GamepadName@update:name names gamepad 0 from an update on, with \s for a space, such as GamepadName@1:DualSense\sWireless\sController`)
			}
			text = strings.NewReplacer(`\\`, `\`, `\s`, " ").Replace(text)
			s.gamepadNames = append(s.gamepadNames, typing{update: update, text: text})
			continue
		case strings.EqualFold(name, "Tilt"):
			update, x, y, ok := parsePointAt(when)
			if !ok || x < -1 || x > 1 || y < -1 || y > 1 {
				return inputScript{}, inputScriptError(item, "Tilt@update:x,y tilts the device, with x and y from -1 to 1 as Input.Tilt gives them, such as Tilt@10:0.3,0")
			}
			s.tilts = append(s.tilts, tiltMove{update: update, x: x, y: y})
			continue
		case strings.EqualFold(name, "MouseWheel"):
			update, amount, ok := parseAmountAt(when)
			if !ok {
				return inputScript{}, inputScriptError(item, "MouseWheel@update:notches turns the mouse wheel, up when positive, such as MouseWheel@50:-1")
			}
			s.wheel = append(s.wheel, wheelTurn{update: update, amount: amount})
			continue
		case strings.EqualFold(name, "GamepadLeftStick"), strings.EqualFold(name, "GamepadRightStick"):
			update, x, y, ok := parsePointAt(when)
			if !ok || x < -1 || x > 1 || y < -1 || y > 1 {
				return inputScript{}, inputScriptError(item, "GamepadLeftStick@update:x,y tilts a stick, with x and y from -1 to 1, such as GamepadLeftStick@10:1,0")
			}
			s.sticks = append(s.sticks, stickMove{right: strings.EqualFold(name, "GamepadRightStick"), update: update, x: x, y: y})
			continue
		}

		key, isKey := byName(keyNames, name)
		mouseButton, isMouseButton := byName(mouseButtonNames, name)
		gamepadButton, isGamepadButton := byName(gamepadButtonNames, name)
		if !isKey && !isMouseButton && !isGamepadButton {
			return inputScript{}, inputScriptError(item, fmt.Sprintf("there is no key or button named %q (keys: %s; mouse buttons: %s; gamepad buttons: %s)",
				name, strings.Join(sortedNames(keyNames), ", "), strings.Join(sortedNames(mouseButtonNames), ", "), strings.Join(sortedNames(gamepadButtonNames), ", ")))
		}
		first, last, ok := parseUpdates(when)
		if !ok {
			return inputScript{}, inputScriptError(item, "updates count from 1, and a range runs from its first update to the same or a later one")
		}
		switch {
		case isKey:
			s.keys = append(s.keys, hold[Key]{of: key, first: first, last: last})
		case isMouseButton:
			s.buttons = append(s.buttons, hold[MouseButton]{of: mouseButton, first: first, last: last})
		default:
			s.gamepadButtons = append(s.gamepadButtons, hold[GamepadButton]{of: gamepadButton, first: first, last: last})
		}
	}
	sort.SliceStable(s.moves, func(i, j int) bool { return s.moves[i].update < s.moves[j].update })
	sort.SliceStable(s.sticks, func(i, j int) bool { return s.sticks[i].update < s.sticks[j].update })
	sort.SliceStable(s.gamepadNames, func(i, j int) bool { return s.gamepadNames[i].update < s.gamepadNames[j].update })
	sort.SliceStable(s.tilts, func(i, j int) bool { return s.tilts[i].update < s.tilts[j].update })
	return s, nil
}

// parseUpdates parses "N", one update, or "A-B", a range of updates.
func parseUpdates(text string) (first, last int, ok bool) {
	firstText, lastText, isRange := strings.Cut(text, "-")
	first, err := strconv.Atoi(firstText)
	if err != nil {
		return 0, 0, false
	}
	last = first
	if isRange {
		if last, err = strconv.Atoi(lastText); err != nil {
			return 0, 0, false
		}
	}
	return first, last, first >= 1 && last >= first
}

// parsePointAt parses "update:x,y".
func parsePointAt(text string) (update int, x, y float32, ok bool) {
	updateText, point, hasColon := strings.Cut(text, ":")
	xText, yText, hasComma := strings.Cut(point, ",")
	update, updateErr := strconv.Atoi(updateText)
	parsedX, xErr := strconv.ParseFloat(xText, 32)
	parsedY, yErr := strconv.ParseFloat(yText, 32)
	if !hasColon || !hasComma || updateErr != nil || xErr != nil || yErr != nil || update < 1 {
		return 0, 0, 0, false
	}
	return update, float32(parsedX), float32(parsedY), true
}

// parseTouchAt parses "update:x,y", one update, or "first-last:x,y", a range
// of them.
func parseTouchAt(text string) (first, last int, x, y float32, ok bool) {
	updates, point, hasColon := strings.Cut(text, ":")
	xText, yText, hasComma := strings.Cut(point, ",")
	first, last, okUpdates := parseUpdates(updates)
	parsedX, xErr := strconv.ParseFloat(xText, 32)
	parsedY, yErr := strconv.ParseFloat(yText, 32)
	if !hasColon || !hasComma || !okUpdates || xErr != nil || yErr != nil {
		return 0, 0, 0, 0, false
	}
	return first, last, float32(parsedX), float32(parsedY), true
}

// parseAmountAt parses "update:amount".
func parseAmountAt(text string) (update int, amount float32, ok bool) {
	updateText, amountText, hasColon := strings.Cut(text, ":")
	update, updateErr := strconv.Atoi(updateText)
	parsed, amountErr := strconv.ParseFloat(amountText, 32)
	if !hasColon || updateErr != nil || amountErr != nil || update < 1 {
		return 0, 0, false
	}
	return update, float32(parsed), true
}

func inputScriptError(item, reason string) error {
	return fmt.Errorf("golib.Run: invalid input %q for golib shot --input: %s. Example: --input \"Enter@1 Right@30-90 Mouse@100:640,360 MouseLeft@101 Touch@120-180:200,600\"", item, reason)
}

// pointerAt returns where the mouse pointer is in update number update: on the
// oldest finger on the screen, as a finger moves the pointer in a window, or
// else where the last finger lifted or a Mouse move after that put it, and
// 0, 0 before any.
func (s inputScript) pointerAt(update int) (x, y float32) {
	for _, touch := range s.touches {
		if update >= touch.first && update <= touch.last {
			return touch.x, touch.y
		}
	}
	lifted := 0 // the last update with a finger on the screen
	for _, touch := range s.touches {
		if touch.last < update {
			lifted = max(lifted, touch.last)
		}
	}
	if lifted > 0 {
		x, y = s.pointerAt(lifted)
	}
	for _, move := range s.moves {
		if move.update > update {
			break
		}
		if move.update > lifted {
			x, y = move.x, move.y
		}
	}
	return x, y
}

// mouseMovedBy reports whether a Mouse item has moved the pointer in or
// before update number update.
func (s inputScript) mouseMovedBy(update int) bool {
	return len(s.moves) > 0 && s.moves[0].update <= update
}

// at returns the input update number update sees: the keys and buttons the
// script holds down, which of those were up in the update before, where the
// latest moves so far put the mouse pointer and the sticks, whether the
// pointer moved since the update before, and how far the wheel turns in this
// update. Gamepad 0 is connected when the script uses it.
func (s inputScript) at(update int) Input {
	var in Input
	for _, h := range s.keys {
		if heldAt(s.keys, h.of, update) {
			in.down[h.of] = true
			in.pressed[h.of] = !heldAt(s.keys, h.of, update-1)
		}
	}
	for _, h := range s.buttons {
		if heldAt(s.buttons, h.of, update) {
			in.mouseDown[h.of] = true
			in.mousePressed[h.of] = !heldAt(s.buttons, h.of, update-1)
		}
	}
	for i, touch := range s.touches {
		if update < touch.first || update > touch.last || in.touchCount >= maxTouches {
			continue
		}
		in.touches[in.touchCount] = Touch{
			ID:       i + 1,
			Position: Vector2{X: touch.x, Y: touch.y},
			Pressed:  update == touch.first,
		}
		in.touchCount++
	}
	// A finger holds the left mouse button down and clicks it as it lands, as
	// it does in a window, so a menu written for a mouse is tapped in a shot.
	for _, touch := range in.Touches() {
		in.mouseDown[MouseLeft] = true
		if touch.Pressed {
			in.mousePressed[MouseLeft] = true
		}
	}
	in.mouseX, in.mouseY = s.pointerAt(update)
	if update > 1 {
		// As in a window, the first update sees no move.
		x, y := s.pointerAt(update - 1)
		in.mouseMoved = in.mouseX != x || in.mouseY != y
		in.moveX, in.moveY = in.mouseX-x, in.mouseY-y
	}
	for _, turn := range s.wheel {
		if turn.update == update {
			in.mouseWheel += turn.amount
		}
	}
	for _, t := range s.texts {
		if t.update == update {
			in.typed += t.text
		}
	}

	// A script that tilts the device has an accelerometer from its start.
	in.hasTilt = len(s.tilts) > 0
	for _, tilt := range s.tilts {
		if tilt.update > update {
			break
		}
		in.tiltX, in.tiltY = tilt.x, tilt.y
	}

	if len(s.gamepadButtons) == 0 && len(s.sticks) == 0 && len(s.gamepadNames) == 0 {
		return in
	}
	gamepad := &in.gamepads[0]
	gamepad.connected = true
	gamepad.name = scriptedGamepadName
	for _, n := range s.gamepadNames {
		if n.update <= update {
			gamepad.name = n.text
		}
	}
	for _, h := range s.gamepadButtons {
		if heldAt(s.gamepadButtons, h.of, update) {
			gamepad.down[h.of] = true
			gamepad.pressed[h.of] = !heldAt(s.gamepadButtons, h.of, update-1)
		}
	}
	for _, stick := range s.sticks {
		if stick.update > update {
			break
		}
		if stick.right {
			gamepad.rightX, gamepad.rightY = stick.x, stick.y
		} else {
			gamepad.leftX, gamepad.leftY = stick.x, stick.y
		}
	}
	return in
}

// shotFileName returns the file name for a frame's screenshot, such as
// frame-000060.png.
func shotFileName(frame int) string {
	return fmt.Sprintf("frame-%06d.png", frame)
}

// runShots runs the game in a hidden window, without waiting between frames.
// Every frame runs exactly one update, so frame N always shows the game after N
// updates, on any machine. The planned frames are saved as PNG files.
func runShots(game Game, config Config, plan *shotPlan) error {
	// A script with fingers in it is played with fingers, as a script with
	// gamepad items has that gamepad connected: a game that draws its on-screen
	// controls only for a player using them draws them in these shots, in every
	// frame and not only in the ones a finger is down in. A script with gamepad
	// items is played with the gamepad in the same way, so the game's prompts
	// show its buttons from the first frame.
	playingWithTouch.Store(len(plan.input.touches) > 0)
	playingWithGamepad.Store(len(plan.input.gamepadButtons) > 0 || len(plan.input.sticks) > 0)
	if device.WritesFiles {
		if err := os.MkdirAll(plan.dir, 0o755); err != nil {
			return fmt.Errorf("golib.Run: cannot create the screenshot folder: %w", err)
		}
	}
	if err := openWindow(config, true); err != nil {
		return err
	}
	defer device.CloseWindow()

	// Draw the final picture into a texture instead of the window: a hidden or
	// covered window has no reliable pixels to read back.
	render := newRenderer(config)
	defer render.close()
	// A pixel-art game's enlarged pictures are drawn at their size, as the
	// window draws the game: its pixels enlarged whole, and what is drawn at
	// the window's resolution, such as text with TextOptions.FullResolution,
	// as sharp as in a window that size. Other games' are enlarged after.
	drawScale, saveScale := 1, plan.scale
	if config.PixelArt {
		drawScale, saveScale = plan.scale, 1
	}
	picture := device.NewTarget(config.Width*drawScale, config.Height*drawScale, !config.PixelArt)
	defer device.UnloadTarget(picture)
	whole := device.Rectangle{Width: float32(config.Width * drawScale), Height: float32(config.Height * drawScale)}
	overScale = float32(drawScale) // TextWidth measures full-resolution text at the size it is drawn

	screen := &Screen{width: float32(config.Width), height: float32(config.Height), fills: config.FillWindow}
	scene := game
	var input Input
	next := 0
	for frame := 1; next < len(plan.frames); frame++ {
		// Frame N shows the game after update N, which sees the script's input
		// for update N. Real devices are ignored, so shots repeat.
		fill := func(in *Input) { *in = plan.input.at(frame) }
		var (
			quit bool
			err  error
		)
		// Now reads 1/60 s later for every update, whatever time the
		// pictures take to make.
		shotClock.updates.Store(int64(frame))
		scene, quit, err = runUpdates(scene, &input, fill, 1)
		if err != nil {
			return err
		}
		if quit {
			return fmt.Errorf("golib.Run: the game called golib.Quit in update %d, so frame %d can't be captured: take screenshots of earlier frames", frame, plan.frames[next])
		}
		screen.time = float32(frame) * updateStep
		if err := render.drawScene(scene, screen); err != nil {
			return err
		}
		if frame == plan.frames[next] {
			// The screenshot shows the picture after post-processing, at the
			// screen's size, with the mouse sprite once the script has moved
			// the mouse.
			x, y := plan.input.pointerAt(frame)
			render.pointer = pointerAt(x, y, plan.input.mouseMovedBy(frame))
			render.seeThrough = transparentWindow(config)
			if err := render.present(&picture, whole, float32(frame)*updateStep); err != nil {
				return err
			}
			if err := savePicture(picture, filepath.Join(plan.dir, shotFileName(frame)), saveScale, render.seeThrough); err != nil {
				return err
			}
			if device.WritesFiles {
				if err := saveShotState(plan.dir, frame, scene); err != nil {
					return err
				}
			}
			next++
		}
		// An empty drawing pass lets the backend handle window events, as
		// every frame of a normal run does.
		device.BeginFrame()
		device.EndFrame()
	}
	return nil
}

// savePicture writes what was drawn into target to a PNG file, scale times as
// large: whole-number nearest neighbour, the way the window enlarges pixel
// art, so a bigger picture shows exactly the pixels the game drew. With
// opacity, the picture keeps the opacity the game left in its pixels.
func savePicture(target device.Target, path string, scale int, opacity bool) error {
	if !device.SavePicture(target, path, scale, opacity) {
		return fmt.Errorf("golib.Run: could not save the screenshot %s", path)
	}
	return nil
}

// String writes the script back as golib shot's --input takes it, items in
// the order of their first update. Parsing it gives the same input.
func (s inputScript) String() string {
	type item struct {
		update int
		text   string
	}
	var items []item
	span := func(first, last int) string {
		if first == last {
			return strconv.Itoa(first)
		}
		return strconv.Itoa(first) + "-" + strconv.Itoa(last)
	}
	number := func(v float32) string { return strconv.FormatFloat(float64(v), 'g', -1, 32) }
	escape := strings.NewReplacer(`\`, `\\`, " ", `\s`).Replace
	for _, h := range s.keys {
		items = append(items, item{h.first, keyNames[h.of] + "@" + span(h.first, h.last)})
	}
	for _, h := range s.buttons {
		items = append(items, item{h.first, mouseButtonNames[h.of] + "@" + span(h.first, h.last)})
	}
	for _, h := range s.gamepadButtons {
		items = append(items, item{h.first, gamepadButtonNames[h.of] + "@" + span(h.first, h.last)})
	}
	for _, m := range s.moves {
		items = append(items, item{m.update, fmt.Sprintf("Mouse@%d:%s,%s", m.update, number(m.x), number(m.y))})
	}
	for _, st := range s.sticks {
		name := "GamepadLeftStick"
		if st.right {
			name = "GamepadRightStick"
		}
		items = append(items, item{st.update, fmt.Sprintf("%s@%d:%s,%s", name, st.update, number(st.x), number(st.y))})
	}
	for _, w := range s.wheel {
		items = append(items, item{w.update, fmt.Sprintf("MouseWheel@%d:%s", w.update, number(w.amount))})
	}
	for _, t := range s.touches {
		items = append(items, item{t.first, fmt.Sprintf("Touch@%s:%s,%s", span(t.first, t.last), number(t.x), number(t.y))})
	}
	for _, t := range s.texts {
		items = append(items, item{t.update, fmt.Sprintf("Type@%d:%s", t.update, escape(t.text))})
	}
	for _, n := range s.gamepadNames {
		items = append(items, item{n.update, fmt.Sprintf("GamepadName@%d:%s", n.update, escape(n.text))})
	}
	for _, t := range s.tilts {
		items = append(items, item{t.update, fmt.Sprintf("Tilt@%d:%s,%s", t.update, number(t.x), number(t.y))})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].update < items[j].update })
	texts := make([]string, len(items))
	for i, it := range items {
		texts[i] = it.text
	}
	return strings.Join(texts, " ")
}
