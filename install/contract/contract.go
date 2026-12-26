// Package contract is the release format the installer reads and
// .github/build.sh writes: how the files of a release are named, FORMAT,
// SHA256SUMS, and what the installer says about itself on --version.
//
// A release directory holds, for each system mingos is released for, the
// two programs as bare files named FileName(program, goos, goarch); FORMAT,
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

// FormatVersion is the release format this code reads.
const FormatVersion = 1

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
