// Package receipt is the installer's install record, receipt.json below
// the data base directory: what it installed, from where, which version,
// the directories it created, and the install in flight.
//
// Stub: not written yet.
package receipt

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
