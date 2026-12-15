//go:build darwin

package x

import "os"

// Breaks, on macOS only.
var mac = os.Getenv("TMPDIR") // want
