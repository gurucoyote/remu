# ptyshare Next Commands And Recent Fixes

Date: 2026-03-26
Scope: follow-up command roadmap after Gate 1 usability fixes

## Purpose

Capture:

- the fixes just made to the current prototype
- the next command-level features discussed during testing
- the intended user-facing workflow direction

This note is deliberately practical. It tracks concrete CLI behavior rather than broad architecture.

## Recent fixes now in the prototype

The following issues were observed during live testing and addressed:

### 1. `new <session>` on an already-running session

Previous behavior:

- fell through into a confusing socket/file error

Current behavior:

- fails clearly with a "session already exists and is running; use attach or kill" message

### 2. Viewer detach

Previous behavior:

- only available via the attach-client control keystroke

Current behavior:

- command path exists via `detach <session>`
- session-level inference detaches the sole viewer in the common two-party case

### 3. `kill <session>` consistency

Previous behavior:

- sent `SIGTERM` and returned immediately
- `status` could still show `running: true` right after

Current behavior:

- waits for shutdown
- escalates to `SIGKILL` if needed
- returns a clearer final result (`stopped` or `killed`)

### 4. In-session visibility

Previous behavior:

- no explicit command for "am I inside a ptyshare session?"

Current behavior:

- `current` prints the active shared session name
- `PTYSHARE_SESSION` is also set inside the shared shell

### 5. `new` startup race

Previous behavior:

- `new` could race daemon startup and fail before the control socket existed

Current behavior:

- waits for the control socket before attaching

## Current intended CLI workflow

The target is a command-centric model closer to `tmux new` / `tmux attach` than to a special-key driven interface.

Current workflow:

```sh
ptyshare new shared
ptyshare attach shared
ptyshare control shared
ptyshare detach shared
ptyshare release shared
ptyshare current
ptyshare status shared
ptyshare replay shared
ptyshare kill shared
```

Interactive keystrokes still exist as convenience, but they are not the primary UX.

## Next commands and behavior changes discussed

### 1. Smarter dead-session attach/reopen

Desired behavior:

- `attach <session>` on a stopped session should not just fail with a missing socket error
- it should replay previous history and then restart a fresh live session under the same name

Likely behavior split:

- `attach <session>`: attach if running; otherwise reopen from stored history and start fresh
- `replay <session>`: replay only, no restart
- possible future strict mode if needed

This is the highest-value next behavior change because it matches the expected `atch`-like workflow most closely.

### 2. `clear <session>`

Purpose:

- delete recorded history but keep session identity semantics

Expected behavior:

- for stopped sessions: remove recording data cleanly
- for running sessions: likely refuse at first, or only clear persisted history while keeping live state explicit

### 3. `rm <session>` or `delete <session>`

Purpose:

- remove a stopped session completely, including metadata and recording

Expected behavior:

- refuse for running sessions unless `--force`
- remove the session directory from the cache path

This is needed because "killed" and "removed" are not the same operation.

### 4. Better stopped-session messaging

Desired behavior:

- when a session is stopped, commands should say so explicitly
- avoid low-level socket-path errors for user-facing flows

This applies especially to `attach`, `new`, and `status`.

### 5. Viewer terminal-state bug follow-up

Observed by user:

- if the session is killed from the controlling shell, a viewer terminal may remain non-normal afterward

Current state:

- not reproduced reliably in my test runs

Next step:

- keep this open as a concrete bug to re-test after dead-session attach/reopen changes
- likely area: attach client shutdown / raw-mode restoration / terminal cleanup ordering

### 6. Temporary takeover should hand back automatically

Observed by user:

- if client B takes control from client A and later releases or detaches, control currently falls to "nobody"
- client A remains attached as a viewer and must manually reacquire control

Desired behavior:

- a forced takeover should remember the previous controller
- when the temporary controller releases or detaches, control should return to the previous controller if still attached
- if that previous controller is gone, fall back to "no controller"

Implementation stance for v1:

- keep this to a single-level handback rule
- do not build a complex ownership stack yet
- preserve explicit `control --client-id <id>` for directed handoff when the user wants to choose a specific viewer

## Priority order

Recommended implementation order:

1. smarter dead-session `attach`
2. `clear`
3. `rm` / `delete`
4. improved stopped-session error/messages throughout
5. temporary takeover handback
6. investigate viewer terminal cleanup bug if still reproducible

## Design constraint reminders

- keep zero-config as default behavior
- prefer command workflow over hidden special interactions
- keep commands legible and few
- do not make the user think in client IDs unless inference is genuinely ambiguous
- JSON remains a bootstrap control-plane format and is not the intended long-term wire format
