// Package build makes a release of one commit and puts it in place: in a
// clean clone of the main checkout's repository, the programs of the
// release format (install/contract) for each of its systems, built with
// CGO_ENABLED=0 -trimpath -buildvcs=true in an environment given in full
// (the caller's GOFLAGS, go env file and other build settings do not
// reach it), then FORMAT and SHA256SUMS. Before it hands the files over
// it checks them: each program's build information names its main
// package, its system, the commit and a clean tree; no file holds a word
// of the private list or a path of the build machine; and the root and
// the installer built for this machine start and agree on one version, the
// release's, three numbers without a suffix. Only then does the release
// take the place of the release directory, wholly.
package build

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	release "github.com/mingosx/mingos/install/contract"
	root "github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/words"
	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/proc"
	rel "github.com/mingosx/mingos/tools/mingos-release/internal/release"
	"github.com/mingosx/mingos/tools/mingos-release/internal/repo"
)

// The bounds: one go build of one program; one --version of a program
// just built.
const (
	goBuildLimit = 10 * time.Minute
	versionLimit = 30 * time.Second
)

// Env is what a build uses, read by the entry and handed down.
type Env struct {
	Git      repo.Git // git in the main checkout
	CloneEnv []string // the environment of git in the clone
	Go       string   // the go binary
	GoEnv    []string // the whole environment of go and of the programs built (GoEnviron)
	Words    []words.Word
	Home     string // the build machine's home, which no file may hold; "" when unknown
	GOOS     string // this machine's system, whose programs are started
	GOARCH   string
	Tmp      string // a directory of this run's own, removed after it
}

// passed are the caller's variables go is given: where it finds itself,
// its caches and the temporary directory, the module proxy, and the
// toolchain — GOROOT and GOTOOLCHAIN do choose the compiler, and with it
// the bytes written: the caller picks it in its environment, as setup-go
// does on a hosted runner (go env -w settings do not reach this go, see
// GoEnviron). Everything else that changes the bytes for one toolchain
// (GOFLAGS, GOEXPERIMENT, GOAMD64, the go env file …) is left out or set
// below.
var passed = []string{
	"PATH", basedir.VarHome, "TMPDIR", "GOROOT", "GOPATH", "GOCACHE", "GOMODCACHE", "GOTOOLCHAIN", "GOPROXY",
	"SystemRoot", basedir.VarLocalAppData, "USERPROFILE", "TEMP", "TMP", "PATHEXT", "ComSpec",
}

// GoEnviron is the environment go builds in, taken from the caller's
// environment env: the variables of passed as they are, no go env file
// (GOENV=off) and no GOFLAGS. With no go env file, a GOTOOLCHAIN or GOPROXY
// a person set with go env -w holds for the go that started this tool, not
// for the go it starts: on the development machine the two can differ.
func GoEnviron(env []string) []string {
	out := []string{"GOENV=off", "GOFLAGS="}
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if slices.Contains(passed, name) {
			out = append(out, kv)
		}
	}
	return out
}

// Release is a release built, checked and in place.
type Release struct {
	Commit string     `json:"commit"`
	Tag    string     `json:"tag"`
	Dir    string     `json:"dir"`
	Files  []rel.File `json:"files"` // every file, sorted by name
}

// Into builds the commit name names and puts its release in place of
// the directory dest. replace says what dest may hold: when true (the
// fixed release directory, the tool's own), whatever is there is replaced
// wholly; when false (a directory the caller names), dest must not be
// there yet or be empty, else out_not_empty. Nothing is left beside dest
// when the build fails: neither the staging directory nor a parent it
// made.
func Into(ctx context.Context, e Env, name, dest string, replace bool) (Release, error) {
	commit, err := e.Git.Resolve(ctx, name)
	if err != nil {
		return Release{}, err
	}
	if !replace {
		if err := empty(dest); err != nil {
			return Release{}, err
		}
	}
	parent := filepath.Dir(dest)
	made, err := makeDirs(parent)
	if err != nil {
		return Release{}, err
	}
	r, err := stageAndPlace(ctx, e, commit, dest)
	if err != nil {
		for _, d := range slices.Backward(made) {
			_ = os.Remove(d) // made by this run, empty again: the build left nothing in it
		}
	}
	return r, err
}

