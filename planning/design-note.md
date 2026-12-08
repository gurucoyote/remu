# Shared PTY + Screen Model Design Notes

Date: 2026-03-25
Project context: `atch` exploration and possible Go reimplementation

## Goal

Build one tool that supports both:

- shared shell/session access for a human and Codex-style agent
- machine-readable observation of terminal UIs such as `vim` and other ncurses/full-screen apps

The intended workflow is simpler than `tmux` for the human, while still providing enough structured state for an agent and later for accessibility tooling.

The deeper product goal is not "a better `atch`" or "a simpler `tmux`". It is a terminal collaboration substrate that can later support machine observation and accessibility without forcing the user through pane/window complexity.

## Three Layers Of Truth

This project should treat terminal interaction as three separate kinds of truth:

### 1. Live PTY truth

What the shell or TUI is actually doing.

- one real PTY
- one real process/session tree
- raw terminal I/O preserved for attached interactive clients
- persistent capture of the terminal stream for later replay

### 2. Interaction truth

Who is allowed to act on that PTY right now.

- one active input owner at a time
- multiple viewers/observers possible
- explicit acquire/release semantics
- release on detach/disconnect

### 3. Rendered-screen truth

What a human, agent, or screen reader can meaningfully perceive from the PTY output.

- sidecar VT parsing
- current rendered screen model
- cursor and viewport state
- review/speech built on top of that model

These layers must remain separate. If they collapse into one representation, the implementation will either become a crude `tmux` clone or a tangled accessibility prototype with a weak session core.

## Core product idea

The system should preserve the strongest property of `atch`:

- one real PTY running the shell or command
- multiple local clients can attach to the same live session
- raw terminal I/O is preserved for the live attached clients
- the session can record the terminal stream so a past interaction can be replayed later, but only when recording was explicitly asked for

On top of that, add a sidecar terminal-state layer:

- parse PTY output with a VT100/xterm-style parser
- maintain a virtual screen model of what is currently rendered
- expose screen snapshots and review operations to agents and future accessibility layers

This aims to combine:

- `atch`-style transparent shared PTY access
- explicit, opt-in session recording and replay (the capability `atch` gives, not its default)
- enough rendered-screen understanding to make TUI observation and assistance practical
- a path toward a screen-reader/review tool similar in spirit to `yasr` / `fenrir`

The primary identity of the tool should be:

- collaboration infrastructure first
- terminal intelligence second
- accessibility platform third

That order matters. The later layers depend on the first one being trustworthy and conceptually clean.

## Non-goals for the first phase

Do not start with:

- panes/windows/layout management like `tmux`
- multi-user permission sharing across Unix users
- full accessibility stack from day one
- semantic understanding of `vim` or any specific TUI
- solving simultaneous typing/input arbitration immediately

Those can come later if needed.

## Why not just use tmux?

`tmux` solves some of the observation problem because it owns a screen model and can capture pane state. But it also inserts a terminal emulation layer and carries pane/window/session complexity that this project is trying to avoid.

This design should instead:

- keep raw PTY passthrough as the primary live path
- maintain screen state as a sidecar model for observation/review
- avoid turning the user-facing tool into a full terminal multiplexer

## Architectural layers

### 1. Session core

A Go daemon owns a PTY and launches the shell or target command.

Responsibilities:

- create and manage the PTY
- launch child process/session
- maintain Unix socket for local clients
- fan out PTY output to attached clients
- forward client input into the PTY
- persist the raw stream and session metadata for later replay
- manage attach/detach lifecycle and session metadata

This layer should be designed around a shared terminal situation rather than `tmux`-style pane abstractions:

- one process world
- multiple participants
- explicit control ownership
- inspectable session state
- recorded history, only when recording was asked for

### 2. Raw stream fanout

The daemon should forward PTY output to attached clients with minimal interference.

Principle:

- live viewers should receive the original stream
- screen modeling happens in parallel, not by mutating the visible stream
- raw stream capture for replay also happens in parallel, not by changing the live stream

This preserves compatibility with advanced terminal features better than tmux-style full mediation.

The recording layer belongs to the first-class session substrate as a capability, not as a default. It stays off unless someone asks for it:

- recording appends raw PTY output durably, including everything typed into the child
- it records enough timing and resize metadata to support useful replay
- it allows later inspection/replay even after the live session has ended or disconnected
- it is switched on explicitly, at start or at runtime, and its state is visible in `status` - never silently on

Why opt-in: the stream holds everything the child printed and everything typed into it, including passwords, tokens and private text. A capture nobody asked for is keylogger territory, and a shared session is exactly the setting where the other participant does not expect a transcript. The live screen model covers the function remu exists for - one shared session, observation, measurement. Durable history is an extra that the requester turns on, and turning it off must leave the live session untouched.

