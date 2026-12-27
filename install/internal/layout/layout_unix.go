//go:build unix

package layout

import "github.com/mingosx/mingos/root/contract"

// Exe ends a program's file name.
const Exe = ""

const commandFile = contract.Name // below basedir.Programs

// Asides are the old files of target an install moved aside: none, a running
// program's file is replaced where it is.
func Asides(target string) []string { return nil }
