//go:build unix

package main

// install.sh and uninstall.sh, run by the lines people paste, their two addresses
// alone replaced by the test's page (script_test.go).

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The lines for macOS and Linux, written out.
const (
	installLine   = "curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/install.sh | sh"
	uninstallLine = "curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/uninstall.sh | sh"
)

// shellEnv is what a person's shell gives the line: the system's own
// command directories, and no ~/.local/bin (a clean Mac has none on PATH).
// An address left as it is would leave this machine: https goes to a proxy
// that is not there. Its zsh reads its files elsewhere, so that no line is
// added in the home.
func (w *world) shellEnv() []string {
	return w.withPath(w.aux+":/usr/bin:/bin:/usr/sbin:/sbin", "SHELL=/bin/zsh", "ZDOTDIR="+filepath.Join(w.aux, "zsh"), "https_proxy=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1")
}

// line runs one of the lines against the page.
func (w *world) line(p *page, line string) result {
	w.t.Helper()
	return w.run("/bin/sh", w.shellEnv(), "-c", p.local(line))
}

// lineWithoutTMPDIR is line where the shell has no TMPDIR, as on Linux.
func (w *world) lineWithoutTMPDIR(p *page, line string) result {
	w.t.Helper()
	env := slices.DeleteFunc(w.shellEnv(), func(kv string) bool { return strings.HasPrefix(kv, "TMPDIR=") })
	return w.run("/bin/sh", env, "-c", p.local(line))
}

// done runs a line that must succeed and leave its temporary directory
// removed and its working directory as it was.
func (w *world) done(p *page, line string) result {
	w.t.Helper()
	r := w.line(p, line)
	if r.code != 0 {
		w.t.Fatalf("%s exited %d; want 0\nstdout: %s\nstderr: %s", line, r.code, r.stdout, r.stderr)
	}
	w.nothingLeft()
	return r
}

// nothingLeft checks TMPDIR and the working directory are empty.
func (w *world) nothingLeft() {
	w.t.Helper()
	for _, dir := range []string{w.tmp, w.cwd} {
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) > 0 {
			w.t.Errorf("%s holds %v (%v); want nothing left behind", dir, entries, err)
		}
	}
}

// The first line anybody pastes: it must install this system's release, say
// meanwhile what it waits for, and leave nothing else on the machine.
func TestTheInstallLineInstallsIntoAnEmptyHomeAndLeavesNothingElse(t *testing.T) {
	t.Parallel()
	rel := built(t, "A")
	w := newWorld(t)
	p := newPage(t, rel.files, nil)
	var during []os.DirEntry
	p.onSums = func() { during, _ = os.ReadDir(w.tmp) }
	r := w.done(p, installLine)
	w.hasVersion(rel)
	p.onlyOwn(t)
	if said := string(r.stderr); !strings.Contains(strings.ToLower(said), "download") || !json.Valid(r.stdout) {
		t.Errorf("stderr %q, stdout %q; want to be told of the download, and JSON alone", said, r.stdout)
	}
	if len(during) == 0 {
		t.Errorf("TMPDIR was empty while the release was downloaded: it went somewhere this test does not see")
	}
	bin := filepath.Dir(w.installerPath()) // the components' programs and manifests
	for p := range snapshot(w.home) {
		program, _ := strings.CutPrefix(p, bin+"/")
		if !strings.HasPrefix(w.rootPath(), p) && !strings.HasPrefix(bin, p) && rel.files[relName(program)] == nil && filepath.Ext(program) != ".json" {
			t.Errorf("the install line left %s in the home", p)
		}
	}
}

// README says that the install line updates too.
func TestTheInstallLineUpdatesWhatIsInstalled(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.done(newPage(t, built(t, "A").files, nil), installLine)
	b := built(t, "B")
	w.done(newPage(t, b.files, nil), installLine)
	w.hasVersion(b)
}

