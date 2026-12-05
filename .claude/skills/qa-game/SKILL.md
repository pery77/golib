---
name: qa-game
description: Test a GoLib game to find what is wrong with it - crashes, softlocks, broken progress, mechanics that don't work, data and text that disagree, screens that draw wrong - and write a report with proof. Use when the user asks to QA, test, playtest, audit or look for bugs in a game in this project.
argument-hint: "<game> [what to focus on]"
---

# QA a game

Request: $ARGUMENTS

1. Read `docs/ai/qa-a-game.md` in full and follow it. The playbook is the source of truth; this skill only starts it.
2. The first word of the request is the game, a folder in `games/` or `examples/`; the rest, if any, is what to focus on, and narrows the plan to it. With no game named and one game in `games/`, that is the one; with several, ask which.
3. Report, don't fix: change nothing in the game unless the user asks after reading the report. What you add, `qa_*_test.go` files and a `qa_state.go`, is untracked, behind QA's own build tags, and never committed.
4. In a large game, split the plan's areas among subagents, each with its own test file, build tag and `golib shot --out` folders. They return their findings as text; you run every proof again and write the report.
5. Talk to the user in their language. Everything written to files stays in English.
