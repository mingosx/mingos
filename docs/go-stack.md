# Go stack record / Go 栈记录

What this repository relies on about Go and its toolchain, each fact with
the version it was measured or read on. After a toolchain upgrade, measure
again before trusting a line.

这个仓依赖的 Go 与工具链行为，每条带实测或读原文时的版本；升级工具链之后先复测再信。

## Running tests / 跑测试

- Parallel: go test runs test binaries of several packages at once (`-p`, default GOMAXPROCS) and parallel tests inside one binary up to `-parallel` (Go 1.27.4).
- Cache: go test replays a passing result from the build cache when the binary, its cacheable flags, the environment variables the tests read after `m.Run` starts, and the files they opened inside the module (by size and modification time) are unchanged; files opened outside the module are not rechecked, nor what a child process read, and a run without `-test.testlogfile` is never cached (read in cmd/go/internal/test/test.go and measured, Go 1.27.4) — the seal (`shared/testseal`) takes that flag away, so no result of this repository is ever replayed.
- Fake clock: the standard library has `testing/synctest` — inside its bubble time moves only when every goroutine of the bubble is blocked; the bound of the installer's wait for the lock is tested in it (Go 1.27.4, `go doc testing/synctest`).
- Standard pieces: `t.TempDir` (removed after the test), `t.Setenv` (refuses parallel tests), `-shuffle=N` for a seeded random order, `go test -json` for machine-readable events (Go 1.27.4).
- What the runner cannot do: no time limit per test — `-timeout` panics the whole binary; no hook that runs before a package's variables and `init` (they run before `TestMain`, and so before the seal) (Go 1.27.4).
- `go test` exits 0 when tests were skipped and when no test ran (`-run` matching none) — `.github/test.sh` is red on both; `-skip` matches test names only, not packages (Go 1.27.4, measured 2026-12-08 and 2026-12-26).

## Build and environment / 构建与环境

