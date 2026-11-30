# Floating

## Pitch
A strip of three jars along the bottom of the screen, over the desktop. Point at a jar and a balloon floats up over it, outside the strip, with a button that drops a bean in. Everything around the strip and the balloon is still the desktop's: its windows show through, and clicks there reach them.

It is GoLib's example of a game that isn't a rectangle: `Config.Transparent` and `golib.SetMouseAreas`, with `golib.SetWindowFrame`, `golib.SetWindowOnTop`, `golib.SetWindowPosition` and `golib.WorkArea` to keep it at the screen's edge.

## Core loop
Point at a jar, drop beans in it, and go back to what you were doing in another program while the strip stays there.

## Controls
| Input | Action |
| --- | --- |
| Pointer over a jar | Opens its balloon; it closes when the pointer leaves the jar and the balloon |
| Click on "Drop a bean" | One more bean in that jar |
| Click on the x at the strip's right end, or Esc while the game has the keyboard | Quit |

## Rules
No score and no end: three counters.

## Screens
One scene, in `play.go`. The window is as wide as the part of the monitor free for windows and 316 pixels high: the strip, 96 high, and 220 of clear room over it for the balloons. The screen has the window's size (`Config.WindowScale` 1), cleared with `golib.Blank` every frame.

The game's areas, told to `golib.SetMouseAreas` every update, are the strip and, while a balloon is open, the rectangle from the balloon down to its jar, so the pointer keeps the mouse on its way up to the balloon.

Under `golib shot` there is no monitor: the screen is 1280 by 316 and the pictures keep the opacity, clear where the desktop would show.

## Tuning
The layout's sizes are at the top of `world.go`.

## Later
Nothing planned: it stays small, to be read.

## Changelog
- 2026-11-30: made, with `Config.Transparent` and `golib.SetMouseAreas`.
