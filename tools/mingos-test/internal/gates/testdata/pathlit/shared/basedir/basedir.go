// Allowed: the one package that may spell system paths out.
package basedir

import "path/filepath"

func Paths(home, local string) []string {
	return []string{filepath.Join(home, ".local/share"), filepath.Join(home, ".local", "share"),
		filepath.Join(home, "AppData", "Local"), "XDG_DATA_HOME", "LOCALAPPDATA", local}
}
