// Package aitool knows the AI tools mingos can start, and finds a program the
// one way mingos looks for one: theirs, and any the user names to run.
package aitool

import "path/filepath"

// Tool is one AI tool: what it is called, and the program that runs it.
type Tool struct{ Name, Program string }

// Tools are all that mingos knows, in the order shown.
var Tools = []Tool{
	{"Claude Code", "claude"},
	{"Codex", "codex"},
	{"Antigravity", "agy"},
}

// Find is the file name stands for: an absolute path, or a program in a
// directory of pathList; "" when there is none. A relative path is not taken,
// nor an empty or relative entry of pathList looked in: either would run a
// program out of the directory one happens to be in, a space pulled from
// somebody else included.
func Find(pathList, name string) string {
	dirs := []string{""}
	if !filepath.IsAbs(name) {
		if name != filepath.Base(name) {
			return ""
		}
		dirs = filepath.SplitList(pathList)
	}
	for _, dir := range dirs {
		if file := filepath.Join(dir, name); filepath.IsAbs(file) {
			if found := runnable(file); found != "" {
				return found
			}
		}
	}
	return ""
}
