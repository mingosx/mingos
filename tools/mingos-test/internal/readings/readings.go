// Package readings reads the commit and the content fingerprint of the
// module a run tests, or of the copy a verdict tests. It only reads: no git command it runs writes the
// index or anything else in the repository.
package readings

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Readings are the commit and the fingerprint; a reading that could not be
// taken is nil, with the reason in Unavailable.
type Readings struct {
	Commit      *string           `json:"commit"`
	Fingerprint *string           `json:"fingerprint"`
	Unavailable map[string]string `json:"unavailable,omitempty"`
}

// gitLimit bounds every git command.
const gitLimit = 30 * time.Second

// Git runs read-only git commands in a module.
type Git struct {
	Path string   // absolute path of git; empty when there is none
	Env  []string // environment of git
	Dir  string   // module root
}

// Read takes both readings. The fingerprint hashes every file git tracks
// under the module root as it is in the working tree now (path and
// content), so editing a tracked file moves it and an untracked file does
// not.
func Read(ctx context.Context, g Git) Readings {
	r := Readings{Unavailable: map[string]string{}}
	if g.Path == "" {
		r.Unavailable["commit"] = "git is not on PATH"
		r.Unavailable["fingerprint"] = "git is not on PATH"
		return r
	}
	if out, err := g.output(ctx, "rev-parse", "--verify", "HEAD"); err != nil {
		r.Unavailable["commit"] = err.Error()
	} else {
		c := strings.TrimSpace(string(out))
		r.Commit = &c
	}
	if fp, err := fingerprint(ctx, g); err != nil {
		r.Unavailable["fingerprint"] = err.Error()
	} else {
		r.Fingerprint = &fp
	}
	return r
}

// Committed takes the readings of a verdict: the commit is the one named,
// and the fingerprint is taken in g, the copy of that commit — so it
// follows the commit's content, whatever the working tree it was named in
// holds.
func Committed(ctx context.Context, g Git, commit string) Readings {
	r := Readings{Commit: &commit, Unavailable: map[string]string{}}
	if fp, err := fingerprint(ctx, g); err != nil {
		r.Unavailable["fingerprint"] = err.Error()
	} else {
		r.Fingerprint = &fp
	}
	return r
}

func (g Git) output(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, gitLimit)
	defer cancel()
	// --no-optional-locks: never refresh the index (a plain status would),
	// so a run never contends with the person's own git commands.
	cmd := exec.CommandContext(ctx, g.Path, append([]string{"--no-optional-locks"}, args...)...)
	cmd.Dir, cmd.Env = g.Dir, g.Env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

func fingerprint(ctx context.Context, g Git) (string, error) {
	out, err := g.output(ctx, "ls-files", "-z")
	if err != nil {
		return "", err
	}
	files := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
	slices.Sort(files)
	h := sha256.New()
	for _, f := range files {
		if f == "" {
			continue
		}
		sum, err := fileSum(filepath.Join(g.Dir, filepath.FromSlash(f)))
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s\x00%s\n", f, sum)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// fileSum hashes one tracked path as it is now: a file by its content, a
// symbolic link by its target, a directory (a submodule) and a deleted file
// by what they are.
func fileSum(path string) (string, error) {
	fi, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "deleted", nil
	case err != nil:
		return "", err
	case fi.Mode()&fs.ModeSymlink != 0:
		target, err := os.Readlink(path)
		return "link:" + target, err
	case fi.IsDir():
		return "dir", nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
