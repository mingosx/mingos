# The contract between the root and a component

The root, `mingos`, forwards `mingos <word>` to the component whose manifest
claims the word. It owns the manifest's format, version 1. The Go package
beside this file reads and judges manifests; use it instead of writing the
format again.

## The manifest

One file per component, `<component>.json`, beside the components' programs in
`~/.mingos/bin` (on Windows `%USERPROFILE%\.mingos\bin`):

```json
{"min_reader_version": 1,
 "program": "<home>/.mingos/bin/mingos-example",
 "words": [{"name": "example", "description": "one line saying what the word does", "default": false}]}
```

- The component's name is the file name without `.json`. Names and words are a
  lower-case letter, then lower-case letters and digits: `^[a-z][a-z0-9]*$`.
- `min_reader_version` (integer, needed): the oldest version of this format
  that may read the manifest. A change that an older reader would misread
  raises it; a new field that one may ignore does not.
- `program` (string, needed): the absolute path of the component's program; on
  Windows it ends in `.exe`. An update puts the new program at the same path.
- `words` (list): each word with its one-line description, and `default`
  (boolean, may be left out): true for the word a bare `mingos` at a terminal
  stands for. A root that does not know the field ignores it.

Field names are spelled exactly so, letter case included. A field not listed
here is ignored.

## What sets a manifest aside

One bad manifest takes no other component away. It is not used, and
`mingos --help` says so, at a terminal too; its JSON lists it under `broken` with
its problem and, in `detail`, what exactly is wrong:

- `unreadable`: the file cannot be read at all.
- `too_new`: `min_reader_version` is above what this root knows. Of the other
  fields nothing is said then.
- `unparsable`: anything else that is not as above. A key held twice counts
  too: readers differ in which copy they keep.

Whether a program is there and starts is known only when its word is typed
(`component_start_failed`). Whether two manifests claim one word is not looked
at: no two of one release do, but one that an older release left may.

## What the root hands a component

- The arguments: the word, then everything after it, unchanged. `--help` and
  `--version` typed before the word come right after it.
- `mingos` typed alone, with stdout a terminal: the default word, as if it had
  been typed; of several, the first by the manifest's file name. With no default
  word the root prints its help and exits 2. With stdout anything else, a bare
  `mingos` is the error `usage`, default word or not.
- The caller's environment, streams and working directory. On macOS and Linux
  the root becomes the component; on Windows it waits for it and exits with its
  exit code.

## What a component does

- It keeps its words in its own `contract` package. The installer writes the
  manifest from there; a component never writes one.
- It keeps the user's data in `~/.mingos/<component>/<name>.jsonl`, one directory
  for each component, never in `bin`. `shared/basedir` gives `~/.mingos`. The
  directory has the mode 0755, the file 0600: what it holds is the user's own.
- A data file holds one JSON object on each line, never a bare value, so that a
  field can be added later. Each object carries two integers, `min_reader_version`
  and `min_writer_version`, both initially 1. Check them before the other fields.
  A reader below the first must stop. A writer below the second may read the
  record and ignore fields it does not know, but may never change that record.
  It may still append a record of its own version. Adding a field to an existing
  format requires raising `min_writer_version`. An unknown field at writer version 1
  means the record is corrupt; at a higher one `jsonl.Decode` ignores it.
- Embed `jsonl.Version` in the record and initialize it with
  `jsonl.Version{Reader: 1, Writer: 1}` for the initial format. Before appending,
  validate the whole file with `jsonl.Read` from `shared/jsonl`. It splits lines
  and rejects a missing final newline. In the callback, use a fresh record per
  line. Call `jsonl.Decode(line, &record)` to check versions and unknown fields,
  then check the component-specific fields. Return any error. Read and append failures
  report `io_failed` with the path and, for a bad record, its line number.
  Use `jsonl.Append` to write the object and final newline in one write, leaving
  earlier lines in place. The JSON uses `encoding/json/v2`. Before storing text,
  check it with `utf8.ValidString` and return `cli.WrongLine` (`usage`) if invalid.
- It leaves that data to the user. An uninstall removes the programs and the
  manifests, leaves the data, and says where: on the screen, and in `kept_dirs`.
  Such a directory is not a leftover: nobody deletes `~/.mingos` whole to tidy
  up.
- It does not look for `sudo`: an install or uninstall that sudo runs in the
  user's home is refused by the installer already.
