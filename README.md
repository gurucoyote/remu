# remu

remu shares one real terminal between a person and an agent, and lets the agent
measure what happens inside it.

- One PTY, many viewers, one holder of input. A human attaches with an ordinary
  terminal; an agent writes keys and reads state without a TTY. Detaching or
  ending one side never kills the other.
- The screen is a second truth. Next to the raw byte stream remu keeps a
  rendered screen, so an agent can ask what is on the screen, on which line, and
  where the cursor is, instead of guessing from escape sequences.
- Measuring is a command, not a library: `status`, `list`, `screen`, `diff`,
  `wait` and `expect` answer in JSON with exit codes, and `expect` does send,
  wait and compare in one call. A shell script or an agent can act on that.
- Recording is opt-in: with `--record` a session keeps raw bytes with
  timestamps, geometry changes, the exit code and who typed. Off by default,
  because the stream holds everything typed into the child, passwords included.
- Local by default. One Unix socket per session, ssh for the remote case, and
  nothing to configure.

This is useful when an agent has to drive a TUI program - vim, less, a pager, a
menu - and cannot fake its screen. remu keeps three answers apart on purpose:
what the child really wrote, who owns input right now, and what the sidecar
believes the screen shows. A shortcut that lets one grow into another is the
failure this tool exists to avoid.

Goals:

- one PTY-backed shell or command per session
- one controller, many viewers
- explicit acquire/release semantics
- opt-in raw-stream recording and later replay
- a non-interactive path for agents: send input, read the screen, read status
- zero-config defaults

What it is not: no panes, windows or layouts, no tmux wire protocol (only the
common commands are mapped), no browser terminal.

## Scope: one screen per session

A session is one PTY, one child and one screen. There are no windows, panes,
splits or layouts, no tmux server, no wire protocol and no control mode. That is
a decision, not a gap: the rendered screen is a second source of truth beside the
PTY, and a pane tree would need a third one that every command has to keep out
of the other two. `planning/design-note.md` records the reasoning.

The tmux and screen spellings exist so an agent finds the calls it already uses;
they promise familiarity, not feature parity. A verb that needs a window or a
pane is refused with exit 2 and a reason, and the reason names the replacement:
one session per task.

## Two settings

Two environment variables change behaviour. Everything else is a flag, and there
is no config file: a setting belongs to the call that behaved differently.

| variable | default | meaning |
| --- | --- | --- |
| `REMU_PREFIX` | `C-g` | the prefix key of an attached client; `C-x` with a letter, nothing else |
| `REMU_HISTORY` | `1000` | lines of scrollback the screen model keeps; `0` keeps the screen alone |

A malformed value is a call error (exit 2), never a silent fallback.
`REMU_CACHE_HOME`, `REMU_SOCKET` and `XDG_CACHE_HOME` say where sessions live and
how they are reached; they are addressing, not behaviour.

## Build

```sh
./scripts/build-remu.sh      # writes bin/remu, version from git describe
go build ./... && go vet ./... && go test ./...
```

All examples below use `bin/remu`; call that path or put it on `$PATH`.

## A human and an agent, one terminal

The point of remu is that both work in the same session at the same time.

```sh
# terminal 1: the human starts a real shell and stays in it
bin/remu start shared
bin/remu attach shared

# elsewhere, without a TTY: the agent reads and types into the same session
bin/remu screen shared --json
bin/remu send shared --text "ls -l" --as agent
bin/remu expect shared --wait "total" --as agent
bin/remu status shared       # ... last input from agent
```

Both see the same screen and the same child process. The human keeps the
terminal and takes input with `control`; the agent writes into the PTY from
outside and never takes the session away. If the human holds input, `send`
refuses and names that client unless `--force` is given, and `status` says who
typed last.

`new <session>` combines start and attach for when you want to sit in the
session right away:

```sh
bin/remu new work -- /bin/bash
```

When the work is done:

```sh
bin/remu kill shared
bin/remu rm shared
```

Inside a shared session, single-session commands default to the current
session, so `bin/remu status` or `bin/remu screen` need no name:

- `status`, `screen`, `screen-line`, `screen-word`, `screen-search`
- `control`, `release`, `detach`, `replay`, `kill`, `clear`, `rm`, `send`, `wait`

