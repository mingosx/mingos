// Package contract is the root's contract with the components: the format
// of the manifest each component puts into the components directory, where
// that directory is, and the two variables the root sets when it starts a
// component. FORMAT.md beside this file describes the format in prose and
// samples/ holds the owner's published samples; components import this
// package instead of writing the format again.
package contract

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/mingosx/mingos/shared/basedir"
)

// FormatVersion is the manifest format version this code reads and writes.
const FormatVersion = 1

// Version is the version of the contract between the root and a component;
// the root hands it to every component it starts, in EnvVersion.
const Version = "1"

// Variables the root sets in a component's environment. A component reads
// them at start-up and removes them from its own environment (Take), so a
// process it starts does not inherit them.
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
	MinWriterVersion int    `json:"min_writer_version"`
	Program          string `json:"program"`
	Words            []Word `json:"words"`
}

// Problem says why a manifest is not used.
//
//mingos:enum
type Problem string

// The problems a manifest can have; Problems describes each.
const (
	ProblemUnparsable           Problem = "unparsable"
	ProblemTooNew               Problem = "too_new"
	ProblemUnknownField         Problem = "unknown_field"
	ProblemProgramNotAbsolute   Problem = "program_not_absolute"
	ProblemProgramNotExe        Problem = "program_not_exe"
	ProblemInvalidWord          Problem = "invalid_word"
	ProblemInvalidComponentName Problem = "invalid_component_name"
	ProblemUnreadable           Problem = "unreadable"
)

// ProblemInfo says when a manifest has a problem.
type ProblemInfo struct {
	Problem Problem `json:"problem"`
	Meaning string  `json:"meaning"`
}

// Problems is the one table of the problems, in the order a manifest is
// judged: every Problem has its row here.
var Problems = []ProblemInfo{
	{ProblemUnreadable, "the file cannot be read at all: a link to nothing, a directory, no permission"},
	{ProblemUnparsable, "not a JSON object; a version field missing or not an integer; a key twice in one object, or the scan for repeated keys not reaching the end; or a known field of the wrong type"},
	{ProblemTooNew, "min_reader_version is above the format version this reader knows"},
	{ProblemUnknownField, "a field this format version does not know, in a manifest not written by a newer version"},
	{ProblemProgramNotAbsolute, "program is not an absolute path"},
	{ProblemProgramNotExe, "on Windows, program does not end in .exe"},
	{ProblemInvalidWord, "a word outside ^[a-z][a-z0-9]*$, or a word listed twice"},
	{ProblemInvalidComponentName, "the component's name, the file name without .json, is outside ^[a-z][a-z0-9]*$"},
}

// Error is a manifest that is not used, and why.
type Error struct {
	Problem Problem
	Detail  string
}

func (e *Error) Error() string { return string(e.Problem) + ": " + e.Detail }

func refuse(p Problem, format string, args ...any) error {
	return &Error{Problem: p, Detail: fmt.Sprintf(format, args...)}
}

