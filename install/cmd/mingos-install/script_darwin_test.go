//go:build darwin && arm64

package main

import (
	"path/filepath"
	"testing"
)

// Intent 2026-12-26 怎么做「Mac 上用 `sysctl` 认 Apple 芯片（转译终端里 `uname` 会答成 Intel）」.
// Oracle: a terminal under Rosetta stood in for by a uname, first on PATH,
// that answers x86_64 as the real one does there; the line installs this
// machine's own release, darwin_arm64.
//
//mingos:tier 2
func TestTheInstallLineKnowsAppleSiliconInATranslatedTerminal(t *testing.T) {
	t.Parallel()
	rel := built(t, "A")
	w := newWorld(t)
	w.writeFile(filepath.Join(w.aux, "uname"), `#!/bin/sh
case "$*" in
-m | -p) echo x86_64 ;;
-sm | -ms | "-s -m" | "-m -s") echo Darwin x86_64 ;;
*) echo Darwin ;;
esac
`, 0o755)
	p := newPage(t, rel.files, nil)
	env := w.withPath(w.aux + ":/usr/bin:/bin:/usr/sbin:/sbin")
	if r := w.run("/bin/sh", env, "-c", p.local(installLine)); r.code != 0 {
		t.Fatalf("exited %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	w.hasVersion(rel)
}
