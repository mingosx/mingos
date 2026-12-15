//go:build unix

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// absolutePaths are the absolute paths a hint names, trimmed of quotes and
// the punctuation a sentence puts after them.
func absolutePaths(hint string) []string {
	var out []string
	for _, p := range regexp.MustCompile(`/[^\s'"(),;]+`).FindAllString(hint, -1) {
		out = append(out, strings.TrimRight(p, ".:"))
	}
	return out
}

// tableHint is the hint the installer's help lists for code.
func tableHint(t *testing.T, code string) string {
	t.Helper()
	var rows []struct {
		Code string `json:"code"`
		Hint string `json:"hint"`
	}
	if err := json.Unmarshal(installerHelp(t)["error_codes"], &rows); err != nil {
		t.Fatalf("help's error_codes: %v", err)
	}
	for _, r := range rows {
		if r.Code == code {
			return r.Hint
		}
	}
	t.Fatalf("help lists no error code %s", code)
	return ""
}

// [裁] (测试员交回②; code review r2 低3, the second report on 中1's place):
// 开发标准「3.4」— the next step a hint gives runs where it is read; each
// error gives its own. Oracle: the manifest already taken away (an
// uninstall stopped after its first step, 清单格式第 3 条) and the record
// unreadable — run again with the release directory's installer, as the
// intent's recovery path says — the error object's hint names only paths
// that exist in this world (no fixed release directory that was never
// built, no installed file already gone), and it is not empty.
//
//mingos:tier 2
func TestAnUninstallWithTheManifestGoneAndTheRecordUnreadableHintsWhatIsThere(t *testing.T) {
	rel := built(t, "A")
	w := newWorld(t)
	w.furnish()
	src := copyRelease(t, rel)
	w.firstInstall(src)
	if err := os.Remove(w.manifestPath()); err != nil {
		t.Fatal(err)
	}
	w.writeFile(w.receiptPath(), "not json", 0o644)
	r := w.run(installerIn(src), w.env(), "uninstall")
	obj := r.one(t)
	if str(t, obj, "type") != "error" {
		t.Fatalf("uninstall with an unreadable record: %s; want an error object", r.stdout)
	}
	r.exitsRegisteredFailure(t)
	h := strings.TrimSpace(str(t, obj, "hint"))
	if h == "" {
		t.Fatalf("no hint")
	}
	for _, p := range absolutePaths(h) {
		if !exists(p) {
			t.Errorf("hint %q names %s, which is not there", h, p)
		}
	}
}

// [裁] (测试员交回②): a busy lock keeps its own next step — wait for the
// other run to end — whatever else the uninstall knows. Oracle: the
// manifest already taken away (an uninstall stopped after its first step),
// then an install held inside the lock by a named pipe in place of
// SHA256SUMS ([裁] ②); the release directory's uninstall started meanwhile
// ends by itself — within this test's four minutes — with busy, and its
// hint is the one help lists for busy, not the redirect for a manifest
// gone. Tier 3: it waits out the installer's own lock wait.
//
//mingos:tier 3
func TestAnUninstallThatFindsTheLockTakenKeepsTheBusyHint(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	src := copyRelease(t, a)
	w.firstInstall(src)
	if err := os.Remove(w.manifestPath()); err != nil {
		t.Fatal(err)
	}
	held := copyRelease(t, b)
	gate := newFifoGate(t, filepath.Join(held, sumsName))
	first := w.start(runOpts{}, w.installerPath(), w.env(), "install", "--from", held)
	gate.waitReader(t, first, time.Minute)

	obj := w.runWith(runOpts{timeout: 4 * time.Minute}, installerIn(src), w.env(), "uninstall").errorObject(t, "busy")
	if h, want := str(t, obj, "hint"), tableHint(t, "busy"); h != want {
		t.Errorf("busy hint %q; want help's own hint for busy %q", h, want)
	}
	gate.release(t)
	first.wait(t, 2*time.Minute).outcome(t, "installed")
}
