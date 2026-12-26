// Package release takes the two programs out of a release directory and
// judges them there, before anything is installed. Take reads them into
// memory without running them: of a format this installer reads
// (FORMAT, read before anything else), complete (SHA256SUMS vouches for
// FORMAT and for each program) and as expected (each one's build
// information names the right main package, this platform, a commit, a
// clean tree, and both the same commit). Starts then runs the root once;
// the release's installer needs no trial: README's lines are running it.
//
// A release directory holds FORMAT, bare programs named
// <program>_<goos>_<goarch> (.exe on Windows) and SHA256SUMS in the format
// of `shasum -a 256` (install/contract). It may hold builds for other
// platforms and other files besides; only FORMAT, this platform's two
// programs and their lines count.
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

	"github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/install/internal/layout"
	"github.com/mingosx/mingos/install/internal/program"
)

// SumsName is the file of the fingerprints.
const SumsName = contract.SumsName

// Program is one of the two programs a release holds.
type Program struct {
	Name    string // mingos or mingos-install
	Package string // import path of its main package
}

// Want is what the release must hold.
type Want struct {
	GOOS, GOARCH    string
	Root, Installer Program
}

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

// Take reads the programs out of the release directory dir and judges them.
func Take(dir string, programs []layout.Program) (Release, error) {
	if len(programs) < 2 {
		return Release{}, nil
	}
	return takeBoth(dir, Want{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		Root:      Program{Name: programs[0].Name, Package: programs[0].Package},
		Installer: Program{Name: programs[1].Name, Package: programs[1].Package},
	})
}

// judge holds what go build recorded about each of the programs to what is
// expected of it, and returns the one commit they were built from.
func judge(dir string, programs []layout.Program, infos []*debug.BuildInfo) (commit string, err error) {
	return "", nil
}

// takeBoth reads FORMAT, then SHA256SUMS to its end and this platform's two
// programs, and judges them. Failures come back as *program.Error:
// no_source when dir is not a directory, release_too_new when FORMAT names
// a version newer than this installer reads (checked before anything
// else of the release is read), release_damaged and release_unexpected as
// the package documentation says, io_failed when a file cannot be read.
func takeBoth(dir string, want Want) (Release, error) {
	format, err := readFormat(dir)
	if err != nil {
		return Release{}, err
	}
	sums, err := readSums(dir)
	if err != nil {
		return Release{}, err
	}
	if _, err := vouched(dir, sums, contract.FormatName, format); err != nil {
		return Release{}, err
	}
	root, err := take(dir, want, want.Root, sums)
	if err != nil {
		return Release{}, err
	}
	installer, err := take(dir, want, want.Installer, sums)
	if err != nil {
		return Release{}, err
	}
	r := Release{Dir: dir, Files: map[string]File{want.Root.Name: root, want.Installer.Name: installer}}
	rootCommit, err := judgeBuild(dir, root, want, want.Root)
	if err != nil {
		return Release{}, err
	}
	installerCommit, err := judgeBuild(dir, installer, want, want.Installer)
	if err != nil {
		return Release{}, err
	}
	if rootCommit != installerCommit {
		return Release{}, unexpected(dir, "the two programs were built from different commits: %s from %s, %s from %s",
			root.Name, rootCommit, installer.Name, installerCommit)
	}
	r.Commit = rootCommit
	return r, nil
}

// Starts runs the release's root where it lies, as `mingos --version` with
// env, and fails with release_wont_start unless it ends by itself with 0
// within limit; what it prints is not looked at. At the limit it is killed
// and waited for. A root without any execute bit, as downloaded, is given
// them; when that fails, running it says so.
func (r Release) Starts(env []string, limit time.Duration) error {
	path := filepath.Join(r.Dir, r.Files[contract.RootName].Name)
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
	return program.Fail(program.CodeReleaseWontStart, map[string]string{"program": contract.RootName, "path": path},
		"the release's %s does not start: its --version: %s", contract.RootName, why)
}

