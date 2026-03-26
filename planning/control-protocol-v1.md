# Control Protocol And State Model V1

Date: 2026-03-25
Scope: first implementation target for the Go session core

## Purpose

Define the minimum control model needed to pass Gate 1:

- shared-shell handoff is genuinely useful
- one writer, many viewers
- durable recording/replay
- zero-config by default

This is intentionally small. It is not a general remote terminal protocol.

## Design principles

- KISS over flexibility
- zero-config by default
- one daemon-owned PTY per session
- one active input owner at a time
- many viewers allowed
- raw PTY stream remains the live truth
- control traffic is explicit and out-of-band
- recording/replay is part of the core contract

## User-facing model

The user should experience a session as:

- a named shared terminal
- attachable from multiple local terminals
- one client currently has input control
- other clients can watch
- control can be acquired and released explicitly
- recorded output can be replayed later even if the live session is gone

## Roles

V1 should keep roles minimal:

- `viewer`: receives output, cannot send PTY input
- `controller`: receives output and may send PTY input

Implementation note:

- only one attached client can be `controller` at a time
- all other attached clients are `viewer`
- a disconnected controller automatically relinquishes control

## Session state

Minimum session state:

- session id/name
- process state: starting, running, exited
- active controller client id or none
- attached client list
- PTY size
- recording path
- replay metadata: start time, end time if exited, byte count

Possible Go sketch:

```go
type SessionState struct {
    Name               string
    Running            bool
    PID                int
    ControllerClientID string
    Clients            map[string]ClientState
    Rows               int
    Cols               int
    RecordPath         string
    StartedAt          time.Time
    EndedAt            *time.Time
    BytesRecorded      int64
}
```

## Client state

Minimum client state:

- client id
- role: viewer/controller
- attached time
- tty presence
- last known size

Go sketch:

```go
type ClientState struct {
    ID         string
    Role       string
    AttachedAt time.Time
    Rows       int
    Cols       int
}
```

## Ownership model

The ownership model should be strict and boring.

Recommended V1 rule:

- first attached client becomes controller automatically if no controller exists
- later clients attach as viewers
- a viewer may explicitly acquire control
- acquire fails if another controller exists, unless V1 chooses a single explicit force mode
- release always succeeds if called by the controller
- controller role is released automatically on detach/disconnect

Why this default:

- zero-config
- matches user expectation for the first terminal that creates/attaches to a session
- avoids requiring an explicit acquire step for the common case

## Acquire semantics

V1 should choose one of these and avoid anything more elaborate:

### Option A: conservative acquire

- if no controller exists, acquire succeeds
- if a controller exists, acquire fails

Pros:

- simplest mental model
- least surprising

Cons:

- human takeover may require waiting for release or detach

### Option B: explicit force acquire

- `acquire` fails by default if another controller exists
- `acquire --force` steals control immediately

Pros:

- practical for human intervention
- still explicit

Cons:

- requires clear UI feedback

Recommended:

- V1 protocol should support both plain acquire and force acquire
- human client can bind a special key sequence to one or both

## Release semantics

Release should be straightforward:

- only controller may release
- on release, session has no controller until another client acquires
- on controller detach/disconnect, release happens automatically

Optional future behavior:

- transfer to most recent viewer

Do not add this in V1.

## Resize semantics

V1 resize policy should also be simple.

Recommended rule:

- only the controller's terminal size drives PTY resize
- viewer sizes are ignored for PTY resizing

Why:

- avoids resize fights
- fits the one-writer-many-viewers model

Future observers may query their own preferred render width separately, but that is not a V1 concern.

## Recording and replay model

Recording is part of the core session layer.

V1 should record:

- raw PTY output bytes
- resize events with timestamps
- session start/end metadata

V1 does not need a fancy replay engine. It needs a useful one.

Minimum replay modes:

- `replay dump`: emit recorded output as a plain byte stream
- `replay watch`: play back with approximate timing if timing metadata exists

If choosing only one for the first cut, prioritize:

- `replay dump`

because it is simpler and already preserves value after disconnect or process exit.

## Control messages

These are logical protocol messages, not necessarily the final wire format.

### Session lifecycle

- `attach`
- `detach`
- `status`

### Control

- `acquire`
- `release`
- `resize`

### Data

- `input`
- `output`

### Replay

- `replay_info`
- `replay_dump`

## Suggested wire shape

Keep the first wire protocol embarrassingly simple.

Good candidates:

- length-prefixed JSON messages over Unix sockets
- one control connection per client
- PTY output sent as framed `output` messages or switched into a streaming mode after attach

Important note:

- JSON is a bootstrap choice for the first control-plane iteration, not the intended long-term protocol
- once the full message set and attach/handoff model are clearer, the protocol should likely move toward a smaller framed binary control format closer in spirit to `atch`
- raw PTY output should remain separate from rich structured control as the design matures

Avoid in V1:

- RPC frameworks
- multiplexed substreams
- schema negotiation
- transport abstraction for remote networking

This is local-first infrastructure.

## CLI shape

Use `cobra` from the start.

The CLI should stay small and obvious.

Suggested commands:

- `tool new <session> [cmd...]`
- `tool attach <session>`
- `tool start <session> [cmd...]`
- `tool list`
- `tool status <session>`
- `tool acquire <session>`
- `tool release <session>`
- `tool replay <session>`
- `tool kill <session>`

Suggested global/default behavior:

- bare `tool <session>` means attach-or-create
- no config file required
- sensible default storage path under the user's cache directory

## Human client key handling

The human interactive client may bind special key sequences for:

- detach
- acquire
- force acquire
- release

Important:

- these are client-side escape/control bindings
- they must not be forwarded to the PTY as normal input
- the daemon should only see explicit control messages

This keeps application input separate from session control.

## Storage defaults

Zero-config default:

- session socket/state under the user's cache directory
- durable recording stored alongside session metadata

Suggested shape:

- `~/.cache/<tool>/sessions/<name>/`

Contents:

- socket or control endpoint
- raw recording
- metadata file
- optional replay index later

V1 can keep this even simpler if desired, but the storage should be private to the user and discoverable without configuration.

## What not to add in V1

- panes/windows
- cross-user sharing
- ACLs or per-client permissions
- complex lock queues
- automatic transfer of control
- rendered-screen modeling
- speech/review keymaps
- remote TCP protocol

## V1 success criteria

The model is good enough when:

- a user can run a shell in a named session
- another terminal can attach and watch
- one side can take control explicitly
- detach releases control
- the session remains understandable and predictable
- recorded output is available after the session ends

## Immediate implementation consequence

Before writing the daemon, define:

- exact `cobra` command set
- session directory layout
- control message structs
- acquire/force-acquire behavior
- recording file format for V1
