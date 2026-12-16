package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	release "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-release/internal/build"
	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/github"
	"github.com/mingosx/mingos/tools/mingos-release/internal/publish"
	"github.com/mingosx/mingos/tools/mingos-release/internal/repo"
	"github.com/mingosx/mingos/tools/mingos-release/internal/words"
)

// Identity is what --version prints.
type Identity struct {
	Program  string `json:"program"` // always Name
	Version  string `json:"version"`
	Commit   string `json:"commit"`   // the commit the tool was built from; "" when the build recorded none
	Modified *bool  `json:"modified"` // that tree had uncommitted changes; nil when the build recorded nothing about it
}

// Input is everything the entry read from the outside world.
type Input struct {
	Args       []string
	Identity   Identity
	Env        []string    // the whole environment, for the programs the tool starts
	WordsFile  string      // MINGOS_FORBIDDEN_WORDS_FILE; "" when unset
	TokenGiven bool        // GH_TOKEN is set and not empty
	Base       basedir.Env // the variables the cache base is built on
	Cwd        string      // the working directory: in the main checkout
	TmpRoot    string      // the system's temporary directory
	Git, Go    string      // found on PATH; "" when not there
	GH         string
	GOOS       string // this machine's system
	GOARCH     string
	Stdout     io.Writer
	Stderr     io.Writer
}

// Run carries out one call and returns its exit code. When ctx ends — the
// caller aborted the tool — it writes nothing: the entry then ends the
// process by that signal.
func Run(ctx context.Context, in Input) int {
	o := output{id: in.Identity, w: in.Stdout, errw: in.Stderr}
	req, err := Parse(in.Args)
	if req.Command == CmdPublish {
		o.run = publish.NewTrace() // an error before the publish proper has written nothing on GitHub
	}
	var usage *UsageError
	switch {
	case errors.As(err, &usage):
		return o.fail(ctx, failure.New(failure.Usage, map[string]any{"commands": commandNames(), "options": optionNames()}, "%s", usage.Message))
	case req.Help:
		return o.read(help(in.Identity.Version))
	case req.Version:
		return o.read(in.Identity)
	case req.Command == CmdPublish && !req.DryRun && !req.Yes:
		e := failure.New(failure.ConfirmationRequired, nil, "publish makes a release public, which cannot be taken back: it needs %s, or %s to see what it would do", optYes, optDryRun)
		again := "go tool " + Name + " " + CmdPublish + " " + shellWord(req.Commit) + " "
		e.Hint = again + optDryRun + ", then " + again + optYes
		return o.fail(ctx, e)
	}
	tmp, err := os.MkdirTemp(in.TmpRoot, Name+"-")
	if err != nil {
		return o.fail(ctx, failure.IO("making a temporary directory in", in.TmpRoot, err))
	}
	defer os.RemoveAll(tmp)
	env, err := prepare(in, req, tmp)
	if err != nil {
		return o.fail(ctx, err)
	}
	if req.Command == CmdBuild {
		out, err := buildCmd(ctx, env, in, req.Commit)
		if err != nil {
			return o.fail(ctx, err)
		}
		return o.result(ctx, false, out)
	}
	res, err := publish.Publish(ctx, env, req.Commit, req.DryRun)
	if err != nil {
		return o.fail(ctx, err)
	}
	return o.result(ctx, req.DryRun, publishOut{o.heading(), res})
}

// buildOut is what build reports.
type buildOut struct {
	head
	publish.Built
	BaseFrom string `json:"dir_base_from"`
}

type publishOut struct {
	head
	publish.Result
}

// head is what every output carries.
type head struct {
	Program string `json:"program"`
	Version string `json:"version"`
}

func buildCmd(ctx context.Context, env publish.Env, in Input, commit string) (any, error) {
	base, err := basedir.Cache(in.Base)
	if err != nil {
		return nil, failure.New(failure.NoCacheBase, map[string]string{"error": err.Error()}, "no cache base directory: %v", err)
	}
	b, err := publish.Build(ctx, env, commit, release.FixedReleaseDir(base.Path))
	if err != nil {
		return nil, err
	}
	return buildOut{head{Name, in.Identity.Version}, b, base.Source}, nil
}

