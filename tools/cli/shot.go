package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Shot settings: the frame captured when none is given, one second of game
// time, how long a game may run before it is stopped, and the largest --scale.
const (
	shotDefaultFrame = 60
	shotTimeout      = 120 * time.Second
	shotMaxScale     = 8

	// shotMaxTimeout is the most seconds --timeout gives a game.
	shotMaxTimeout = 3600
)

// shot runs a debug build of a game in a hidden window and saves screenshots
// of chosen frames (see docs/tooling.md#screenshots). Its options are frame
// numbers, --input, --save, --scale, --crop, --sheet, --compare, --out,
// --timeout, --web, --tags and a game name, in any
// order.
func (c *cli) shot(options []string) int {
	options, exitCode := c.takeTags("shot", options)
	if exitCode != 0 {
		return exitCode
	}
	var names []string
	var frames []int
	input, save := "", ""
	scale := 1
	web := false
	after := shotAfter{}
	for i := 0; i < len(options); i++ {
		option := options[i]
		value := ""
		switch {
		case option == "":
			return c.usage("shot got an empty argument")
		case option == "--web":
			web = true
			continue
		case option == "--sheet":
			after.sheet = true
			continue
		case option == "--compare":
			after.compare = true
			continue
		case option == "--input", option == "--save", option == "--scale", option == "--crop", option == "--out", option == "--timeout":
			if i+1 >= len(options) {
				return c.usage(shotOptionUsage(option))
			}
			i++
			value = options[i]
		case strings.HasPrefix(option, "--input="), strings.HasPrefix(option, "--save="), strings.HasPrefix(option, "--scale="), strings.HasPrefix(option, "--crop="), strings.HasPrefix(option, "--out="), strings.HasPrefix(option, "--timeout="):
			option, value, _ = strings.Cut(option, "=")
		case strings.HasPrefix(option, "-"):
			return c.usage("unknown option for shot: " + option)
		case strings.Trim(option, "0123456789") == "":
			frame, _ := strconv.Atoi(option)
			if len(option) > 6 || frame < 1 {
				return c.usage(fmt.Sprintf("frame numbers go from 1 to 999999 (got: %s)", option))
			}
			frames = append(frames, frame)
			continue
		default:
			names = append(names, option)
			continue
		}
		switch option {
		case "--input":
			input = value
			if file, ok := strings.CutPrefix(value, "@"); ok {
				text, err := os.ReadFile(file)
				if err != nil {
					return c.usage(fmt.Sprintf("shot --input %s: cannot read the script: %v", value, err))
				}
				input = strings.Join(strings.Fields(string(text)), " ")
			}
		case "--save":
			if value == "" {
				return c.usage(shotOptionUsage(option))
			}
			save = value
		case "--scale":
			size, err := strconv.Atoi(value)
			if err != nil || size < 1 || size > shotMaxScale {
				return c.usage(fmt.Sprintf("shot --scale takes a whole number from 1 to %d, which the screenshots are enlarged by (got: %s)", shotMaxScale, value))
			}
			scale = size
		case "--crop":
			area, ok := parseCrop(value)
			if !ok {
				return c.usage(shotOptionUsage(option))
			}
			after.crop = area
		case "--out":
			if value == "" {
				return c.usage(shotOptionUsage(option))
			}
			path, err := filepath.Abs(value)
			if err != nil {
				return c.usage(fmt.Sprintf("shot --out cannot use the path %s: %v", value, err))
			}
			after.out = path
		case "--timeout":
			seconds, err := strconv.Atoi(value)
			if err != nil || seconds < 1 || seconds > shotMaxTimeout {
				return c.usage(shotOptionUsage(option))
			}
			after.timeout = time.Duration(seconds) * time.Second
		}
	}
	savePath := ""
	if save != "" {
		path, err := filepath.Abs(save)
		if err != nil {
			return c.usage(fmt.Sprintf("shot --save cannot use the path %s: %v", save, err))
		}
		savePath = path
	}
	if len(frames) == 0 {
		frames = []int{shotDefaultFrame}
	}
	if savePath != "" && !isFile(savePath) {
		c.check("fail", fmt.Sprintf("shot --save: there is no file %s (it holds the data the game starts with, such as {\"progress\": {\"level\": 8}})", c.shown(savePath)))
		return c.summary("shot")
	}
	slices.Sort(frames)
	frames = slices.Compact(frames)
	game, exitCode := c.resolveGame("shot", names)
	if game == "" {
		return exitCode
	}
	if web && savePath != "" {
		return c.usage("shot --web cannot use --save yet: a page cannot read a file from this machine")
	}
	c.reportTags()
	if web {
		return c.shotWeb(game, frames, input, scale, after)
	}
	exe := c.buildGame(game)
	if exe == "" {
		return c.summary("shot")
	}

	shots, shownShots := c.path("build", game, "shots"), fmt.Sprintf("build/%s/shots", game)
	if after.out != "" {
		shots, shownShots = after.out, strings.TrimSuffix(c.shown(after.out), "/")
	}
	if err := c.emptyShots(shots, after.out != ""); err != nil {
		c.check("fail", fmt.Sprintf("cannot empty %s/: %v", shownShots, err))
		return c.summary("shot")
	}
	extras := ""
	if input != "" {
		extras += ", playing " + shortInput(input)
	}
	if savePath != "" {
		extras += ", starting with the data in " + c.shown(savePath)
	}
	if scale > 1 {
		extras += fmt.Sprintf(", enlarged %d times", scale)
	}
	c.check("info", fmt.Sprintf("running %s for %d frame(s) in a hidden window%s", game, frames[len(frames)-1], extras))
	list := make([]string, len(frames))
	for i, frame := range frames {
		list[i] = strconv.Itoa(frame)
	}
	// golib.Run reads these variables and takes the screenshots.
	env := c.gameEnv(game, "GOLIB_SHOT_DIR="+shots, "GOLIB_SHOT_FRAMES="+strings.Join(list, ","))
	if input != "" {
		env = append(env, "GOLIB_SHOT_INPUT="+input)
	}
	if savePath != "" {
		env = append(env, "GOLIB_SHOT_SAVE="+savePath)
	}
	if scale > 1 {
		env = append(env, "GOLIB_SHOT_SCALE="+strconv.Itoa(scale))
	}
	// A game that never finishes is stopped, so whoever waits for shot isn't
	// stuck.
	timeout := shotTimeout
	if after.timeout > 0 {
		timeout = after.timeout
	}
	code, timedOut, err := c.runGame(gameRun{exe: exe, dir: c.gameDir(game), env: env, timeout: timeout})
	switch {
	case err != nil:
		c.check("fail", fmt.Sprintf("cannot start %s: %v", c.shown(exe), err))
	case timedOut:
		c.check("fail", fmt.Sprintf("%s didn't finish within %d seconds and was stopped (does Update or Draw loop forever? A long run may need --timeout)", game, int(timeout.Seconds())))
	case code != 0:
		c.check("fail", fmt.Sprintf("%s exited with code %d (see its output above)", game, code))
	}
	for _, frame := range frames {
		name := fmt.Sprintf("frame-%06d.png", frame)
		if isFile(filepath.Join(shots, name)) {
			state := ""
			if json := strings.TrimSuffix(name, ".png") + ".json"; isFile(filepath.Join(shots, json)) {
				state = ", with the game's state in " + json
			}
			c.check("ok", fmt.Sprintf("frame %d: %s/%s%s", frame, shownShots, name, state))
		} else {
			c.check("fail", fmt.Sprintf("frame %d: no screenshot was saved", frame))
		}
	}
	c.afterShots(shots, shownShots, c.path("build", game, "shots-web"), fmt.Sprintf("build/%s/shots-web", game), frames, scale, after)
	return c.summary("shot")
}

