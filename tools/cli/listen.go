package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// listenTimeout is how long a game may take to make its sounds before it is
// stopped.
const listenTimeout = 120 * time.Second

// What golib listen warns about.
const (
	listenFlattened = 0.001 // the share of a sound's samples stuck at full scale
	listenSilent    = -60.0 // the loudest sample, in dBFS, of a sound nobody hears
	listenLate      = 0.05  // the seconds of silence before a sound that make it feel late
	listenEnd       = 0.05  // how far from silence a sound may end without a click
	listenSeam      = 2.0   // how many times bigger than those near it a loop's jump may be
)

// listenedCall and listenedSound are what golib.Run writes in sounds.json
// about each sound of a game: see framework/listen.go.
type listenedCall struct {
	File string `json:"file"`
	Line int    `json:"line"`
	In   string `json:"in"`
	Call string `json:"call"`
}

type listenedSound struct {
	WAV    string         `json:"wav"`
	Kind   string         `json:"kind"`
	Asset  string         `json:"asset"`
	Music  bool           `json:"music"`
	Loops  bool           `json:"loops"`
	Volume float64        `json:"volume"`
	Error  string         `json:"error"`
	Skip   string         `json:"skip"`
	Calls  []listenedCall `json:"calls"`
}

// soundReport is what golib listen writes in sounds.json about each sound, in
// place of what the game wrote.
type soundReport struct {
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	MadeAt   string  `json:"madeAt,omitempty"` // the file and line of the game
	Asset    string  `json:"asset,omitempty"`
	Music    bool    `json:"music"`
	Volume   float64 `json:"volume"`
	WAV      string  `json:"wav,omitempty"`
	Picture  string  `json:"picture,omitempty"`
	Error    string  `json:"error,omitempty"`
	NotSaved string  `json:"notSaved,omitempty"`

	*soundMeasures
	Warnings []string `json:"warnings,omitempty"`
}

// listen saves every sound and music a game makes as a WAV file, measures
// each and draws its spectrum, for whoever can't hear them, such as an agent
// (see docs/tooling.md#listening). Its options are --only, --out, --tags and a
// game name, in any order.
func (c *cli) listen(options []string) int {
	options, exitCode := c.takeTags("listen", options)
	if exitCode != 0 {
		return exitCode
	}
	var names, only []string
	out := ""
	for i := 0; i < len(options); i++ {
		option, value, hasValue := strings.Cut(options[i], "=")
		switch {
		case option == "--only", option == "--out":
			if !hasValue && i+1 < len(options) {
				i++
				value = options[i]
			}
			if value == "" {
				return c.usage(listenOptionUsage(option))
			}
			if option == "--out" {
				folder, err := filepath.Abs(value)
				if err != nil {
					return c.usage(fmt.Sprintf("listen --out cannot use the path %s: %v", value, err))
				}
				out = folder
				continue
			}
			for name := range strings.SplitSeq(value, ",") {
				if name = strings.TrimSpace(name); name != "" {
					only = append(only, name)
				}
			}
		case options[i] == "":
			return c.usage("listen got an empty argument")
		case strings.HasPrefix(option, "-"):
			return c.usage("unknown option for listen: " + options[i])
		default:
			names = append(names, options[i])
		}
	}
	game, exitCode := c.resolveGame("listen", names)
	if game == "" {
		return exitCode
	}
	c.reportTags()
	exe := c.buildGame(game)
	if exe == "" {
		return c.summary("listen")
	}
	c.listenTo(game, exe, only, out)
	return c.summary("listen")
}

// listenOptionUsage explains an option of listen that was given no value.
func listenOptionUsage(option string) string {
	if option == "--out" {
		return "listen --out needs a folder to save the sounds in, instead of build/<game>/listen/, for example: --out build/rocks/qa/sounds"
	}
	return "listen --only needs the names of the sounds to save, separated by commas, for example: --only theme,jump"
}

