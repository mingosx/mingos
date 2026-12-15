package x

import "os"

// Breaks: reads the environment outside an entry.
var _ = func() any { v := []any{os.Environ()}; return v } // want
