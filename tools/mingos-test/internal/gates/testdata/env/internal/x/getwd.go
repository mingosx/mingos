package x

import (
	"os"
	"path/filepath"
)

// Breaks: os.Getwd reads PWD first on Unix, and filepath.Abs goes through
// it (code review r1 中2).
var _ = func() any { v, _ := os.Getwd(); return v } // want

var _ = func() any { v, _ := filepath.Abs("rel"); return v } // want
