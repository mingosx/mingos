//go:build unix

package contract

import "path/filepath"

// checkProgram judges the program a manifest points at, as written; the
// file itself is not touched (whether it starts is known only when the
// root starts it).
func checkProgram(p string) error {
	if !filepath.IsAbs(p) {
		return refuse(ProblemProgramNotAbsolute, "program %q is not an absolute path", p)
	}
	return nil
}