// prepare checks what the command needs from the environment — the tools,
// the word list, for publish the token — and hands each child its own
// environment: gh alone gets the token; git and go in the clone get no
// variable that would point them at another repository.
func prepare(in Input, req Request, tmp string) (publish.Env, error) {
	need := map[string]string{"git": in.Git, "go": in.Go}
	if req.Command == CmdPublish {
		need["gh"] = in.GH
	}
	for _, tool := range []string{"git", "go", "gh"} {
		if p, ok := need[tool]; ok && p == "" {
			return publish.Env{}, failure.New(failure.MissingTool, map[string]string{"tool": tool}, "%s is not on PATH", tool)
		}
	}
	if in.WordsFile == "" {
		return publish.Env{}, failure.New(failure.NoWordList, nil, "%s is not set: the products cannot be scanned for the private list's words", VarWords)
	}
	list, err := words.Load(in.WordsFile)
	if err != nil {
		return publish.Env{}, failure.New(failure.NoWordList, map[string]string{"error": err.Error()}, "the word list named by %s cannot be used: %v", VarWords, err)
	}
	if req.Command == CmdPublish && !in.TokenGiven {
		return publish.Env{}, failure.New(failure.NoToken, nil, "%s is not set or empty: a release is published only with the machine account's token, given there", VarToken)
	}
	tokenless := without(in.Env, VarToken, varOtherToken)
	clean := without(tokenless, gitLocation...)
	return publish.Env{
		Git:      repo.Git{Path: in.Git, Env: tokenless, Dir: in.Cwd},
		Build:    build.Tools{Go: in.Go, Env: clean},
		GH:       github.GH{Path: in.GH, Env: append(slices.Clip(in.Env), varPromptsOff+"=1", varNoUpdateNote+"=1"), Dir: tmp},
		Input:    build.Input{Words: list, Home: in.Base.Home, GOOS: in.GOOS, GOARCH: in.GOARCH},
		CloneEnv: clean,
		Tmp:      tmp,
	}, nil
}

// gitLocation are the variables that point git at a repository other than
// the one of its working directory.
var gitLocation = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_COMMON_DIR", "GIT_NAMESPACE"}

// without is env with every entry of the named variables taken out.
func without(env []string, names ...string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
}

// output writes the tool's one JSON object.
type output struct {
	id   Identity
	w    io.Writer      // stdout
	errw io.Writer      // stderr, only for a result that could not be written
	run  *publish.Trace // for publish: what an error carries when the publish proper did not attach its own
}

func (o output) heading() head { return head{Name, o.id.Version} }

// read writes the result of a read-only call: a reader gone away ends the
// process at once with 0.
func (o output) read(v any) int { return o.emit(true, cli.ExitOK, v) }

// result writes a result; a read-only one (a dry run) ends at once with 0
// when the reader has gone away, a writing one exits by its result.
func (o output) result(ctx context.Context, readOnly bool, v any) int {
	if ctx.Err() != nil {
		return ExitFailed // aborted: the entry ends the process by the signal
	}
	return o.emit(readOnly, cli.ExitOK, v)
}

// errorOut is an error object carrying the tool's program and version,
// and for publish what the run did on GitHub.
type errorOut struct {
	*cli.Error
	head
	Run any `json:"run,omitempty"`
}

func (o output) fail(ctx context.Context, err error) int {
	if ctx.Err() != nil {
		return ExitFailed // aborted: the entry ends the process by the signal
	}
	var e *failure.Error
	if !errors.As(err, &e) {
		panic(fmt.Sprintf("command: an error without a code: %v", err)) // every failure is built with one
	}
	exit := ExitFailed
	if e.Code == failure.Usage {
		exit = cli.ExitUsage
	}
	run := e.Run
	if run == nil && o.run != nil {
		run = o.run
	}
	return o.emit(false, exit, errorOut{cli.NewError(string(e.Code), e.Message, failure.HintFor(e), e.Details), o.heading(), run})
}

func (o output) emit(readOnly bool, exit int, v any) int {
	err := cli.NewLines(o.w, readOnly).Emit(v)
	if err != nil && !errors.Is(err, cli.ErrBrokenPipe) {
		fmt.Fprintf(o.errw, "%s: writing the result to stdout failed: %v\n", Name, err)
		return ExitFailed
	}
	return exit
}

// Crash is the error object for a bug, written by the entry's crash
// handler; it returns the code to exit with.
func Crash(id Identity, w io.Writer, v any) int {
	_ = cli.NewLines(w, false).Emit(errorOut{cli.NewError(string(failure.Internal), fmt.Sprintf("%s crashed: %v", Name, v), failure.CrashHint, nil), head{Name, id.Version}, nil})
	return ExitInternal
}

// shellWord is s as one word of a POSIX shell: as it is when it holds
// nothing the shell reads, else in single quotes.
func shellWord(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._/-^~@:", r))
	}) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
