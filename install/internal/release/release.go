// Package release is the release format, as .github/build.sh writes it, and
// takes mingos's programs out of a release directory and judges them there,
// before anything is installed. Take reads them into memory without running
// them: of a format this installer reads (FORMAT, read before anything
// else), complete (SHA256SUMS vouches for FORMAT and for each program) and
// as expected (each one's build information names the right main package,
// this platform, a commit, a clean tree, and all the same commit). Starts
// then runs the root once; the release's installer needs no trial: README's
// lines are running it.
//
// A release directory holds, for each system mingos is released for, the
// programs as bare files named <program>_<goos>_<goarch> (.exe on Windows);
// FORMAT, the release format's version; and SHA256SUMS in the format of
// `shasum -a 256`, naming each of the others by its bare file name. It may
// hold other files besides; only FORMAT, this platform's programs and their
// lines count.
package release

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
)

// File is one program taken out of the release.
type File struct {
	Name string // its file name in the release directory
	Data []byte
}

// Release is a release directory taken and judged.
type Release struct {
	Dir    string
	Commit string          // the commit every program was built from
	Files  map[string]File // by the program's name
}

// Take reads FORMAT, then SHA256SUMS to its end and this platform's build of
// each of programs out of the release directory dir, and judges them.
// Failures come back as *program.Error: no_source when dir is not a
// directory, release_too_new when FORMAT names a version newer than this
// installer reads (checked before anything else of the release is read),
// release_damaged and release_unexpected as the package documentation says,
// io_failed when a file cannot be read.
func Take(dir string, programs []layout.Program) (Release, error) {
	format, err := readFormat(dir)
	if err != nil {
		return Release{}, err
	}
	sums, err := readSums(dir)
	if err != nil {
		return Release{}, err
	}
	if err := vouched(dir, sums, FormatName, format); err != nil {
		return Release{}, err
	}
	r := Release{Dir: dir, Files: map[string]File{}}
	for _, p := range programs {
		if r.Files[p.Name], err = take(dir, p.Name, sums); err != nil {
			return Release{}, err
		}
	}
	var infos []*debug.BuildInfo
	for _, p := range programs {
		info, err := buildinfo.Read(bytes.NewReader(r.Files[p.Name].Data))
		if err != nil {
			return Release{}, unexpected(dir, "%s carries no Go build information: %v", r.Files[p.Name].Name, err)
		}
		infos = append(infos, info)
	}
	if r.Commit, err = judge(dir, programs, infos); err != nil {
		return Release{}, err
	}
	return r, nil
}

// judge holds what go build recorded about each of the programs to what is
// expected of it, and returns the one commit they were built from.
func judge(dir string, programs []layout.Program, infos []*debug.BuildInfo) (commit string, err error) {
	for i, p := range programs {
		name, settings := fileName(p.Name), map[string]string{}
		for _, s := range infos[i].Settings {
			settings[s.Key] = s.Value
		}
		revision := settings["vcs.revision"]
		switch {
		case infos[i].Path != p.Package:
			return "", unexpected(dir, "%s is a build of %s, not of %s", name, infos[i].Path, p.Package)
		case settings["GOOS"] != runtime.GOOS || settings["GOARCH"] != runtime.GOARCH:
			return "", unexpected(dir, "%s is built for %s/%s, not for %s/%s", name, settings["GOOS"], settings["GOARCH"], runtime.GOOS, runtime.GOARCH)
		case revision == "":
			return "", unexpected(dir, "%s records no commit: build it with -buildvcs=true in a git checkout", name)
		case settings["vcs.modified"] != "false":
			return "", unexpected(dir, "%s is not recorded as built from a clean tree (vcs.modified %q)", name, settings["vcs.modified"])
		case i > 0 && revision != commit:
			return "", unexpected(dir, "the programs were built from different commits: %s from %s, %s from %s", fileName(programs[0].Name), commit, name, revision)
		}
		commit = revision
	}
	return commit, nil
}

