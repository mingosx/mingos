package basedir

// FolderID is "": mingos has no way to find a folder by its number on Linux,
// so none is recorded and a moved folder is not found.
func FolderID(string) string { return "" }

// FolderPath is "" for the same reason.
func FolderPath(_, _ string) string { return "" }
