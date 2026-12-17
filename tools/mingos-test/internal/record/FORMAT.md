# The records of mingos-test: the pass record and the run record

`mingos-test` owns two record formats, each listed in its `--help` under
`formats` with the version it writes:

- `mingos-test.pass-record`, version 1: a verdict (`go tool mingos-test
  verdict <commit>`) whose every selected test passed leaves one, so that
  the same content judged again under the same settings is recognised
  instead of run again. Most of this file describes it.
- `mingos-test.run-record`, version 1: a plain run (`go tool mingos-test`,
  with or without `--full`) of a clean checkout whose every selected test
  passed leaves one, so that the same run again starts no test. It shares
  the directory, the file naming, the envelope and the way a reader judges
  a file with the pass record; what differs is in
  [The run record](#the-run-record-format-version-1) at the end.

The Go package beside this file
(`github.com/mingosx/mingos/tools/mingos-test/internal/record`) reads and
writes both (`Store`, `Decode` for pass records, `DecodeRun` for run
records); `samples/` holds the pass record's samples and `samples/run/` the
run record's, each named after the outcome it must give (`ok*.json`
decodes, `<problem>*.json` is refused with that problem).

A record is a derived cache: deleting any record, or the whole directory,
loses nothing — the next verdict or run of that content runs again. The
format name opens every key (below), so a key of one format never names a
file of the other: a verdict never finds a run record, nor a run a pass
record.

## Where

One directory per user, built on the cache base directory:

- macOS and Linux: `$XDG_CACHE_HOME/mingos/test` when `XDG_CACHE_HOME`
  holds an absolute path, otherwise `$HOME/.cache/mingos/test`. A relative
  `XDG_CACHE_HOME` is ignored, as the XDG Base Directory specification
  says.
- Windows: `%LOCALAPPDATA%\mingos\test`.

Every verdict's summary names the directory and the variable it came from
(`verdict.records`), and so does a plain run's (`run_record.records`).

## The pass record, format version 1

### One file per record

The file is `<64 hex digits>.json`: the digits of the record's `key`. A
file is replaced in one rename, written first to a temporary file
`.tmp-<writer's process id>-<random>` in the same directory; files not
ending in `.json` are not records. A writer removes temporary files left
by writers killed half way: those whose process is no longer running and
that are more than an hour old.

```json
{"min_reader_version": 1, "min_writer_version": 1,
 "key": "sha256:<64 lower-case hex digits>",
 "written": "2026-12-15T04:00:00Z", "attempt": 1,
 "run": {"fingerprint": "sha256:<64 lower-case hex digits>", "seed": 854476130, "parallelism": 8,
         "passed": [{"package": "example.invalid/m/p", "test": "TestX", "tier": 1}],
         "platform_excluded": [{"package": "example.invalid/m/p", "test": "TestOnWindows", "tier": 1}]}}
```

- `min_reader_version`, `min_writer_version` (integers, both required): the
  oldest format version that may read this record, and the version that
  wrote it. Any change to the format raises the writer version; a change an
  older reader would misread raises the reader version too. A change to
  what goes into the key raises the writer version.
- `key` (string): `sha256:` and the lower-case hex SHA-256 of the items
  listed under "What goes into the key" (below). Nothing of what goes into
  it is written anywhere in plain text.
- `written` (string, RFC 3339 with a zone): when the record was written,
  by the writer's clock.
- `attempt` (integer, at least 1): which real run of this key passed — 1,
  or one more than the attempt of the expired record it replaces.
- `run` (object): what the passing run observed, as its summary reported
  it — a reused verdict reports these instead of anything of its own:
  - `fingerprint` (string): the content fingerprint (`""` when the run
    could not take one);
  - `seed`, `parallelism` (integers): the seed of its shuffled order and
    its parallelism;
  - `passed` (list, may be empty): the tests that passed, each with its
    package, name (`test`) and tier;
  - `platform_excluded` (list, may be empty): the tests not selected
    because they build only on other systems, the same way.

### What goes into the key

Each item below is written as its length (unsigned varint) followed by its
bytes, in this order, and the whole is hashed — so no two keys share a
hash however their values run together:

1. the format name `mingos-test.pass-record` and the format version (a
   varint);
