package p

import "path/filepath"

// Breaks.
var appdata = filepath.Join(`C:\Users\u`, "AppData", "Local") // want