// listenTo has the game write its sounds, then names, measures and draws the
// ones in only, or all of them, into the folder out, or build/<game>/listen/.
func (c *cli) listenTo(game, exe string, only []string, out string) {
	folder := c.path("build", game, "listen")
	if out != "" {
		folder = out
	}
	shown := strings.TrimSuffix(c.shown(folder), "/")
	// The game writes in a folder of its own, so that one that fails leaves
	// what the last listen saved alone.
	if err := os.MkdirAll(c.path("build", game), 0o755); err != nil {
		c.check("fail", fmt.Sprintf("cannot create build/%s/: %v", game, err))
		return
	}
	raw, err := os.MkdirTemp(c.path("build", game), "listening-")
	if err != nil {
		c.check("fail", fmt.Sprintf("cannot create a folder in build/%s/: %v", game, err))
		return
	}
	defer os.RemoveAll(raw)
	c.check("info", fmt.Sprintf("having %s make its sounds, with no window", game))
	code, timedOut, err := c.runGame(gameRun{exe: exe, dir: c.gameDir(game), env: c.gameEnv(game, "GOLIB_LISTEN_DIR="+raw), timeout: listenTimeout})
	switch {
	case err != nil:
		c.check("fail", fmt.Sprintf("cannot start %s: %v", c.shown(exe), err))
		return
	case timedOut:
		c.check("fail", fmt.Sprintf("%s didn't finish within %d seconds and was stopped (does main reach golib.Run?)", game, int(listenTimeout.Seconds())))
		return
	case code != 0:
		c.check("fail", fmt.Sprintf("%s exited with code %d (see its output above)", game, code))
		return
	}
	var sounds []listenedSound
	data, err := os.ReadFile(filepath.Join(raw, "sounds.json"))
	if err == nil {
		err = json.Unmarshal(data, &sounds)
	}
	if err != nil {
		c.check("fail", fmt.Sprintf("%s ended without listing its sounds: does main call golib.Run? (%v)", game, err))
		return
	}
	if len(sounds) == 0 {
		c.check("info", fmt.Sprintf("%s makes no sounds before golib.Run: listen hears the ones in package variables and those main makes", game))
		return
	}

	reports := make([]soundReport, len(sounds))
	taken := map[string]bool{}
	source := gameSource{}
	for i, sound := range sounds {
		reports[i] = c.describeSound(sound, uniqueName(source.nameSound(sound, i+1), taken))
	}
	if len(only) > 0 && !c.keepOnly(only, &reports, &sounds) {
		return
	}
	if err := emptyListened(folder, out != ""); err != nil {
		c.check("fail", fmt.Sprintf("cannot empty %s/: %v", shown, err))
		return
	}
	// Measuring and drawing take most of the time, and each sound's has
	// nothing to do with the others'.
	var working sync.WaitGroup
	free := make(chan struct{}, runtime.NumCPU())
	for i := range reports {
		working.Go(func() {
			free <- struct{}{}
			defer func() { <-free }()
			saveSound(&reports[i], sounds[i], raw, folder)
		})
	}
	working.Wait()
	for _, report := range reports {
		c.showSound(report)
	}
	c.compareSounds(reports)
	data, err = json.MarshalIndent(reports, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(folder, "sounds.json"), append(data, '\n'), 0o644)
	}
	if err != nil {
		c.check("fail", fmt.Sprintf("cannot write %s/sounds.json: %v", shown, err))
		return
	}
	c.check("ok", fmt.Sprintf("in %s/: a .wav and a .png of each, its wave over its spectrum, and sounds.json with all that was measured", shown))
}

// describeSound starts the report of a sound, with what the game said of it.
func (c *cli) describeSound(sound listenedSound, name string) soundReport {
	report := soundReport{Name: name, Kind: sound.Kind, Asset: sound.Asset, Music: sound.Music, Volume: sound.Volume, Error: sound.Error, NotSaved: sound.Skip}
	if len(sound.Calls) > 0 {
		report.MadeAt = fmt.Sprintf("%s:%d", c.shown(filepath.FromSlash(sound.Calls[0].File)), sound.Calls[0].Line)
	}
	return report
}

