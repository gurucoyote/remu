# Review Mode V0

Date: 2026-03-26
Scope: first text-only review operations on top of `ptyshare` screen snapshots

## Purpose

Start the review layer without dragging in speech, keymaps, or a persistent review cursor.

This is the smallest useful step after `screen`:

- prove that review-style operations can be built on the snapshot model
- improve machine and human inspection of a live shared session
- stay aligned with the current Codex/human collaboration use case

The reference influence here is mostly conceptual from `yasr`:

- line review
- word review
- search over the maintained screen state

## Non-goals

V0 should not include:

- speech
- sound icons
- a persistent review cursor
- keybindings inside the attached client
- typing heuristics or screen diffs
- table mode
- bookmarks
- semantic understanding of `vim`

## Commands

V0 should expose three new commands:

### `screen-line [session]`

Return one line of the current rendered screen.

Default behavior:

- read the line under the application cursor

Optional future flags:

- `--line N`

### `screen-word [session]`

Return the word around the application cursor.

V0 definition of word:

- contiguous non-space characters on the cursor line

This is intentionally simple. It is good enough for prompts, shell commands, and many review tasks.

### `screen-search <query> [session]`

Search the current rendered screen text for a substring.

V0 behavior:

- case-insensitive
- return first match only
- print line/column plus the matching line text

## Data model assumptions

These commands should operate only on the current `screen` snapshot:

- visible text
- cursor row/column
- rows/cols
- alternate-screen flag if available

They should not depend on:

- raw PTY parsing in the command layer
- replay history
- input ownership

## Why this is the right cut

This keeps the layering clean:

- PTY/session core stays untouched
- `termstate` remains the source of rendered-screen truth
- review commands become pure consumers of screen snapshots

It also gives immediate value for the current workflow:

- ask what line a prompt is on
- inspect the word under the cursor
- find visible text before taking control

## Success criteria

V0 is successful if:

- commands work for ordinary shell prompts and line-oriented tools
- commands are useful without requiring a live attach
- they work both for running sessions and stopped sessions through the existing snapshot path
- no new coupling to speech or accessibility runtime abstractions is introduced

## Likely next step after V0

If these commands prove useful, the next review milestone should be:

- add a persistent review cursor separate from the application cursor
- add read top-to-cursor / cursor-to-bottom operations
- then consider observer-oriented RPC for agents
