// Package contract is the root's contract with the components: what the root
// is known by, the format of the manifest each component has in the components directory, where that
// directory is, and the two variables the root sets when it starts a
// component. FORMAT.md beside this file describes the format in prose;
// components import this package instead of writing the format again.
package contract

import (
	"encoding/json/v2"
	"fmt"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/mingosx/mingos/shared/basedir"
)

// Name is the root's program name, the command a person types.
const Name = "mingos"

// Package is the import path of the root's main package, and what an installer
// knows the installed command by. The install line runs the newest release's
// installer over whatever command is there, however old. So the release that
// changes this path, and every one after it, must take both paths for the root's
// until no machine has a command of the old one: an installer that knows only the
// new path neither updates nor uninstalls those. A release in between that knows
// both is no help: a machine may never have run it.
const Package = "github.com/mingosx/mingos/root/cmd/mingos"

// FormatVersion is the manifest format version this code reads and writes.
const FormatVersion = 1

// Version is the version of the contract between the root and a component;
// the root hands it to every component it starts, in EnvVersion.
const Version = "1"

// Variables the root sets in a component's environment. A component takes
// both out of its own at start-up (Take), so that no process it starts
// inherits them.
const (
	EnvDepth   = "MINGOS_DISPATCH_DEPTH"
	EnvVersion = "MINGOS_CONTRACT_VERSION"
)

// Word is one word a component claims.
type Word struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Manifest is one component's manifest, <component>.json in the components
// directory.
type Manifest struct {
	MinReaderVersion int    `json:"min_reader_version"`
	Program          string `json:"program"`
	Words            []Word `json:"words"`
}

// Problem says why a manifest is not used.
type Problem string

const (
	ProblemUnreadable Problem = "unreadable" // the file cannot be read at all
	ProblemTooNew     Problem = "too_new"    // min_reader_version is above FormatVersion
	ProblemUnparsable Problem = "unparsable" // anything else that is not as FORMAT.md has it
)

// Error is a manifest that is not used, and why.
type Error struct {
	Problem Problem
	Detail  string
}

func (e *Error) Error() string { return string(e.Problem) + ": " + e.Detail }

func unparsable(format string, args ...any) *Error {
	return &Error{ProblemUnparsable, fmt.Sprintf(format, args...)}
}

// Decode judges one manifest, its version before the other fields: a newer
// format may have another shape. A field this version does not know is
// ignored, so that one can be added without shutting older readers out. A key
// held twice is refused, since readers differ in which copy they keep.
func Decode(data []byte) (Manifest, *Error) {
	type version struct { // the name an error gives
		Reader int `json:"min_reader_version"`
	}
	var v version
	err := json.Unmarshal(data, &v)
	switch {
	case err != nil:
		return Manifest{}, unparsable("%v", err)
	case v.Reader < 1:
		return Manifest{}, unparsable("min_reader_version is missing or below 1")
	case v.Reader > FormatVersion:
		return Manifest{}, &Error{ProblemTooNew, fmt.Sprintf("min_reader_version %d is above %d, the version this reader knows", v.Reader, FormatVersion)}
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, unparsable("%v", err)
	}
	return m, m.check()
}

// check judges what the types leave open. Whether the program starts is known
// only when the root starts it.
func (m Manifest) check() *Error {
	switch {
	case !filepath.IsAbs(m.Program):
		return unparsable("program %q is not an absolute path", m.Program)
	case runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(m.Program), ".exe"): // all that a child process takes as it is
		return unparsable("program %q does not end in .exe", m.Program)
	}
	seen := map[string]bool{}
	for _, w := range m.Words {
		switch {
		case !ValidName(w.Name):
			return unparsable("word %q is not a lower-case letter followed by lower-case letters and digits", w.Name)
		case seen[w.Name]:
			return unparsable("word %q is listed twice", w.Name)
		}
		seen[w.Name] = true
	}
	return nil
}

// ValidName reports whether s may be a word or a component name: a
// lower-case ASCII letter followed by lower-case ASCII letters and digits
// (^[a-z][a-z0-9]*$). Widening this set raises min_reader_version, so an
// older root sets the new manifests aside as too new instead of misreading
// them.
func ValidName(s string) bool {
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// ComponentsDir is where the manifests live, and the components' programs
// beside them.
func ComponentsDir(env basedir.Env) (string, error) {
	own, err := basedir.Mingos(env)
	if err != nil {
		return "", err
	}
	return filepath.Join(own, "bin"), nil
}

// Take reads the root's two variables from env: the depth, 0 when it is not
// there or no non-negative decimal number, which the root never writes; and
// returns env without them, in its original order. When a variable appears
// more than once, the first counts and every copy is removed.
func Take(env []string) (depth int, rest []string) {
	seen := false
	rest = make([]string, 0, len(env))
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		switch {
		case k == EnvDepth && !seen:
			seen = true
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				depth = n
			}
		case k == EnvVersion, k == EnvDepth: // the version, or a later copy
		default:
			rest = append(rest, kv)
		}
	}
	return depth, rest
}