- File names are not build constraints: `x_unix.go` builds on Windows too; every system-only file carries a `//go:build` line (Go 1.27.4, measured 2026-12-14).
- `GOOS=windows go vet ./...` type-checks Windows-only files, tests included, on a Mac; `go build` never builds test files, so an import a test file must not make only shows under `go vet` or `go list` (Go 1.27.4, measured 2026-12-07).
- The compiler stops imports across `internal/`, import cycles and imports of main packages; it does not stop one component importing another's non-internal package (Go 1.27.4, measured 2026-12-07).
- Without `HOME` and without `GOCACHE` the go command refuses to start (`GOCACHE is not defined and $HOME is not defined`); without `HOME` and without `GOMODCACHE` it takes every directory for the immutable module cache, and one `GOCACHE` shared by runs with and without `HOME` then serves stale results — give go children a home or a `GOMODCACHE` (Go 1.27.4, measured 2026-12-14).
- Given a home, the go command writes telemetry counters; the `GOTELEMETRY` variable does not stop it, only `go telemetry off` or no home does (Go 1.27.4, measured 2026-12-14).
- Version stamping runs `git status` in the repository (rewriting its index); without git on PATH `go build` silently records no commit, while `-buildvcs=true` fails loudly — go children of the tests pass `-buildvcs=false`, the root's install build `-buildvcs=true` (Go 1.27.4, measured 2026-12-14).
- The build information also carries a version of the main module made of the git tags at and before the commit: the same commit builds to other bytes once it is tagged, or in a checkout without the tags — `release.yml` builds with the whole history (Go 1.27.4, measured 2026-12-26: v0.2.0's commit built without its tag gives the public `SHA256SUMS` byte for byte, with it not).
- A `toolchain` line in go.mod makes the go command download that toolchain before anything runs when `GOTOOLCHAIN=auto` (Go 1.27.4, measured 2026-12-14); go.mod carries none.
- `//go:embed` takes no `..`: a program embeds only files below its own directory (Go 1.27.4, measured 2026-12-08).
- The root's dependency closure, counted as the lines of `go list -deps ./root/cmd/mingos` with GOOS and GOARCH set (the root itself included; standard-library packages only, with `-f '{{if .Standard}}…{{end}}'`, in brackets): darwin/arm64 82 (76), linux/amd64 and linux/arm64 84 (78), windows/amd64 89 (83); the budget test allows 100 (Go 1.27.4, measured 2026-12-26 on this tree).
- `net` alone closes over 64 packages and `net/http` over 187 (lines of `go list -deps net`, `go list -deps net/http` on darwin/arm64); how much of that the root already holds was not measured (Go 1.27.4, measured 2026-12-15).

## Git and gh / git 与 gh

- `git ls-remote --exit-code <remote> refs/tags/<tag>` exits 0 when the tag is there, 2 with nothing on stdout when it is not, and 128 when the remote could not be asked: not there and not known are told apart (git 2.56.1, measured 2026-12-16 and 2026-12-26).
- `gh api --paginate --jq` runs the filter on each page by itself; an answer that is an error gives exit 1, its body on stdout unfiltered (gh 2.106.1, `gh api --help` and measured 2026-12-26).

## Processes and the system / 进程与系统

- `os.Environ` drops duplicate keys, keeping the first; the environment the kernel hands a process keeps every copy (`ps -E` on macOS, /proc/self/environ on Linux), so a program that hands on an environment removes stale copies itself (Go 1.27.4, measured 2026-12-15).
- A write to a broken pipe on stdout or stderr kills a Go program with SIGPIPE (exit 141) unless it calls `signal.Notify` or `signal.Ignore` for it; an ignored SIGPIPE stays ignored across `exec` into another program, a notified one is reset to the default there — `shared/cli` notifies (Go 1.27.4, measured 2026-12-15).
- A Go program started with stdin, stdout or stderr closed finds /dev/null there: the runtime opens it on the missing descriptors before main runs (runtime/fds_unix.go), so writes to a closed stdout succeed and `mingos --version >&-` exits 0 — no Go program can tell; a stdout open for reading only does fail the write (Go 1.27.4, measured 2026-12-15).
- `encoding/json/v2` needs no switch; `encoding/json` is built on it, so a program that uses v1 links v2 already. Decoding, v2 refuses what v1 lets pass: a key twice in one object, text that is not UTF-8 (an escaped half of a surrogate pair too), and a field spelled in another letter case, which is an unknown one. Encoding, it writes a nil slice as `[]`, leaves a map's keys in no fixed order and fails on text that is not UTF-8 — the files the programs keep are read and written with v2, what they answer on stdout with v1 (Go 1.27.4, measured 2026-12-26).
- `exec.CommandContext` kills only the process it started when the context ends; a child of it that still holds its stdout or stderr keeps a read of `StdoutPipe` and `Wait` blocked until that child exits. `Cmd.WaitDelay` closes those pipes that long after the context ended: with a shell-script fake git whose `sleep 60` outlived it holding stdout and stderr, a copy with a 1s limit returned after 60s without it and after 6s with a WaitDelay of 5s (Go 1.27.4, macOS, measured 2026-12-17). It closes them only while a copying goroutine (a non-file stderr's) is still running: once every holder of stderr has closed it, a child holding stdout alone is waited for (`watchCtx` in `os/exec/exec.go`, read in Go 1.27.4, not measured). On Windows, `Close` of a pipe calls `CancelIoEx` on it and then waits for the pending read to return (`internal/poll/fd_windows.go`, read in Go 1.27.4); whether that ends the read was not run on Windows, so a grace that relies on it is no bound there.
- On Windows, `errors.Is(err, fs.ErrNotExist)` holds for a missing directory on the way (`ERROR_PATH_NOT_FOUND`) as for a missing file, so the installer's lock tells "its directory was removed" the same way on every system; `os.Remove` of a file another process holds open without sharing fails, which is how an uninstall leaves the lock to the next holder (syscall_windows.go and file_windows.go read in Go 1.27.4, not measured here).
- `syscall.Exec` replaces the process on macOS and Linux (same pid); on Windows it only returns `EWINDOWS`, so the root starts a child there and passes its exit code on (Go 1.27.4, measured 2026-12-07).
- An unrecovered panic exits with code 2 — the usage code — so every entry recovers at the top (`cli.Main`); that does not catch a panic in another goroutine, and the programs start none (Go 1.27.4, measured 2026-12-07).
- On a Mac, `path/filepath` builds Windows paths with mixed separators and `IsAbs` is false for `C:\…`: Windows paths are judged only in Windows-only files (Go 1.27.4, measured 2026-12-08).
- `os.SameFile` sees through case differences, symbolic and hard links, but not a copy: the root ends loops by counting forwards, not by comparing files (Go 1.27.4, measured 2026-12-08).
- The standard library has no per-user data directory function, and `os.UserConfigDir` on macOS is `~/Library/Application Support`, ignoring the XDG variables: `shared/basedir` computes the base itself (Go 1.27.4, measured 2026-12-07).
- Go's ad-hoc code signature on Apple silicon is the same for two builds of the same source and changes with every change of the source; whether macOS keys a grant to the path or the signature is not measured yet (Go 1.27.4, measured 2026-12-08).
