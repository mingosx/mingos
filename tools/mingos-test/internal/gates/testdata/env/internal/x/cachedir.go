package x

import "os"

// Breaks: reads the environment outside an entry.
var _ = func() any { v, _ := os.UserCacheDir(); return v } // want