func stageAndPlace(ctx context.Context, e Env, commit, dest string) (Release, error) {
	staging, err := os.MkdirTemp(filepath.Dir(dest), ".release-new-")
	if err != nil {
		return Release{}, failure.IO("making a directory beside", dest, err)
	}
	defer os.RemoveAll(staging) // gone once renamed into place; what is left of a failed build otherwise
	clone := filepath.Join(e.Tmp, "clone")
	if err := e.Git.Clone(ctx, e.CloneEnv, clone, commit); err != nil {
		return Release{}, err
	}
	r, err := build(ctx, e, commit, clone, staging)
	if err != nil {
		return Release{}, err
	}
	if err := os.Chmod(staging, 0o755); err != nil {
		return Release{}, failure.IO("opening up", staging, err)
	}
	if err := replaceDir(staging, dest); err != nil {
		return Release{}, err
	}
	r.Dir = dest
	return r, nil
}

// empty refuses a dest that holds something.
func empty(dest string) error {
	entries, err := os.ReadDir(dest)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return failure.IO("reading", dest, err)
	case len(entries) > 0:
		return failure.New(failure.OutNotEmpty, map[string]string{"dir": dest}, "%s holds %d entries: build puts a release only into a directory that is not there yet or is empty", dest, len(entries))
	}
	return nil
}

// makeDirs makes dir and every missing parent, and returns the ones it
// made, outermost first.
func makeDirs(dir string) ([]string, error) {
	var missing []string
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(d); err == nil || filepath.Dir(d) == d {
			break
		}
		missing = append(missing, d)
	}
	slices.Reverse(missing)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, failure.IO("making", dir, err)
	}
	return missing, nil
}

// replaceDir puts dir new in place of dir old. Two renames: the old one
// aside (into a fresh .release-old-* beside it: a directory is not renamed
// onto another, even an empty one, on every system), then the new one in.
// Between them old is missing; a run killed there leaves the old release
// in .release-old-*, and a second rename that fails puts it back.
func replaceDir(new, old string) error {
	holder, err := os.MkdirTemp(filepath.Dir(old), ".release-old-")
	if err != nil {
		return failure.IO("making a directory beside", old, err)
	}
	aside := filepath.Join(holder, filepath.Base(old))
	moved := true
	if err := os.Rename(old, aside); errors.Is(err, fs.ErrNotExist) {
		moved = false
	} else if err != nil {
		_ = os.Remove(holder)
		return failure.IO("moving aside", old, err)
	}
	if err := os.Rename(new, old); err != nil {
		if moved {
			if back := os.Rename(aside, old); back != nil {
				return failure.IO("renaming into place (the old release is left at "+aside+")", old, err)
			}
		}
		_ = os.Remove(holder)
		return failure.IO("renaming into place", old, err)
	}
	_ = os.RemoveAll(holder) // the new release is in place; what cannot be removed stays beside, as after a kill between the renames
	return nil
}

// build writes the release of commit into out (an empty directory),
// building in clone, a clean clone at that commit. Nothing is written
// anywhere else.
func build(ctx context.Context, e Env, commit, clone, out string) (Release, error) {
	r := Release{Commit: commit}
	sums := map[string]string{}
	var findings []finding
	for _, pl := range release.Platforms {
		for _, p := range release.Programs {
			f, data, err := compile(ctx, e, clone, out, p, pl)
			if err != nil {
				return Release{}, err
			}
			if err := checkBuild(f.Name, data, p, pl, commit); err != nil {
				return Release{}, err
			}
			if found, ok := find(e.Words, f.Name, data, forbiddenPaths(e.Home)); ok {
				findings = append(findings, found)
			}
			r.Files = append(r.Files, f)
			sums[f.Name] = f.SHA256
		}
	}
	if len(findings) > 0 {
		return Release{}, forbidden(findings)
	}
	version := release.FormatFile()
	if err := writeFile(out, release.FormatName, version); err != nil {
		return Release{}, err
	}
	r.Files = append(r.Files, fileOf(release.FormatName, version))
	sums[release.FormatName] = rel.Fingerprint(version)
	data := release.FormatSums(sums)
	if err := writeFile(out, release.SumsName, data); err != nil {
		return Release{}, err
	}
	r.Files = append(r.Files, fileOf(release.SumsName, data))
	slices.SortFunc(r.Files, func(a, b rel.File) int { return strings.Compare(a.Name, b.Name) })
	v, err := programsVersion(ctx, e, commit, out)
	if err != nil {
		return Release{}, err
	}
	r.Tag = release.Tag(v)
	return r, nil
}