// Whoever pastes the line again over the same release must lose nothing by it.
// The second run's shell has no TMPDIR, which Linux does not set.
func TestTheInstallLineRunAgainWritesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p := newPage(t, built(t, "A").files, nil)
	w.done(p, installLine)
	before := snapshot(w.home)
	r := w.lineWithoutTMPDIR(p, installLine)
	if r.code != 0 || !strings.Contains(string(r.stdout), `"already_installed"`) {
		t.Errorf("the second run exited %d; want 0 and already_installed\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	w.same(before, snapshot(w.home), "the second run wrote")
}

// An uninstall line that leaves something behind, or takes somebody else's
// file, is not to be had back. Oracle: the home before the install, entry for
// entry, other programs' files in the same directories with it; the control: the
// root was there in between. (`mingos uninstall` itself: install_test.go.)
// The release's own script takes everything from the release; then both once by
// the old lines, which people go on having.
func TestTheUninstallLineTakesEverythingAway(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.furnish()
	p := newPage(t, built(t, "A").files, nil)
	before := snapshot(w.home)
	w.done(p, installLine)
	if !exists(w.rootPath()) {
		t.Errorf("control: the install line installed no root")
	}
	for range 2 { // over an install, and with nothing installed
		w.done(p, uninstallLine)
		w.asBefore(before)
	}
	if asked := p.askedFor(); slices.Contains(asked, "main/install.sh") {
		t.Errorf("asked for %q; want nothing but the release's files", asked)
	}
	w.done(p, old(installLine))
	w.hasVersion(built(t, "A"))
	w.done(p, old(uninstallLine))
	w.asBefore(before)
}

// A line whose download breaks off must not end as a success, nor harm what is
// installed: every file a line fetches fails once in every way it can.
func TestALineWhoseDownloadFailsChangesNothing(t *testing.T) {
	t.Parallel()
	a, b := built(t, "A"), built(t, "B")
	w := newWorld(t)
	w.done(newPage(t, a.files, nil), installLine)
	before := snapshot(w.home)
	type row struct {
		line, file string
		fault      fault
	}
	rows := []row{
		{uninstallLine, "install.sh", missing}, {uninstallLine, "install.sh", cut}, {uninstallLine, "install.sh", empty},
		{uninstallLine, sumsName, missing},
		{installLine, relName(installerProg), noexec},
	}
	for _, file := range []string{sumsName, relName(rootProg), relName(installerProg)} {
		rows = append(rows, row{installLine, file, missing}, row{installLine, file, cut})
	}
	for _, r := range rows {
		if !t.Run(r.line[strings.LastIndex(r.line, "/")+1:]+", "+r.file+" "+string(r.fault), func(t *testing.T) {
			w := w.with(t)
			p := newPage(t, b.files, map[string]fault{r.file: r.fault})
			if r.fault == noexec { // a chmod that does nothing: as on a disk mounted noexec, the shell may not start the file
				w.writeFile(filepath.Join(w.aux, "chmod"), []byte("#!/bin/sh\n"), 0o755)
				defer os.Remove(filepath.Join(w.aux, "chmod"))
			}
			res := w.line(p, r.line)
			if res.code == 0 {
				t.Errorf("it exited 0\nstdout: %s\nstderr: %s", res.stdout, res.stderr)
			}
			said := string(res.stderr)
			if !strings.Contains(said, "again") || regexp.MustCompile(`\binstall\b`).MatchString(said) {
				t.Errorf("stderr %q; want it to say to paste the same line again, whichever it was", said)
			}
			if r.fault == noexec && (!strings.Contains(said, "TMPDIR") || len(res.stdout) > 0) {
				t.Errorf("stdout %q, stderr %q; want TMPDIR named on stderr", res.stdout, said)
			}
			if !slices.Contains(p.askedFor(), r.file) {
				t.Errorf("control: %s was never asked for (%q)", r.file, p.askedFor())
			}
			w.same(before, snapshot(w.home), "a failed download changed the home")
			w.nothingLeft()
			if c := w.commit(); c != a.commit {
				t.Errorf("the installed root reports commit %q; want %q", c, a.commit)
			}
		}) {
			return // the rows after it begin with what it left
		}
	}
}

// An uninstall that left a program behind must not be taken for one that
// worked.
func TestTheUninstallLineFailsWhenTheInstallerDoes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p := newPage(t, built(t, "A").files, nil)
	w.done(p, installLine)
	script := []byte("#!/bin/sh\n")
	w.writeFile(w.rootPath(), script, 0o755)
	if r := w.line(p, uninstallLine); r.code == 0 || strings.Contains(string(r.stderr), "again") { // no download broke: the same line would fail the same way
		t.Errorf("it exited %d with another program in the root's place, or says to paste the line again\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	if got, err := os.ReadFile(w.rootPath()); err != nil || !bytes.Equal(got, script) {
		t.Errorf("the script in the root's place holds %q (%v); want it untouched", got, err)
	}
	if exists(w.installerPath()) {
		t.Errorf("%s is left, though it is the installer's", w.installerPath())
	}
	w.nothingLeft()
}

// A shell runs a script while it is still coming down: one cut short after any
// line must do nothing at all.
func TestAScriptCutShortRunsNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	p := newPage(t, built(t, "A").files, nil)
	for _, name := range []string{"../../../../install.sh", "../../../../uninstall.sh"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Error(err)
			continue
		}
		lines := strings.SplitAfter(strings.TrimRight(p.local(string(data)), "\n"), "\n")
		sh := func(script string) {
			w.feed(strings.NewReader(script), "/bin/sh", w.shellEnv())
		}
		before := w.strict()
		for n := 1; n < len(lines); n++ {
			sh(strings.Join(lines[:n], ""))
			if asked := p.askedFor(); len(asked) != 0 {
				t.Fatalf("%s cut after line %d of %d asked for %q", name, n, len(lines), asked)
			}
		}
		w.same(before, w.strict(), name+" cut short wrote")
		sh(strings.Join(lines, ""))
		if !slices.Contains(p.askedFor(), sumsName) {
			t.Errorf("control: %s whole asked for no release (%q)", name, p.askedFor())
		}
		p.mu.Lock()
		p.asked = nil
		p.mu.Unlock()
	}
}

