//go:build unix

package main

// The installer reads the release format's version before anything else
// (intent 2026-12-18 怎么做「v0.1.0 的安装程序就先读它：读者版本高于自己认得的就拒并报出两个
// 数，缺了也拒，`install --help` 的格式清单报出它」; 测什么「⑥…读者版本 2 → 安装程序拒并报两个
// 数；缺 `FORMAT` → 拒；`--help` 列出这个格式」).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fmEdit changes a copied release directory before the install reads it.
type fmEdit func(t *testing.T, w *world, dir string)

// fmSetFormat writes content as the release's FORMAT and lists it again in
// SHA256SUMS: a release whose fingerprints vouch for that FORMAT.
func fmSetFormat(content string) fmEdit {
	return func(t *testing.T, w *world, dir string) {
		w.writeFile(filepath.Join(dir, fmFormatName), content, 0o644)
		if err := writeSums(dir); err != nil {
			t.Fatal(err)
		}
	}
}

// fmThen applies edits in order.
func fmThen(edits ...fmEdit) fmEdit {
	return func(t *testing.T, w *world, dir string) {
		for _, e := range edits {
			e(t, w, dir)
		}
	}
}

// fmBreakSums appends a line that is not of shasum -a 256's format:
// SHA256SUMS can no longer be read.
func fmBreakSums(t *testing.T, w *world, dir string) {
	p := filepath.Join(dir, sumsName)
	w.writeBytes(p, append(w.read(p), []byte("this is not a line of SHA256SUMS\n")...), 0o644)
}

// fmDropFormat removes FORMAT and lists the rest again: everything else of
// the release is vouched for.
func fmDropFormat(t *testing.T, w *world, dir string) {
	if err := os.Remove(filepath.Join(dir, fmFormatName)); err != nil {
		t.Fatal(err)
	}
	if err := writeSums(dir); err != nil {
		t.Fatal(err)
	}
}

// fmSumsLine rewrites FORMAT's line of SHA256SUMS: drop it, or give it the
// fingerprint of other bytes; every other line stays as it is.
func fmSumsLine(drop bool) fmEdit {
	return func(t *testing.T, w *world, dir string) {
		p := filepath.Join(dir, sumsName)
		var out []string
		found := false
		for _, line := range strings.SplitAfter(string(w.read(p)), "\n") {
			if strings.HasSuffix(strings.TrimSuffix(line, "\n"), "  "+fmFormatName) {
				found = true
				if drop {
					continue
				}
				line = sha([]byte("2\n")) + "  " + fmFormatName + "\n"
			}
			out = append(out, line)
		}
		if !found {
			t.Fatalf("harness: SHA256SUMS of the copied release has no line for %s: %s", fmFormatName, w.read(p))
		}
		w.writeFile(p, strings.Join(out, ""), 0o644)
	}
}

// Oracle: written out by hand per row — the code the installer must give,
// or that it installs (the control, in the same table); for a refusal, the
// world exactly as before but the side lock (snapStrict: content, identity
// and times of everything below the test's root — the install record, the
// installed root and installer on PATH, their directories). Both ways a
// release reaches the installer: a fresh machine running the release's own
// installer, and a machine where release A is installed whose root is
// asked to install release B (the installed, older installer meets a newer
// release — the case 「读者版本高于自己认得的」 is about). release_too_new carries
// details.format, the number read, and details.supported, 1 — the two
// numbers. A FORMAT of 2 next to a SHA256SUMS that cannot be read is still
// release_too_new: 开发标准「4.1」「版本检查先于结构校验」.
//
//mingos:tier 2
func TestTheInstallerReadsFormatFirstAndRefusesANewerOrMissingOne(t *testing.T) {
	a, b := built(t, "A"), built(t, "B")
	rows := []struct {
		name string
		edit fmEdit
		code string // "" — it installs
	}{
		{"FORMAT 1 vouched for by SHA256SUMS installs", nil, ""},
		{"FORMAT 2 is refused as too new with both numbers", fmSetFormat("2\n"), "release_too_new"},
		{"FORMAT 2 is refused as too new even when SHA256SUMS cannot be read", fmThen(fmSetFormat("2\n"), fmBreakSums), "release_too_new"},
		{"no FORMAT is refused as damaged", fmDropFormat, "release_damaged"},
		{"a FORMAT that is not a number is refused as damaged", fmSetFormat("x\n"), "release_damaged"},
		{"FORMAT 1 without its line in SHA256SUMS is refused as damaged", fmSumsLine(true), "release_damaged"},
		{"FORMAT 1 whose line in SHA256SUMS does not match it is refused as damaged", fmSumsLine(false), "release_damaged"},
	}
	for _, r := range rows {
		for _, installed := range []bool{false, true} {
			how := "on a fresh machine with the release's own installer"
			if installed {
				how = "over an installed release through the installed root"
			}
			t.Run(r.name+" "+how, func(t *testing.T) {
				w := newWorld(t)
				w.furnish()
				if installed {
					w.firstInstall(copyRelease(t, a))
				}
				src := copyRelease(t, b)
				if r.edit != nil {
					r.edit(t, w, src)
				}
				before := w.snapStrict()
				var res result
				if installed {
					res = w.rootRun(w.env(), "install", "--from", src)
				} else {
					res = w.run(installerIn(src), w.env(), "install", "--from", src)
				}
				if r.code == "" {
					res.outcome(t, "installed")
					w.hasVersion(b)
					return
				}
				obj := res.errorObject(t, r.code)
				w.sameButLock(before, w.snapStrict(), "an install refused for its release's FORMAT wrote")
				if r.code != "release_too_new" {
					return
				}
				details := field[map[string]json.RawMessage](t, obj, "details")
				for key, want := range map[string]string{"format": "2", "supported": "1"} {
					if got := strings.TrimSpace(string(details[key])); got != want {
						t.Errorf("details.%s = %s; want the number %s\n%s", key, details[key], want, res.stdout)
					}
				}
			})
		}
	}
}

// Intent 测什么「⑥…`--help` 列出这个格式」; 开发标准「3.5」(the machine-readable
// self-description reports the formats and their versions). Guards: an
// installer that reads FORMAT while its help keeps silent about which
// version it reads, so a caller cannot tell an installer that will refuse
// a newer release from one that will not.
// Oracle: help's formats hold the release format, named release, at
// version 1, beside the install record (receipt, version 1) already there.
//
//mingos:tier 2
func TestHelpListsTheReleaseFormatTheInstallerReads(t *testing.T) {
	doc := installerHelp(t)
	var release, receipt bool
	for _, f := range field[[]struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
	}](t, doc, "formats") {
		release = release || (f.Name == "release" && f.Version == 1)
		receipt = receipt || (f.Name == "receipt" && f.Version == 1)
	}
	if !release || !receipt {
		t.Errorf("help's formats %s; want the release format (release, version 1) and the install record (receipt, version 1)", doc["formats"])
	}
}
