package command

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	release "github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/words"
	"github.com/mingosx/mingos/tools/mingos-release/internal/build"
	"github.com/mingosx/mingos/tools/mingos-release/internal/draft"
	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/github"
	"github.com/mingosx/mingos/tools/mingos-release/internal/guard"
	"github.com/mingosx/mingos/tools/mingos-release/internal/publishdraft"
	"github.com/mingosx/mingos/tools/mingos-release/internal/repo"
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
	Run        guard.Run   // what the hosted runner says about the run
	OutputFile string      // GITHUB_OUTPUT; "" when unset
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
	var usage *UsageError
	switch {
	case errors.As(err, &usage):
		return o.fail(ctx, failure.New(failure.Usage, map[string]any{"commands": commandNames(), "options": optionNames()}, "%s", usage.Message))
	case req.Help:
		return o.read(help(in.Identity.Version))
	case req.Version:
		return o.read(in.Identity)
	}
	if req.Command == CmdDraft || req.Command == CmdPublishDraft {
		o.run = github.NewTrace() // what an error of these carries: the write calls made on GitHub
	}
	if req.Command == CmdPublishDraft && !req.DryRun && !req.Yes {
		e := failure.New(failure.ConfirmationRequired, nil, "publish-draft makes a release public, which cannot be taken back: it needs %s, or %s to see it checked", optYes, optDryRun)
		again := "go tool " + Name + " " + CmdPublishDraft + " " + optCommit + " " + req.Commit + " " + optDraftID + " " + strconv.FormatInt(req.DraftID, 10) + " " + optSums + " " + req.Sums + " "
		e.Hint = again + optDryRun + ", then " + again + optYes
		return o.fail(ctx, e)
	}
	tmp, err := os.MkdirTemp(in.TmpRoot, Name+"-")
	if err != nil {
		return o.fail(ctx, failure.IO("making a temporary directory in", in.TmpRoot, err))
	}
	defer os.RemoveAll(tmp)
	res, err := carryOut(ctx, in, req, tmp, o.run)
	if err != nil {
		return o.fail(ctx, err)
	}
	return o.result(ctx, req.Command == CmdGuard || req.DryRun, res)
}

// carryOut runs the command req names and returns its result, with the
// heading every output carries.
func carryOut(ctx context.Context, in Input, req Request, tmp string, trace *github.Trace) (any, error) {
	h := head{Name, in.Identity.Version}
	if req.Command == CmdBuild {
		r, from, err := buildCmd(ctx, in, req, tmp)
		if err != nil {
			return nil, err
		}
		return struct {
			head
			build.Release
			BaseFrom string `json:"dir_base_from"`
		}{h, r, from}, stepOutput(in.OutputFile, "tag", r.Tag)
	}
	gh, err := ghOf(in, tmp, trace)
	if err != nil {
		return nil, err
	}
	if req.Command != CmdGuard {
		if err := guard.Actor(in.Run.Actor); err != nil {
			return nil, err
		}
	}
	switch req.Command {
	case CmdGuard:
		r, err := guard.Check(ctx, gh, in.Run, req.Stage, req.Commit)
		return struct {
			head
			guard.Result
		}{h, r}, err
	case CmdDraft:
		r, err := draft.Make(ctx, gh, req.Commit, req.Tag, absolute(in.Cwd, req.From))
		if err == nil {
			err = stepOutput(in.OutputFile, "draft_id", strconv.FormatInt(r.DraftID, 10))
		}
		return struct {
			head
			draft.Result
		}{h, r}, err
	}
	r, err := publishdraft.Publish(ctx, gh, publishdraft.Request{Commit: req.Commit, DraftID: req.DraftID, Sums: req.Sums, DryRun: req.DryRun}, tmp)
	return struct {
		head
		publishdraft.Result
	}{h, r}, err
}

// head is what every output carries.
type head struct {
	Program string `json:"program"`
	Version string `json:"version"`
}