## Agent workflow without a terminal

This path needs no TTY and works from a script:

```sh
bin/remu start agent-demo -- /bin/sh
bin/remu send agent-demo --text "echo hallo" --as agent
bin/remu send agent-demo --key enter
bin/remu wait agent-demo --text hallo --timeout 5s
bin/remu expect agent-demo --send "ls -l" --wait "total" --as agent
bin/remu screen agent-demo
bin/remu status agent-demo
bin/remu status agent-demo --json
bin/remu list --json
bin/remu kill agent-demo
bin/remu rm agent-demo
```

What the agent gets from this, and could not get from a plain subprocess:

- the screen as text with cursor position (`screen`, `screen --json`), plus
  line and word lookups and attributes on request
- a diff against an earlier snapshot (`diff`), so a step can be proven to have
  changed something
- waits that report where a match appeared (`wait --text`), not just that it did
- one call with one exit status for send-wait-compare (`expect`)
- a record of raw bytes, geometry, exit code and who typed, which survives the
  session

`send` writes only into the PTY input; it never attaches and never takes
control:

- `--text "..."` sends the text followed by Enter (`--no-enter` drops the Enter)
- `--raw "..."` sends exactly those bytes, no Enter appended
- `--key enter|tab|esc|ctrl-c` sends one key
- if an attached client owns input, `send` refuses and names that client unless
  `--force` is given

Exit codes, the same across commands:

- 0 the command did what it said
- 1 anything else that failed (a missing file, a failed write)
- 2 bad invocation: unknown flag, missing argument, unknown command or session
- 3 the session is missing, stopped, or its daemon is gone
- 4 a wait ran into its timeout
- 5 an attached client controls the session and `--force` was not given
- with `wait --exit` the child's own exit code is the answer

`remu version` (or `--version`) prints the build: version, platform, VCS
revision and whether the tree had uncommitted changes.

Driving a TUI works the same way, for example `vim`:

```sh
bin/remu start edit -- vim -Nu NONE -n notes.txt
bin/remu screen edit                     # wait until the file is drawn
bin/remu send edit --text ":q!"
```

## Waiting instead of sleeping

`wait` blocks until a condition holds, so a script does not need sleep-and-poll:

```sh
bin/remu wait agent-demo --text "password:" --timeout 10s
bin/remu wait agent-demo --idle 300ms
bin/remu wait agent-demo --exit                  # returns the child's exit code
bin/remu wait agent-demo --text hallo --json
```

- `--text` matches the rendered screen, case-insensitive unless
  `--case-sensitive` is given
- `--idle` fires when no output arrived for the given duration
- `--exit` returns the child's exit code as the command's exit status
- `--timeout` gives up after a duration; without it, `wait` waits without limit
- `--json` prints `condition`, `line`, `column`, `idle_ms`, `exit_code` and `at`
- `wait` reads the sidecar state over the control socket; it does not attach and
  does not block the daemon

Exit codes of `wait`: 0 condition met, 2 bad invocation, 3 session missing or
stopped, 4 timeout. With `--exit` the child's code wins. Exactly one of
`--text`, `--idle`, `--exit` may be given; combining them is rejected instead of
silently picking one.

## Child commands and `--`

`start` and `new` stop parsing their own flags at the session name, so
everything after it belongs to the child:

```sh
bin/remu start probe -- vim -Nu NONE -n notes.txt
bin/remu start probe vim -Nu NONE -n notes.txt   # same thing, no separator
```

A leading `--` is optional and is dropped. A child that ends immediately makes
`start` return at once with a message naming the cause instead of waiting for a
socket that will never appear; `bin/remu rm <session>` removes such a session.
For a one-shot child, use `start` only if you want its output recorded, and
read it afterwards with `replay`.

Own flags go before the session name, because parsing stops there. `--hold` is
such an own flag:

```sh
bin/remu start --hold probe -- /bin/sh -c 'echo done; exit 7'
```

A held session keeps its last screen, its exit code and its recording after the
child ends: `status` reports `held`, `screen`, `screen --json` and `attach` show
the frozen screen, `attach` stays read-only with a message, and `send` refuses
with the same explanation. `kill` stops a held session by signalling the
daemon, after that it is a normal stopped session and `rm` can remove it.

