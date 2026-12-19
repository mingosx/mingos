package main

// Helpers of plugin_path_unix_test.go and plugin_path_windows_test.go, on
// every system.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// ppRepoFile reads a file of the repository, by its slash path below the
// repository root (three levels above this package).
func ppRepoFile(t *testing.T, rel string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "..")
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("%s cannot be read: %v", rel, err)
	}
	return string(data)
}

const ppSkill = "plugins/luban/skills/mingos/SKILL.md"

// ppRootPaths are the paths to a root program a text gives: each maximal
// run of path characters that is a rooted Unix path ending in /mingos, or
// a Windows path ending in \mingos.exe or /mingos.exe — not a longer name (mingos-download,
// mingos-install_…), not the repository (mingosx/mingos), not an address.
// Punctuation ending a sentence is cut first.
func ppRootPaths(text string) []string {
	isPath := func(r rune) bool {
		return r < 128 && (r == '~' || r == '$' || r == '%' || r == '{' || r == '}' || r == '.' || r == '/' ||
			r == '\\' || r == ':' || r == '-' || r == '_' || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || ('0' <= r && r <= '9'))
	}
	var out []string
	for _, tok := range strings.FieldsFunc(text, func(r rune) bool { return !isPath(r) }) {
		tok = strings.TrimRight(tok, ".:")
		if strings.Contains(tok, "://") || strings.Contains(tok, "mingosx/") {
			continue
		}
		// A Unix path to the root is rooted (/, ~, $) and ends in /mingos; a
		// Windows one ends in \mingos.exe. A relative path (skills/mingos)
		// and a Windows directory (…\Programs\mingos) are not the root
		// (review r2 L1).
		unix := !strings.Contains(tok, "\\") && strings.HasSuffix(tok, "/mingos") && strings.ContainsAny(tok[:1], "/~$")
		windows := strings.HasSuffix(tok, "\\mingos.exe") || strings.HasSuffix(tok, "/mingos.exe")
		if unix || windows {
			out = append(out, tok)
		}
	}
	return out
}