func writeFile(dir, name string, data []byte) error {
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return failure.IO("writing", p, err)
	}
	return nil
}

// forbiddenPaths are the paths of the build machine no product may hold:
// where homes lie on macOS and Linux, and this machine's own home (a home
// that is the file system's root would match every path; it is left to
// the other two).
func forbiddenPaths(home string) []path {
	if filepath.Clean(home) == string(filepath.Separator) {
		home = ""
	}
	return []path{{text: "/Users/", name: "/Users/"}, {text: "/home/", name: "/home/"}, {text: home, name: "the build machine's home"}}
}

// path is a path no product may hold, and how a report names it (a home
// directory names its owner, so it is not repeated).
type path struct{ text, name string }

// finding is what one product holds that no product may: the list's lines
// whose word it holds (the words themselves are never repeated) and the
// paths it holds, named by what they are.
type finding struct {
	File  string   `json:"file"`
	Lines []int    `json:"list_lines,omitempty"`
	Paths []string `json:"paths,omitempty"`
}

// find reports what content, the product file, holds: a word of the list
// or one of paths, in any case (a file system that ignores case reads
// /users/ as /Users/). ok is false when it holds nothing.
func find(list []words.Word, file string, content []byte, paths []path) (f finding, ok bool) {
	f.File = file
	lower := bytes.ToLower(content)
	for _, w := range list {
		if bytes.Contains(lower, []byte(w.Text)) {
			f.Lines = append(f.Lines, w.Line)
		}
	}
	for _, p := range paths {
		if p.text != "" && bytes.Contains(lower, bytes.ToLower([]byte(p.text))) {
			f.Paths = append(f.Paths, p.name)
		}
	}
	return f, len(f.Lines)+len(f.Paths) > 0
}

func forbidden(findings []finding) error {
	var names []string
	for _, f := range findings {
		names = append(names, f.File)
	}
	return failure.New(failure.ForbiddenContent, map[string]any{"files": names, "findings": findings},
		"%d of the release's files hold what no product may (a word of the list, named by its line, or a path of the build machine): %s", len(names), strings.Join(names, ", "))
}