## Socket address and forwarding

Every command accepts `--socket <path>`, and `REMU_SOCKET` sets the same thing
for a whole shell. The session's other files are looked up next to the socket,
so a forwarded socket carries the session with it.

- `status`, `screen`, `screen --json`, `screen --attrs`, `send`, `wait` and
  `attach` answer from the daemon; they need no local metadata.
- `list` with `--socket` shows the one session behind that socket.
- `kill` and `rm` need the session folder on the host that runs the daemon and
  say so instead of pretending the session is missing.
- Own flags still go before the session name: `remu status --socket P demo`.

A forwarding is one line once the paths are known:

```sh
ssh -L /home/me/remu.sock:/home/me/.cache/remu/sessions/demo/control.sock host
bin/remu status --socket /home/me/remu.sock demo
```

### What was measured

Probe on 06.12.2026 with a throwaway `sshd` on `127.0.0.1:2244` (own host key,
own config) and a session whose socket lived in its own directory. The client
used only the forwarded socket file, never the session folder:

- `ssh -N -L <local.sock>:<remote.sock>` works: `status`, `screen`,
  `screen --json`, `send`, `wait --text`, `diff` and `list` all answer.
- `ssh -N -R <remote.sock>:<local.sock>` works in the other direction.
- The server must allow stream-local forwarding in that direction. With
  `AllowTcpForwarding local` in `sshd_config`, the reverse direction is refused
  ("request to remote forward to path ... was denied"); `AllowStreamLocalForwarding
  all` plus `AllowTcpForwarding yes` made it work.
- The client needs `-o StreamLocalBindUnlink=yes`, otherwise a leftover socket
  file blocks the bind.
- A socket path over roughly 107 bytes fails with `bind: invalid argument`;
  `start` now names that line from `daemon.log` instead of only reporting that
  no socket appeared.

Honest limit: client and server were on the same machine, so this proves the
forwarding and the client end, not a real network's latency or path length
across operating systems.

## tmux commands

`remu tmux <verb>` maps the tmux verbs that agents and scripts use. There is no
tmux server, no tmux wire protocol and no pane tree: each verb calls the remu
command with the same meaning.

| tmux | remu | notes |
| --- | --- | --- |
| `new-session -d -s s cmd...` | `remu tmux new-session -d -s s cmd...` | starts detached like `remu start`; the words are one shell command (`$SHELL -c`), as in tmux; `-s` is required, `-x`/`-y` set the size |
| `send-keys -t s key...` | `remu tmux send-keys -t s key...` | keys are literal and no Enter is appended; `Enter`, `Tab`, `Space`, `Escape`, `BSpace` and `C-a`..`C-z` are translated; `-l` sends every word unchanged |
| `capture-pane -t s -p` | `remu tmux capture-pane -t s` | exactly the text `remu screen` prints; `-S -N` includes N scrolled-off lines, `-S -` everything the session kept |
| `list-sessions` | `remu tmux list-sessions` | one line per live session, `<name>: running`; exit 1 when none is running |
| `has-session -t s` | `remu tmux has-session -t s` | 0 while running, 1 otherwise |
| `kill-session -t s` | `remu tmux kill-session -t s` | same as `remu kill`, without the confirmation line |
| `wait-for channel` | `remu tmux wait-for -t s --text X`, `--idle D`, `--exit` | tmux waits on named channels; remu waits on the screen, on quiet output or on the child |

Exit codes: 0 success, 1 for any failure including a missing session, 2 for a
wrong call. One exception, on purpose: `wait-for --exit` returns the child's own
status, like `remu wait --exit`.

A verb that needs a window or a pane - `new-window`, `split-window`,
`select-pane`, `list-panes` - is refused with exit 2 and a message that names the
way out: one session per task. They are not silently ignored, because an agent
that believes it opened a window would read the wrong screen next.

Deliberately missing beyond that: layouts, keybindings, `attach-session` and the
control mode (`-CC`). Those need a server architecture remu does not have; the
idea is written down in `planning/transport.md`.

## A binary named tmux or screen

A symlink with the right name makes the familiar call work without a wrapper
script, because the binary reads its own name:

```sh
ln -s /root/remu/bin/remu ~/bin/tmux
ln -s /root/remu/bin/remu ~/bin/screen
tmux new-session -d -s build -- bash
tmux send-keys -t build 'make test' Enter
tmux has-session -t build && tmux capture-pane -p -S -50 -t build
```

A command that ends at once ends the session: unlike tmux, remu has no server
that keeps the window around, so `new-session -d -s x ls` reports that the
session ended and leaves the screen for reading until `remu rm x`. Start a
shell, a server or a long job when the session should stay up.

As `screen` it speaks screen's command line:

| screen | effect |
| --- | --- |
| `screen -dmS name [command]` | start detached, like `remu start name command` |
| `screen -ls` | one line per live session, `<name>` and `(Attached)` or `(Detached)`; exit 1 when none |
| `screen -S name -X stuff TEXT` | type TEXT literally, no Enter; `-p N` is accepted and ignored |
| `screen -S name -X hardcopy [file]` | write the visible screen to file, or to stdout without a file |
| `screen -S name -X quit` | stop the session |

`screen -r`, `-x` and a bare `-S name` would attach; remu refuses them and points
at `remu attach`, which is where the prefix key lives. Everything after
`-dmS name` belongs to the child, so `screen -dmS b /bin/sh -c 'make test'` keeps
its `-c`.

Exit codes follow screen's habit rather than remu's table: 0 on success and 1 for
any failure, including a wrong command line, because a script that checks screen's
status only knows those two. The tmux spelling keeps 0/1/2 as described above.

Keep the symlink out of a directory that shadows a real tmux or screen if you use
both: name it in a separate directory and put that first on PATH.

## Script mode: one call

`remu expect` does send, wait and compare in one command, so a shell script
needs one exit status instead of a chain:

```sh
bin/remu expect demo --send 'ls -l' --wait 'total' --reject 'Permission denied'
```

- `--send TEXT` is typed first, with Enter (`--no-enter` suppresses it).
- `--wait TEXT` must appear on the rendered screen.
- `--reject TEXT` fails as soon as it appears and is checked before `--wait`, so
  a failure can never be read as success.
- `--timeout` defaults to 10s; `0` waits without limit. `--case-sensitive`
  matches exactly, `--force` sends while another client controls the session.
- `--json` prints the versioned result from `planning/agent-json-v1.md`.

Exit codes: 0 matched, 1 rejection text found, 2 wrong call, 3 session missing,
4 timeout. A script that needs several steps calls `expect` once per step.

## Who typed that

A mark inside the terminal is impossible without disturbing the program: every
byte shown there is input to whatever runs - vim would see it as keys. So the
mark lives in remu's own layer:

- `send`, `expect` and `tmux send-keys` take `--as NAME` (default `cli`, `cli`
  and `tmux`). An agent should say `--as agent`.
- The daemon records each marked write as an `input` event in `events.jsonl`
  with `from` and `bytes`, and sets `last_input_from`/`last_input_at` in
  `session.json` and in `status`.
- The bytes themselves are never stored in the event: typed input can hold a
  password. `stream.rec` still holds the raw session as before.
- Typing at an attached terminal is not marked; that is the human by
  definition, and it leaves no event.

`remu status demo` then reads `demo: running, ..., last input from agent`.

## Attached controls

- the prefix key is `Ctrl-G`; `REMU_PREFIX` moves it (`C-a`, `C-b`, ...). It is
  always one Ctrl letter - a printable key as prefix would make typing unsafe