// shotOptionUsage explains an option of shot that was given no value.
func shotOptionUsage(option string) string {
	switch option {
	case "--save":
		return `shot --save needs a JSON file with the data the game starts with, for example: --save shots/level8.json`
	case "--scale":
		return fmt.Sprintf("shot --scale needs a whole number from 1 to %d, which the screenshots are enlarged by, for example: --scale 3", shotMaxScale)
	case "--out":
		return "shot --out needs a folder to save the screenshots in, instead of build/<game>/shots/, for example: --out build/rocks/qa/menu"
	case "--timeout":
		return fmt.Sprintf("shot --timeout needs how many seconds the game may run, from 1 to %d, for example: --timeout 600", shotMaxTimeout)
	case "--crop":
		return "shot --crop needs a part of the screen as x,y,width,height in the screen's pixels, for example: --crop 1400,40,520,400"
	default:
		return `shot --input needs input to play, for example: --input "Enter@1 Right@30-90"`
	}
}

// shortInputLength is how much of an --input script shot repeats in its
// output. Scripts that play a whole level can be thousands of characters.
const shortInputLength = 100

// shortInput returns input as shot's output shows it: whole when it is short,
// otherwise its first events and how many there are.
func shortInput(input string) string {
	events := strings.Fields(input)
	if len(input) <= shortInputLength {
		return strings.Join(events, " ")
	}
	shown := ""
	for _, event := range events {
		if len(shown)+len(event) > shortInputLength {
			break
		}
		shown += event + " "
	}
	return fmt.Sprintf("%s... (%d events)", shown, len(events))
}
