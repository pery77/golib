# Playbook: QA of a game

How an AI agent tests a game made with GoLib, to find what is wrong with it before players do: crashes, places a player can't get out of, progress that can't be made or is made too soon, mechanics that don't do what the design says, numbers and text that disagree with each other, and screens that draw wrong.

QA finds and proves. It doesn't fix: the result is a report the game's author decides on. Making or changing a game is [making-a-game.md](making-a-game.md).

## Rules

1. **Report, don't fix.** Change nothing in the game's code, data, balance or assets, unless the user asks for a fix after reading the report. What you add is untracked and behind a build tag of QA's: tests that prove something (see step 4) and, if the game has none, a file that writes its state beside the shots (see step 2).
2. **A finding needs proof.** A command that shows it every time: a `golib shot` line with its picture, or a test that fails. What you only suspect from reading code goes in the report apart, as a suspicion, and says so.
3. **The design is the judge.** A bug is a difference between what the game does and what its `DESIGN.md`, its texts and its own rules say it does. Where the design is silent, judge by what a player would expect, and say that it is your judgment. A change the design lists as made on purpose is not a finding.
4. **Say what you couldn't check.** Sound, feel, difficulty for a person, real gamepads, phones, Steam with a client logged in, other systems than the one you are on. List them at the end of the report with what the user should try.
5. **Don't flood.** Ten findings that hold are worth more than fifty to sift. Check each one again before it goes in (step 7), and merge those with one cause.
6. Write everything in English, as the repository is, and talk to the user in their language.

## Where things go

```text
build/<game>/qa/
  plan.md          what the game is and what will be tested (step 1)
  report.md        the findings (step 8)
  evidence/        a folder per finding, which golib shot --out fills
  saves/           the JSON files given to golib shot --save
  scripts/         long input scripts, for golib shot --input @file
```

`build/` is git-ignored and `golib clean` deletes it: tell the user where the report is, and copy it into the game's folder only if they ask. `golib shot` empties `build/<game>/shots/` each time; take the shots that prove something with `--out build/<game>/qa/evidence/<finding>`, which keeps them, and lets two agents take shots of one game at once.

## 1. Learn the game

Read, in this order: the game's `DESIGN.md` (and any other design file it has), `game.json`, its tests' names, and then its code. Write `plan.md` with:

