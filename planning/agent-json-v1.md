# Agent JSON, version 1

Everything an agent queries is available as JSON with an explicit `version`.
Consumers must check the version and ignore fields they do not know. The screen
schema has its own document: `planning/screen-json-v1.md`.

## status --json

`status --json` carries `last_input_from` and `last_input_at` once someone has
written into the session through `send`, `expect` or `tmux send-keys`. Typing at
an attached terminal leaves no mark.

`status` answers from the daemon when one is reachable and only falls back to
`session.json` for a session whose daemon is gone. With `--socket` (or
`REMU_SOCKET`) it talks to that address instead of the cache tree, so status
works for a forwarded session that has no local files.

One object:

- `version` (number, `1`).
- `session` (string).
- `running` (bool): the daemon answers right now.
- `held` (bool, optional): the child ended, the session is kept alive on
  purpose (`start --hold`).
- `pid` (number): daemon process id.
- `rows`, `cols` (number): screen geometry.
- `controller` (string, optional): client that owns input right now.
- `clients` (array of strings, optional): attached client ids.
- `command` (array, optional): the child's argv.
- `started_at` (timestamp).
- `ended_at` (timestamp, optional).
- `exit_code` (number, optional): the child's exit status, negative when it
  died from a signal.
- `bytes_recorded` (number): bytes in `stream.rec`.
- `record_path` (string): absolute path of the raw recording.

## expect --json

`remu expect` prints one object when `--json` is given:

```json
{
  "version": 1,
  "session": "demo",
  "condition": "expect",
  "matched": true,
  "rejected": false,
  "text": "total 4",
  "line": 3,
  "column": 1,
  "at": "2026-12-06T11:37:06.504174533+01:00"
}
```

`text` is the whole screen line that contained the match, the same text `wait`
reports. `matched` and `rejected` are never both true. A timeout prints no
object: it is exit code 4 with a message.

## list --json

`{"version": 1, "sessions": [...status objects...]}`, sorted by name. The
sessions were last seen in `session.json`; a session whose daemon is gone still
appears with `running: false`.

## current --json

`{"version": 1, "session": "name"}` for the session the shell is running in
(`REMU_SESSION`). Without a session the command fails with exit code 1.

## diff --json

`remu diff <session> <snapshot.json>` compares the current screen with a file
written by `remu screen --json` and prints only the differences. Exit codes:
0 identical, 1 different, 3 session missing, 2 unreadable snapshot.

With `--json`:

```json
{
  "version": 1,
  "session": "demo",
  "equal": false,
  "changes": [
    {"line": 3, "old": "golang #", "new": "golang #ls"},
    {"line": 4, "new": "file.txt"}
  ]
}
```

`line` is the line number on the side where the line exists: a replaced line
names its old line, an added line its new line.

## wait --changed

`remu wait <session> --changed [--timeout 5s]` returns as soon as the screen
text differs from the state when the wait started. The JSON form is the usual
wait result with `condition: "changed"` and the same `changes` array as diff.
Timeout is exit code 4.

## Text output

`status` without `--json` prints one line, one fact after the other:

    demo: running, pid 4242, 80x24, controller c1, 2 attached, 1.5 KB
    alt: stopped, pid 0, 40x10, exit code 7, ended 2026-12-05 22:00:00, 999 B
    keep: held, pid 99, 80x24, child exited with 0, 2.0 KB

`list` without `--json` keeps its tab separated lines
(`name<TAB>state<TAB>pid=<n><TAB>bytes=<n>`). `current` prints the bare name.

Sizes are decimal (KB, MB, GB) with one decimal, not raw byte counts.
