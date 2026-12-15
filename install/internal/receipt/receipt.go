// Package receipt is the installer's install record, receipt.json below
// the data base directory: what it installed, from where, which version,
// the directories it created, and the install in flight.
//
// The installer owns the format and is its only reader and writer, in
// every version of it. A record carries two version numbers: the oldest
// format version that may read it and the one that wrote it. Every use of
// the record ends in writing it again (an install rewrites it, an uninstall
// removes it), so a record from a newer format in either number is refused
// as a whole rather than read and written back without the fields this
// version does not know.
package receipt

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// FormatVersion is the record format version this code reads and writes.
const FormatVersion = 1

// Role says which of the installed files a File is.
type Role string

// The installed files.
const (
	RoleInstaller Role = "installer"
	RoleManifest  Role = "manifest"
	RoleRoot      Role = "root"
)

// File is one file the installer put down, or is about to.
type File struct {
	Role   Role   `json:"role"`
	Path   string `json:"path"`   // absolute
	SHA256 string `json:"sha256"` // lower-case hex of the file's SHA-256
}

// Pending is the install in flight: the paths it takes with the
// fingerprints they will hold, and the directories it creates.
type Pending struct {
	Commit string   `json:"commit"`
	Files  []File   `json:"files"`
	Dirs   []string `json:"dirs"`
}

// Receipt is the whole record.
type Receipt struct {
	MinReaderVersion int      `json:"min_reader_version"`
	MinWriterVersion int      `json:"min_writer_version"`
	Source           string   `json:"source"` // the release directory installed from, absolute
	Commit           string   `json:"commit"` // the installed version; "" before a first install completes
	Files            []File   `json:"files"`
	Dirs             []string `json:"dirs"`    // directories the installer created, absolute
	Pending          *Pending `json:"pending"` // nil when nothing is in flight
}

// New is an empty record of this format version: nothing installed.
func New() Receipt {
	return Receipt{MinReaderVersion: FormatVersion, MinWriterVersion: FormatVersion, Files: []File{}, Dirs: []string{}}
}

// Owned maps each path the record names to the fingerprints that make the
// file there the installer's own: the installed one, and the one of the
// install in flight.
func (r Receipt) Owned() map[string]map[string]bool {
	owned := map[string]map[string]bool{}
	for _, f := range r.AllFiles() {
		if owned[f.Path] == nil {
			owned[f.Path] = map[string]bool{}
		}
		owned[f.Path][f.SHA256] = true
	}
	return owned
}

// AllFiles are the installed files and those of the install in flight.
func (r Receipt) AllFiles() []File {
	if r.Pending == nil {
		return slices.Clone(r.Files)
	}
	return slices.Concat(r.Files, r.Pending.Files)
}

// AllDirs are the directories the installer made and those the install in
// flight makes.
func (r Receipt) AllDirs() []string {
	if r.Pending == nil {
		return slices.Clone(r.Dirs)
	}
	return slices.Concat(r.Dirs, r.Pending.Dirs)
}

// TooNewError is a record a newer format wrote.
type TooNewError struct{ Reader, Writer int }

func (e *TooNewError) Error() string {
	return fmt.Sprintf("the record's min_reader_version %d and min_writer_version %d: format version %d is the newest this installer knows", e.Reader, e.Writer, FormatVersion)
}

// Decode reads a record. The versions are judged first; then every field
// must be one of this version's, and the record must hold what it says it
// holds: known roles, absolute paths, fingerprints of SHA-256's form.
func Decode(data []byte) (Receipt, error) {
	var v struct {
		Reader *int `json:"min_reader_version"`
		Writer *int `json:"min_writer_version"`
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return Receipt{}, err
	}
	if v.Reader == nil || v.Writer == nil {
		return Receipt{}, errors.New("min_reader_version and min_writer_version must both be present")
	}
	if *v.Reader > FormatVersion || *v.Writer > FormatVersion {
		return Receipt{}, &TooNewError{Reader: *v.Reader, Writer: *v.Writer}
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var r Receipt
	if err := dec.Decode(&r); err != nil {
		return Receipt{}, err
	}
	if dec.More() {
		return Receipt{}, errors.New("more than one JSON value")
	}
	return r, r.check()
}

func (r Receipt) check() error {
	if r.Source != "" && !filepath.IsAbs(r.Source) {
		return fmt.Errorf("source %q is not an absolute path", r.Source)
	}
	for _, f := range r.AllFiles() {
		switch {
		case f.Role != RoleInstaller && f.Role != RoleManifest && f.Role != RoleRoot:
			return fmt.Errorf("file %q has the unknown role %q", f.Path, f.Role)
		case !filepath.IsAbs(f.Path):
			return fmt.Errorf("file %q is not an absolute path", f.Path)
		case !isSHA256(f.SHA256):
			return fmt.Errorf("file %q: %q is not a lower-case hex SHA-256", f.Path, f.SHA256)
		}
	}
	for _, d := range r.AllDirs() {
		if !filepath.IsAbs(d) {
			return fmt.Errorf("directory %q is not an absolute path", d)
		}
	}
	return nil
}

func isSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range []byte(s) {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Encode is the record as it is written: one JSON object and a newline,
// lists written as [] when empty.
func Encode(r Receipt) []byte {
	r.Files, r.Dirs = orEmpty(r.Files), orEmpty(r.Dirs)
	if r.Pending != nil {
		p := *r.Pending
		p.Files, p.Dirs = orEmpty(p.Files), orEmpty(p.Dirs)
		r.Pending = &p
	}
	data, err := json.Marshal(r)
	if err != nil {
		panic("receipt: " + err.Error()) // the type holds nothing json cannot encode
	}
	return append(data, '\n')
}

func orEmpty[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

// Read reads the record at path; found is false when there is none.
func Read(path string) (r Receipt, found bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return New(), false, nil
	}
	if err != nil {
		return Receipt{}, false, err
	}
	r, err = Decode(data)
	return r, true, err
}
