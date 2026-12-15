package x

import "os"

// Breaks: reads the environment outside an entry.
var _ = func() any { v, _ := os.LookupEnv("A"); return v } // want