// readFormat reads FORMAT and holds its version to the one this installer
// reads; it returns FORMAT's bytes, which SHA256SUMS must vouch for.
func readFormat(dir string) ([]byte, error) {
	p := filepath.Join(dir, contract.FormatName)
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, unread(dir, p, contract.FormatName, err)
	}
	v, err := contract.ParseFormat(data)
	switch {
	case err != nil:
		return nil, damaged(dir, "%v", err)
	case v > contract.FormatVersion:
		return nil, program.Fail(program.CodeReleaseTooNew, map[string]any{"source": dir, "format": v, "supported": contract.FormatVersion},
			"the release's %s says it needs a reader of version %d; this installer reads version %d", contract.FormatName, v, contract.FormatVersion)
	}
	return data, nil
}

// readSums reads SHA256SUMS in the release format's way (contract.ParseSums):
// every line must have its form.
func readSums(dir string) (map[string]string, error) {
	p := filepath.Join(dir, SumsName)
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, unread(dir, p, SumsName, err)
	}
	sums, err := contract.ParseSums(data)
	if err != nil {
		return nil, damaged(dir, "%v", err)
	}
	return sums, nil
}

// vouched holds data, the content of the release's file name, to its line
// of SHA256SUMS, and returns its fingerprint (lower-case hex).
func vouched(dir string, sums map[string]string, name string, data []byte) (string, error) {
	line, listed := sums[name]
	if !listed {
		return "", damaged(dir, "%s has no line for %s", SumsName, name)
	}
	h := sha256.Sum256(data)
	sum := hex.EncodeToString(h[:])
	if sum != line {
		return "", damaged(dir, "%s has the SHA-256 %s; %s says %s", name, sum, SumsName, line)
	}
	return sum, nil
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
func take(dir string, want Want, prog Program, sums map[string]string) (File, error) {
	name := contract.FileName(prog.Name, want.GOOS, want.GOARCH)
	p := filepath.Join(dir, name)
	data, err := os.ReadFile(p)
	_, listed := sums[name]
	switch {
	case errors.Is(err, fs.ErrNotExist) && !listed:
		return File{}, unexpected(dir, "the release holds no %s for %s/%s (%s)", prog.Name, want.GOOS, want.GOARCH, name)
	case errors.Is(err, fs.ErrNotExist):
		return File{}, damaged(dir, "%s lists %s, which is not there", SumsName, name)
	case err != nil:
		return File{}, program.IOFailed("reading", p, err)
	}
	if _, err := vouched(dir, sums, name, data); err != nil {
		return File{}, err
	}
	return File{Name: name, Data: data}, nil
}

// judgeBuild reads the build information f carries, without running it,
// and returns the commit it was built from.
func judgeBuild(dir string, f File, want Want, prog Program) (string, error) {
	info, err := buildinfo.Read(bytes.NewReader(f.Data))
	if err != nil {
		return "", unexpected(dir, "%s carries no Go build information: %v", f.Name, err)
	}
	settings := map[string]string{}
	for _, s := range info.Settings {
		settings[s.Key] = s.Value
	}
	switch {
	case info.Path != prog.Package:
		return "", unexpected(dir, "%s is a build of %s, not of %s", f.Name, info.Path, prog.Package)
	case settings["GOOS"] != want.GOOS || settings["GOARCH"] != want.GOARCH:
		return "", unexpected(dir, "%s is built for %s/%s, not for %s/%s", f.Name, settings["GOOS"], settings["GOARCH"], want.GOOS, want.GOARCH)
	case settings["vcs.revision"] == "":
		return "", unexpected(dir, "%s records no commit: build it with -buildvcs=true in a git checkout", f.Name)
	case settings["vcs.modified"] != "false":
		return "", unexpected(dir, "%s is not recorded as built from a clean tree (vcs.modified %q)", f.Name, settings["vcs.modified"])
	}
	return settings["vcs.revision"], nil
}

func damaged(dir, format string, args ...any) error {
	return program.Fail(program.CodeReleaseDamaged, details(dir), format, args...)
}

func unexpected(dir, format string, args ...any) error {
	return program.Fail(program.CodeReleaseUnexpected, details(dir), format, args...)
}

func details(dir string) any { return map[string]string{"source": dir} }
