package release

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"strconv"
	"strings"
)

// FormatName is the file that carries the release format's version: one
// number, the lowest reader version that can read the release, and a
// newline. It is listed in SHA256SUMS like every other file of a release.
const FormatName = "FORMAT"

// FormatVersion is the release format this code reads.
const FormatVersion = 1

// SumsName is the file of the fingerprints.
const SumsName = "SHA256SUMS"

// fileName is the file name of program built for this system in a release.
func fileName(program string) string {
	name := program + "_" + runtime.GOOS + "_" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// parseFormat reads the content of FORMAT: one decimal number, at least 1,
// without a leading zero, then at most one newline. Anything else — no
// number, spaces, a carriage return, a second line — is no format at all.
func parseFormat(data []byte) (int, error) {
	text := strings.TrimSuffix(string(data), "\n")
	n, err := strconv.Atoi(text)
	if err != nil || n < 1 || strconv.Itoa(n) != text {
		return 0, fmt.Errorf("%s is not one number of at least 1 followed by a newline: %q", FormatName, data)
	}
	return n, nil
}

// parseSums reads SHA256SUMS: one "<hex> <mode><name>" line per file, the
// mode a space (text) or * (binary), blank lines skipped. Every other line
// is an error, and so is a name given twice. The fingerprints come back in
// lower case, by name.
func parseSums(data []byte) (map[string]string, error) {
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
