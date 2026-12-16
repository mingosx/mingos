# Go stack record / Go 栈记录

What this repository relies on about Go and its toolchain, each fact with
the version it was measured or read on. After a toolchain upgrade, measure
again before trusting a line. `go tool mingos-test` is the entry; see
`go tool mingos-test --help` for its options.

这个仓依赖的 Go 与工具链行为，每条带实测或读原文时的版本；升级工具链之后先复测再信。

## Running tests / 跑测试

- Parallel: go test runs test binaries of several packages at once (`-p`, default GOMAXPROCS) and parallel tests inside one binary up to `-parallel`; mingos-test sets both from its own parallelism (Go 1.27.4).
- Cache: go test replays a passing result from the build cache when the binary, its cacheable flags, the environment variables the tests read after `m.Run` starts, and the files they opened inside the module (by size and modification time) are unchanged; files opened outside the module are not rechecked, a run without `-test.testlogfile` is never cached, and a run through `-exec` is never cached (read in cmd/go/internal/test/test.go and measured, Go 1.27.4).
- Fake clock: the standard library has `testing/synctest` — inside its bubble time moves only when every goroutine of the bubble is blocked; nothing here uses it yet (Go 1.27.4, `go doc testing/synctest`).
- Standard pieces: `t.TempDir` (removed after the test), `t.Setenv` (refuses parallel tests), `-shuffle=N` for a seeded random order, `go test -json` for machine-readable events (Go 1.27.4).
- What the runner cannot do: no time limit per test — `-timeout` panics the whole binary; no hook that runs before a package's variables and `init` (they run before `TestMain`), so the seal also runs as the `-exec` layer (Go 1.27.4).
- `-skip` matches test names only, not packages: skipping a name skips it in every package (Go 1.27.4, measured 2026-12-08).
- Events: `t.Skip` gives a test-level skip event; a package without test files gives a package-level skip; tests whose file a build constraint excludes give no event at all, and neither do tests left out by `-skip` (Go 1.27.4, measured 2026-12-08).
- `go list ./...` leaves out a package whose files are all excluded on the current system; naming the directory lists it (Go 1.27.4, measured 2026-12-08).
- The `-exec` wrapper runs in the package's source directory; at a time limit, killing only the test binary leaves its children running — kill the process group (Go 1.27.4, measured 2026-12-08).
- A direct `go test ./...` is refused by the seal (`shared/testseal`): it reads its parent's arguments (kern.procargs2 on macOS, /proc/<pid>/cmdline on Linux) skipping the value of each flag that takes one (the list is copied by hand from cmd/go's flag definitions; nothing notices when a Go upgrade adds a flag that takes a value, or turns one into a switch), and, for a named package, drops `-test.testlogfile` so a later whole-tree run cannot replay a cached pass (Go 1.27.4, measured 2026-12-15).

## Build and environment / 构建与环境

- File names are not build constraints: `x_unix.go` builds on Windows too; every system-only file carries a `//go:build` line (Go 1.27.4, measured 2026-12-14).
- `GOOS=windows go vet ./...` type-checks Windows-only files, tests included, on a Mac; `go build` never builds test files, so an import a test file must not make only shows under `go vet` or `go list` (Go 1.27.4, measured 2026-12-07).
- The compiler stops imports across `internal/`, import cycles and imports of main packages; it does not stop one component importing another's non-internal package (Go 1.27.4, measured 2026-12-07).
- Without `HOME` and without `GOCACHE` the go command refuses to start (`GOCACHE is not defined and $HOME is not defined`); without `HOME` and without `GOMODCACHE` it takes every directory for the immutable module cache, and one `GOCACHE` shared by runs with and without `HOME` then serves stale results — give go children a home or a `GOMODCACHE` (Go 1.27.4, measured 2026-12-14).
- Given a home, the go command writes telemetry counters, and `go tool` writes the default build cache before the tool starts; the `GOTELEMETRY` variable does not stop it, only `go telemetry off` or no home does (Go 1.27.4, measured 2026-12-14).
- Version stamping runs `git status` in the repository (rewriting its index); without git on PATH `go build` silently records no commit, while `-buildvcs=true` fails loudly — go children of the tests pass `-buildvcs=false`, the root's install build `-buildvcs=true` (Go 1.27.4, measured 2026-12-14).
- `go run` replaces the program's exit code with 1 and writes to stderr; a tool registered in go.mod and started with `go tool` passes both through (Go 1.27.4, measured 2026-12-07).
- A `toolchain` line in go.mod makes the go command download that toolchain before anything runs when `GOTOOLCHAIN=auto` (Go 1.27.4, measured 2026-12-14); the Toolchain gate refuses the line.
- `//go:embed` takes no `..`: a program embeds only files below its own directory (Go 1.27.4, measured 2026-12-08).
- The root's dependency closure, counted as the lines of `go list -deps ./root/cmd/mingos` with GOOS and GOARCH set (the root itself included; standard-library packages only, with `-f '{{if .Standard}}…{{end}}'`, in brackets): darwin/arm64 83 (76), linux/amd64 and linux/arm64 85 (78), windows/amd64 90 (83); the budget test allows 100 and no `net` (Go 1.27.4, measured 2026-12-15 on this tree).
- `net` alone closes over 64 packages and `net/http` over 187 (lines of `go list -deps net`, `go list -deps net/http` on darwin/arm64); how much of that the root already holds was not measured (Go 1.27.4, measured 2026-12-15).