- **Screens**: every scene, window and state a player can be in, and how each is entered and left. This is the list the shots must cover.
- **Mechanics**: each rule the player acts on, in one line, with where it is in the code.
- **Progress**: what unlocks what, in order, as a graph: levels, upgrades, missions, currencies, endings. Mark what is needed to finish the game and what is optional.
- **Numbers**: prices, rewards, targets and timers, and where they are kept. Note the ones the texts also state, since those can disagree.
- **Saved data**: every value saved, when it is written, and what happens when it is missing, old or broken.
- **Variants**: build tags (`game.json`'s `buildTags`), languages, input devices, web and desktop.
- **What is tested already**, so you spend the time where the tests don't reach.
- **Risks**: the five or ten places you expect bugs, with why. Rules with many states, code changed last, features the design says were never tried by hand, anything the changelog marks as untested, and what the "Project status" table in `AGENTS.md` says GoLib hasn't tried on this system, or with this device.

A list that doesn't apply says so in a line: a game that saves nothing has no saved data to test, and one whose rules use no random numbers gains nothing from seeds, so vary the input instead.

Then a test plan: for each risk and each part of the lists above, which of the steps below checks it.

## 2. Baseline

- `golib test <game>`, and with each of the game's build tags, `--tags <tag>`. Failures here are findings already.
- `golib shot <game>` with no input: the game starts and draws. Then each build tag.
- `golib listen <game>`: every sound can be made, and none is silent, cut off or clicks (see [docs/tooling.md](../tooling.md#listening)). A `[warn]` is a suspicion until its picture, or the code, confirms it: a sound that loops may end abruptly on purpose.
- **The state beside the shots.** If the game calls `golib.SetShotState`, every shot comes with `frame-NNNNNN.json`. If it doesn't, add an untracked file of QA's that does, which changes nothing in the game: `qa_state.go`, with `//go:build qa_state` and an `init` that calls `golib.SetShotState` with what the plan needs, then take shots with `--tags qa_state`. Put in it the scene, what is open, the score or progress, and what a picture is hard to read for: where the camera is and what it looks at, and where the player, the enemies and moving hazards are, so `--crop` can be aimed at them. In a 3D game this is most of what the pictures can't tell you. `examples/platformer/state.go` is an example of the function; say in the report that the game could keep one.
- Read the game's own debug and test helpers: a debug build, an autopilot, a playtest bot, a tour of its screens, a `--save` format, a way to skip an intro. They are the fastest way into the game; the design file usually names them. A bot the game already has plays its rules better than one you write in an hour.

## 3. Check the data against itself

Most games carry tables: levels, upgrades, missions, achievements, translations. Write tests over them (see step 4 for where) that check what no single unit test does:

- Every id a table refers to exists: a mission's reward, an upgrade's requirement, a level's next level.
- Nothing is orphaned: every level, upgrade, mission and achievement can be reached from the start, by walking the graph from step 1.
- Targets can be met: a mission that asks for 50 of something the game only has 40 of, an achievement whose value stops growing before its target, a price higher than a currency's cap.
- Texts agree with numbers: where a description states a value, compare it with the value the rule uses.
- Every asset the code names exists, and every map loads (`Map.Err`). `golib.ListAssets` gives the files.
- Every text has every language, and formats keep their verbs.

## 4. Play the rules without a window

Shots can't tell that level 12 can't be finished or that the game stalls after an hour. Tests can: the game's rules run in a test with no window (see "Testing a game" in [framework/README.md](../../framework/README.md#testing-a-game)), thousands of times faster than play.

- **Drive the rules with a bot.** If the game has one already, a playtest or an autopilot, use it. Otherwise write the simplest player that makes progress: buy the cheapest thing, take the first exit, press the button when it is lit. Call `golib.SetRandomSeed` first, and run several seeds.
- **Look for a stall.** Play until the end, or until nothing has changed for a long time: no currency grew, no level was finished, nothing can be bought. A stall is a softlock: save the state that shows it.
- **Play badly too.** The player who spends everything on the wrong upgrade, never buys one, sells what they need, dies at once, or does things out of order is the one who finds the softlock. Try each choice the game lets a player regret.
- **Check invariants every update**: no number below zero that shouldn't be, no NaN or infinity, nothing outside the level, counts that only grow never shrinking, a total equal to the sum of its parts.
- **Puzzles**: solve every level with a search, as [making-a-game.md](making-a-game.md) says.
- **Save and load in the middle**: marshal what the game saves, load it into a new game, and compare. Then load a save with fields missing, of the wrong kind, and from an older version if the game has had one.

Put these tests in the game's folder, in files named `qa_<topic>_test.go`, each with a build tag of its own, `qa_<topic>` (`//go:build qa_progress`), so the game's normal tests don't run them and one file that doesn't compile doesn't stop the others. Helpers more than one file needs go in `qa_helpers_test.go`, built with any of them (`//go:build qa_flow || qa_rules || qa_progress`); give each file's own helpers its topic as a prefix, so the files also build together. Name a test that proves a bug `TestQABug...`, and fails while the bug is there, and one that checks something that holds `TestQACheck...`, so a run's `[fail]` lines are the bugs: `golib test <game> --tags qa_flow,qa_rules --run 'TestQA'` runs them all, `--run TestQABug` the proofs. They are untracked files in the game's repository: never commit them. List them in the report; the author keeps the ones worth keeping.

**Play the whole game in a test** with `golib.NewPlaythrough` ("Playing a game in a test" in [framework/README.md](../../framework/README.md#playing-a-game-in-a-test)): it runs the game's scenes update by update, with no window, with input in `golib shot`'s script form counted from the next update, so a test presses Enter, looks at the state, then decides what to press next, and `RunUntil` waits for a scene or an event. It is how to check the flow between screens with each device: press Esc, P, Start and Back in every state; open one window over another; click outside everything; and play thousands of updates of random input from seeds you write down, checking the game's invariants after every `Run`. `Play` scripts from a bot or from random input as the test goes, and `Script()` gives back the whole run as one script, its updates counted from the first: write it to `build/<game>/qa/scripts/<name>.txt`, and `golib shot <game> <frames> --input @build/<game>/qa/scripts/<name>.txt` shows the same run in pictures. Write scripts by hand with a gap between two presses of one key, `Space@10 Space@12`: `Space@10 Space@11` is one hold, one press. `Draw` doesn't run in a playthrough: what a game changes only there, such as a camera moved in `Draw`, is checked in shots.

Tests save in memory (see [framework/README.md](../../framework/README.md#testing-a-game)): a saved file that isn't JSON, or that is cut short, can't be tried in one. Read that code instead, and list it for the user to try by hand.

If the rules can't be called without a window, because they are mixed with drawing or input, say so in the report as a limit of what you could test, and lean on shots.

## 5. Play it in pictures

`golib shot` is how you see the game (see [docs/tooling.md](../tooling.md#screenshots)). The same command gives the same pictures, so you play by extending a script: take a shot, look, add input after the last update, take it again.

- **Read the state beside each picture** when the game calls `golib.SetShotState`: `frame-NNNNNN.json` says the scene, the score, what is open. Compare it with the picture: a header that says one thing and a state that says another is a finding.
- **Read small text** with `--crop x,y,w,h`, in the screen's pixels: `frame-NNNNNN-crop.png` is that part of each frame enlarged, so a cut word or a missing letter shows. A picture shrunk to fit your view hides them. A part under 480 pixels wide is enlarged at least twice, one under 240 four times.
- **Look at many frames at once** with `--sheet`: twelve frames of a run in one picture, `build/<game>/shots/sheet.png`, each with its number. Ask for a frame every second or so of a script to see where it went, then open the single frames that matter at full size. A sheet is for layout and flow; read small text in the frame's own file.
- **Cover the list of screens** from step 1: one picture of each, reached as a player reaches it. Tick them off in `plan.md`. Reach far states with `--save` instead of long scripts: write the save by hand, or let a test from step 4 print one.
- **Try each mechanic** as the design states it: do the thing, and take the frames before and after. Then try it at its edges: at the wall, with nothing left, twice at once, at the moment something else happens.
- **Go where the flow isn't meant to**: pause in the middle of a transition, open a window over another, press back on the first screen, confirm twice, hold two opposite directions, click outside everything, press keys the game doesn't use.
- **Each device** the game claims: keyboard, mouse, gamepad (`GamepadA@N`), touch (`Touch@N:X,Y`). A script with a gamepad or touch item changes the prompts the game shows; check they match, on every screen, the HUD and the menus alike. `GamepadName@1:DualSense\sWireless\sController` makes the gamepad a PlayStation one, and `GamepadName@1:Nintendo\sSwitch\sPro\sController` a Nintendo one, for their prompts; a long name shows whether it fits where the game writes it. Mouse and touch coordinates are the screen's pixels, `Config.Width` by `Config.Height`, not the window's.
- **Each language**, at least on the screens with the most text and the longest words, and each setting that changes drawing.
- **The web build**, if the game ships one: the same frames with `--web`, then the desktop's with `--compare`, which says how many pixels differ in each frame and shows them in red.
- **A long run** in pictures, past 120 seconds of the machine's time, needs `--timeout <seconds>`.

In each picture, look for: text cut, overflowing or over other text; a letter missing from its font; a number formatted two ways; something drawn outside the screen or under what should be under it; a prompt for the wrong device; a state the header shows and the screen contradicts; leftovers of the screen before.

Read the command's output as well as the pictures: a `[fail]` line for a missing frame means the game ended early, which is a crash or a quit to explain.

## 6. Stress it

- **Long runs**: the bot from step 4 for hours of game time; a shot at a late frame of a script that does nothing, and one that holds a key.
- **Random input**: a script of random keys, clicks, gamepad buttons and pauses from a seed you write down, a few thousand updates long, several seeds, played with `golib.NewPlaythrough` in a test, which is thousands of times faster than shots. A panic, an error from `Run` or a broken invariant is a finding, with the seed and the script as its proof; cut the script down to the part that matters, and take a shot of it.
- **Saves at the edges**: empty, everything at its top, numbers at their largest, each window's state saved open if the game saves that.
- **Numbers at the top**: a counter past what its text has room for, a currency past what its type holds.

## 7. Check every finding again

Before a finding goes in the report:

1. Reproduce it from nothing with one command. Make the script or the test as short as it can be and still show it.
2. Find the cause in the code, to the file and line, or say that you couldn't.
3. Read the design again: is it on purpose, or a known difference? In a port, what the original does too is the author's call: report it, marked as inherited.
4. Merge it with others that have the same cause.

With subagents: give each area of the plan to one (progress, the mechanics, saved data, the flow between screens and input), with its own test file and build tag, and its own `--out` folders for shots. A subagent may be unable to write `.md` files: have each return its findings as text, in the report's form, and write `report.md` yourself. Run every proof yourself before it goes in the report, and merge what two agents found apart; a finding two found is a strong one.

## 8. The report

`build/<game>/qa/report.md`:

```markdown
# QA of <game>, <date>

Version <game.json's version>, commit <hash> of the game's repository, GoLib commit <hash>, on <system>. For one of GoLib's examples, only GoLib's commit.

## Summary
What was tested, in three lines, and the count of findings by severity.

## Findings

### 1. <What is wrong, as a player would say it>  [blocker | major | minor | cosmetic]
- **Kind**: crash | softlock | progress | mechanic | data | text | drawing | input | saving
- **What happens**: ...
- **What should happen**: ..., and where the design says so
- **To see it**: `golib shot ...` or `golib test ... --run ...`, and evidence/<file>.png
- **Cause**: file:line, and why
- **Fix**: what would fix it, in a line; not done

## Suspicions
Read in the code, not reproduced.

## Covered
The plan's lists, with what each was checked by.

## Not covered
What you couldn't check, and what the user should try by hand. Most reports list sound, feel and difficulty, real gamepads and their names, the window losing focus (`Config.PauseUnfocused`), other window sizes and fullscreen, other systems, a damaged save file on disk, and what the web build does in a real browser beyond pictures.

## Tests written
The qa_*_test.go files, and what each proves.
```

Severity, with an example of each:

- **blocker**: a player can't finish the game, or loses progress they didn't choose to lose: a level that can't be done, a crash on a screen every player reaches, a save that stops being written.
- **major**: a mechanic or a screen many players meet is broken, or progress is lost by a choice the game said was safe: a pause option "checkpoints are kept" that loses the checkpoint, a key that throws the player out of the game the first time they press it.
- **minor**: wrong, but in the way of few, or with a way round: a prompt that names the keyboard's key to a gamepad player, a reward counted late.
- **cosmetic**: only seen: text that overflows, a picture a pixel off, a camera that hides the player for a moment.

End with a summary to the user in their language: the blockers and majors in a line each, where the report is, and what to try by hand.

## When GoLib is what's missing

If the QA keeps needing something `golib` doesn't do, that is a change to GoLib, not something to work around in the game: say so to the user, and see [contributing.md](../contributing.md).