// Starts runs the release's root where it lies, as `mingos --version` with
// env, and fails with release_wont_start unless it ends by itself with 0
// within limit; what it prints is not looked at. At the limit it is killed
// and waited for. A root without any execute bit, as downloaded, is given
// them; when that fails, running it says so.
func (r Release) Starts(env []string, limit time.Duration) error {
	path := filepath.Join(r.Dir, r.Files[layout.RootName].Name)
	if info, err := os.Stat(path); err == nil && info.Mode()&0o111 == 0 {
		_ = os.Chmod(path, info.Mode()|0o111)
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	cmd.Env = env
	err := cmd.Run()
	if err == nil {
		return nil
	}
	why := err.Error()
	if ctx.Err() != nil {
		why = "no end within " + limit.String()
	}
	return program.Fail(program.CodeReleaseWontStart, map[string]string{"program": layout.RootName, "path": path},
		"the release's %s does not start: its --version: %s", layout.RootName, why)
}

// readFormat reads FORMAT and holds its version to the one this installer
// reads; it returns FORMAT's bytes, which SHA256SUMS must vouch for.
func readFormat(dir string) ([]byte, error) {
	p := filepath.Join(dir, FormatName)
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, unread(dir, p, FormatName, err)
	}
	v, err := parseFormat(data)
	switch {
	case err != nil:
		return nil, damaged(dir, "%v", err)
	case v > FormatVersion:
		return nil, program.Fail(program.CodeReleaseTooNew, map[string]any{"source": dir, "format": v, "supported": FormatVersion},
			"the release's %s says it needs a reader of version %d; this installer reads version %d", FormatName, v, FormatVersion)
	}
	return data, nil
}

// readSums reads SHA256SUMS; every line must have its form.
func readSums(dir string) (map[string]string, error) {
	p := filepath.Join(dir, SumsName)
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, unread(dir, p, SumsName, err)
	}
	sums, err := parseSums(data)
	if err != nil {
		return nil, damaged(dir, "%v", err)
	}
	return sums, nil
}

// vouched holds data, the content of the release's file name, to its line
// of SHA256SUMS.
func vouched(dir string, sums map[string]string, name string, data []byte) error {
	line, listed := sums[name]
	if !listed {
		return damaged(dir, "%s has no line for %s", SumsName, name)
	}
	h := sha256.Sum256(data)
	if sum := hex.EncodeToString(h[:]); sum != line {
		return damaged(dir, "%s has the SHA-256 %s; %s says %s", name, sum, SumsName, line)
	}
	return nil
}

// unread explains why the release's file name, at p, could not be read:
// the directory is not there, or it is there without the file, or reading
// failed.
func unread(dir, p, name string, err error) error {
	info, serr := os.Stat(dir)
	switch {
	case errors.Is(serr, fs.ErrNotExist):
		return program.Fail(program.CodeNoSource, map[string]string{"source": dir}, "the release directory %s is not there", dir)
	case serr != nil:
		return program.IOFailed("looking at", dir, serr)
	case !info.IsDir():
		return program.Fail(program.CodeNoSource, map[string]string{"source": dir}, "the release directory %s is not a directory", dir)
	case errors.Is(err, fs.ErrNotExist):
		return damaged(dir, "the release directory has no %s", name)
	}
	return program.IOFailed("reading", p, err)
}

// take reads one program and checks its line. A program with neither file
// nor line is not in this release; one without the other, or whose bytes
// do not give its line's fingerprint, is damaged.
func take(dir, prog string, sums map[string]string) (File, error) {
	name := fileName(prog)
	p := filepath.Join(dir, name)
	data, err := os.ReadFile(p)
	_, listed := sums[name]
	switch {
	case errors.Is(err, fs.ErrNotExist) && !listed:
		return File{}, unexpected(dir, "the release holds no %s for %s/%s (%s)", prog, runtime.GOOS, runtime.GOARCH, name)
	case errors.Is(err, fs.ErrNotExist):
		return File{}, damaged(dir, "%s lists %s, which is not there", SumsName, name)
	case err != nil:
		return File{}, program.IOFailed("reading", p, err)
	}
	return File{Name: name, Data: data}, vouched(dir, sums, name, data)
}

func damaged(dir, format string, args ...any) error {
	return program.Fail(program.CodeReleaseDamaged, details(dir), format, args...)
}

func unexpected(dir, format string, args ...any) error {
	return program.Fail(program.CodeReleaseUnexpected, details(dir), format, args...)
}

func details(dir string) any { return map[string]string{"source": dir} }
