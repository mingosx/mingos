// Package release judges a release's files against the release format
// (install/contract): exactly the files of a release, each the one its
// SHA256SUMS names — in a release directory before it is uploaded, and on
// GitHub as the server reports them. It is what ties the files built, the
// files shown and the files made public into one batch of bytes.
package release

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mingosx/mingos/install/contract"
	"github.com/mingosx/mingos/tools/mingos-release/internal/failure"
	"github.com/mingosx/mingos/tools/mingos-release/internal/github"
)

// File is one file of a release.
type File struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Dir is a release directory read and judged.
type Dir struct {
	Path  string
	Files []File // every file, sorted by name
	Sums  Sums
}

// Sums is SHA256SUMS: its lines, and the fingerprint of its own bytes.
type Sums struct {
	Lines map[string]string // name → lower-case hex
	Self  string
}

// ParseSums reads the bytes of a release's SHA256SUMS.
func ParseSums(data []byte) (Sums, error) {
	lines, err := contract.ParseSums(data)
	return Sums{Lines: lines, Self: Fingerprint(data)}, err
}

// Fingerprint is the lower-case hex SHA-256 of data.
func Fingerprint(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// want is the fingerprint SHA256SUMS gives the file name: its line, or for
// SHA256SUMS itself its own bytes'.
func (s Sums) want(name string) (string, bool) {
	if name == contract.SumsName {
		return s.Self, true
	}
	v, ok := s.Lines[name]
	return v, ok
}

// Read reads the release directory at path: it must hold exactly the
// release's files, SHA256SUMS naming each of the others with the
// fingerprint of its bytes, FORMAT one number. Anything else is
// release_damaged, every problem listed.
func Read(path string) (Dir, error) {
	d := Dir{Path: path}
	var problems []string
	entries, err := os.ReadDir(path)
	if err != nil {
		return Dir{}, damaged(path, []string{fmt.Sprintf("it cannot be read: %v", err)})
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	problems = append(problems, nameProblems(names)...)
	data := map[string][]byte{}
	for _, n := range contract.Files() {
		b, err := os.ReadFile(filepath.Join(path, n))
		if err != nil {
			continue // named above as missing, or not a file
		}
		data[n] = b
		d.Files = append(d.Files, File{Name: n, Size: int64(len(b)), SHA256: Fingerprint(b)})
	}
	if b, ok := data[contract.SumsName]; ok {
		if d.Sums, err = ParseSums(b); err != nil {
			problems = append(problems, err.Error())
		}
		for n := range d.Sums.Lines {
			if n == contract.SumsName || !slices.Contains(contract.Files(), n) {
				problems = append(problems, contract.SumsName+" names "+n+", not another file of a release")
			}
		}
		for _, f := range d.Files {
			if want, ok := d.Sums.want(f.Name); !ok {
				problems = append(problems, contract.SumsName+" has no line for "+f.Name)
			} else if want != f.SHA256 {
				problems = append(problems, fmt.Sprintf("%s has the SHA-256 %s; %s says %s", f.Name, f.SHA256, contract.SumsName, want))
			}
		}
	}
	if b, ok := data[contract.FormatName]; ok {
		if _, err := contract.ParseFormat(b); err != nil {
			problems = append(problems, err.Error())
		}
	}
	if len(problems) > 0 {
		return Dir{}, damaged(path, problems)
	}
	return d, nil
}

// nameProblems says how names differ from the files of a release.
func nameProblems(names []string) []string {
	var problems []string
	for _, n := range contract.Files() {
		if c := countOf(names, n); c == 0 {
			problems = append(problems, n+" is missing")
		} else if c > 1 {
			problems = append(problems, n+" is there twice")
		}
	}
	for _, n := range names {
		if !slices.Contains(contract.Files(), n) {
			problems = append(problems, n+" is not a file of a release")
		}
	}
	return problems
}

func countOf(names []string, n string) int {
	c := 0
	for _, x := range names {
		if x == n {
			c++
		}
	}
	return c
}

func damaged(path string, problems []string) error {
	return failure.New(failure.ReleaseDamaged, map[string]any{"dir": path, "problems": problems},
		"%s is not a release directory SHA256SUMS vouches for: %d problems", path, len(problems))
}

// Differences says how the assets of a release on GitHub differ from the
// release sums names: exactly the release's files, each uploaded whole,
// its server fingerprint the one sums gives it. None when they hold
// exactly the release.
func Differences(assets []github.Asset, sums Sums) []string {
	var names []string
	for _, a := range assets {
		names = append(names, a.Name)
	}
	diff := nameProblems(names)
	for _, a := range assets {
		want, ok := sums.want(a.Name)
		switch {
		case !ok:
		case a.State != "uploaded":
			diff = append(diff, fmt.Sprintf("%s is not uploaded whole (state %q)", a.Name, a.State))
		case a.SHA256() == "":
			diff = append(diff, a.Name+" has no server fingerprint")
		case a.SHA256() != want:
			diff = append(diff, fmt.Sprintf("%s has the server fingerprint %s; %s says %s", a.Name, a.SHA256(), contract.SumsName, want))
		}
	}
	return diff
}

// Listed is the files of assets as the tool lists them: name, size and the
// server's fingerprint, sorted by name.
func Listed(assets []github.Asset) []File {
	var out []File
	for _, a := range assets {
		out = append(out, File{Name: a.Name, Size: a.Size, SHA256: a.SHA256()})
	}
	slices.SortFunc(out, func(a, b File) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Asset is the asset of assets called name; nil when there is none.
func Asset(assets []github.Asset, name string) *github.Asset {
	for i := range assets {
		if assets[i].Name == name {
			return &assets[i]
		}
	}
	return nil
}