### 3. Terminal-state sidecar

All PTY output should also be fed into a VT parser / terminal emulator library.

Responsibilities:

- maintain current rendered screen contents
- track cursor position
- handle wrapping and scrolling
- support alternate screen
- seed initial `LINES`/`COLUMNS` environment from PTY size so unattended TUIs have a sane startup size baseline
- when launching from a real terminal, carry the creator terminal's rows/cols into the child PTY instead of always booting sessions at a fixed default size
- treat live resize as part of screen-truth correctness too: the PTY, persisted session metadata, and sidecar screen model should stay aligned as controllers change terminal size
- answer basic terminal queries for the PTY child when TUIs probe for device attributes or colors, with cursor-position queries handled only under constrained conditions because they can interact badly with interactive shell editing
- retain enough history or snapshots for review
- optionally track attributes when needed for later accessibility work

This layer is the key enabler for agent observation of TUIs.

### 4. Observer/read-only API

Expose screen-state queries without requiring the observer to parse the raw stream.

Initial capabilities:

- get current rendered screen as text
- get cursor row/column
- get current mode summary (normal vs alternate screen, dimensions)
- get selected line or rectangular region
- get diffs/since-last-update snapshots

Potential transport:

- local Unix socket RPC
- simple JSON protocol
- read-only attach mode for tools

Observer should be a first-class role from the beginning, even before screen parsing exists. Clients should not all be treated as equivalent attachers. The minimum useful distinction is:

- controller candidate
- viewer
- later: agent observer

This is important for Codex-style workflows and for future review/speech layers.

### 5. Review / screen-reader layer

Build review operations on top of the screen model rather than the PTY stream directly.

Early commands:

- read current line
- read current word / character around review cursor
- search visible screen
- move review cursor independent of application cursor
- read full screen / top-to-cursor / cursor-to-bottom

Later additions:

- speech synthesis integration
- sound icons
- bookmarks / regions
- table navigation and structured review concepts

## Go implementation direction

Go is a good fit for the core because it provides:

- solid PTY/process control via existing packages or direct syscalls
- strong concurrency for daemon/client/event fanout design
- easy local RPC over Unix sockets
- a path to a clean modular codebase

Suggested package split:

- `session/` or `internal/session/`: PTY, process lifecycle, clients, attach/detach
- `control/`: ownership, acquire/release, viewer/controller roles
- `stream/`: raw PTY fanout, durable capture, replay, history
- `termstate/`: VT parser integration and screen model wrappers
- `protocol/`: message types and local RPC protocol
- `cmd/daemon`: main long-running daemon
- `cmd/client`: CLI attach/query client
- `review/`: screen review operations
- `speech/`: optional TTS integration later

CLI direction:

- use `cobra` from the start for subcommands and flag parsing
- keep command shapes obvious and few
- prefer strong defaults over configuration files
- treat zero-config behavior and KISS as design constraints, not aspirations

## Relation to YASR and Fenrir

Relevant lessons from neighboring projects:

### YASR

Useful precedent:

- wraps a shell in a PTY
- intercepts input/output
- maintains a screen model from terminal output
- provides review-mode navigation separate from application cursor

This is very close to the intended long-term direction.

### Fenrir

Useful precedent:

- modular architecture
- separation of input driver, screen driver, remote control, and speech/sound
- review mode as a first-class feature

The main lesson is to keep the layers separate from the beginning.

## First milestones

### Milestone 1: Go parity with minimal `atch`-like behavior

- start a shell/command in a PTY
- attach from multiple local clients
- detach and reattach cleanly
- explicit controller/viewer distinction
- one active input owner at a time
- acquire/release semantics
- release on detach/disconnect
- opt-in raw-stream recording, off unless requested
- replay of prior session output after disconnect or process exit, for the time recording was on
- no screen model yet required

### Milestone 2: Sidecar rendered screen snapshots

- feed PTY output into VT parser
- maintain current rendered screen state
- expose a CLI or RPC command to dump the current visible screen
- verify against common TUIs, especially `vim`

This is the critical proof point.

### Milestone 3: Agent-observer support

- add a read-only observer client mode
- expose cursor/screen snapshot queries cheaply
- make Codex-style observation of a live TUI practical

### Milestone 4: Review mode

- implement screen review cursor and commands
- line/word/character reading operations
- search on visible content

### Milestone 5: Speech / screen reader features

- pluggable TTS backend
- basic reading commands wired to speech output
- keymap/review UX inspired by `yasr` / `fenrir`

## Approach And Sequencing

The implementation should begin as a daemon/client system, not as a single wrapper binary with ad hoc control behavior.

This means:

- define a control protocol early
- keep input ownership explicit
- preserve raw stream fidelity
- keep recording/replay in the core contract as an opt-in capability, off by default
- add rendered-screen modeling only as a sidecar