2. the tree object id of the commit judged (a commit that differs only in
   its message has the same tree);
3. the directory of the module judged, in the tree (where the nearest
   `go.mod` at or above the caller's directory lies, slash-separated, empty
   at the top): a verdict asked anywhere in one module has one key, one
   asked in another module of the same repository another;
4. the fingerprint (`sha256:` and hex) of the content of the program that
   judges — the running mingos-test, whose tier limits, -exec layer,
   whitelist and judging rules decide the outcome;
5. go's settings: `GOVERSION`, `GOOS` and `GOARCH` as `go env -json`
   reports them, each followed by a newline, then the whole output of
   `go env -changed -json` (which holds what the environment and
   `go env -w` change) — all asked with the caller's environment plus
   `GOTOOLCHAIN=local`, before mingos-test adds what it sets afresh for
   each run;
6. the number of variables the tests see from the sealing module's
   whitelist (the temporary-directory variables — `TMPDIR`, on Windows
   `TEMP` and `TMP` — and the word list's path left out: the first are set
   afresh for each test program, the second counts by its content), then
   each name and value, sorted by name;
7. whether the word list (`MINGOS_FORBIDDEN_WORDS_FILE`) was given: one
   byte, 1 or 0; when 1, its content follows.

The seed is not in the key. Neither is the time limit: a verdict keeps
the tier limits and takes no `--timeout`.

### How a reader judges a record

In this order; the first that applies decides.

1. `unparsable`: the file is not JSON (empty, cut short, a syntax error),
   or not an object.
2. `unparsable`: any key appears twice in one object — at the top, in
   `run`, in a test, whichever key, the version fields included (readers
   differ in which copy they keep, so neither is trusted; a version field
   held twice has no one value to judge by). A writer of any version never
   repeats a key.
3. `unparsable`: either version field is missing, `null` or not an
   integer.
4. `too_new`: `min_reader_version` above 1 — the versions decide before
   any other field is looked at.
5. `unparsable`: in a record whose `min_writer_version` is not above 1, a
   field not listed above, at any level; any listed field missing, `null`
   where a list or object belongs, or of the wrong type; `written` not
   RFC 3339 with a zone; `key` not `sha256:` and 64 lower-case hex digits;
   `attempt` below 1. Written by a newer version, fields it added are
   ignored.

### How a verdict uses a record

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

## The run record, format version 1

Same directory, same file naming (`<64 hex digits>.json`, the digits of its
`key`), same temporary files and clean-up as the pass record.

```json
{"min_reader_version": 1, "min_writer_version": 1,
 "key": "sha256:<64 lower-case hex digits>",
 "written": "2026-12-17T12:00:00Z",
 "run": {"run_id": "5f0c3a9e7b1d2468ace0135792468bdf", "seed": 854476130, "parallelism": 8,
         "passed": [{"package": "example.invalid/m/p", "test": "TestX", "tier": 1}],
         "platform_excluded": [{"package": "example.invalid/m/p", "test": "TestOnWindows", "tier": 1}],
         "out_of_scope": [{"package": "example.invalid/m/p", "test": "TestDeep", "tier": 3}],
         "switched_off": [{"package": "example.invalid/m/p", "test": "TestBehindASwitch", "variable": "EXAMPLE_SWITCH"}]}}
```

- `min_reader_version`, `min_writer_version`, `key`, `written`: as in the
  pass record, the versions counting this format's versions.
- `run` (object): what the passing run observed, as its summary reported
  it — a run standing on the record reports these instead of anything of
  its own:
  - `run_id` (string, not empty): the `run_id` of its start line;
  - `seed`, `parallelism` (integers): the seed of its shuffled order and
    its parallelism;
  - `passed` (list, at least one test): the tests that passed, each with
    its package, name (`test`) and tier;
  - `platform_excluded`, `out_of_scope` (lists, may be empty): the tests not
    selected because they build only on other systems, and those built here
    of a tier the run did not select, the same way;
  - `switched_off` (list, may be empty): the tests not selected because
    their switch was off, each with its package, name (`test`) and the
    variable that turns it on (`variable`).