// Choosing space must not replace a working install if Git or the new program fails.
func TestOnlyChoosingSpaceNeedsWorkingGit(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, tool := range []string{"/bin/sh", "/bin/rm", "/bin/chmod", "/usr/bin/curl", "/usr/bin/uname", "/usr/bin/mktemp", "/usr/bin/sed"} {
		if err := os.Symlink(tool, filepath.Join(w.aux, filepath.Base(tool))); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"git", "brew", "xcode-select"} {
		w.writeFile(filepath.Join(w.aux, name), []byte(`#!/bin/sh
echo "${0##*/} $*" >>"${0%/*}/calls"
case "${0##*/} $*" in
"brew install git") [ -f "${0%/*}/allowed" ] || { echo "request cancelled" >&2; exit 19; }
 /bin/ln -s "$0" "${0%/*}/git" ;;
"git --version"|"git version") echo "broken Git client" >&2; exit 1 ;;
*) exit 1 ;;
esac
`), 0o755)
	}
	next := t.TempDir()
	env := w.withPath(w.aux+":"+next, "https_proxy=http://127.0.0.1:1", "HTTPS_PROXY=http://127.0.0.1:1")
	a, b := built(t, "A"), built(t, "B")
	line := func(p *page, args string) result {
		return w.run("/bin/sh", env, "-c", p.local(installLine+args))
	}
	components := func(r result, want []string) {
		t.Helper()
		var obj map[string]json.RawMessage
		var actual []string
		if json.Unmarshal(r.stdout, &obj) != nil || json.Unmarshal(obj["components"], &actual) != nil || actual == nil || !slices.Equal(actual, want) {
			t.Errorf("installed components %#v; want %#v", actual, want)
		}
	}
	r := line(newPage(t, a.files, nil), "")
	components(r, []string{})
	if r.code != 0 {
		t.Fatalf("plain install: %d, %s %s", r.code, r.stdout, r.stderr)
	}
	trace := filepath.Join(w.aux, "calls")
	for _, file := range []string{trace, filepath.Join(w.home, ".mingos/bin/space.json"), filepath.Join(w.home, ".mingos/bin/mingos-space")} {
		if _, err := os.Lstat(file); !os.IsNotExist(err) {
			t.Fatalf("plain install left %s (%v)", file, err)
		}
	}

	before := timeless(snapshot(w.home))
	unchanged := func() {
		t.Helper()
		w.nothingLeft()
		w.same(before, timeless(snapshot(w.home)), "failed selection changed the install")
		v := w.run(w.rootPath(), env, "install", "--version").says(t, 0, installerProg)
		if got := str(t, v, "commit"); got != a.commit {
			t.Errorf("installer reports commit %s, want %s", got, a.commit)
		}
	}
	p := newPage(t, b.files, nil)
	const selectSpace = " -s -- install space"
	git := filepath.Join(w.aux, "git")
	if err := os.Remove(git); err != nil {
		t.Fatal(err)
	}
	gitError := func(r result) string {
		t.Helper()
		var e struct{ Code, Message, Hint string }
		if r.code != 3 || json.Unmarshal(r.stdout, &e) != nil || e.Code != "git_unavailable" || !strings.Contains(strings.ToLower(e.Message+e.Hint), "git") {
			t.Errorf("want a Git failure, got %d, %s %s", r.code, r.stdout, r.stderr)
		}
		return e.Message + e.Hint
	}
	if runtime.GOOS == "darwin" {
		why := gitError(line(p, selectSpace))
		for _, key := range []string{"exit status 19", "request cancelled", "https://git-scm.com/downloads", "same line", "allow", "nothing"} {
			if !strings.Contains(strings.ToLower(why), key) {
				t.Errorf("cancellation lacks %q: %s", key, why)
			}
		}
		unchanged()
		w.writeFile(filepath.Join(w.aux, "allowed"), nil, 0600)
	}
	w.writeFile(trace, nil, 0600)
	r = line(p, selectSpace)
	calls, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	reason := gitError(r)
	if runtime.GOOS == "darwin" {
		if _, after, ok := strings.Cut(string(calls), "brew install git\n"); !ok || !strings.Contains(after, "git ") {
			t.Errorf("want Git tried after brew succeeded, calls: %q", calls)
		}
	} else if !strings.Contains(reason, "https://git-scm.com/downloads") || strings.Contains(string(calls), "brew ") {
		t.Errorf("want only the Git download page, got %s, calls: %q", r.stdout, calls)
	}
	unchanged()
	w.writeFile(trace, nil, 0o644)
	if runtime.GOOS != "darwin" {
		if err := os.Symlink("brew", git); err != nil {
			t.Fatal(err)
		}
	}
	r = line(p, selectSpace)
	calls, err = os.ReadFile(trace)
	if err != nil || !strings.Contains(gitError(r), "broken Git client") || bytes.Contains(calls, []byte("brew ")) || bytes.Contains(calls, []byte("xcode-select --install")) {
		t.Errorf("a broken Git must be reported, not replaced: %s, calls %q (%v)", r.stdout, calls, err)
	}
	unchanged()
	w.writeFile(trace, nil, 0600)
	w.writeFile(filepath.Join(next, "git"), []byte(`#!/bin/sh
case "$*" in --version|version) echo 'git version 2.46.1';; *) exit 1;; esac
`), 0o755)

	broken := maps.Clone(b.files)
	name := relName("mingos-space")
	broken[name] = []byte("#!/bin/sh\nexit 7\n")
	broken[sumsName] = bytes.Replace(b.files[sumsName], []byte(sha(b.files[name])), []byte(sha(broken[name])), 1)
	r = line(newPage(t, broken, nil), selectSpace)
	var failed struct{ Code string }
	if r.code != 3 || json.Unmarshal(r.stdout, &failed) != nil || failed.Code != "release_wont_start" {
		t.Errorf("want release_wont_start for space, got %d, %s %s", r.code, r.stdout, r.stderr)
	}
	unchanged()
	r = line(p, selectSpace)
	components(r, []string{"space"})
	if r.code != 0 {
		t.Fatalf("choosing space with Git: %d, %s %s", r.code, r.stdout, r.stderr)
	}
	if got, err := os.ReadFile(trace); err != nil || bytes.Contains(got, []byte("brew ")) || bytes.Contains(got, []byte("xcode-select --install")) {
		t.Errorf("Git already works, calls: %q (%v)", got, err)
	}
	installed := func(rel release) {
		t.Helper()
		w.hasVersion(rel)
		v := w.run(w.rootPath(), env, "space", "--version").says(t, 0, "mingos-space")
		if got := str(t, v, "commit"); got != rel.commit {
			t.Errorf("space reports commit %s, want %s", got, rel.commit)
		}
	}
	installed(b)

	// A broken Git must not strand users on an old version when they paste the usual line.
	if err := os.Remove(filepath.Join(next, "git")); err != nil {
		t.Fatal(err)
	}
	gitError(line(p, " -s -- install all"))
	w.writeFile(trace, nil, 0600)
	r = line(newPage(t, a.files, nil), "")
	if calls, err := os.ReadFile(trace); err != nil || len(calls) != 0 || r.code != 0 {
		t.Fatalf("plain update: exit %d, calls %q (%v), %s %s", r.code, calls, err, r.stdout, r.stderr)
	}
	components(r, []string{"space"})
	installed(a)

	// Removing one component by the uninstall line must not cost somebody all of mingos while it reports success.
	r = w.run("/bin/sh", env, "-c", newPage(t, a.files, nil).local(uninstallLine+" -s -- --components space"))
	if r.code != 0 {
		t.Errorf("removing space: %d, %s %s", r.code, r.stdout, r.stderr)
	}
	for _, file := range []string{".mingos/bin/mingos-space", ".mingos/bin/space.json"} {
		if exists(filepath.Join(w.home, file)) {
			t.Errorf("removing space left %s", file)
		}
	}
	w.nothingLeft()
	w.hasVersion(a)
}
