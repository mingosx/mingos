# The component manifest, format version 1

The root, `mingos`, owns this format. One manifest in the components
directory tells the root which words a component answers to; the root reads
every manifest on each call and forwards a word to the program that claims
it. The Go package beside this file
(`github.com/mingosx/mingos/root/contract`) reads and judges manifests
(`Decode`, `ValidName`), says where the directory is (`ComponentsDir`) and
takes what the root adds out of a component's environment (`Take`).

## Where

One directory per user: `$HOME/.mingos/bin` on macOS and Linux,
`%USERPROFILE%\.mingos\bin` on Windows; one that does not exist holds no
component. Only the install component writes there, manifests and programs
side by side: a component does not put its own manifest there.

## One file per component

The file is `<component>.json`; the component's name is the file name
without `.json`. Files not ending in `.json` are ignored. Names and words
both follow `^[a-z][a-z0-9]*$`: a lower-case letter, then lower-case
letters and digits.

```json
{"min_reader_version": 1,
 "program": "/opt/example/bin/example",
 "words": [{"name": "example", "description": "one line saying what the word does"}]}
```

- `min_reader_version` (integer, required, at least 1): the oldest format
  version that may read this manifest. A change an older reader would misread
  raises it, widening the set of names or words among them; a field that an
  older reader may ignore does not.
- `program` (string): absolute path of the component's program; on Windows
  it ends in `.exe`. It is a stable path: an upgrade replaces the file at
  the same path.
- `words` (list, may be empty): each word with its one-line description.

Field names are spelled exactly as here, letter case included: `Program` is
not `program`.

## How the root judges a manifest

A manifest set aside is listed by `mingos --help` with its problem and, in
`detail`, what exactly is wrong; every other manifest is used as usual. The
problems:

1. `unreadable`: the file cannot be read at all (a link to nothing, a
   directory, no permission).
2. `too_new`: `min_reader_version` is above 1; the other fields are then
   not looked at.
3. `unparsable`: anything else that is not as above — not a JSON object, cut
   short, no `min_reader_version`, a value of the wrong type, a key twice in
   one object (readers differ in which copy they keep), text that is not
   UTF-8, a `program` that is not an absolute path or on Windows does not end
   in `.exe`, a word outside the rule or listed twice, a file name outside it.

A field not listed above is ignored.

The program the manifest points at is not looked at while manifests are
read: when it cannot be started, forwarding fails with
`component_start_failed` and the manifest stays as good as it was. Two
manifests claiming the same word: that word is refused (`word_conflict`,
naming both components), every other word works.

## What the root hands a component

`mingos <word> [arguments…]` starts `program` with the arguments `<word>`
and the rest unchanged (on macOS and Linux the root replaces itself with
the program; on Windows it starts it as a child, waits, and exits with its
exit code). The environment is the caller's, plus two variables, each
exactly once:

- `MINGOS_CONTRACT_VERSION`: the version of this contract, now `1`. With
  one version there is nothing to judge: a component does not look at it,
  and `Take` takes it out together with the depth. The change that raises
  the contract to version 2 adds the judging, in the root and in the
  components at once.
- `MINGOS_DISPATCH_DEPTH`: how many times the root has forwarded on the
  way here, counting this time. The root refuses to forward when the count
  would reach 8 (`dispatch_depth_exceeded`). That ends the loops that pass
  through no component keeping rule 4 below — a manifest pointing at
  `mingos`, at a link or a copy of it, or at a script that calls it. A
  component that keeps rule 4 starts the count again from 1, so a loop
  through it is not ended by the root: rule 5 keeps such loops from being
  made.

## What a component must do

1. Its top-level commands and the words in its manifest come from one
   command definition.
2. `program` is a stable real path; an upgrade replaces the file in
   place.
3. An upgrade, which the install component carries out, has two commit
   points, the program and the manifest: when words are added, replace the
   program first; when words are removed, replace the manifest first; both
   at once takes three steps.
4. At start-up, take both variables out of its own environment before
   starting anything (`Take` does, and gives the depth), so that a
   session it starts that calls `mingos` again begins counting from 1.
   Left in place, the depth piles up across nested sessions until a
   legitimate call is refused.
5. Once it has taken the two variables out, it never calls through
   the root a word that may lead back to itself — its own words, and
   another component's word whose work calls back into it (A calling B
   while B calls A). Every pass through it starts the count again from 1,
   so the root's limit never stops such a loop and it never ends.

## What the root says about itself: `mingos --version`

`mingos --version` prints the root's identity, one JSON object on one line
on stdout, and exits 0; every other output of the root carries the same
four fields. When stdout is a terminal, a person reads it: the root then
answers in words instead, `mingos 0.1.0 (0123456)`. A program that reads the
answer gives the root a pipe or a file, and always gets the object.

```json
{"program": "mingos", "version": "0.1.0",
 "commit": "0123456789abcdef0123456789abcdef01234567", "modified": false}
```

- `"program"` (string): always `mingos`, so the root's output is told
  apart from what a component prints after a forward.
- `"version"` (string): the root's program version.
- `"commit"` (string): the commit the root was built from; empty when the
  build recorded none (built with `-buildvcs=false`, or outside a git
  checkout).
- `"modified"` (boolean or `null`): `true` when that tree had uncommitted
  changes, `false` when it had none, `null` when the build recorded
  nothing about it — whether the tree was clean is then not known.

Fields may be added; a reader ignores those it does not know.