// keepOnly leaves in reports and sounds the ones named in only, and says
// whether it found them all.
func (c *cli) keepOnly(only []string, reports *[]soundReport, sounds *[]listenedSound) bool {
	var kept []soundReport
	var keptSounds []listenedSound
	found := map[string]bool{}
	var names []string
	for i, report := range *reports {
		names = append(names, report.Name)
		for _, name := range only {
			if strings.EqualFold(name, report.Name) {
				kept, keptSounds = append(kept, report), append(keptSounds, (*sounds)[i])
				found[name] = true
				break
			}
		}
	}
	for _, name := range only {
		if !found[name] {
			c.check("fail", fmt.Sprintf("there is no sound named %s: the game makes %s", name, strings.Join(names, ", ")))
			return false
		}
	}
	*reports, *sounds = kept, keptSounds
	return true
}

// emptyListened creates folder, empty. When own says it is one the user chose
// with --out, which may hold more, it only takes out what an earlier listen
// saved: the sounds.json there says which files those are.
func emptyListened(folder string, own bool) error {
	if !own {
		if err := os.RemoveAll(folder); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	list := filepath.Join(folder, "sounds.json")
	data, err := os.ReadFile(list)
	if os.IsNotExist(err) {
		return nil
	}
	var old []struct{ WAV, Picture string }
	if err == nil {
		err = json.Unmarshal(data, &old)
	}
	if err != nil {
		return fmt.Errorf("its sounds.json isn't one golib listen wrote: %w", err)
	}
	for _, report := range old {
		for _, file := range []string{report.WAV, report.Picture} {
			if file == "" || file != filepath.Base(file) {
				continue
			}
			if err := os.Remove(filepath.Join(folder, file)); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return os.Remove(list)
}

// saveSound puts a sound's WAV file in folder with its picture, and adds to
// its report what it measures, or what went wrong.
func saveSound(report *soundReport, sound listenedSound, raw, folder string) {
	if report.Error != "" || report.NotSaved != "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(raw, filepath.Base(sound.WAV)))
	var track soundtrack
	if err == nil {
		track, err = readWAV(data)
	}
	if err != nil {
		report.Error = fmt.Sprintf("cannot read its samples: %v", err)
		return
	}
	wav, picture := report.Name+".wav", report.Name+".png"
	if err = os.WriteFile(filepath.Join(folder, wav), data, 0o644); err == nil {
		report.WAV = wav
		if err = savePNG(filepath.Join(folder, picture), drawSound(track)); err == nil {
			report.Picture = picture
		}
	}
	if err != nil {
		report.Error = fmt.Sprintf("cannot save it: %v", err)
		return
	}
	m := measure(track)
	report.soundMeasures = &m
	report.Warnings = soundWarnings(*report, sound.Loops)
}

// showSound prints what saveSound found.
func (c *cli) showSound(report soundReport) {
	switch {
	case report.Error != "":
		c.check("fail", fmt.Sprintf("%s: %s", report.Name, report.Error))
		return
	case report.NotSaved != "":
		c.check("info", fmt.Sprintf("%s: not saved: %s", report.Name, report.NotSaved))
		return
	}
	m := report.soundMeasures
	volume := ""
	if report.Volume != 1 {
		volume = fmt.Sprintf(", at volume %.2g", report.Volume)
	}
	line := fmt.Sprintf("%s (%s): %s, %.1f LUFS, peak %.1f dB%s, low %.0f%% mid %.0f%% high %.0f%%",
		report.Name, soundKind(report), shownSeconds(m.Seconds), playedLoudness(report), m.Peak, volume, 100*m.Low, 100*m.Mid, 100*m.High)
	if len(report.Warnings) == 0 {
		c.check("ok", line)
		return
	}
	c.check("warn", line+": "+strings.Join(report.Warnings, "; "))
}

// playedLoudness returns how loud a sound is played, in LUFS: its own
// loudness, turned down by its volume.
func playedLoudness(report soundReport) float64 {
	return max(quietest, report.Loudness+decibels(report.Volume))
}

// soundKind says in a word or two what a sound was made from.
func soundKind(report soundReport) string {
	switch {
	case report.Kind == "tune":
		return "tune"
	case report.Kind == "file" && report.Music:
		return "music, " + report.Asset
	case report.Kind == "file":
		return report.Asset
	case report.Kind == "jfxr":
		return "jfxr sound"
	}
	return "sound"
}

// shownSeconds writes how long a sound lasts: 0.08 s, 24.5 s.
func shownSeconds(seconds float64) string {
	if seconds < 1 {
		return fmt.Sprintf("%.2f s", seconds)
	}
	return fmt.Sprintf("%.1f s", seconds)
}

// soundWarnings says what is likely wrong with a measured sound, and what to
// do about it.
func soundWarnings(report soundReport, loops bool) []string {
	m := report.soundMeasures
	if m.Seconds == 0 || m.Peak < listenSilent {
		return []string{"it is silent"}
	}
	var warnings []string
	// A square wave made at full volume is flat at full scale and sounds as it
	// should: only a mix, or a recording, has its top cut off there.
	if m.Flattened >= listenFlattened && (report.Kind == "tune" || report.Kind == "file") {
		fix := "record or export it quieter"
		if report.Kind == "tune" {
			fix = "lower the Volume of its voices"
		}
		warnings = append(warnings, fmt.Sprintf("too loud to fit: %.1f%% of it is cut off at full scale, which distorts: %s", 100*m.Flattened, fix))
	}
	if !report.Music && m.Late >= listenLate {
		warnings = append(warnings, fmt.Sprintf("it starts with %.2f s of silence, so it is heard late", m.Late))
	}
	if loops {
		if m.Seam >= listenSeam && m.SeamJump >= listenEnd {
			warnings = append(warnings, "its end jumps to its start, which clicks every time it loops")
		}
	} else if m.End >= listenEnd {
		warnings = append(warnings, "it stops before it has faded out, which clicks (unless it is made to loop): give it a fade at its end")
	}
	return warnings
}

// compareSounds says how far apart the loudest and the quietest are, of the
// music and of the sound effects.
func (c *cli) compareSounds(reports []soundReport) {
	for _, music := range []bool{true, false} {
		var heard []soundReport
		var levels []float64
		for _, report := range reports {
			// One at volume 0 waits for the game to turn it up as it runs.
			if report.soundMeasures != nil && report.Music == music && report.Peak >= listenSilent && report.Volume > 0 {
				heard = append(heard, report)
				levels = append(levels, playedLoudness(report))
			}
		}
		if len(heard) < 2 {
			continue
		}
		byLevel := func(a, b soundReport) int {
			return int(math.Copysign(1, playedLoudness(a)-playedLoudness(b)))
		}
		quiet, loud := slices.MinFunc(heard, byLevel), slices.MaxFunc(heard, byLevel)
		kind := "sound effects"
		if music {
			kind = "pieces of music"
		}
		c.check("info", fmt.Sprintf("%d %s, half of them over %.1f LUFS: from %s at %.1f to %s at %.1f, before any volume the game sets as it runs",
			len(heard), kind, median(levels), quiet.Name, playedLoudness(quiet), loud.Name, playedLoudness(loud)))
	}
}

// gameSource holds the files of a game read to name its sounds, by path; nil
// for one that can't be read.
type gameSource map[string]*sourceFile

type sourceFile struct {
	set  *token.FileSet
	file *ast.File
}

// nameSound returns a name for a sound, fit for a file: its asset's, such as
// coin for sounds/coin.wav, or the one it has in the game's code, such as
// theme for var theme = golib.NewTune(...), or else sound and its number.
func (g gameSource) nameSound(sound listenedSound, number int) string {
	if sound.Asset != "" {
		base := path.Base(sound.Asset)
		if name := fileNameOf(strings.TrimSuffix(base, path.Ext(base))); name != "" {
			return name
		}
	}
	// A package variable names it best, however many functions the game has
	// between the variable and golib. Without one, the closest name does.
	for _, packageOnly := range []bool{true, false} {
		for _, call := range sound.Calls {
			packageLevel := strings.HasSuffix(call.In, ".init") || strings.Contains(call.In, ".map.init.")
			if packageOnly != packageLevel {
				continue
			}
			if name := fileNameOf(g.nameCall(call)); name != "" {
				return name
			}
		}
	}
	return fmt.Sprintf("sound-%d", number)
}

// nameCall returns the name the code gives what a call returns: the variable,
// the field or the key it goes in, such as jump for jump := golib.Jump(), or
// "sounds.jump" for a field of the variable sounds. "" when it has none.
func (g gameSource) nameCall(call listenedCall) string {
	source, read := g[call.File]
	if !read {
		set := token.NewFileSet()
		if file, err := parser.ParseFile(set, filepath.FromSlash(call.File), nil, parser.SkipObjectResolution); err == nil {
			source = &sourceFile{set, file}
		}
		g[call.File] = source
	}
	if source == nil {
		return ""
	}
	line := func(pos token.Pos) int { return source.set.Position(pos).Line }
	var around []ast.Node // the nodes the one being visited is in
	name := ""
	ast.Inspect(source.file, func(node ast.Node) bool {
		if node == nil {
			around = around[:len(around)-1]
			return true
		}
		around = append(around, node)
		made, ok := node.(*ast.CallExpr)
		if ok && name == "" && calledName(made.Fun) == call.Call && line(made.Pos()) <= call.Line && call.Line <= line(made.Lparen) {
			name = nameAround(around)
		}
		return true
	})
	return name
}

// calledName returns the name of the function an expression calls, without
// its package or value: NewSound for golib.NewSound.
func calledName(function ast.Expr) string {
	switch f := function.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		return f.Sel.Name
	case *ast.IndexExpr:
		return calledName(f.X)
	case *ast.ParenExpr:
		return calledName(f.X)
	}
	return ""
}

// nameAround returns the name of the value the last of these nodes is, or is
// part of, each node being in the one before.
func nameAround(around []ast.Node) string {
	var parts []string
	for i := len(around) - 2; i >= 0; i-- {
		inside := around[i+1]
		which := func(values []ast.Expr) int {
			return slices.IndexFunc(values, func(value ast.Expr) bool { return value == inside })
		}
		switch node := around[i].(type) {
		case *ast.KeyValueExpr:
			parts = append(parts, valueName(node.Key))
		case *ast.ValueSpec:
			if v := which(node.Values); v >= 0 && v < len(node.Names) {
				return joinName(node.Names[v].Name, parts)
			}
			return ""
		case *ast.AssignStmt:
			if v := which(node.Rhs); v >= 0 && v < len(node.Lhs) {
				return joinName(valueName(node.Lhs[v]), parts)
			}
			return ""
		case ast.Stmt, *ast.FuncDecl:
			return joinName("", parts)
		}
	}
	return ""
}

// joinName joins the name of a variable with those of the fields or keys in
// it, which come innermost first.
func joinName(variable string, parts []string) string {
	names := []string{variable}
	for _, part := range slices.Backward(parts) {
		names = append(names, part)
	}
	names = slices.DeleteFunc(names, func(name string) bool { return name == "" || name == "_" })
	return strings.Join(names, ".")
}

// valueName returns the last name in an expression something is stored in or
// under: jump for g.sounds.jump and for sounds["jump"]. "" when it has none
// that is the same every time, such as sounds[i].
func valueName(value ast.Expr) string {
	switch v := value.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return v.Sel.Name
	case *ast.BasicLit:
		if text, err := strconv.Unquote(v.Value); err == nil {
			return text
		}
		return v.Value
	case *ast.IndexExpr:
		if _, literal := v.Index.(*ast.BasicLit); literal {
			return joinName(valueName(v.X), []string{valueName(v.Index)})
		}
		return valueName(v.X)
	}
	return ""
}

// fileNameOf returns name with only what every system takes in a file's name.
func fileNameOf(name string) string {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		}
		return '-'
	}, name)
	return strings.Trim(clean, ".-")
}

// uniqueName returns name, or name and a number when another sound has taken
// it, in any letter case, since some systems don't tell them apart.
func uniqueName(name string, taken map[string]bool) string {
	unique := name
	for i := 2; taken[strings.ToLower(unique)]; i++ {
		unique = fmt.Sprintf("%s-%d", name, i)
	}
	taken[strings.ToLower(unique)] = true
	return unique
}
