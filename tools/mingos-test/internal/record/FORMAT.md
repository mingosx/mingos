# The pass record, format version 1

`mingos-test` owns this format (`mingos-test.pass-record` in its
`--help`, under `formats`). A verdict (`go tool mingos-test verdict
<commit>`) whose every selected test passed leaves one record, so that the
same content judged again under the same settings is recognised instead of
run again. The Go package beside this file
(`github.com/mingosx/mingos/tools/mingos-test/internal/record`) reads and
writes records (`Store`, `Decode`); `samples/` holds the owner's samples,
each named after the outcome it must give (`ok*.json` decodes,
`<problem>*.json` is refused with that problem).

A record is a derived cache: deleting any record, or the whole directory,
loses nothing — the next verdict of that content runs again.

## Where

One directory per user, built on the cache base directory:

- macOS and Linux: `$XDG_CACHE_HOME/mingos/test` when `XDG_CACHE_HOME`
  holds an absolute path, otherwise `$HOME/.cache/mingos/test`. A relative
  `XDG_CACHE_HOME` is ignored, as the XDG Base Directory specification
  says.
- Windows: `%LOCALAPPDATA%\mingos\test`.

Every verdict's summary names the directory and the variable it came from
(`verdict.records`).

## One file per record

The file is `<64 hex digits>.json`: the digits of the record's `key`. A
file is replaced in one rename (written to a temporary file `.tmp-*` in
the same directory first); files not ending in `.json` are not records.

```json
{"min_reader_version": 1, "min_writer_version": 1,
 "key": "sha256:<64 lower-case hex digits>",
 "written": "2026-12-15T04:00:00Z", "attempt": 1,
 "fingerprint": "sha256:<64 lower-case hex digits>",
 "passed": [{"package": "example.invalid/m/p", "test": "TestX", "tier": 1}]}
```

- `min_reader_version`, `min_writer_version` (integers, both required): the
  oldest format version that may read this record, and the version that
  wrote it. Any change to the format raises the writer version; a change an
  older reader would misread raises the reader version too. A change to
  what goes into the key raises the writer version.
- `key` (string): `sha256:` and the lower-case hex SHA-256 of everything
  the verdict's outcome depends on (below). Nothing of what goes into it is
  written anywhere in plain text.
- `written` (string, RFC 3339 with a zone): when the record was written,
  by the writer's clock.
- `attempt` (integer, at least 1): which real run of this key passed — 1,
  or one more than the attempt of the expired record it replaces.
- `fingerprint` (string): the content fingerprint the passing run
  reported (its summary's `fingerprint`).
- `passed` (list, may be empty): the tests that passed, each with its
  package, name and tier.

## What goes into the key

Each item below is written as its length (unsigned varint) followed by its
bytes, in this order, and the whole is hashed — so no two keys share a
hash however their values run together:

1. the format name `mingos-test.pass-record` and the format version (a
   varint);
2. the tree object id of the commit judged (a commit that differs only in
   its message has the same tree);
3. where in the tree the verdict was asked (the caller's directory relative
   to the top of the repository, slash-separated, empty at the top): it
   decides the module that runs;
4. go's settings: `GOVERSION`, `GOOS` and `GOARCH` as `go env -json`
   reports them, each followed by a newline, then the whole output of
   `go env -changed -json` (which holds what the environment and
   `go env -w` change) — all asked with the caller's environment plus
   `GOTOOLCHAIN=local`, before mingos-test adds what it sets afresh for
   each run;
5. the number of variables the tests see from the sealing module's
   whitelist (`TMPDIR` and the word list's path left out: the first is set
   afresh for each test program, the second counts by its content), then
   each name and value, sorted by name;
6. whether the word list (`MINGOS_FORBIDDEN_WORDS_FILE`) was given: one
   byte, 1 or 0; when 1, its content follows.

The seed is not in the key.

## How a reader judges a record

In this order; the first that applies decides.

1. `unparsable`: the file is not JSON (empty, cut short, a syntax error),
   or not an object, or either version field is missing, `null` or not an
   integer.
2. `too_new`: `min_reader_version` above 1.
3. `unparsable`: in a record whose `min_writer_version` is not above 1, a
   field not listed above, at the top or in a test; any listed field
   missing or of the wrong type; `key` not `sha256:` and 64 lower-case hex
   digits; `attempt` below 1. Written by a newer version, fields it added
   are ignored.

A key appears once in each object; a writer never repeats one, and this
reader does not look for repeats.

## How a verdict uses a record

The verdict looks for the file of its key:

- none: it runs (`attempt` 1, `rerun_reason` "");
- `unparsable`, or a readable record holding another `key`, or a
  `written` later than the reader's clock: the record is discarded and the
  verdict runs (`rerun_reason` "broken"); the record it writes replaces it;
- `too_new`, or `min_writer_version` above 1: the verdict runs
  (`rerun_reason` "too_new") and leaves that file exactly as it is — no
  delete, no overwrite, so it writes no record of its own either;
- `written` more than 7 days (168 hours) before now: the verdict runs
  (`rerun_reason` "expired", `attempt` one more than the record's) and
  replaces it;
- otherwise the record is recognised: no test runs, the verdict passes,
  and its summary says `reused` with the record's `written`.

A file that cannot be read at all (no permission, a directory in its
place) stops the verdict before anything runs (`records_unreadable`): what
is there is unknown, so it is neither trusted nor replaced.

Only a verdict in which every selected test passed — at least one, none
left out behind a switch, the word list given — writes a record.