- `Ctrl-G c` take control, `Ctrl-G r` release control, `Ctrl-G d` detach
- `Ctrl-\`, `Ctrl-]` and `Ctrl-/` reach the child, because programs need them:
  Ctrl-\ sends SIGQUIT, Ctrl-] is vim's tag jump, Ctrl-/ is undo in some editors
- `--classic-keys` on `attach` or `new` brings the old single-key bindings back
  (Ctrl-\ detach, Ctrl-] take control, Ctrl-/ release), for muscle memory
- `remu detach <session>` detaches an attached client from outside, which works
  even when no prefix is at hand

In the normal two-party case `control` promotes the sole viewer, and `release`
works without client ids. If a viewer takes control temporarily, a later
`release` or detach returns control to the previous controller.

## Sessions, recording, replay

- session state lives under `$XDG_CACHE_HOME/remu/sessions/<name>/`
  (`control.sock`, `session.json`)
- `--record` adds `stream.rec` and `events.jsonl`; without it nothing is
  written, the live screen and every command still work, and a stopped session
  has no screen left to rebuild (`screen` and `replay` say so)
- `stream.rec` is the raw byte stream, unchanged, for measurements
- `events.jsonl` is the second truth: every output chunk with its timestamp,
  every `resize` with rows and cols, and the `exit` with the child's code
- output events store an offset and a length into `stream.rec` instead of the
  bytes themselves (measured: a 1 MB recording with 3,632-byte chunks left an
  event file of 25 KB instead of 1.4 MB); old event files keep their inline
  payloads and are read the same way, and an offset past the end of the
  recording is an error rather than a silently short screen
- the recording stops after `--record-max` bytes per run (64 MiB by default,
  `0` records everything): the session keeps running, clients keep receiving
  output, one `record_cap` event and a `daemon.log` line say where the file
  ended. The cap counts from the start of the run, so a restarted session
  records again instead of stopping at its first byte; pass the flag before the
  session name (`start --record-max 0 shared`), because everything after the
  name belongs to the child command
- `record on|off|status <session>` switches a running session without touching
  it: off stops the bytes, on writes a `record_on` event carrying how many
  bytes were never recorded, so a replay cannot pretend the gap was empty
- `screen <session>` shows the rendered text of a running session, and rebuilds
  a stopped one from the event file at the geometry that was in force for each
  stretch; recordings that predate the event file fall back to `stream.rec`
- the screen model keeps lines that scrolled off the top: `REMU_HISTORY` sets
  how many (default 1000, `0` keeps none, so `screen` shows only the visible
  screen again). `screen --history N` prints up to N of those lines above the
  screen, `--from-line M` starts at retained line M; `remu tmux capture-pane
  -S -N` and `-S -` are the tmux spelling of the same read
- `status` and `session.json` carry `exit_code` once the child has ended
- `start --hold` keeps the session after the child exits: `status` says `held`,
  the screen stays readable through the daemon, input is refused with the exit
  code named, and `kill` ends it
- `status`, `list` and `current` print readable text by default; `--json` gives
  the versioned schema from `planning/agent-json-v1.md`
- `screen --watch <session>` redraws until the session stops or you interrupt;
  do not use it as a long-running background watch with a screen reader
- `screen-line`, `screen-word`, `screen-search <query> [session]` read the
  visible screen at the cursor
- `screen --json <session>` prints the versioned screen schema with attribute
  spans (fg, bg, bold, reverse, underline), documented in
  `planning/screen-json-v1.md`; `screen --attrs` prints the same as one
  readable line per row
- `wait <session> --changed` returns as soon as the screen text differs from
  the start of the wait; the result carries the changed lines
- `diff <session> <snapshot.json>` compares the screen with a saved
  `screen --json` snapshot: exit 0 identical, 1 different, 3 session missing
- `replay <session>` dumps the recorded raw output
- `replay --timing <session>` writes the output again with the recorded gaps
- `replay --steps <session>` prints one plain-text frame per recorded geometry,
  so the wrapping before and after a resize stays visible
- `replay --text <session>` prints the recording as readable text: colours and
  cursor codes drop out, a progress bar keeps its last state, and
  `--timestamps` puts the arrival time in front of each line. It exists only
  where `--record` wrote the stream, because a text log holds the same content
- `attach <session>` on a stopped session prints its last recorded screen and
  stops with the child's exit code (3); it never restarts by itself
- `attach --restart <session>` asks for that start: it replays the old output,
  then runs the same command again under the same name, and keeps recording if
  the session was recorded
- `kill` stops a session, `clear` drops its recording, `rm` removes it entirely
- `kill` and `rm` accept shell globs; quote them so your shell does not expand
  them locally (`bin/remu rm 'old-*'`)
- `kill`, `clear` and `rm` treat a session without a reachable control socket
  as stopped, even if old metadata or socket files remain
- `list` and `status` call a session whose daemon no longer runs `dead`
  (`status` exits 3 then), and `send` and `wait` say the daemon is gone instead
  of timing out; `prune` removes those leftovers, `prune --dry-run` only names
  them and `prune --older 24h` leaves recent ones alone
- a deep cache path plus a long session name can exceed the Unix socket path
  limit; both `start` and every client name the path and the 107-byte limit
  instead of a bare `bind: invalid argument`

## Prompt marker

Inside a shared session `REMU_SESSION` is set, and `bin/remu prompt` prints a
short marker such as `[remu:shared] ` (and nothing outside a session).

Automatic injection:

- for `bash` the marker goes into `PS1` through an injected rc file
- for `sh` or BusyBox `ash` it goes through `ENV`
- this covers `new` and explicit starts such as `bin/remu start s -- /bin/sh`
- arbitrary commands use the manual helper:

```sh
PS1='$(bin/remu prompt)'"$PS1"
```

- `--no-prompt` on `new` or `start` turns injection off

## Terminal queries

TUIs ask the terminal questions at startup. remu answers them itself, so the
answer never depends on which terminal is attached, and the questions never
reach a client:

| query | answer |
| --- | --- |
| `CSI c`, `CSI 0c` (DA1) | VT220 with ANSI colour, `CSI ?62;22c` |
| `CSI >c` (DA2) | `CSI >0;115;0c` |
| `CSI 6n` (cursor position) | from the screen model |
| `CSI 18t` (size in chars) | from the screen model |
| `CSI 14t` (size in pixels) | from the screen model, 10x20 pixel cells |
| `CSI ?<n>$p` (DECRQM) | "not recognised", `CSI ?<n>;0$y` |
| `OSC 10;?`, `OSC 11;?` | white on black |

Deliberately not answered: palette queries (`OSC 4`), clipboard (`OSC 52`),
`XTVERSION` (`CSI >0q`), DECRQSS and kitty graphics queries. A program that
depends on those gets silence, not a made-up answer.

## Current limitations

- version 0: the CLI and the JSON shapes are documented, but both may still move before 1.0
- one screen per session: there are no windows, panes or splits, and no server
  that keeps a window alive. A command that ends at once ends the session, and
  the tmux and screen spellings refuse what needs a window (exit 2)
- the sidecar screen model is not a full terminal emulator: it renders text,
  cursor, size and alternate-screen state, not every attribute
- terminal queries are answered by remu, not by the attached terminal: DA2,
  OSC 10/11 and the cursor position (CSI 6n) come from the screen model, so the
  answer is the same with and without a client, but it follows the model when
  model and reality differ
- full-screen TUIs work through the shared PTY and are covered by tests
  (`vim`, `vi`, `less`, live resize); a viewer that attaches gets text, cursor,
  the right screen mode and the colours and attributes as they were last drawn
  (sent as truecolour, so a 16-colour terminal approximates), and leaves the
  alternate screen again on detach
- the common terminal queries are answered (see Terminal queries above); deeper
  ones (palette, clipboard, XTVERSION, kitty graphics) get silence, so a TUI
  that needs them degrades instead of being lied to; `remu` models output more
  than it emulates a full terminal

## Embedding remu (library mode)

A harness (lait and others) can embed remu instead of starting the binary:

```go
s, err := remu.Start(remu.Config{
    Name:    "agent",
    Command: []string{"/path/to/akmesh-shell", "sh"},
    CacheHome: dir,   // or leave empty and set REMU_CACHE_HOME
})
defer s.Stop()
s.Send("ls")
match, err := s.WaitText(ctx, "README", 5*time.Second)
snap, err := s.Screen()
```

The daemon runs as a goroutine in the harness process, so the session ends with
the harness: stopping goes over the control socket (`stop_req`), never by
signalling a pid that is the caller's own; and if the harness dies hard, closing
the PTY master sends SIGHUP to the child. The standalone binary keeps the same
socket stop; the signal path stays only as a fallback for daemons it does not
own.

The agent gets text in and text out - send, screen, wait, stop - and no shell;
the shell that runs underneath is the command the harness chose. remu does not
sandbox that child: if the child must be confined, start a confined one
(`akmesh-shell` applies its policy itself).
