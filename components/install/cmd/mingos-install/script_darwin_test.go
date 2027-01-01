//go:build darwin && arm64

package main

import (
	"path/filepath"
	"testing"
)

// In a terminal translated for Intel, uname calls Apple silicon x86_64, for
// which there is no release. Oracle: a uname, first on PATH, that answers as it
// does there; the line installs this machine's own release.
func TestTheInstallLineKnowsAppleSiliconInATranslatedTerminal(t *testing.T) {
	t.Parallel()
	rel := built(t, "A")
	w := newWorld(t)
	w.writeFile(filepath.Join(w.aux, "uname"), []byte(`#!/bin/sh
case "$*" in
-m | -p) echo x86_64 ;;
-sm | -ms | "-s -m" | "-m -s") echo Darwin x86_64 ;;
*) echo Darwin ;;
esac
`), 0o755)
	p := newPage(t, rel.files, nil)
	env := w.withPath(w.aux + ":/usr/bin:/bin:/usr/sbin:/sbin")
	if r := w.run("/bin/sh", env, "-c", p.local(installLine)); r.code != 0 {
		t.Fatalf("exited %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	w.hasVersion(rel)
}
