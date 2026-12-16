// Package release takes the two programs out of a release directory and
// judges them without running them: complete (SHA256SUMS vouches for each)
// and as expected (each one's build information names the right main
// package, this platform, a commit, a clean tree, and both the same
// commit). It only reads.
//
// A release directory holds bare programs named <program>_<goos>_<goarch>
// (.exe on Windows) and SHA256SUMS in the format of `shasum -a 256`. It may
// hold builds for other platforms and other files besides; only this
// platform's two programs and their lines count.
package release

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mingosx/mingos/install/contract"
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
	Name   string // its file name in the release directory
	Data   []byte
	SHA256 string // lower-case hex
}

// Release is a release directory taken and judged.
type Release struct {
	Dir             string
	Commit          string // the commit both programs were built from
	Root, Installer File
}

// Take reads SHA256SUMS to its end and this platform's two programs, and
// judges them. Failures come back as *program.Error: no_source when dir is
// not a directory, release_damaged and release_unexpected as the package
// documentation says, io_failed when a file cannot be read.
func Take(dir string, want Want) (Release, error) {
	sums, err := readSums(dir)
	if err != nil {
		return Release{}, err
	}
	r := Release{Dir: dir}
	if r.Root, err = take(dir, want, want.Root, sums); err != nil {
		return Release{}, err
	}
	if r.Installer, err = take(dir, want, want.Installer, sums); err != nil {
		return Release{}, err
	}
	rootCommit, err := judgeBuild(dir, r.Root, want, want.Root)
	if err != nil {
		return Release{}, err
	}
	installerCommit, err := judgeBuild(dir, r.Installer, want, want.Installer)
	if err != nil {
		return Release{}, err
	}
	if rootCommit != installerCommit {
		return Release{}, unexpected(dir, "the two programs were built from different commits: %s from %s, %s from %s",
			r.Root.Name, rootCommit, r.Installer.Name, installerCommit)
	}
	r.Commit = rootCommit
	return r, nil
}

// readSums reads SHA256SUMS in the release format's way (contract.ParseSums):
// every line must have its form.
func readSums(dir string) (map[string]string, error) {
	p := filepath.Join(dir, SumsName)
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, sumsUnread(dir, p, err)
	}
	sums, err := contract.ParseSums(data)
	if err != nil {
		return nil, damaged(dir, "%v", err)
	}
	return sums, nil
}

// sumsUnread explains why SHA256SUMS could not be read: the directory is
// not there, or it is there without SHA256SUMS, or reading failed.
func sumsUnread(dir, p string, err error) error {
	info, serr := os.Stat(dir)
	switch {
	case errors.Is(serr, fs.ErrNotExist):
		return program.Fail(program.CodeNoSource, map[string]string{"source": dir}, "the release directory %s is not there", dir)
	case serr != nil:
		return program.IOFailed("looking at", dir, serr)
	case !info.IsDir():
		return program.Fail(program.CodeNoSource, map[string]string{"source": dir}, "the release directory %s is not a directory", dir)
	case errors.Is(err, fs.ErrNotExist):
		return damaged(dir, "the release directory has no %s", SumsName)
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
	line, listed := sums[name]
	switch {
	case errors.Is(err, fs.ErrNotExist) && !listed:
		return File{}, unexpected(dir, "the release holds no %s for %s/%s (%s)", prog.Name, want.GOOS, want.GOARCH, name)
	case errors.Is(err, fs.ErrNotExist):
		return File{}, damaged(dir, "%s lists %s, which is not there", SumsName, name)
	case err != nil:
		return File{}, program.IOFailed("reading", p, err)
	case !listed:
		return File{}, damaged(dir, "%s has no line for %s", SumsName, name)
	}
	h := sha256.Sum256(data)
	f := File{Name: name, Data: data, SHA256: hex.EncodeToString(h[:])}
	if f.SHA256 != line {
		return File{}, damaged(dir, "%s has the SHA-256 %s; %s says %s", name, f.SHA256, SumsName, line)
	}
	return f, nil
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
