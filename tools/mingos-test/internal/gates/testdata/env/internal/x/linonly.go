//go:build linux

package x

import "os"

// Breaks, on Linux only.
var lin = os.Getenv("XDG_RUNTIME_DIR") // want