// compile builds program p for platform pl into out and reads it back.
func compile(ctx context.Context, e Env, clone, out string, p release.Program, pl release.Platform) (rel.File, []byte, error) {
	name := release.FileName(p.Name, pl.GOOS, pl.GOARCH)
	target := filepath.Join(out, name)
	args := []string{"build", "-trimpath", "-buildvcs=true", "-o", target, "./" + p.Package}
	env := append(slices.Clip(e.GoEnv), "CGO_ENABLED=0", "GOOS="+pl.GOOS, "GOARCH="+pl.GOARCH)
	res, err := proc.Run(ctx, proc.Cmd{Path: e.Go, Args: args, Env: env, Dir: clone, Limit: goBuildLimit})
	if err == nil && res.Exit != 0 {
		err = fmt.Errorf("exited %d: %s", res.Exit, strings.TrimSpace(string(res.Stderr)))
	}
	if err != nil {
		return rel.File{}, nil, failure.New(failure.BuildFailed, map[string]any{"file": name, "args": args, "error": err.Error()},
			"go build of %s for %s/%s failed: %v", p.Package, pl.GOOS, pl.GOARCH, err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return rel.File{}, nil, failure.IO("reading", target, err)
	}
	return fileOf(name, data), data, nil
}

func fileOf(name string, data []byte) rel.File {
	return rel.File{Name: name, Size: int64(len(data)), SHA256: rel.Fingerprint(data)}
}

// checkBuild reads a program's build information, without running it, and
// holds it to what was asked for.
func checkBuild(name string, data []byte, p release.Program, pl release.Platform, commit string) error {
	info, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil {
		return unexpected(name, "it carries no Go build information: %v", err)
	}
	set := map[string]string{}
	for _, s := range info.Settings {
		set[s.Key] = s.Value
	}
	if want := info.Main.Path + "/" + p.Package; info.Path != want {
		return unexpected(name, "it is a build of %s, not of %s", info.Path, want)
	}
	for _, kv := range [][2]string{
		{"GOOS", pl.GOOS}, {"GOARCH", pl.GOARCH}, {"CGO_ENABLED", "0"}, {"-trimpath", "true"},
		{"vcs", "git"}, {"vcs.revision", commit}, {"vcs.modified", "false"},
	} {
		if set[kv[0]] != kv[1] {
			return unexpected(name, "its build setting %s is %q, not %q", kv[0], set[kv[0]], kv[1])
		}
	}
	return nil
}

func unexpected(name, format string, args ...any) error {
	return failure.New(failure.BuildFailed, map[string]string{"file": name}, "%s: "+format, append([]any{name}, args...)...)
}

// programsVersion starts this machine's root and installer of the release with
// --version and returns the version both carry: each must start, name
// itself, the commit and a clean tree, and the two the same version of
// three numbers without a suffix.
func programsVersion(ctx context.Context, e Env, commit, out string) (string, error) {
	if !slices.Contains(release.Platforms, release.Platform{GOOS: e.GOOS, GOARCH: e.GOARCH}) {
		return "", failure.New(failure.BuildFailed, map[string]string{"system": e.GOOS + "/" + e.GOARCH},
			"this machine (%s/%s) is not a system of the release: its programs cannot be started to read the release's version", e.GOOS, e.GOARCH)
	}
	type said struct {
		program, version, commit string
		modified                 *bool
	}
	ask := func(p release.Program, decode func([]byte) (said, error)) (said, error) {
		name := release.FileName(p.Name, e.GOOS, e.GOARCH)
		res, err := proc.Run(ctx, proc.Cmd{Path: filepath.Join(out, name), Args: []string{"--version"}, Env: e.GoEnv, Dir: out, Limit: versionLimit})
		if err == nil && res.Exit != 0 {
			err = fmt.Errorf("--version exited %d", res.Exit)
		}
		var s said
		if err == nil {
			s, err = decode(res.Stdout)
		}
		switch {
		case err != nil:
			return said{}, unexpected(name, "--version: %v", err)
		case s.program != p.Name || s.commit != commit || s.modified == nil || *s.modified || s.version == "":
			return said{}, unexpected(name, "--version names program %q, version %q, commit %q, modified %v; want %s, a version, %s, false",
				s.program, s.version, s.commit, s.modified, p.Name, commit)
		}
		return s, nil
	}
	r, err := ask(release.Root, func(b []byte) (said, error) {
		id, err := root.DecodeIdentity(b)
		return said{id.Program, id.Version, id.Commit, id.Modified}, err
	})
	if err != nil {
		return "", err
	}
	i, err := ask(release.Installer, func(b []byte) (said, error) {
		id, err := release.DecodeIdentity(b)
		return said{id.Program, id.Version, id.Commit, id.Modified}, err
	})
	if err != nil {
		return "", err
	}
	versions := map[string]string{release.RootName: r.version, release.InstallerName: i.version}
	switch {
	case r.version != i.version:
		return "", failure.New(failure.BuildFailed, versions, "the root carries version %s and the installer %s: a release has one version", r.version, i.version)
	case !release.IsReleaseVersion(r.version):
		return "", failure.New(failure.BuildFailed, versions, "the programs carry version %q: a release's version is three numbers without a suffix", r.version)
	}
	return r.version, nil
}
