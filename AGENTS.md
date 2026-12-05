# Agent Instructions

remu is a shared PTY session tool: one real terminal session that a human and
an agent can use at the same time, plus a rendered-screen sidecar for reading
and measuring.

This repository is local-only. There is no remote, no push, no pull. Do not
add one or run remote git operations unless the user asks for it.

## Layout

- `cmd/remu/`: CLI entry point.
- `internal/session/`: PTY runtime, daemon, client connections, recording.
- `internal/termstate/`: terminal parsing and the rendered-screen model.
- `internal/control/`: controller/viewer ownership state.
- `internal/app/`: one file per command.
- `planning/`: design notes carried over from the origin repository.
- `scripts/build-remu.sh`: builds `bin/remu`.

## Three layers of truth

Keep these apart, as the design note demands:

- live PTY truth: what the child process actually wrote.
- input-control truth: who owns input right now.
- rendered-screen truth: what the sidecar believes the screen shows.

A shortcut that lets one layer grow into another is the failure this design
exists to prevent, even when tests pass.

## Commands

```sh
go build ./... && go vet ./... && go test ./...
./scripts/build-remu.sh
```

The suite drives real PTYs and real `vim`, `vi` and `less`; tests skip when a
program is missing. After a change to the screen model, run the whole suite,
not a single `-run` case. Run `gofmt -w` on every changed Go file.

## Tickets

This project uses bd. Tracker lives in `.beads/`, prefix `remu`, daemon off.

- `bd ready`, `bd list --all`, `bd show <id>`, `bd update <id> --status in_progress`
- Create a ticket before the commit that closes it, and put the real ID in the
  commit message. Never guess an ID.
- Run `bd export -o .beads/issues.jsonl` before committing ticket changes.
- Close with the commit hash in the reason.

## Conventions

- Code, identifiers, flags, error messages and comments are English. Prose
  documents may be German.
- Commit messages are short, present tense, one logical change.
- Do not commit built binaries; `bin/` and `*.test` are ignored.
- Licence: BSD-3-Clause, Copyright (c) 2026, Guru Coyote. See `LICENSE`.