- `go env -changed -json` lists only the settings that differ from Go's defaults: those given in the environment (`GOCACHE`, `GOFLAGS`, `GOPROXY`, `GOTOOLCHAIN`, `GOMODCACHE`…) and those written in the settings file, which also brings `GOENV` itself when the file was given by that variable; `TMPDIR` never shows, nor `GOVERSION`, `GOOS`, `GOARCH` at their defaults; with names after it, it lists only those of them that changed; a home or no home makes no difference when `GOCACHE` is given; a `go.work` found from the working directory does not show (Go 1.27.4, measured 2026-12-15).
- `go env` makes its work directory in `TMPDIR` and removes it; with `TMPDIR` pointing at nothing it fails (`go: creating work dir`) (Go 1.27.4, measured 2026-12-15).

## Git / git

- `git archive --format=tar <commit>` works the same in a linked worktree (whose `.git` is a file), only reads, and starts the stream with a pax global header (`pax_global_header`, the commit id); it keeps only the executable bit of a file's mode, gives symbolic links as links, and drops what an `export-ignore` attribute names (git 2.56.1, read by mingos-test built with Go 1.27.4; measured 2026-12-15).
- `git rev-parse --show-toplevel --path-format=absolute --git-common-dir --show-prefix` answers all three in one call, one line each in that order, real paths (`/private/tmp`, not `/tmp`, on macOS); the prefix line is empty at the top of the working tree and ends in `/` below it; in a linked worktree the common directory is the main repository's `.git` (git 2.56.1, read by mingos-test built with Go 1.27.4; measured 2026-12-15).
- `git rev-parse --verify --end-of-options <name>^{commit}` takes a full or short id, a branch or a tag and gives the full commit id, an annotated tag peeled to its commit; an unknown name fails with `fatal: Needed a single revision` (git 2.56.1, read by mingos-test built with Go 1.27.4; measured 2026-12-15).

- `git ls-remote --exit-code <remote> refs/tags/<tag>` lists an annotated tag's own object only; its commit shows when `refs/tags/<tag>^{}` is named as well (a second line); with no ref matching, exit 2 and nothing on stdout. Patterns match the tail of a ref name, so the release tool compares the names it gets exactly (git 2.56.1, read by mingos-release built with Go 1.27.4; measured 2026-12-16 on a bare clone).
- `gh api --paginate` prints each page of a JSON array answer as an array of its own, one after the other; `--slurp` wraps them in one outer array (gh 2.106.1, read in `gh api --help` on 2026-12-16; mingos-release, built with Go 1.27.4, decodes a stream of arrays).

## Processes and the system / 进程与系统

- `os.Environ` drops duplicate keys, keeping the first; the environment the kernel hands a process keeps every copy (`ps -E` on macOS, /proc/self/environ on Linux), so a program that hands on an environment removes stale copies itself (Go 1.27.4, measured 2026-12-15).
- A write to a broken pipe on stdout or stderr kills a Go program with SIGPIPE (exit 141) unless it calls `signal.Notify` or `signal.Ignore` for it; an ignored SIGPIPE stays ignored across `exec` into another program, a notified one is reset to the default there — `shared/cli` notifies (Go 1.27.4, measured 2026-12-15).
- A Go program started with stdin, stdout or stderr closed finds /dev/null there: the runtime opens it on the missing descriptors before main runs (runtime/fds_unix.go), so writes to a closed stdout succeed and `mingos --version >&-` exits 0 — no Go program can tell; a stdout open for reading only does fail the write (Go 1.27.4, measured 2026-12-15).
- `json.Decoder.Token` fails on a valid JSON number beyond float64's range (`1e400`, `-1e400`: "cannot unmarshal number 1e400 into Go value of type float64") and so stops a token scan half way; after `UseNumber` it yields the number as text and the scan reaches the end — the repeated-key scan of `root/contract` uses it (Go 1.27.4, measured 2026-12-15 with a throw-away test scanning `{"x":1e400,"y":[-1e400,123456789012345678901234567890]}` both ways).
- `syscall.Exec` replaces the process on macOS and Linux (same pid); on Windows it only returns `EWINDOWS`, so the root starts a child there and passes its exit code on (Go 1.27.4, measured 2026-12-07).
- An unrecovered panic exits with code 2 — the usage code — so every entry recovers at the top and every goroutine starts through `cli.Go` (Go 1.27.4, measured 2026-12-07).
- On a Mac, `path/filepath` builds Windows paths with mixed separators and `IsAbs` is false for `C:\…`: Windows paths are judged only in Windows-only files (Go 1.27.4, measured 2026-12-08).
- `os.SameFile` sees through case differences, symbolic and hard links, but not a copy: the root ends loops by counting forwards, not by comparing files (Go 1.27.4, measured 2026-12-08).
- The standard library has no per-user data directory function, and `os.UserConfigDir` on macOS is `~/Library/Application Support`, ignoring the XDG variables: `shared/basedir` computes the base itself (Go 1.27.4, measured 2026-12-07).
- Go's ad-hoc code signature on Apple silicon is the same for two builds of the same source and changes with every change of the source; whether macOS keys a grant to the path or the signature is not measured yet (Go 1.27.4, measured 2026-12-08).
