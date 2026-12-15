//go:build windows

package contract

import (
	"path/filepath"
	"strings"
)

// checkProgram judges the program a manifest points at, as written; the
// file itself is not touched (whether it starts is known only when the
// root starts it). On Windows the root starts it as a child process, which
// takes only an .exe as it is.
func checkProgram(p string) error {
	switch {
	case !filepath.IsAbs(p):
		return refuse(ProblemProgramNotAbsolute, "program %q is not an absolute path with a drive or share", p)
	case !strings.EqualFold(filepath.Ext(p), ".exe"):
		return refuse(ProblemProgramNotExe, "program %q does not end in .exe", p)
	}
	return nil
}
