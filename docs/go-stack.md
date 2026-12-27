# Go stack record

Why the code, the tests and the workflows are written the way they are,
where Go or a tool is the reason: each fact with what relies on it and the
version it was measured or read on. After a toolchain upgrade, measure again
before trusting a line.

## Running tests

- Cache: go test replays a passing result from the build cache when the binary, its cacheable flags, the environment variables the tests read after `m.Run` starts, and the files they opened inside the module (by size and modification time) are unchanged; files opened outside the module are not rechecked, nor what a child process read; `-shuffle` is not among the cacheable flags (read in cmd/go/internal/test/test.go and measured, Go 1.27.4) — `.github/test.sh` passes `-shuffle=on`, so no result it judges is ever replayed; a bare `go test` may replay one.
- What the runner cannot do: no time limit per test — `-timeout` panics the whole binary — so the harnesses that start programs carry a limit of their own; no hook that runs before a package's variables and `init` (they run before `TestMain`, and so before the seal) (Go 1.27.4).

## Build and environment

- File names are not build constraints: `x_unix.go` builds on Windows too; every system-only file carries a `//go:build` line (Go 1.27.4, measured 2026-12-14).
- Without `HOME` and without `GOCACHE` the go command refuses to start (`GOCACHE is not defined and $HOME is not defined`); without `HOME` and without `GOMODCACHE` it takes every directory for the immutable module cache, and one `GOCACHE` shared by runs with and without `HOME` then serves stale results — give go children a home or a `GOMODCACHE` (Go 1.27.4, measured 2026-12-14).
- Version stamping runs `git status` in the repository (rewriting its index); without git on PATH `go build` silently records no commit, while `-buildvcs=true` fails loudly — the root's tests build with `-buildvcs=false`, `.github/build.sh` and the installer's tests with `-buildvcs=true` (Go 1.27.4, measured 2026-12-14).
- The build information also carries a version of the main module made of the git tags at and before the commit: the same commit builds to other bytes once it is tagged, or in a checkout without the tags — `release.yml` builds with the whole history (Go 1.27.4, measured 2026-12-26: v0.2.0's commit built without its tag gives the public `SHA256SUMS` byte for byte, with it not).
- A `toolchain` line in go.mod makes the go command download that toolchain before anything runs when `GOTOOLCHAIN=auto` (Go 1.27.4, measured 2026-12-14); go.mod carries none.

## Git and gh

- `git ls-remote --exit-code <remote> refs/tags/<tag>` exits 0 when the tag is there, 2 with nothing on stdout when it is not, and 128 when the remote could not be asked: not there and not known are told apart (git 2.56.1, measured 2026-12-16 and 2026-12-26).
- `gh api --paginate --jq` runs the filter on each page by itself; an answer that is an error gives exit 1, its body on stdout unfiltered (gh 2.106.1, `gh api --help` and measured 2026-12-26).

## Processes and the system

- Under `set -e`, macOS's `/bin/sh` (bash 3.2.57) makes 1 of the 126 of a program it cannot start when the call is guarded, `program || code=$?`; bash 5.3 and dash give 126, and so does 3.2 without `-e`. A program that starts and itself exits 126 gives 126 everywhere, so only one the shell really cannot start tells them apart — `install.sh` turns `-e` off before it starts the installer (macOS 27, on a volume mounted noexec, measured 2026-12-27).
- `os.Environ` drops duplicate keys, keeping the first; the environment the kernel hands a process keeps every copy (`ps -E` on macOS, /proc/self/environ on Linux), so the root, which adds its two variables and hands the list on as it is, first takes out every stale copy (`contract.Take`) (Go 1.27.4, measured 2026-12-15).
- A write to a broken pipe on stdout or stderr kills a Go program with SIGPIPE (exit 141) unless it calls `signal.Notify` or `signal.Ignore` for it; an ignored SIGPIPE stays ignored across `exec` into another program, a notified one is reset to the default there — `shared/cli` notifies (Go 1.27.4, measured 2026-12-15).
- `encoding/json/v2` needs no switch; `encoding/json` is built on it, so a program that uses v1 links v2 already. Decoding, v2 refuses what v1 lets pass: a key twice in one object, text that is not UTF-8 (an escaped half of a surrogate pair too), and a field spelled in another letter case, which is an unknown one. Encoding, it writes a nil slice as `[]`, leaves a map's keys in no fixed order and fails on text that is not UTF-8 — the files the programs keep are read and written with v2, what they answer on stdout with v1 (Go 1.27.4, measured 2026-12-26).
- `exec.CommandContext` kills only the process it started when the context ends; a child of it that still holds its stdout or stderr pipe keeps `Wait` blocked until that child exits, unless `Cmd.WaitDelay` closes the pipes: a copy with a 1s limit returned after 60s without it and after 6s with a WaitDelay of 5s (Go 1.27.4, macOS, measured 2026-12-17) — the trial run of a release's root is given no pipe, and the harnesses of the installer's tests set a WaitDelay.
- On Windows, `errors.Is(err, fs.ErrNotExist)` holds for a missing directory on the way (`ERROR_PATH_NOT_FOUND`) as for a missing file, so "its directory is not there" is told the same way on every system (syscall_windows.go and zerrors_windows.go read in Go 1.27.4).
- On Windows, `os.Remove` of a running program's file says "Access is denied.", word for word what a missing permission gives; of a file another handle holds open, "The process cannot access the file because it is being used by another process." (Windows Server 2025, Go 1.27.4, measured 2026-12-27) — an uninstall does not try to tell them apart: it hands on what the system said (`not_removed`).
- `flock` works on a directory opened read-only, and the system lets go of it when its holder dies; the lock belongs to the open directory, which a program the holder starts does not inherit (Go opens with close-on-exec) — the installer locks the home itself and leaves nothing on disk (Go 1.27.4, macOS 27, measured 2026-12-27). Windows locks no directory: there a named object does it. A mutex named with `Global\` is seen from every session and, unlike a file mapping, needs no privilege; `CreateMutexW` says `ERROR_ALREADY_EXISTS` when it is there already and `ERROR_ACCESS_DENIED` when its maker had more rights; it is gone with its last handle, which the system closes when a process ends (Microsoft Learn, "CreateMutexW function" and "Kernel object namespaces", read 2026-12-27).
- `syscall.Exec` replaces the process on macOS and Linux (same pid); on Windows it only returns `EWINDOWS`, so the root starts a child there and passes its exit code on (Go 1.27.4, measured 2026-12-07).
- An unrecovered panic exits with code 2 — the usage code — so every entry recovers at the top (`cli.Main`); that does not catch a panic in another goroutine, and the programs start none (Go 1.27.4, measured 2026-12-07).
- On a Mac, `path/filepath` builds Windows paths with mixed separators and `IsAbs` is false for `C:\…`: Windows paths are judged only in Windows-only files (Go 1.27.4, measured 2026-12-08).
- `os.SameFile` sees through case differences, symbolic and hard links, but not a copy: the installer compares PATH entries by it, and the root ends loops by counting forwards, not by comparing files (Go 1.27.4, measured 2026-12-08).
