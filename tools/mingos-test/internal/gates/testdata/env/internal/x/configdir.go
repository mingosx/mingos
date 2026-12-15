package x

import "os"

// Breaks: os.UserConfigDir reads HOME and XDG_CONFIG_HOME.
var _ = func() any { v, _ := os.UserConfigDir(); return v } // want
