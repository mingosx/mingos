package x

import "os"

// Breaks: os.TempDir reads TMPDIR.
var tmp = os.TempDir() // want