// Decode judges one manifest. A manifest that is not used comes back as a
// *Error. The versions are judged before anything else (a manifest from a
// newer format is too new, whatever its other fields look like); then a key
// held twice in any object makes the manifest unparsable, whoever wrote it
// — readers differ in which copy they keep, so no copy is trusted — and so
// does a manifest that scan cannot read to its end; a field
// this version does not know is refused unless a newer version wrote the
// manifest, in which case it is ignored.
func Decode(data []byte) (Manifest, error) {
	var v struct {
		Reader *int `json:"min_reader_version"`
		Writer *int `json:"min_writer_version"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return Manifest{}, refuse(ProblemUnparsable, "%v", err)
	}
	if v.Reader == nil || v.Writer == nil {
		return Manifest{}, refuse(ProblemUnparsable, "min_reader_version and min_writer_version must both be present")
	}
	if *v.Reader > FormatVersion {
		return Manifest{}, refuse(ProblemTooNew, "min_reader_version %d is above %d, the version this reader knows", *v.Reader, FormatVersion)
	}
	if err := checkKeysOnce(data); err != nil {
		return Manifest{}, refuse(ProblemUnparsable, "%v", err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return Manifest{}, refuse(ProblemUnparsable, "%v", err)
	}
	if *v.Writer <= FormatVersion {
		if field := unknownField(data); field != "" {
			return Manifest{}, refuse(ProblemUnknownField, "%s is not a field of format version %d", field, FormatVersion)
		}
	}
	if err := checkProgram(m.Program); err != nil {
		return Manifest{}, err
	}
	return m, checkWords(m.Words)
}

// checkKeysOnce reports the first key that appears twice in one object of
// data, at any depth. Numbers are kept as text (UseNumber), so every valid
// JSON scans to its end; a scan that still stops early is reported too: a
// scan cut short proves nothing about the keys after that point.
func checkKeysOnce(data []byte) error {
	type object struct {
		keys     map[string]bool
		wantsKey bool // the next string token is a key, not a value
	}
	var open []*object // innermost last; nil for an array
	inKeyPosition := func() *object {
		if n := len(open); n > 0 && open[n-1] != nil && open[n-1].wantsKey {
			return open[n-1]
		}
		return nil
	}
	valueDone := func() {
		if n := len(open); n > 0 && open[n-1] != nil {
			open[n-1].wantsKey = true
		}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // a float64 would refuse valid numbers beyond its range, 1e400
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the keys could not be checked for repeats: %v", err)
		}
		switch tok {
		case json.Delim('{'):
			open = append(open, &object{keys: map[string]bool{}, wantsKey: true})
			continue
		case json.Delim('['):
			open = append(open, nil)
			continue
		case json.Delim('}'), json.Delim(']'):
			open = open[:len(open)-1]
			valueDone() // the object or array just closed was a value
			continue
		}
		if o := inKeyPosition(); o != nil {
			k := tok.(string) // in key position the decoder yields only strings
			if o.keys[k] {
				return fmt.Errorf("key %s appears twice in one object", strconv.Quote(k))
			}
			o.keys[k], o.wantsKey = true, false
			continue
		}
		valueDone()
	}
}

// unknownField names the first field of data (already known to decode
// into a Manifest) that Manifest and Word do not declare; "" when none.
func unknownField(data []byte) string {
	var top map[string]json.RawMessage
	_ = json.Unmarshal(data, &top) // decoded once already
	if f := firstUnknown(top, reflect.TypeFor[Manifest]()); f != "" {
		return f
	}
	var words []map[string]json.RawMessage
	_ = json.Unmarshal(top["words"], &words)
	for i, w := range words {
		if f := firstUnknown(w, reflect.TypeFor[Word]()); f != "" {
			return fmt.Sprintf("words[%d].%s", i, f)
		}
	}
	return ""
}

// firstUnknown returns the smallest key of obj that is not the JSON name
// of a field of t, quoted; "" when every key is known.
func firstUnknown(obj map[string]json.RawMessage, t reflect.Type) string {
	known := map[string]bool{}
	for i := range t.NumField() {
		known[strings.Split(t.Field(i).Tag.Get("json"), ",")[0]] = true
	}
	var unknown []string
	for k := range obj {
		if !known[k] {
			unknown = append(unknown, strconv.Quote(k))
		}
	}
	if len(unknown) == 0 {
		return ""
	}
	return slices.Min(unknown)
}

func checkWords(words []Word) error {
	seen := map[string]bool{}
	for _, w := range words {
		if !ValidName(w.Name) {
			return refuse(ProblemInvalidWord, "word %q is not a lower-case letter followed by lower-case letters and digits", w.Name)
		}
		if seen[w.Name] {
			return refuse(ProblemInvalidWord, "word %q is listed twice", w.Name)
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

// ComponentsDir is where the manifests live, built on the data base
// directory; Source and Ignored are those of the base directory.
func ComponentsDir(env basedir.Env) (basedir.Dir, error) {
	d, err := basedir.Data(env)
	if err != nil {
		return basedir.Dir{}, err
	}
	d.Path = filepath.Join(d.Path, "mingos", "components")
	return d, nil
}

// Dispatch is what the root told a component it started.
type Dispatch struct {
	Present bool   // the component was started by the root
	Depth   int    // EnvDepth
	Version string // EnvVersion
}

// Take reads the two variables from env and returns env without them, in
// its original order. When a variable appears more than once, the first
// value counts and every copy is removed. Present says EnvVersion was
// there: the root always sets it, so a component started any other way (by
// a host directly) sees false. A depth that is not a non-negative decimal
// number — the root never writes one — counts as 0.
func Take(env []string) (Dispatch, []string) {
	var d Dispatch
	var depthSeen bool
	rest := make([]string, 0, len(env))
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		switch {
		case k == EnvVersion && !d.Present:
			d.Present, d.Version = true, v
		case k == EnvDepth && !depthSeen:
			depthSeen = true
			if n, err := strconv.Atoi(v); err == nil && n >= 0 {
				d.Depth = n
			}
		case k == EnvVersion, k == EnvDepth: // a later copy: dropped
		default:
			rest = append(rest, kv)
		}
	}
	return d, rest
}
