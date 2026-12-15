//go:build windows

package x

import "os"

// Breaks, on Windows only.
var win = os.Getenv("LOCALAPPDATA") // want
