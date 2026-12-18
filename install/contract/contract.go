// Package contract is the release format the installer reads and the
// release tool (tools/mingos-release) writes: which programs a release
// holds, for which systems, how their files are named, SHA256SUMS, how a
// release is tagged, where the development machine keeps its release
// directory, and what the installer says about itself on --version. Both
// sides use this one definition; neither spells any of it out again.
//
// A release directory holds, for each system of Platforms, the programs
// of Programs as bare files named FileName(program, goos, goarch); FORMAT,
// the release format's version (FormatName); and SHA256SUMS in the format
// of `shasum -a 256` naming each of the others by its bare file name. A
// reader reads FORMAT first and refuses a release whose version it does
// not know; it may meet more files than these, and takes the ones it needs
// and their lines.
package contract

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The two programs' names: the "program" of their identities and the start
// of their file names in a release.
const (
	RootName      = "mingos"
	InstallerName = "mingos-install"
)

// Program is one program of a release: its name and its main package,
// relative to the module root.
type Program struct {
	Name    string
	Package string
}

// The two programs of every release.
var (
	Root      = Program{Name: RootName, Package: "root/cmd/mingos"}
	Installer = Program{Name: InstallerName, Package: "install/cmd/mingos-install"}
)

// Programs are the programs every release holds, the root first.
var Programs = []Program{Root, Installer}

// Platform is one system a release holds programs for.
type Platform struct{ GOOS, GOARCH string }

// Platforms are the systems every release holds programs for. No Intel Mac:
// the customers' Macs are Apple silicon.
var Platforms = []Platform{
	{GOOS: "darwin", GOARCH: "arm64"},
	{GOOS: "linux", GOARCH: "amd64"},
	{GOOS: "linux", GOARCH: "arm64"},
	{GOOS: "windows", GOARCH: "amd64"},
}

// FileName is the file name of program built for goos and goarch in a
// release: <program>_<goos>_<goarch>, with .exe on Windows.
func FileName(program, goos, goarch string) string {
	name := program + "_" + goos + "_" + goarch
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

// SumsName is the file of the fingerprints.
const SumsName = "SHA256SUMS"

// Files are the names of every file of a release: each program for each
// platform, FORMAT and SHA256SUMS; sorted.
func Files() []string {
	names := []string{FormatName, SumsName}
	for _, pl := range Platforms {
		for _, p := range Programs {
			names = append(names, FileName(p.Name, pl.GOOS, pl.GOARCH))
		}
	}
	slices.Sort(names)
	return names
}

// ParseSums reads SHA256SUMS: one "<hex> <mode><name>" line per file, the
// mode a space (text) or * (binary), blank lines skipped. Every other line
// is an error, and so is a name given twice. The fingerprints come back in
// lower case, by name.
func ParseSums(data []byte) (map[string]string, error) {
	sums := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if line == "" {
			continue
		}
		sum, rest, ok := strings.Cut(line, " ")
		if !ok || len(sum) != sha256.Size*2 || len(rest) < 2 || (rest[0] != ' ' && rest[0] != '*') {
			return nil, fmt.Errorf("%s line %d is not \"<sha256> <name>\": %q", SumsName, n, line)
		}
		if _, err := hex.DecodeString(sum); err != nil {
			return nil, fmt.Errorf("%s line %d: %q is not a hex SHA-256", SumsName, n, sum)
		}
		name := rest[1:]
		if _, twice := sums[name]; twice {
			return nil, fmt.Errorf("%s names %s twice", SumsName, name)
		}
		sums[name] = strings.ToLower(sum)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s: %v", SumsName, err)
	}
	return sums, nil
}

// FormatSums writes SHA256SUMS for sums (bare file name → lower-case hex):
// "<hex>  <name>\n" per file, sorted by name — what `shasum -a 256 -c` and
// `sha256sum -c` read in the release directory. A name that is not bare,
// or a fingerprint that is not a SHA-256, is a bug of the writer.
func FormatSums(sums map[string]string) []byte {
	names := make([]string, 0, len(sums))
	for n := range sums {
		names = append(names, n)
	}
	slices.Sort(names)
	var b bytes.Buffer
	for _, n := range names {
		sum := sums[n]
		if n == "" || filepath.Base(n) != n || strings.ContainsAny(n, "/\\\n") {
			panic(fmt.Sprintf("contract: %q is not a bare file name", n))
		}
		if _, err := hex.DecodeString(sum); err != nil || len(sum) != sha256.Size*2 || strings.ToLower(sum) != sum {
			panic(fmt.Sprintf("contract: %q is not a lower-case hex SHA-256", sum))
		}
		fmt.Fprintf(&b, "%s  %s\n", sum, n)
	}
	return b.Bytes()
}

// Tag is the tag of the release of version: v<version>.
func Tag(version string) string { return "v" + version }

// releaseVersion is the version a release carries: three numbers, no
// leading zero, no suffix (no -beta: the version stays below 1.0.0
// instead).
var releaseVersion = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// IsReleaseVersion says whether version may be a release's.
func IsReleaseVersion(version string) bool { return releaseVersion.MatchString(version) }

// IsReleaseTag says whether tag is the tag of a release's version.
func IsReleaseTag(tag string) bool {
	v, ok := strings.CutPrefix(tag, "v")
	return ok && IsReleaseVersion(v)
}

// FixedDir is where the development machine keeps its release directory,
// as path elements below the cache base directory (shared/basedir.Cache):
// the release tool's build writes it when given no other directory, and
// the install records of the development machine name it as their source.
func FixedDir() []string { return []string{"mingos", "release"} }

// FixedReleaseDir is the fixed release directory below the cache base
// directory cache.
func FixedReleaseDir(cache string) string {
	return filepath.Join(append([]string{cache}, FixedDir()...)...)
}

// Identity is what the installer says about itself on `mingos-install
// --version`: one JSON object on stdout. Every other output of the
// installer carries the same fields.
type Identity struct {
	Program  string `json:"program"` // always InstallerName
	Version  string `json:"version"`
	Commit   string `json:"commit"`   // the commit it was built from; "" when the build recorded none
	Modified *bool  `json:"modified"` // that tree had uncommitted changes; nil when the build recorded nothing about it
}

// DecodeIdentity reads an installer's --version output: one JSON object.
// Fields a later installer adds are ignored.
func DecodeIdentity(data []byte) (Identity, error) {
	var id *Identity
	if err := json.Unmarshal(data, &id); err != nil {
		return Identity{}, err
	}
	if id == nil {
		return Identity{}, errors.New("contract: the identity is null, not a JSON object")
	}
	return *id, nil
}

// FormatName is the file that carries the release format's version: one
// number, the lowest reader version that can read the release, and a
// newline. It is listed in SHA256SUMS like every other file of a release.
const FormatName = "FORMAT"

// FormatVersion is the release format this code writes and reads.
const FormatVersion = 1

// FormatFile is the content of FORMAT for this code's release format.
func FormatFile() []byte { return []byte(strconv.Itoa(FormatVersion) + "\n") }

// ParseFormat reads the content of FORMAT: one decimal number, at least 1,
// without a leading zero, then at most one newline. Anything else — no
// number, spaces, a carriage return, a second line — is no format at all.
func ParseFormat(data []byte) (int, error) {
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" || text[0] == '0' || strings.ContainsFunc(text, func(r rune) bool { return r < '0' || r > '9' }) {
		return 0, fmt.Errorf("%s is not one number of at least 1 followed by a newline: %q", FormatName, data)
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		return 0, fmt.Errorf("%s holds %q: %v", FormatName, text, err)
	}
	return n, nil
}
