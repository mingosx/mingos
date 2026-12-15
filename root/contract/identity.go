package contract

import (
	"encoding/json"
	"errors"
)

// Identity is what the root says about itself on `mingos --version`: one
// JSON object on stdout. Every other machine output of the root carries the
// same fields. A component that installs the root reads it to learn which
// build it is looking at.
type Identity struct {
	Program  string `json:"program"`  // always "mingos"
	Version  string `json:"version"`  // the root's program version
	Commit   string `json:"commit"`   // the commit the root was built from; "" when the build recorded none
	Modified *bool  `json:"modified"` // that tree had uncommitted changes; nil when the build recorded nothing about it
}

// DecodeIdentity reads the root's --version output: one JSON object,
// optionally followed by a newline. Anything else — empty, cut short, not
// an object — is an error. Fields the root adds later are ignored.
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