A reader judges a run record file in steps 1 to 4 of the pass record's
[reader](#how-a-reader-judges-a-record), the versions counting this
format's. Step 5 is narrower here: in a record whose `min_writer_version`
is not above 1 a field not listed above, at any level, is `unparsable`;
in any record so is a field of the wrong type, `written` missing or not
RFC 3339 with a zone, `key` not `sha256:` and 64 lower-case hex digits,
`run` missing or `null`, `run_id` missing or empty, `passed` missing or
empty, or `platform_excluded`, `out_of_scope` or `switched_off` missing or
`null`. A field inside `run` or inside a test that is missing or `null` and
not named here — `seed`, `parallelism`, a test's `package`, `test`, `tier`
or `variable`, a `null` in place of a test — is read as zero or empty, not
refused. Only this program writes run records, whole and in one rename.

### What goes into the key

Written and hashed as for the pass record, in this order:

1. the format name `mingos-test.run-record` and the format version (a
   varint);
2. items 2 to 7 of the pass record's key, taken the same way by the same
   code — with the checkout's HEAD as the commit, the module go runs in the
   caller's directory as the module, and the word list's content when
   `MINGOS_FORBIDDEN_WORDS_FILE` is given (not empty; given and unreadable,
   the run looks no record up and writes none: `word_list_unreadable`);
3. the fingerprint (`sha256:` and hex) of the ignored files in the working
   tree: for each file git lists as ignored (`git ls-files --others
   --ignored --exclude-standard`, which lists the files of an ignored
   directory one by one), sorted by path, its path, a zero byte, the hex
   SHA-256 of its content (`link:` and the target for a symbolic link) and
   a newline — so an ignored file that turns up, goes or changes is another
   key, and one left as it was is not; an ignored symbolic link counts by
   the path it holds only, not by what lies at that path;
4. the fingerprint (`sha256:` and hex) of the repository's own settings,
   which git reads to answer a test's question about the repository
   (`git check-attr`, `git config`): of the checkout's git directory and
   then, when it is another, of the common one (a linked worktree's), each
   file at or below `config`, `config.worktree`, `info/`, `hooks/`,
   `objects/info/alternates`, `objects/info/http-alternates` and `shallow`,
   in that order and sorted below each, as `git-dir/` or `common-dir/` and
   its path there, a zero byte, its content's hex SHA-256 (`link:` and the
   target for a symbolic link) and a newline. The history (objects, refs,
   logs, `HEAD`) is left out: a commit differing only in its message has
   the same key; the index is not keyed but must be the commit (below);
5. the number of tiers the run selects, then each tier (varints), sorted:
   1 and 2 for a plain run, 1, 2 and 3 with `--full`;
6. the number of switch variables the module's tests declare
   (`//mingos:switch`) that were on — given a non-empty value — then each
   name, sorted: a run with a switch on and one with it off have two keys.

The key holds these items and nothing else; what that leaves out is under
[What the key leaves out](#what-the-key-leaves-out).

### When a run looks its record up, and when it writes one

Only a plain run looks a record up: no test named, no `--seed`, no
`--timeout`. It looks one up only when all of this holds, and otherwise
runs as it always did, writes nothing and says why in the summary's
`run_record.not_recorded`:

- the caller's directory lies in a git working tree whose HEAD is a
  commit, and the module go runs there is the one the commit's nearest
  `go.mod` above that directory holds;
- the index is HEAD's tree (nothing staged, nothing taken out of it) with
  no entry flagged `skip-worktree` or `assume-unchanged` and none unmerged:
  a test reading the index (`git ls-files`) reads the commit;
- the working tree holds exactly HEAD's tree and no untracked file that is
  not ignored: git compares it against a fresh index read from HEAD, so a
  change hidden by an index flag or by `status.showUntrackedFiles` counts;
- the repository's own configuration (scopes `local` and `worktree`) sets
  none of `core.attributesFile`, `core.excludesFile`, `core.hooksPath`,
  `core.worktree`, `core.fsmonitor`, `include.path`, `includeIf.*.path`,
  whatever the value. `core.attributesFile`, `core.excludesFile`,
  `include.path` and `includeIf.*.path` name a file git reads,
  `core.hooksPath` a directory of hooks git runs, `core.worktree` the
  directory git takes as the working tree, and `core.fsmonitor` a hook
  program git runs or, set to `true`, git's built-in monitor daemon: what
  they lead git to the key cannot stand for. The condition goes by the
  key, not the value, so `core.fsmonitor` set to `false`, which leads git
  nowhere, is refused too — that costs runs, never a wrong green (the
  caller's global and system configuration count for nothing here, as for
  a verdict);
- every module go builds from a directory — the main module and every
  `replace` with a local path — lies, links followed, inside that working
  tree, and so does the `go.work` go uses, when it uses one;
- every ignored entry and every setting file is a file or a symbolic link
  (an ignored nested repository, which git lists as a directory, is not)
  and can be read;
- the cache base, the program's own file, go's settings and the word list,
  when one is given, can be read.

It reads the file of its key as a verdict does (unparsable, another `key`,
a `written` later than now: `rerun_reason` "broken", the record it writes
replaces it; newer format: "too_new", left exactly as it is and nothing
written; older than 7 days: "expired", replaced; otherwise recognised: no
test runs, exit 0, and the summary says `run_record.reused` with the
record's `run_id` and `written`). A file that cannot be read at all is
neither trusted nor replaced: the run runs and writes nothing.

A run writes its record only when every selected test passed — at least
one; tests left out behind a switch that is off do not stop it, and are
listed in the record — and the key, taken again once the run is over and
before anything is written, is the key taken before the run: a working
tree, a setting of the repository, this program, go's settings or the word
list that changed between the first look at the key and the end of the run
stops the record (`changed_during_run`). The first look comes after the
tests were found; what changed in between is seen only when the first
look refuses it on one of the conditions listed above (see
[What the key leaves out](#what-the-key-leaves-out)). A record that
cannot be written leaves the run's outcome and exit code as they are; the
summary says so.

### What the key leaves out

The key holds the items listed under the run record's "What goes into the
key" and nothing else. Any state on disk that is neither among them nor
refused by the conditions under "When a run looks its record up, and when
it writes one" can make a run stand on a record the same run would not
pass now. The gaps known are these; the list is not exhaustive.

- What git answers from beyond the key. A plain run runs where it stands,
  so its tests can ask git about the repository, and git answers from more
  than the key holds. These neither go into the key nor stop the record;
  they matter where a test reads them:
  - the caller's global and system git configuration (a verdict does not
    look at them either);
  - the history: the key takes HEAD's tree, so a commit that differs only
    in its message is recognised, and a test reading commit ids, messages
    or history reads something else than the recorded run did;
  - any setting of the repository's own configuration that names a file
    git reads or runs but is not one of the seven keys the conditions
    name — those keys are not every such setting (`mailmap.file`,
    `blame.ignoreRevsFile`, `diff.orderFile`, `commit.template` and the
    like are not among them), and what they leave out is missed;
  - a setting file or directory of the repository (`config`, `info/`,
    `hooks/` and the like) that is a symbolic link, of which only the link
    — where it points — is keyed, not what it points to.
- A symbolic link in the working tree — committed, or ignored — counts by
  the path it holds, not by what lies there: one that leads outside the
  working tree lets go and the tests read content the key does not hold,
  and when that content changes the run stands on its record all the same.
- Two gaps in time, which need no test to read anything: what they let
  through is a record standing for a state no run went through whole.
  - A change made and undone while the run was going is not seen by the
    two looks at the key, before and after.
  - A change made after the run found its tests and before its first look
    at the key — a short gap — that the first look refuses on one of the
    conditions stops the record there; any other the first look takes into
    the key as it finds it, and neither look sees it (as measured: a commit
    landing that adds a test function to an existing test file, a new
    ignored test file, a go setting written with `go env -w`). The run then
    selects its tests as the state before held them, so what the change
    adds is not selected and does not run; it runs them on the state
    after, and records them under the key of the state after, which later
    runs with that key stand on.

For all of these "when in doubt, run" is not kept to the letter, only
narrowed. Such a wrong green stays on this machine; every verdict on the
hosted machines judges from scratch, in a copy with a repository of its own.

The other way round, the key costs runs but never a wrong green: since the
repository's settings are keyed by content, changing a branch's tracking
(`git push -u`, `git branch -u`, which write the common directory's
`config`), or `git gc` and `git repack` rewriting the common directory's
`info/refs`, makes the records of every working tree of the repository
stop standing at once; the next run in each runs and records again.