// buildCmd builds into --out, else into the fixed release directory; it
// returns where the release directory's base came from.
func buildCmd(ctx context.Context, in Input, req Request, tmp string) (build.Release, string, error) {
	for _, t := range [][2]string{{"git", in.Git}, {"go", in.Go}} {
		if t[1] == "" {
			return build.Release{}, "", failure.New(failure.MissingTool, map[string]string{"tool": t[0]}, "%s is not on PATH", t[0])
		}
	}
	list, err := wordList(in.WordsFile)
	if err != nil {
		return build.Release{}, "", err
	}
	dest, from, replace := absolute(in.Cwd, req.Out), "option", false
	if req.Out == "" {
		base, err := basedir.Cache(in.Base)
		if err != nil {
			return build.Release{}, "", failure.New(failure.NoCacheBase, map[string]string{"error": err.Error()}, "no cache base directory: %v", err)
		}
		dest, from, replace = release.FixedReleaseDir(base.Path), base.Source, true
	}
	tokenless := without(in.Env, VarToken, varOtherToken)
	clean := without(tokenless, gitLocation...)
	e := build.Env{
		Git: repo.Git{Path: in.Git, Env: tokenless, Dir: in.Cwd}, CloneEnv: clean,
		Go: in.Go, GoEnv: build.GoEnviron(clean),
		Words: list, Home: in.Base.Home, GOOS: in.GOOS, GOARCH: in.GOARCH, Tmp: tmp,
	}
	r, err := build.Into(ctx, e, req.Commit, dest, replace)
	return r, from, err
}

// wordList reads the private list the products are scanned for.
func wordList(path string) ([]words.Word, error) {
	if path == "" {
		return nil, failure.New(failure.NoWordList, nil, "%s is not set: the products cannot be scanned for the private list's words", VarWords)
	}
	list, err := words.Load(path)
	if err != nil {
		return nil, failure.New(failure.NoWordList, map[string]string{"error": err.Error()}, "the word list named by %s cannot be used: %v", VarWords, err)
	}
	return list, nil
}

// ghOf is gh for the commands that talk to GitHub: found on PATH, given
// the token of GH_TOKEN and nothing else.
func ghOf(in Input, tmp string, trace *github.Trace) (github.GH, error) {
	if in.GH == "" {
		return github.GH{}, failure.New(failure.MissingTool, map[string]string{"tool": "gh"}, "gh is not on PATH")
	}
	if !in.TokenGiven {
		return github.GH{}, failure.New(failure.NoToken, nil, "%s is not set or empty: the tool talks to GitHub only with the token given there", VarToken)
	}
	if trace == nil {
		trace = github.NewTrace() // guard writes nothing; its trace is never shown
	}
	env := append(without(in.Env, varOtherToken), varPromptsOff+"=1", varNoUpdateNote+"=1")
	return github.GH{Path: in.GH, Env: env, Dir: tmp, Trace: trace}, nil
}

// stepOutput appends name=value to the step's output file, when there is
// one (GITHUB_OUTPUT): the later steps of the job read it.
func stepOutput(file, name, value string) error {
	if file == "" {
		return nil
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return failure.IO("opening the step's output file", file, err)
	}
	_, err = fmt.Fprintf(f, "%s=%s\n", name, value)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return failure.IO("writing the step's output file", file, err)
	}
	return nil
}

// absolute is p relative to the working directory cwd, when it is not
// absolute already; "" stays "".
func absolute(cwd, p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(cwd, p)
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
	w    io.Writer     // stdout
	errw io.Writer     // stderr, only for a result that could not be written
	run  *github.Trace // for draft and publish-draft: what an error carries
}

// read writes the result of a read-only call: a reader gone away ends the
// process at once with 0.
func (o output) read(v any) int { return o.emit(true, cli.ExitOK, v) }

// result writes a result; a read-only one ends at once with 0 when the
// reader has gone away, a writing one exits by its result.
func (o output) result(ctx context.Context, readOnly bool, v any) int {
	if ctx.Err() != nil {
		return ExitFailed // aborted: the entry ends the process by the signal
	}
	return o.emit(readOnly, cli.ExitOK, v)
}

// errorOut is an error object carrying the tool's program and version,
// and for draft and publish-draft what the run wrote on GitHub.
type errorOut struct {
	*cli.Error
	head
	Run *github.Trace `json:"run,omitempty"`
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
	run := o.run
	if e.Code == failure.Usage {
		exit, run = cli.ExitUsage, nil
	}
	return o.emit(false, exit, errorOut{cli.NewError(string(e.Code), e.Message, failure.HintFor(e), e.Details), head{Name, o.id.Version}, run})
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
