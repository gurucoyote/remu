# Changelog

All notable changes to remu. The format follows Keep a Changelog, and the
version numbers are Semantic Versioning. Before 1.0 the CLI and the JSON shapes
may still move; each change that does is listed here.

## [0.1.0] - 2026-12-08

The first tagged release. It packages the shared-terminal core together with the
compatibility surface an agent needs to find its usual calls.

### Added

- Sessions: one PTY, several viewers, one holder of input, explicit
  acquire/release/release-on-detach, `start`, `new`, `attach`, `detach`,
  `control`, `release`, `kill`, `clear`, `rm`, `list`, `status`.
- A rendered screen beside the PTY: `screen`, `screen --json`, `screen-line`,
  `screen-word`, `screen-search`, `diff`, `wait`, `expect`, and the versioned
  JSON shapes.
- Readable scrollback: `screen --history`, `screen --from-line`, and
  `tmux capture-pane -S -N|0|-`. The ring size is `REMU_HISTORY` (default 1000,
  `0` keeps the visible screen only).
- A configurable prefix: `REMU_PREFIX` (default `C-g`) with `c` take control,
  `r` release, `d` detach. `Ctrl-\`, `Ctrl-]` and `Ctrl-/` reach the child again,
  which restores SIGQUIT, vim's tag jump and undo in editors that use it;
  `--classic-keys` brings the old single-key bindings back.
- tmux spelling: `remu tmux new-session -d -s name [command]`, `send-keys`
  (with `-l` for literal text), `capture-pane -p -S`, `has-session`,
  `list-sessions`, `kill-session`, `wait-for`. A binary named `tmux` speaks the
  same verbs through `argv[0]`.
- screen spelling: a binary named `screen` answers `-dmS name [command]`, `-ls`,
  `-S name -X stuff|hardcopy|quit`, and tolerates `-p N`.
- `replay --text` prints a recording as readable text (escape sequences drop
  out, a progress bar keeps its last state) and `--timestamps` prefixes each
  line with its arrival time.
- Opt-in recording and replay: `--record`, `--record-max`, `replay`,
  `replay --timing`, `replay --steps`, `record`, and `--hold` for inspecting a
  session whose child has exited.
- `REMU_CACHE_HOME`, `REMU_SOCKET` and `--socket` for addressing a session
  elsewhere, including a forwarded socket.

### Changed

- `attach` on a stopped session no longer restarts it silently: it prints the
  last recorded screen, names the child's exit code and exits with 3. The old
  behaviour is available as `attach --restart <name>`.
- Exit codes are documented per verb: 0 success, 1 failure, 2 a wrong call, 3 a
  missing session, 4 a timeout, 5 a controller clash. The screen spelling keeps
  screen's own 0/1, and `wait-for --exit` passes the child's status through.

### Documented

- The scope decision: one screen per session, no windows, panes, splits, server,
  wire protocol or control mode, and what compatibility means instead
  (`planning/design-note.md`).
- The two behaviour settings, `REMU_PREFIX` and `REMU_HISTORY`, with no config
  file, and the rule that a malformed value is a call error.
- A dated status in `planning/target-and-harness-gap.md` that separates the
  measured gaps which are now closed from the ones that stay.
