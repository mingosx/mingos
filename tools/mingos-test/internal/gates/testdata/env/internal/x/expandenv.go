package x

import "os"

// Breaks: reads the environment outside an entry.
var _ = func() any { v := []any{os.ExpandEnv("$A")}; return v } // want
