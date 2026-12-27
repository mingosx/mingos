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
 "words": [{"name": "example", "description": "one line saying what the word does"}]}
```

- The component's name is the file name without `.json`. Names and words are a
  lower-case letter, then lower-case letters and digits: `^[a-z][a-z0-9]*$`.
- `min_reader_version` (integer, needed): the oldest version of this format
  that may read the manifest. A change that an older reader would misread
  raises it; a new field that one may ignore does not.
- `program` (string, needed): the absolute path of the component's program; on
  Windows it ends in `.exe`. An update puts the new program at the same path.
- `words` (list): each word with its one-line description.

Field names are spelled exactly so, letter case included. A field not listed
here is ignored.

## What sets a manifest aside

One bad manifest takes no other component away. It is not used, and
`mingos --help` lists it under `broken` with its problem and, in `detail`,
what exactly is wrong:

- `unreadable`: the file cannot be read at all.
- `too_new`: `min_reader_version` is above what this root knows. Of the other
  fields nothing is said then.
- `unparsable`: anything else that is not as above. A key held twice counts
  too: readers differ in which copy they keep.

A word that two manifests claim is refused (`word_conflict`); their other words
work. Whether a program is there and starts is known only when its word is
typed (`component_start_failed`).

## What the root hands a component

- The arguments: the word, then everything after it, unchanged. `--help` and
  `--version` typed before the word come right after it.
- The caller's environment, streams and working directory. On macOS and Linux
  the root becomes the component; on Windows it waits for it and exits with its
  exit code.
- `MINGOS_DISPATCH_DEPTH`, how many words were forwarded in a row, by which the
  root ends a component that leads back to itself. It is the root's own: a
  component neither reads nor changes it.

## What a component does

- It keeps its words in its own `contract` package. The installer writes the
  manifest from there; a component never writes one.
- It keeps the user's data in `~/.mingos/<component>/`, one directory for each
  component, never in `bin`. `shared/basedir` gives `~/.mingos`.
- It leaves that data to the user. An uninstall removes the programs and the
  manifests, leaves the data, and says where: on the screen, and in `kept_dirs`.
  Such a directory is not a leftover: nobody deletes `~/.mingos` whole to tidy
  up.
