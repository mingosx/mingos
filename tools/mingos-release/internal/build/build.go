// Package build makes a release of one commit: in a clean clone of the
// main checkout's repository, the programs of the release format
// (install/contract) for each of its systems, built with CGO_ENABLED=0
// -trimpath -buildvcs=true, then SHA256SUMS. Before it hands the files
// over it checks them: each program's build information names its main
// package, its system, the commit and a clean tree; no file holds a word of
// the private list or a path of the build machine; and the root and the
// installer built for this machine start and agree on one version, the
// release's.
package build

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	release "github.com/mingosx/mingos/install/contract"
	root "github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/proc"
	"github.com/mingosx/mingos/tools/mingos-release/internal/words"
)

// The bounds: one go build of one program; one --version of a program
// just built.
const (
	goBuildLimit = 10 * time.Minute
	versionLimit = 30 * time.Second
)

// Tools are the programs a build runs.
type Tools struct {
	Go  string   // the go binary
	Env []string // the environment of go, git and the built programs in the clone
}

// Input is what the build is of and what it checks against.
type Input struct {
	Commit string     // full id
	Words  words.List // what no file may hold
	Home   string     // the build machine's home, which no file may hold; "" when unknown
	GOOS   string     // this machine's system, whose programs are started
	GOARCH string
}

// File is one file of a release.
type File struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Release is a release built and checked.
type Release struct {
	Commit  string
	Version string // the version both programs carry
	Tag     string
	Dir     string // where its files are
	Files   []File // every file, sorted by name, SHA256SUMS among them
}

// Path is one file of the release.
func (r Release) Path(f File) string { return filepath.Join(r.Dir, f.Name) }

// Build writes the release of in.Commit into out (an empty directory),
// building in clone, a clean clone at that commit (repo.Git.Clone).
// Nothing is written anywhere else.
func Build(ctx context.Context, t Tools, in Input, clone, out string) (Release, error) {
	r := Release{Commit: in.Commit, Dir: out}
	sums := map[string]string{}
	var findings []words.Finding
	for _, pl := range release.Platforms {
		for _, p := range release.Programs {
			f, data, err := compile(ctx, t, clone, out, p, pl)
			if err != nil {
				return Release{}, err
			}
			if err := checkBuild(f.Name, data, p, pl, in.Commit); err != nil {
				return Release{}, err
			}
			if found, ok := in.Words.Find(f.Name, data, forbiddenPaths(in.Home)); ok {
				findings = append(findings, found)
			}
			r.Files = append(r.Files, f)
			sums[f.Name] = f.SHA256
		}
	}
	if len(findings) > 0 {
		return Release{}, forbidden(findings)
	}
	data := release.FormatSums(sums)
	if err := os.WriteFile(filepath.Join(out, release.SumsName), data, 0o644); err != nil {
		return Release{}, failure.IO("writing", filepath.Join(out, release.SumsName), err)
	}
	r.Files = append(r.Files, fileOf(release.SumsName, data))
	slices.SortFunc(r.Files, func(a, b File) int { return strings.Compare(a.Name, b.Name) })
	var err error
	if r.Version, err = version(ctx, t, in, out); err != nil {
		return Release{}, err
	}
	r.Tag = release.Tag(r.Version)
	return r, nil
}

// forbiddenPaths are the paths of the build machine no product may hold:
// where homes lie on macOS and Linux, and this machine's own home (a home
// that is the file system's root would match every path; it is left to
// the other two).
func forbiddenPaths(home string) []words.Path {
	if filepath.Clean(home) == string(filepath.Separator) {
		home = ""
	}
	return []words.Path{{Text: "/Users/", Name: "/Users/"}, {Text: "/home/", Name: "/home/"}, {Text: home, Name: "the build machine's home"}}
}

func forbidden(findings []words.Finding) error {
	var names []string
	for _, f := range findings {
		names = append(names, f.File)
	}
	return failure.New(failure.ForbiddenContent, map[string]any{"files": names, "findings": findings},
		"%d of the release's files hold what no product may (a word of the list, named by its line, or a path of the build machine): %s", len(names), strings.Join(names, ", "))
}

// compile builds program p for platform pl into out and reads it back.
func compile(ctx context.Context, t Tools, clone, out string, p release.Program, pl release.Platform) (File, []byte, error) {
	name := release.FileName(p.Name, pl.GOOS, pl.GOARCH)
	target := filepath.Join(out, name)
	args := []string{"build", "-trimpath", "-buildvcs=true", "-o", target, "./" + p.Package}
	env := append(slices.Clip(t.Env), "CGO_ENABLED=0", "GOOS="+pl.GOOS, "GOARCH="+pl.GOARCH)
	res, err := proc.Run(ctx, proc.Cmd{Path: t.Go, Args: args, Env: env, Dir: clone, Limit: goBuildLimit})
	if err == nil && res.Exit != 0 {
		err = fmt.Errorf("exited %d: %s", res.Exit, strings.TrimSpace(string(res.Stderr)))
	}
	if err != nil {
		return File{}, nil, failure.New(failure.BuildFailed, map[string]any{"file": name, "args": args, "error": err.Error()},
			"go build of %s for %s/%s failed: %v", p.Package, pl.GOOS, pl.GOARCH, err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return File{}, nil, failure.IO("reading", target, err)
	}
	return fileOf(name, data), data, nil
}

func fileOf(name string, data []byte) File {
	h := sha256.Sum256(data)
	return File{Name: name, Size: int64(len(data)), SHA256: hex.EncodeToString(h[:])}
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

// version starts this machine's root and installer of the release with
// --version and returns the version both carry: each must start, name
// itself, the commit and a clean tree.
func version(ctx context.Context, t Tools, in Input, out string) (string, error) {
	if !slices.Contains(release.Platforms, release.Platform{GOOS: in.GOOS, GOARCH: in.GOARCH}) {
		return "", failure.New(failure.BuildFailed, map[string]string{"system": in.GOOS + "/" + in.GOARCH},
			"this machine (%s/%s) is not a system of the release: its programs cannot be started to read the release's version", in.GOOS, in.GOARCH)
	}
	type said struct {
		program, version, commit string
		modified                 *bool
	}
	ask := func(p release.Program, decode func([]byte) (said, error)) (said, error) {
		name := release.FileName(p.Name, in.GOOS, in.GOARCH)
		res, err := proc.Run(ctx, proc.Cmd{Path: filepath.Join(out, name), Args: []string{"--version"}, Env: t.Env, Dir: out, Limit: versionLimit})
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
		case s.program != p.Name || s.commit != in.Commit || s.modified == nil || *s.modified || s.version == "":
			return said{}, unexpected(name, "--version names program %q, version %q, commit %q, modified %v; want %s, a version, %s, false",
				s.program, s.version, s.commit, s.modified, p.Name, in.Commit)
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
	if r.version != i.version {
		return "", failure.New(failure.BuildFailed, map[string]string{release.RootName: r.version, release.InstallerName: i.version},
			"the root carries version %s and the installer %s: a release has one version", r.version, i.version)
	}
	return r.version, nil
}
