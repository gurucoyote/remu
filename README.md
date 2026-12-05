# remu

`remu` is an early Go prototype for a shared PTY/session tool.

Current goals:

- one PTY-backed shell or command per session
- one controller, many viewers
- explicit acquire/release semantics
- durable raw-stream recording and later replay
- zero-config defaults

Stable repo-local binary:

```sh
/root/remu/tools/go/bin/remu
```

Build it with:

```sh
/root/remu/scripts/build-remu.sh
```

Current CLI workflow:

```sh
/root/remu/tools/go/bin/remu new shared
/root/remu/tools/go/bin/remu attach shared
/root/remu/tools/go/bin/remu control shared
/root/remu/tools/go/bin/remu clear shared
/root/remu/tools/go/bin/remu rm shared
/root/remu/tools/go/bin/remu detach shared
/root/remu/tools/go/bin/remu release shared
/root/remu/tools/go/bin/remu current
/root/remu/tools/go/bin/remu screen shared
/root/remu/tools/go/bin/remu screen --watch shared
/root/remu/tools/go/bin/remu screen-line shared
/root/remu/tools/go/bin/remu screen-word shared
/root/remu/tools/go/bin/remu screen-search prompt shared
/root/remu/tools/go/bin/remu prompt
```

Inside a shared session, single-session management commands default to the current session if you omit the name. This applies to:

- `status`
- `screen`
- `screen-line`
- `screen-word`
- `screen-search`
- `control`
- `release`
- `detach`
- `replay`
- `kill`
- `clear`
- `rm`

In the normal two-party case, `control` promotes the sole viewer to controller and `release` works without requiring client IDs.
If a viewer temporarily takes control from an existing controller, a later `release` or detach returns control to the previous controller if that client is still attached.

Current interactive controls while attached:

- preferred sequence: `Ctrl-G c` force-take control
- preferred sequence: `Ctrl-G r` release control
- preferred sequence: `Ctrl-G d` detach
- fallback: `Ctrl-\` detach
- fallback: `Ctrl-]` force-take control
- fallback: `Ctrl-/` release control

This is still a Gate 1 prototype. The session runtime is real enough for local same-user experimentation, but the protocol and UX are still evolving.

Example setup:

```sh
# terminal 1
/root/remu/tools/go/bin/remu new shared

# terminal 2
/root/remu/tools/go/bin/remu attach shared

# hand control to the other attached side
/root/remu/tools/go/bin/remu control shared

# clear old recorded history from a stopped session
/root/remu/tools/go/bin/remu clear shared

# remove a stopped session completely
/root/remu/tools/go/bin/remu rm shared

# wildcard bulk cleanup (quote globs so the shell does not expand them locally)
/root/remu/tools/go/bin/remu kill 'shared-*'
/root/remu/tools/go/bin/remu rm 'old-*'

# detach the sole viewer from another shell
/root/remu/tools/go/bin/remu detach shared

# release control so nobody owns input
/root/remu/tools/go/bin/remu release shared

# from inside the shared shell, print the current session name
/root/remu/tools/go/bin/remu current

# inspect or replay later
/root/remu/tools/go/bin/remu status shared
/root/remu/tools/go/bin/remu screen shared
/root/remu/tools/go/bin/remu screen --watch shared
/root/remu/tools/go/bin/remu screen-line shared
/root/remu/tools/go/bin/remu screen-word shared
/root/remu/tools/go/bin/remu screen-search token shared
/root/remu/tools/go/bin/remu replay shared
```

Inside the shared shell, `REMU_SESSION` is also set, so prompt integration is possible if desired.

Prompt helper:

```sh
/root/remu/tools/go/bin/remu prompt
```

It prints a short marker such as `[remu:shared] ` when run inside a shared session and prints nothing outside one.

Automatic prompt injection:

- if `remu` starts a Bash shell itself, it injects the session marker into `PS1` automatically
- if `remu` starts a Bourne-style shell such as `sh` or BusyBox `ash`, it injects the marker through `ENV`
- this covers the common `remu new <session>` flow and explicit starts such as `remu start <session> -- /bin/bash` or `remu start <session> -- /bin/sh`
- arbitrary commands still use the manual helper path
- pass `--no-prompt` to `new` or `start` to disable automatic prompt marker injection

Minimal Bash example:

```sh
PS1='$(/root/remu/tools/go/bin/remu prompt)'"$PS1"
```

Stopped-session behavior:

- `attach <session>` replays prior recorded output if the session is stopped, then starts a fresh live session under the same name and attaches to it
- `screen <session>` shows the current rendered text snapshot for a running session, or reconstructs one from the recorded stream for a stopped session
- `screen --watch <session>` polls and redraws the current rendered snapshot until the session stops or you interrupt it
- `screen-line <session>` shows one visible line, defaulting to the cursor line
- `screen-word <session>` shows the word around the cursor on the visible screen
- `screen-search <query> <session>` searches the visible screen text and returns the first match with line and column
- `replay <session>` replays prior recorded output only
- `kill`, `clear`, and `rm` treat sessions without a live reachable control socket as stopped, even if old metadata or socket files remain on disk

Current TUI limitation:

- shared shell control and handoff work
- full-screen TUIs such as `vim` can be driven through the shared PTY
- `remu` now maintains a text-only sidecar rendered-screen model for snapshots and review commands
- the current integration coverage now includes real BusyBox `less`, BusyBox `vi` live edit flow, and `vim -Nu NONE -n` startup, cursor-motion, command-line prompt, insert-mode, and search flows
- live resize is now covered too: `remu` updates the PTY geometry, persists the new rows/cols, and the integration suite exercises a running `vim` instance across resize, command-line/search prompts, and prompt teardown
- session children now normalize `TERM` away from `dumb`, so TUIs started through `remu` get a sane interactive terminal baseline even when the launcher environment is non-interactive
- session children now also start with `LINES` and `COLUMNS` seeded from the initial PTY size, and when `new` / `start` are launched from a real terminal they inherit that terminal's current rows and cols instead of always booting at 24x80
- `remu` now also intercepts a very small set of terminal probes centrally, currently focused on the safer startup queries observed from `vim` such as device-attribute and color probes
- cursor-position queries (`CSI 6n`) are only answered centrally when no terminal clients are attached; with live attached clients they are still left alone so `remu` does not interfere with interactive shell editing
- passive viewer rendering is still rough because that model is not yet a full terminal review engine and is still being hardened for real TUIs
- `screen` and `screen --watch` are the first practical consumers of that sidecar model
- session sockets live under `XDG_CACHE_HOME`; a deep cache path plus a long session name exceeds the Unix socket path limit and fails at startup with a timeout error rather than a clear message
- the next major technical boundary is terminal query/response behavior for TUIs that probe the terminal more deeply, especially cursor-position queries; `remu` still models output far more than it emulates a full terminal
