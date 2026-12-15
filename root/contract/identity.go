package contract

// Identity is what the root says about itself on `mingos --version`: one
// JSON object on stdout. A component that installs the root reads it to
// learn which build it is looking at.
type Identity struct {
	Program  string `json:"program"`  // always "mingos"
	Version  string `json:"version"`  // the root's program version
	Commit   string `json:"commit"`   // the commit the root was built from; "" when the build recorded none
	Modified *bool  `json:"modified"` // that tree had uncommitted changes; nil when the build recorded nothing about it
}

// DecodeIdentity reads the root's --version output.
//
// Stub: not written yet.
func DecodeIdentity(data []byte) (Identity, error) { return Identity{}, nil }
