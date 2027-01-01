//go:build unix

package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What is installed has to be found, updated and taken away by the programs
// themselves, wherever the user's XDG variables point, with everybody else's
// files left alone.
func TestTheInstalledRootUpdatesAndUninstallsWhateverXDGSays(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	w.furnish()
	elsewhere := filepath.Join(w.base, "xdg")
	env := w.env("XDG_DATA_HOME="+filepath.Join(elsewhere, "data"), "XDG_CACHE_HOME="+filepath.Join(elsewhere, "cache"))
	first, next := w.copyRelease(a), w.copyRelease(b)
	before := snapshot(w.home)
	outside := snapshot(w.tmp, w.cwd, first)

	obj := w.run(installerIn(first), env, "install", "--from", first).outcome(t, "installed")
	w.hasVersion(a)
	if str(t, obj, "installed_commit") != a.commit || str(t, obj, "path_hint") != "" {
		t.Errorf("the install said %s; want commit %s, on PATH", obj, a.commit)
	}
	w.same(outside, snapshot(w.tmp, w.cwd, first), "the install wrote outside the home")
	for _, line := range diff(timeless(before), timeless(snapshot(w.home))) {
		if !strings.HasPrefix(line, "added ") {
			t.Errorf("the install touched what was there: %s", line)
		}
	}
	if !exists(w.manifestPath()) {
		t.Errorf("%s is not there", w.manifestPath())
	}
	help := w.run(w.rootPath(), env, "--help").says(t, 0, rootProg)
	var words []struct{ Name, Component string }
	claimed := map[string]string{}
	if err := json.Unmarshal(help["words"], &words); err != nil {
		t.Error(err)
	}
	for _, word := range words {
		claimed[word.Name] = word.Component
	}
	if claimed["install"] != "install" || claimed["uninstall"] != "install" {
		t.Errorf("mingos --help says who claims what: %v; want install and uninstall claimed by install", claimed)
	}
	if string(help["broken"]) != "[]" {
		t.Errorf("mingos --help finds broken %s", help["broken"])
	}

	// Not a word on stderr of what is wrong on a command line, which a parser
	// may write there by itself (says).
	for _, line := range []struct{ args, program string }{{"install", installerProg}, {"install --frob", installerProg}, {"--frob", rootProg}} {
		if e := w.run(w.rootPath(), env, strings.Fields(line.args)...).says(t, 2, line.program); str(t, e, "code") != "usage" {
			t.Errorf("mingos %s said %s; want usage", line.args, e)
		}
	}
	w.run(w.rootPath(), env, "install", "--from", next).outcome(t, "installed")
	w.hasVersion(b)
	w.run(w.rootPath(), env, "uninstall").outcome(t, "uninstalled")
	w.asBefore(before)
	if exists(elsewhere) {
		t.Errorf("%s was made: the variables were followed", elsewhere)
	}
}

// A download cut short or changed on its way must not be installed, nor leave
// anything behind; whoever sees it is told the line that puts it right.
func TestAnInstallWithNothingSoundToInstallFromHintsTheInstallLine(t *testing.T) {
	t.Parallel()
	a := built(t, "A")
	for _, r := range []struct {
		name, code string
		from       func(w *world) string
	}{
		{"a byte more", "release_unusable", func(w *world) string {
			dir, root := w.copyRelease(a), relName(rootProg)
			w.writeFile(filepath.Join(dir, root), append(slices.Clone(a.files[root]), '.'), 0o755)
			return dir
		}},
		{"a root that does not start", "release_wont_start", func(w *world) string { return w.copyRelease(built(t, "root-exit")) }},
	} {
		t.Run(r.name, func(t *testing.T) {
			w := newWorld(t)
			from := r.from(w)
			before := w.strict()
			e := w.run(installerIn(a.dir), w.env(), "install", "--from", from).says(t, 3, installerProg)
			again := r.code != "release_wont_start" // the same line would bring the same program
			if str(t, e, "type") != "error" || str(t, e, "code") != r.code || strings.Contains(str(t, e, "hint"), installLine) != again {
				t.Errorf("%s; want the error %s, and %q in its hint: %v", e, r.code, installLine, again)
			}
			w.same(before, w.strict(), "a refused install wrote")
		})
	}
}