The special key sequence for grab/release can exist in the human client, but internally it should map to explicit control messages such as:

- attach
- detach
- input
- resize
- status
- acquire
- release

This avoids coupling session control to shell/application input and creates a clean seam for later observer, review, and speech features.

## Product Framing

The unit of the system is not a pane or window. It is a shared terminal situation:

- one shell or TUI process world
- multiple participants
- explicit control state
- opt-in stream history
- optional machine-readable rendered state
- later, alternate presentations such as review mode or speech

That framing is a better fit for the actual goals than trying to emulate `tmux`.

## Roadmap Gates

The project should advance through value gates rather than assuming the long-term architecture is automatically justified.

### Gate 1: Shared-shell handoff is genuinely useful

Question:

- Is the shared-shell workflow with human/Codex handoff better than current workarounds?

Required signs:

- attach/detach is reliable
- ownership is clear
- handoff for passwords/prompts is low-friction
- recording, when explicitly enabled, preserves useful context after disconnect or session exit
- with recording off, a stopped session has no screen left and `status` says so
- the system feels safer and simpler than using `tmux` for the same purpose

If this fails, the foundation is wrong and later layers should not be added yet.

### Gate 2: The sidecar screen model is good enough for real TUIs

Question:

- Can the rendered-screen layer survive `vim` or similar redraw-heavy TUIs well enough to be useful?

Required signs:

- current visible screen can be dumped accurately enough
- cursor/alternate-screen behavior is mostly correct
- the output is helpful for agent observation, not just technically interesting

If this fails, the project risks becoming an attractive technical exercise without real user value.

### Gate 3: Review/speech adds real value beyond snapshots

Question:

- Does a review/speech layer materially improve use over simple screen snapshots?

Required signs:

- line/word/character review is coherent
- search/review navigation is useful
- speech or review commands improve human workflows rather than just demonstrating feasibility

If this fails, accessibility features need rethinking before they grow further.

## Key design constraints

- Preserve raw stream fidelity for live attached terminals.
- Keep durable recording/replay in the first-layer substrate as an opt-in capability: off by default, state visible, no silent capture.
- Keep screen modeling as a sidecar, not the user-facing transport.
- Avoid tmux-style pane/window complexity unless it becomes unavoidable.
- Design for local same-user collaboration first.
- Treat TUI observation and accessibility as first-class use cases, not afterthoughts.
- Build collaboration infrastructure first, terminal intelligence second, accessibility third.
- Default to zero-config behavior wherever sensible.
- Prefer a small, legible CLI and protocol over configurable cleverness.

## Open questions

- Which Go VT parser / terminal emulator library is the best fit?
- How much terminal attribute state is needed in the first screen model?
- Should scrollback belong to the raw session layer, the terminal-state layer, or both?
- Which shape takes the recording switch: a flag at start, a `record on|off` command at runtime, or both - and what does a stopped session report when no recording exists?
- What should the observer protocol look like for low-friction agent use?
- When input arbitration is added later, should it be ownership-based or mode-based?
- How should speech/review keybindings coexist with raw terminal passthrough?

## Immediate next step

Write a control-protocol note for the Go daemon/client model:

- client roles
- attach semantics
- acquire/release rules
- release-on-detach behavior
- status reporting

That should come before VT parser selection, because the collaboration substrate is the first value gate.

## Decision 2026-12-08: one screen, and what compatibility means

Decided while adding the tmux and screen surface:

- A session stays one PTY, one child and one screen. No windows, no panes, no
  splits, no layouts, no server, no tmux wire protocol, no control mode.
- The reason is the three layers of truth: live PTY, input control, rendered
  screen. A pane tree would need a fourth truth (which pane has focus, which
  pane is visible) and every command would have to prove it stays out of the
  other three. A second screen also breaks the promise that the sidecar and the
  human see the same thing.
- Compatibility serves agent familiarity, not feature parity. An agent already
  carries the task in its own context; it needs the calls it knows to work
  (`new-session -d -s`, `send-keys`, `capture-pane -S`, `has-session`,
  `kill-session`, `screen -dmS`, `-ls`, `-X stuff|hardcopy|quit`), not tmux's
  window model underneath.
- A verb that needs a window or a pane is a usage error (exit 2) with a reason
  that names the replacement: one session per task. Silently ignoring it would
  let an agent believe it reads the screen it just split.
- Configuration is exactly two behaviour variables, `REMU_PREFIX` and
  `REMU_HISTORY`, both with a documented default and both a call error (exit 2)
  when malformed. No config file: a flag or a variable at the call site is
  visible in the command that behaved differently. `REMU_CACHE_HOME`,
  `REMU_SOCKET` and `XDG_CACHE_HOME` stay what they are - addressing, not
  behaviour.
