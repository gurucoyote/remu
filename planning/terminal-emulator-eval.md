# Terminal Emulator Evaluation

Date: 2026-03-26
Project: `tools/go/ptyshare`

## Why evaluate now

`ptyshare` has reached the point where the current `termstate` layer is no longer a harmless prototype detail.

Current issues:

- `internal/termstate/model.go` depends on `unsafe` and reflection into `govte` internals
- `internal/session/query.go` has become a second terminal-behavior layer for replies
- the existing tests are now strong enough to act as a migration contract for the emulator layer

So the question is no longer whether to evaluate alternatives, but which alternative is the best next adapter target.

## Current `ptyshare` contract

The current emulator integration only needs to satisfy a relatively small public contract:

- `Feed([]byte)`
- `Resize(rows, cols)`
- `Snapshot() -> { rows, cols, cursor row/col, alt-screen flag, visible text }`
- ability to reconstruct a stopped session by replaying `stream.rec`
- enough query/reply support for unattended TUIs

The existing integration tests assert behavior around:

- shell prompts
- prompt redraws
- alternate-screen enter/leave
- BusyBox `less`
- BusyBox `vi`
- `vim -Nu NONE -n`
- unattended `vi` / `vim`
- command-line prompt teardown
- search prompt / jump behavior

That means any swap must be judged against real `ptyshare` behavior, not just library API shape.

## Evaluation criteria

Priority order:

1. exported screen state without `unsafe`
2. plain visible text snapshot
3. cursor position and alt-screen state
4. resize support
5. terminal replies through a public hook
6. fit with current `ptyshare` tests
7. long-term suitability for review / screen-reader features

## Candidate 1: `github.com/danielgatis/go-headless-term`

### Strengths

- very direct fit for the current `ptyshare` contract
- `Terminal.String()` already returns visible screen content as plain text
- `CursorPos()` and `IsAlternateScreen()` are exported
- `Snapshot()` exists if richer review data is needed later
- `WithPTYWriter(...)` / `SetPTYWriter(...)` provide an explicit response path for terminal replies
- many operations that `ptyshare` currently patches manually are already exported on the terminal itself

### Local spike result

A direct local probe showed:

- `CSI 6n` produced a cursor-position reply via the PTY writer
- `CSI > c` produced a device-attributes reply via the PTY writer
- `OSC 10/11` color queries did not produce a reply in the same simple probe

That means it can already replace at least the most important parts of `query.go` with a public API.

### Risks

- the library is scoped as a headless VT220-style terminal, not a promise of full xterm behavior
- it may still fall short on some `vim` edge cases
- if `ptyshare` later needs very specific xterm/private-mode behavior, additional gaps may appear

### Migration shape

This looks like the lowest-risk first adapter:

- replace current `Model` internals with `headless-term`
- remove most of the `unsafe` access layer
- route terminal replies through `PTYWriter`
- keep `ptyshare`'s current snapshot struct as an adapter boundary

## Candidate 2: `github.com/charmbracelet/x/vt`

### Strengths

- richer emulator surface than the current `govte` wrapper
- exported cell access, cursor position, alt-screen state, render/string output
- explicit handler registration for CSI / DCS / OSC / ESC
- likely stronger long-term fit if `ptyshare` grows toward more advanced observer tooling

### Risks

- the package lives in `charmbracelet/x`, which is explicitly described as experimental with no backwards-compatibility promises
- `Render()` is ANSI-styled output, so plain-text snapshot extraction may still require a custom adapter over cell data
- reply behavior is less immediately obvious than with `headless-term`; it likely needs either the input/read path or custom handlers
- the package surface is broader and more ambitious, which increases migration uncertainty for the first swap

### Migration shape

This looks like the higher-upside but higher-uncertainty option:

- stronger long-term candidate if `ptyshare` later needs deeper terminal semantics
- weaker immediate fit for a fast removal of `unsafe` and `query.go`

## Candidate 3: `github.com/hinshun/vt10x`

### Strengths

- real terminal-state object with cells, cursor, and mode flags

### Weaknesses

- older/smaller ecosystem signal
- less clear migration path from current `ptyshare` needs
- no strong reason to prefer it over the first two candidates

## Candidate 4: stay on `govte`

### Strengths

- zero migration cost in the short term
- already integrated and partially tested

### Weaknesses

- leaves `unsafe` / reflection debt in place
- keeps `query.go` as a separate behavior layer
- continues the current pattern of patching around missing public surfaces

This is no longer the right default unless the library evaluation turns up worse-than-expected gaps in the alternatives.

## Current recommendation

After the deeper evaluation, the recommended order is:

1. prototype a `go-headless-term` adapter first
2. keep `x/vt` as the second candidate if the first adapter fails the existing `vim` / BusyBox tests or limits later review work

Reason:

- `go-headless-term` matches the current `ptyshare` snapshot contract more directly
- it already exposes the reply path `ptyshare` needs
- it offers the fastest path to deleting `unsafe` and shrinking `query.go`
- `x/vt` still looks promising, but as the more ambitious second move, not the first one

## Proposed evaluation sequence

1. add a tiny internal emulator adapter interface under `internal/termstate`
2. implement a `go-headless-term` spike behind that interface
3. run the current integration suite unchanged
4. compare failures:
   - real regressions
   - current tests that were encoding prototype quirks
5. only if needed, repeat with `x/vt`

## Success criteria for the first adapter spike

- no `unsafe` or reflection in `termstate`
- current shell/prompt tests still pass
- BusyBox `vi` / `less` / `vim` tests remain mostly green
- `CSI 6n` and DA behavior can move onto the emulator's public reply path
- `query.go` shrinks or becomes narrowly limited to behavior the emulator truly does not handle

## Explicit non-goal

This evaluation is not yet a commitment to a full screen-reader architecture change.

The immediate goal is much smaller:

- replace the fragile emulator seam with a more defensible one
- preserve the current `ptyshare` user-facing behavior
- make later review/screen-reader work safer to build on

## Spike outcome

The first adapter spike used `go-headless-term` behind the existing `termstate`
API.

Outcome:

- `govte` was removed from the `termstate` core
- `unsafe` / reflection access in `internal/termstate/model.go` was deleted
- the existing `ptyshare` unit and integration suite stayed green

At this point the evaluation is no longer hypothetical:

- `go-headless-term` is the current emulator seam
- `query.go` still exists, but the most fragile part of the previous design has been removed
- the next emulator-level decision is whether to migrate more reply behavior into the emulator path or to only revisit that if tests reveal further gaps

Current boundary after the first follow-up pass:

- screen-state modeling is on `go-headless-term`
- cursor-position reply handling can safely use the emulator path under the existing no-clients policy
- DA / DA2 and OSC 10/11 replies remain explicit in `query.go`

Reason:

- `go-headless-term` identifies itself as VT220 (`ESC[?62;c`) through its public handler, which does not match the previous `ptyshare` `ESC[>...c` contract for `ESC[>c`
- OSC 10/11 reply behavior is not yet proven strongly enough against the current `ptyshare` expectations

So the correct near-term move is not "move all replies into the emulator". It is:

- keep the response shim narrow
- only migrate reply classes into the emulator when tests prove the behavior matches what `ptyshare` wants

This boundary is now covered by runtime tests:

- unattended `CSI 6n` reply path
- unattended `ESC[>c` reply expectation
- unattended OSC 10/11 color-query replies
