# Screen JSON schema, version 1

`remu screen --json <session>` prints one JSON object. The schema is versioned
with `version`; a consumer must check it and may reject anything it does not
know.

The same object is returned for a running session (live screen from the daemon)
and for a stopped one (rebuilt from `events.jsonl`, or from `stream.rec` for
recordings that predate the event file).

## Top level

- `version` (number, currently `1`): schema version.
- `rows`, `cols` (numbers): screen geometry.
- `cursor_row`, `cursor_col` (numbers): cursor position, 1-based. `1:1` is the
  top left cell.
- `alternate` (bool): true while the program uses the alternate screen (vim,
  less, most full-screen programs).
- `text` (string): the screen as text, lines separated by `\n`, trailing
  padding removed. This is the same text plain `remu screen` prints.
- `spans` (array): styled runs, see below. Never null, an empty screen gives
  `[]`.
- `updated_at` (RFC 3339 timestamp): when the sidecar last changed its model.

## Spans

Each span is a run of neighbouring cells on one line that share one style:

- `row` (number): 1-based line.
- `col` (number): 1-based column of the first cell of the run.
- `text` (string): the run's text, without trailing spaces.
- `fg`, `bg` (string, optional): `#rrggbb`. Omitted when the cell uses the
  terminal's default colours; those are the theme defaults of the sidecar, not
  colours the program asked for.
- `bold`, `dim`, `italic`, `reverse`, `strikethrough` (bool, optional): omitted
  when false.
- `underline` (string, optional): `single`, `double`, `curly`, `dotted` or
  `dashed`; omitted when the run is not underlined.
- `link` (string, optional): hyperlink target, when the program emitted one.

Rules a consumer can rely on:

- Spans appear in screen order. Gaps between spans are unstyled cells; the gap
  is `next.col - (span.col + length of span.text)`.
- Spaces that only pad a line are not reported as spans.
- Everything the sidecar does not model is simply absent, never guessed. Blink,
  cursor shape, and the terminal's scrollback are not part of this schema.
- Colours are the emulator's resolved values, not the escape sequence that
  produced them. `red` and `\033[31m` both show up as `#cd3131`.

## Example

    remu screen agent --json

```json
{
  "version": 1,
  "rows": 24,
  "cols": 80,
  "cursor_row": 5,
  "cursor_col": 1,
  "alternate": false,
  "text": "golang #\nERR UND REV",
  "spans": [
    {"row": 2, "col": 1, "text": "ERR", "fg": "#cd3131", "bold": true},
    {"row": 2, "col": 5, "text": "UND", "underline": "single"},
    {"row": 2, "col": 9, "text": "REV", "reverse": true}
  ],
  "updated_at": "2026-12-05T22:26:16+01:00"
}
```

## Readable form

`remu screen --attrs <session>` prints the same information as plain text, one
line per screen row:

    <cols>x<rows>, cursor row <r> column <c>
    04: [bold, fg=#cd3131]ERR[/] [underline=single]UND[/] [reverse]REV[/]

The attributes of a run stand in square brackets before its text; `[/]` closes
the run. Rows without content are left out, except the row the cursor is on,
which appears as `(empty)`.

## Adding fields

New optional fields may be added inside a version; consumers must ignore fields
they do not know. Anything that changes the meaning of an existing field
requires a new `version`.
