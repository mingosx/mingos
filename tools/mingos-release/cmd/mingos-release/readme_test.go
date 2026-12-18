//go:build (darwin && arm64) || (linux && (amd64 || arm64))

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// releasesURL is where README's steps download from (他要什么「`mingosx/mingos` 的发布
// 页上有第一版 `v0.1.0`」): below it, releases/download/<tag>/<name> and
// releases/latest/download/<name>.
const releasesURL = "https://github.com/mingosx/mingos/releases/"

// readmeRuns cuts README's shell steps for installing without the plugin
// out of its fenced code blocks (info string sh, bash, shell or zsh). A run
// belongs to one "## " section: it starts at the section's first shell
// block (preparation such as mkdir and cd included), goes through a block
// that downloads from the releases page, and ends at the first block from
// there that starts the installer with `install --from`. Blocks written
// for another system — naming a platform of the release other than this
// machine's, and not this machine's — are left out of this machine's run
// (README may give a block per system); a block naming none, or this one,
// is kept. A run left without its download or install block is another
// system's: counted in all, not returned.
func readmeRuns(readme, plat string) (runs [][]string, all int) {
	type block struct {
		text    string // "" for a block of another kind
		section int
	}
	var blocks []block
	inside, keep, section := false, false, 0
	var cur strings.Builder
	for _, line := range strings.Split(readme, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inside {
			if strings.HasPrefix(line, "## ") {
				section++
			}
			if info, ok := strings.CutPrefix(trimmed, "```"); ok {
				inside, keep = true, false
				switch strings.TrimSpace(info) {
				case "sh", "bash", "shell", "zsh":
					keep = true
				}
				cur.Reset()
			}
			continue
		}
		if trimmed == "```" {
			inside = false
			b := block{section: section}
			if keep {
				b.text = cur.String()
			}
			blocks = append(blocks, b)
			continue
		}
		cur.WriteString(line + "\n")
	}
	others := []string{"darwin_arm64", "linux_amd64", "linux_arm64", "windows_amd64"}
	elsewhere := func(text string) bool {
		if strings.Contains(text, plat) {
			return false
		}
		for _, o := range others {
			if strings.Contains(text, o) {
				return true
			}
		}
		return false
	}
	for i := 0; i < len(blocks); i++ {
		if !strings.Contains(blocks[i].text, releasesURL) {
			continue
		}
		all++
		if elsewhere(blocks[i].text) {
			continue // another system's download block: its run is not this machine's
		}
		start := i
		for start > 0 && blocks[start-1].section == blocks[i].section {
			start--
		}
		var run []string
		downloads, installs := false, false
		for j := start; j < len(blocks) && blocks[j].section == blocks[i].section; j++ {
			if blocks[j].text == "" || elsewhere(blocks[j].text) {
				continue
			}
			run = append(run, blocks[j].text)
			downloads = downloads || strings.Contains(blocks[j].text, releasesURL)
			if downloads && strings.Contains(blocks[j].text, "install --from") {
				installs = true
				if j > i {
					i = j
				}
				break
			}
		}
		if downloads && installs {
			runs = append(runs, run)
		}
	}
	return runs, all
}

// releasePage stands for GitHub's release download paths: like GitHub,
// releases/download/<tag>/<name> answers 302 to where the file lies, and
// releases/latest/download/<name> answers 302 to the tag's path; a client
// that does not follow redirects gets no file, and a tag other than the
// release's (v plus the version constant) gets 404.
type releasePage struct {
	mu    sync.Mutex
	files map[string][]byte
	tag   string
}

func (p *releasePage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch {
	case len(parts) == 3 && parts[0] == "latest" && parts[1] == "download":
		http.Redirect(w, r, "/download/"+p.tag+"/"+parts[2], http.StatusFound)
	case len(parts) == 3 && parts[0] == "download" && parts[1] == p.tag:
		http.Redirect(w, r, "/objects/"+parts[2], http.StatusFound)
	case len(parts) == 2 && parts[0] == "objects" && p.files[parts[1]] != nil:
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(p.files[parts[1]])
	default:
		http.NotFound(w, r)
	}
}

// userShell is the shell a person on this system pastes README's steps
// into, interactive as a terminal's is: zsh on macOS, bash on Linux —
// without start-up files. Interactive matters: an interactive zsh does not
// take # as a comment (INTERACTIVE_COMMENTS is off), so `check && # note`
// leaves the next line to run whatever the check said (seen 2026-12-16,
// zsh on macOS 27.2).
func userShell() []string {
	if runtime.GOOS == "darwin" {
		return []string{"/bin/zsh", "-f", "-i"}
	}
	return []string{"/bin/bash", "--noprofile", "--norc", "-i"}
}

// runSteps runs one run of README's blocks as they are pasted: the blocks'
// lines are typed into one interactive shell on its standard input (see
// userShell), so within a block every line runs whatever the one before
// did (no errexit — a block pasted into a terminal, or handed to an AI as
// one command, runs on); between blocks the run stops when a block's last
// command failed, as a person stops before pasting the next block after
// an error. The releases page is served by page; a fresh home, an empty
// working directory, the network closed to everything but the page.
func runSteps(t *testing.T, w *world, dir string, run []string, pageURL string) ([]byte, error, string) {
	t.Helper()
	home, cwd, scripts := filepath.Join(dir, "home"), filepath.Join(dir, "cwd"), filepath.Join(dir, "steps")
	for _, d := range []string{home, cwd, scripts} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	typed := ""
	for j, block := range run {
		typed += strings.ReplaceAll(block, releasesURL, pageURL+"/")
		if !strings.HasSuffix(typed, "\n") {
			typed += "\n"
		}
		typed += fmt.Sprintf("[ $? -eq 0 ] || exit %d\n", 100+j)
	}
	typed += "exit 0\n"
	w.write(filepath.Join(scripts, "typed.txt"), typed)
	sh := userShell()
	cmd := exec.Command(sh[0], sh[1:]...)
	cmd.Stdin = strings.NewReader(typed)
	cmd.Dir = cwd
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TMPDIR=" + w.tmp, "LC_ALL=C", "PS1=", "PROMPT=", "no_proxy=127.0.0.1,localhost", "NO_PROXY=127.0.0.1,localhost"}
	for _, k := range proxyVars {
		cmd.Env = append(cmd.Env, k+"="+closedProxy)
	}
	out, err := cmd.CombinedOutput()
	return out, err, home
}

// Intent 他要什么「README 写清不经插件怎么装的三步（下载、核对校验和、让安装程序从下载目录装），AI 照着做与人照着做都装
// 得上」(not in 测什么's list; caught here as the dispatch asks); 怎么做「README 中英两种文字
// 照现有写法，加不经插件的三步装法」; 他要什么「没签名，只防损坏」(the checksum step is the one
// protection this version has).
// Oracle: README's shell steps run as written on this machine, in the
// shell a person here uses (zsh on macOS, bash on Linux), each run of
// blocks (see readmeRuns) typed into one interactive shell as pasted (see
// runSteps: no errexit within a block). The
// downloads come from a local server standing for the releases page —
// README's https://github.com/mingosx/mingos/releases/ rewritten to its
// http://127.0.0.1 address; it answers with 302 redirects as GitHub does
// and serves the harness's own build of head (this test does not depend on
// the tool), SHA256SUMS listing all eight programs as the real release
// does, only under v0.1.0 (a README naming another tag gets 404). The network is closed to anything
// else (every proxy variable points at a closed local port), HOME is a
// fresh fake home, PATH /usr/bin:/bin, the working directory empty. Each
// run ends 0 and leaves the root at <home>/.local/bin/mingos answering
// --version with head's commit. Then the same run against a page whose
// installer for this machine is a script that only leaves a marker
// (SHA256SUMS unchanged): the run must fail and never start it — no
// marker, no root. And the same run against a page whose installer is
// that marker script with SHA256SUMS vouching for it, but whose FORMAT has
// one byte changed (its line in SHA256SUMS that of the right FORMAT): the
// run must fail before it starts the installer — no marker, no root —
// which it does only when it downloads FORMAT and checks it with the rest
// (intent 2026-12-18 测什么「⑧…四段装法都下 `FORMAT` 并核它」「改一个字节 → 过不了」). At
// least one run must be for this machine. A README
// step that insists on https (curl --proto '=https') cannot run against
// the local page; that is a limit of this stand-in, not of README.
//
//mingos:tier 2
func TestReadmeInstallStepsInstallTheReleaseAsWritten(t *testing.T) {
	setup(t)
	plat := runtime.GOOS + "_" + runtime.GOARCH
	runs, all := readmeRuns(string(shared.readme), plat)
	if len(runs) == 0 {
		t.Fatalf("README holds no shell steps for %s that download from %s and end with the installer's install --from (%d runs found for other systems)", plat, releasesURL, all)
	}
	w := newWorld(t, "plain")
	page := &releasePage{files: referenceFiles(t, "plain", w.seed.head), tag: "v" + w.seed.version}
	srv := httptest.NewServer(page)
	t.Cleanup(srv.Close)

	for i, run := range runs {
		t.Run(fmt.Sprint("run ", i+1), func(t *testing.T) {
			out, err, home := runSteps(t, w, filepath.Join(w.root, fmt.Sprint("readme-", i)), run, srv.URL)
			if err != nil {
				t.Fatalf("README's steps failed: %v\n--- steps ---\n%s\n--- output ---\n%s", err, strings.Join(run, "\n"), out)
			}
			v, err := exec.Command(filepath.Join(home, ".local", "bin", "mingos"), "--version").Output()
			if err != nil {
				t.Fatalf("after README's steps, %s/.local/bin/mingos --version: %v\n--- output of the steps ---\n%s", home, err, out)
			}
			var id struct {
				Commit string `json:"commit"`
			}
			if err := json.Unmarshal(v, &id); err != nil || id.Commit != w.seed.head {
				t.Errorf("after README's steps the root says %s; want commit %s", v, w.seed.head)
			}

			dir := filepath.Join(w.root, fmt.Sprint("readme-bad-", i))
			marker := filepath.Join(dir, "the-unverified-installer-ran")
			page.mu.Lock()
			good := page.files
			bad := map[string][]byte{}
			for n, d := range good {
				bad[n] = d
			}
			bad["mingos-install_"+plat] = []byte("#!/bin/sh\n: > '" + marker + "'\n")
			page.files = bad
			page.mu.Unlock()
			out, err, home = runSteps(t, w, dir, run, srv.URL)
			page.mu.Lock()
			page.files = good
			page.mu.Unlock()
			for _, p := range refusedTampered("README's steps", out, err, marker, home) {
				t.Error(p)
			}

			dir = filepath.Join(w.root, fmt.Sprint("readme-format-", i))
			marker = filepath.Join(dir, "the-installer-ran-past-a-changed-FORMAT")
			page.mu.Lock()
			page.files = bdFormatTampered(t, good, plat, marker)
			page.mu.Unlock()
			out, err, home = runSteps(t, w, dir, run, srv.URL)
			page.mu.Lock()
			page.files = good
			page.mu.Unlock()
			for _, p := range refusedTampered("README's steps with FORMAT changed", out, err, marker, home) {
				t.Error(p)
			}
		})
	}
}

// bdFormatTampered is the release page good with FORMAT changed in one
// byte ("1\n" → "2\n") while SHA256SUMS keeps FORMAT's right line, and
// this machine's installer replaced by a script leaving marker, which
// SHA256SUMS vouches for (its line recomputed): only a check of FORMAT
// stops a run before that script.
func bdFormatTampered(t *testing.T, good map[string][]byte, plat, marker string) map[string][]byte {
	t.Helper()
	if string(good[bdFormatName]) != bdFormatContent {
		t.Fatalf("the page's FORMAT is %q; want %q to change", good[bdFormatName], bdFormatContent)
	}
	out := map[string][]byte{}
	for n, d := range good {
		out[n] = d
	}
	inst := "mingos-install_" + plat
	script := []byte("#!/bin/sh\n: > '" + marker + "'\n")
	out[inst] = script
	out[bdFormatName] = []byte("2\n")
	var sums strings.Builder
	found := false
	for _, line := range strings.Split(strings.TrimRight(string(good[sumsName]), "\n"), "\n") {
		if strings.HasSuffix(line, "  "+inst) {
			line, found = sha(script)+"  "+inst, true
		}
		sums.WriteString(line + "\n")
	}
	if !found || !strings.Contains(sums.String(), "  "+bdFormatName+"\n") {
		t.Fatalf("the page's SHA256SUMS lacks a line for %s or FORMAT:\n%s", inst, good[sumsName])
	}
	out[sumsName] = []byte(sums.String())
	return out
}

// refusedTampered is the judgement on a run of README's steps against a
// page whose installer SHA256SUMS does not vouch for: the run must fail
// visibly, never start that installer (its marker absent), and install
// nothing.
// It returns what does not hold.
func refusedTampered(what string, out []byte, err error, marker, home string) []string {
	var p []string
	if err == nil {
		p = append(p, fmt.Sprintf("%s ended 0 with an installer SHA256SUMS does not vouch for\n--- output ---\n%s", what, out))
	}
	if exists(marker) {
		p = append(p, what+" ran an installer before checking it against SHA256SUMS")
	}
	if exists(filepath.Join(home, ".local", "bin", "mingos")) {
		p = append(p, what+" installed from a release that does not check out")
	}
	return p
}

// sampleReadme is a README of the shape the README test must accept: one
// "## " section, a block per system, each preparing a download directory,
// downloading four files (FORMAT among them unless format is false),
// checking them, starting the installer. curlFlags and format let the
// control break it.
func sampleReadme(curlFlags string, format bool) string {
	block := func(plat string) string {
		formatLine := ""
		if format {
			formatLine = "curl " + curlFlags + " " + releasesURL + "download/v0.1.0/FORMAT\n"
		}
		return "```sh\nmkdir -p ~/mingos-download && cd ~/mingos-download\n" +
			"curl " + curlFlags + " " + releasesURL + "download/v0.1.0/mingos_" + plat + "\n" +
			"curl " + curlFlags + " " + releasesURL + "download/v0.1.0/mingos-install_" + plat + "\n" +
			"curl " + curlFlags + " " + releasesURL + "download/v0.1.0/SHA256SUMS\n" + formatLine +
			"shasum -a 256 -c --ignore-missing SHA256SUMS &&\n" +
			"  chmod +x mingos-install_" + plat + " &&\n" +
			"  ./mingos-install_" + plat + " install --from \"$PWD\"\n```\n"
	}
	return "# mingos\n\n## Install without the plugin\n\n### macOS\n\n" + block("darwin_arm64") +
		"\n### Linux\n\n" + block("linux_amd64") + "\n" + block("linux_arm64") +
		"\n## License\n\n```sh\necho not a step\n```\n"
}

// The README test's own control (测试标准「1.6」: the check must be seen to
// accept the right thing before its refusals mean anything).
// Oracle: on a sample README with a block per system in one section,
// readmeRuns finds exactly one run for this machine, three in all; that
// run installs the reference release of head from the local releases page
// and leaves a root answering head's commit; against a page whose installer
// SHA256SUMS does not vouch for, the same run fails without starting it;
// the same README without curl's -L (redirects not followed) fails; against
// a page whose FORMAT has one byte changed (installer a vouched-for marker
// script, see bdFormatTampered) that run fails without starting it, while
// the same sample without the FORMAT download runs the marker script (the
// FORMAT check is what tells them apart); the judgement on tampered runs
// (refusedTampered) speaks on each of its three conditions alone.
//
//mingos:tier 2
func TestHarnessReadmeOracleJudgesRightAndWrongReadmes(t *testing.T) {
	setup(t)
	plat := runtime.GOOS + "_" + runtime.GOARCH
	runs, all := readmeRuns(sampleReadme("-fsSLO", true), plat)
	if len(runs) != 1 || all != 3 {
		t.Fatalf("readmeRuns found %d runs for %s, %d in all; want 1 and 3", len(runs), plat, all)
	}
	w := newWorld(t, "plain")
	page := &releasePage{files: referenceFiles(t, "plain", w.seed.head), tag: "v" + w.seed.version}
	srv := httptest.NewServer(page)
	t.Cleanup(srv.Close)
	out, err, home := runSteps(t, w, filepath.Join(w.root, "sample-good"), runs[0], srv.URL)
	if err != nil {
		t.Fatalf("the right sample's steps failed: %v\n%s", err, out)
	}
	v, err := exec.Command(filepath.Join(home, ".local", "bin", "mingos"), "--version").Output()
	if err != nil || !strings.Contains(string(v), w.seed.head) {
		t.Errorf("after the right sample's steps the root says %s (%v); want commit %s", v, err, w.seed.head)
	}
	bad, _ := readmeRuns(sampleReadme("-fsSO", true), plat)
	if _, err, _ := runSteps(t, w, filepath.Join(w.root, "sample-bad"), bad[0], srv.URL); err == nil {
		t.Errorf("a README whose curl does not follow redirects passed")
	}

	// The right sample against an installer SHA256SUMS does not vouch for:
	// the run fails and never starts it.
	marker := filepath.Join(w.root, "sample-unverified-ran")
	page.mu.Lock()
	good := page.files
	tampered := map[string][]byte{}
	for n, d := range good {
		tampered[n] = d
	}
	tampered["mingos-install_"+plat] = []byte("#!/bin/sh\n: > '" + marker + "'\n")
	page.files = tampered
	page.mu.Unlock()
	_, err, home = runSteps(t, w, filepath.Join(w.root, "sample-tampered"), runs[0], srv.URL)
	page.mu.Lock()
	page.files = good
	page.mu.Unlock()
	if p := refusedTampered("the right sample", nil, err, marker, home); len(p) != 0 {
		t.Errorf("the right sample against a tampered installer is judged wrong: %q", p)
	}

	// FORMAT changed in one byte: the sample that downloads FORMAT stops
	// before the installer; the one that does not runs it.
	noFormat, _ := readmeRuns(sampleReadme("-fsSLO", false), plat)
	for _, row := range []struct {
		name    string
		run     []string
		refused bool
	}{{"with FORMAT", runs[0], true}, {"without FORMAT", noFormat[0], false}} {
		dir := filepath.Join(w.root, "sample-format-"+strings.ReplaceAll(row.name, " ", "-"))
		marker := filepath.Join(dir, "ran-past-a-changed-FORMAT")
		page.mu.Lock()
		page.files = bdFormatTampered(t, good, plat, marker)
		page.mu.Unlock()
		_, err, home := runSteps(t, w, dir, row.run, srv.URL)
		page.mu.Lock()
		page.files = good
		page.mu.Unlock()
		if p := refusedTampered(row.name, nil, err, marker, home); (len(p) == 0) != row.refused {
			t.Errorf("the sample %s against a changed FORMAT: refusedTampered says %q; want it refused: %v", row.name, p, row.refused)
		}
	}
	// Each of refusedTampered's three conditions alone makes it speak.
	ranMarker := filepath.Join(w.root, "judge-ran")
	w.write(ranMarker, "")
	installedHome := filepath.Join(w.root, "judge-home")
	w.write(filepath.Join(installedHome, ".local", "bin", "mingos"), "")
	failed := errors.New("exit status 101")
	for name, args := range map[string]struct {
		err          error
		marker, home string
	}{
		"ended 0":          {nil, filepath.Join(w.root, "none"), filepath.Join(w.root, "none")},
		"ran it":           {failed, ranMarker, filepath.Join(w.root, "none")},
		"installed a root": {failed, filepath.Join(w.root, "none"), installedHome},
	} {
		if p := refusedTampered(name, nil, args.err, args.marker, args.home); len(p) != 1 {
			t.Errorf("refusedTampered on a run that only %s says %q; want exactly that", name, p)
		}
	}
}

// bdReadme is the module's README as it is in the working tree.
func bdReadme(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(projectRoot(t), "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// bdFence is one fenced code block of a README: its info string and text.
type bdFence struct{ info, text string }

func bdFences(readme string) []bdFence {
	var out []bdFence
	inside := false
	var cur bdFence
	for _, line := range strings.Split(readme, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inside {
			if info, ok := strings.CutPrefix(trimmed, "```"); ok {
				inside, cur = true, bdFence{info: strings.TrimSpace(info)}
			}
			continue
		}
		if trimmed == "```" {
			inside = false
			out = append(out, cur)
			continue
		}
		cur.text += line + "\n"
	}
	return out
}

// bdSystems are README's four install sections (intent ⑦「README 补 Windows 手动装法」
// and the release's four systems): the label the section carries and the
// platform part of its file names.
var bdSystems = []struct{ label, plat string }{
	{"macOS (Apple silicon)", "darwin_arm64"},
	{"Linux (x86-64)", "linux_amd64"},
	{"Linux (ARM64)", "linux_arm64"},
	{"Windows (x86-64)", "windows_amd64"},
}

// bdInstallProblems judges README's install sections, one per system: its
// label is there; exactly one code block downloads that system's root
// from releases/latest/download/, and that block also downloads the
// installer, SHA256SUMS and FORMAT from there, checks the fingerprints
// (shasum -a 256 -c or sha256sum -c; on Windows Get-FileHash against
// SHA256SUMS) and installs with the installer's install --from.
func bdInstallProblems(readme string) []string {
	var p []string
	latest := releasesURL + "latest/download/"
	for _, sys := range bdSystems {
		if !strings.Contains(readme, sys.label) {
			p = append(p, sys.label+": no section of that label")
		}
		exe := ""
		if strings.HasPrefix(sys.plat, "windows") {
			exe = ".exe"
		}
		var blocks []string
		for _, f := range bdFences(readme) {
			if strings.Contains(f.text, latest+"mingos_"+sys.plat+exe) {
				blocks = append(blocks, f.text)
			}
		}
		if len(blocks) != 1 {
			p = append(p, fmt.Sprintf("%s: %d code blocks download %s; want exactly one", sys.label, len(blocks), "mingos_"+sys.plat+exe))
			continue
		}
		b := blocks[0]
		for _, name := range []string{"mingos-install_" + sys.plat + exe, sumsName, bdFormatName} {
			if !strings.Contains(b, latest+name) {
				p = append(p, sys.label+": the block does not download "+name+" from "+latest)
			}
		}
		if exe == "" {
			if !strings.Contains(b, "shasum -a 256 -c") && !strings.Contains(b, "sha256sum -c") {
				p = append(p, sys.label+": the block does not check SHA256SUMS with shasum -a 256 -c or sha256sum -c")
			}
		} else if !strings.Contains(b, "Get-FileHash") || strings.Count(b, sumsName) < 2 {
			p = append(p, sys.label+": the block does not check the files with Get-FileHash against SHA256SUMS")
		}
		if !strings.Contains(b, "install --from") {
			p = append(p, sys.label+": the block does not install with the installer's install --from")
		}
	}
	return p
}

// bdSampleInstall is a README of the shape bdInstallProblems must accept:
// a section per system, the Windows one in PowerShell; drop names a file
// (or "section") left out of the Windows section.
func bdSampleInstall(drop string) string {
	latest := releasesURL + "latest/download/"
	var b strings.Builder
	b.WriteString("# mingos\n\n## Install\n\n")
	for _, sys := range bdSystems[:3] {
		check := "shasum -a 256 -c --ignore-missing SHA256SUMS"
		if strings.HasPrefix(sys.plat, "linux") {
			check = "sha256sum -c --ignore-missing SHA256SUMS"
		}
		fmt.Fprintf(&b, "%s:\n\n```sh\ncurl -fsSLO %smingos_%s &&\n  curl -fsSLO %smingos-install_%s &&\n  curl -fsSLO %sSHA256SUMS &&\n  curl -fsSLO %sFORMAT &&\n  %s &&\n  ./mingos-install_%s install --from \"$PWD\"\n```\n\n",
			sys.label, latest, sys.plat, latest, sys.plat, latest, latest, check, sys.plat)
	}
	if drop == "section" {
		return b.String()
	}
	b.WriteString("Windows (x86-64):\n\n```powershell\n")
	for _, n := range []string{"mingos_windows_amd64.exe", "mingos-install_windows_amd64.exe", sumsName, bdFormatName} {
		if n != drop {
			fmt.Fprintf(&b, "Invoke-WebRequest -Uri %s%s -OutFile %s\n", latest, n, n)
		}
	}
	b.WriteString("foreach ($line in Get-Content SHA256SUMS) { $sum, $name = $line -split '  '; if ((Get-FileHash $name).Hash -ne $sum) { throw \"$name\" } }\n")
	b.WriteString(".\\mingos-install_windows_amd64.exe install --from \"$PWD\"\n")
	b.WriteString("if ($LASTEXITCODE -ne 0) { throw \"the installer exited $LASTEXITCODE\" }\n")
	b.WriteString("```\n")
	return b.String()
}

// Intent 测什么「⑦README 补 Windows 手动装法」:「Windows 那台照 README 里 Windows 那一段原文装成」;
// 「⑧README 不再写…」:「四段装法都下 `FORMAT` 并核它」; 怎么做「README 四段装法都多下这个文件并核它」.
// What this test can see on this machine is the shape of the four
// sections; the Mac or Linux one is also run as written
// (TestReadmeInstallStepsInstallTheReleaseAsWritten). The Windows one is
// not run here — no test of this package runs on Windows — and is run as
// written by the release workflow's Windows smoke job, on the real
// release (intent「四台冒烟……把 README 里对应系统那一段原文只换下载地址前缀照跑」).
// Oracle: the judge (bdInstallProblems) accepts a hand-written sample with
// four sections and refuses it with FORMAT left out of the Windows block,
// with the Windows section left out, with the check left out of a Linux
// block; then README itself has no problem.
func TestReadmeHasAnInstallSectionPerSystemDownloadingAndCheckingFORMAT(t *testing.T) {
	if p := bdInstallProblems(bdSampleInstall("")); len(p) != 0 {
		t.Fatalf("the judge refuses the right sample: %q", p)
	}
	for _, row := range []struct{ name, readme, want string }{
		{"Windows without FORMAT", bdSampleInstall(bdFormatName), "Windows (x86-64): the block does not download FORMAT"},
		{"no Windows section", bdSampleInstall("section"), "Windows (x86-64): no section"},
		{"a Linux block without the check", strings.Replace(bdSampleInstall(""), "sha256sum -c --ignore-missing SHA256SUMS &&\n  ./mingos-install_linux_arm64", "./mingos-install_linux_arm64", 1), "Linux (ARM64): the block does not check"},
	} {
		p := bdInstallProblems(row.readme)
		if !slices.ContainsFunc(p, func(s string) bool { return strings.HasPrefix(s, row.want) }) {
			t.Errorf("the judge on the sample %s says %q; want a problem starting %q", row.name, p, row.want)
		}
	}
	for _, p := range bdInstallProblems(bdReadme(t)) {
		t.Errorf("README: %s", p)
	}
}

// bdAttestProblems judges README's way to check where a release's files
// come from: a code block runs gh attestation verify with --repo
// mingosx/mingos and --signer-workflow naming the release workflow by its
// path (not a tag ref: no "@refs/tags/" anywhere in README), and README
// says to log in to gh first (gh auth login).
func bdAttestProblems(readme string) []string {
	var p []string
	var block string
	for _, f := range bdFences(readme) {
		if strings.Contains(f.text, "gh attestation verify") {
			block = f.text
			break
		}
	}
	if block == "" {
		return append(p, "no code block runs gh attestation verify")
	}
	if !strings.Contains(block, "--repo mingosx/mingos") {
		p = append(p, "gh attestation verify without --repo mingosx/mingos")
	}
	if !strings.Contains(block, "--signer-workflow mingosx/mingos/.github/workflows/release.yml") {
		p = append(p, "gh attestation verify without --signer-workflow mingosx/mingos/.github/workflows/release.yml")
	}
	if strings.Contains(readme, "@refs/tags/") {
		p = append(p, "README names a tag ref (@refs/tags/)")
	}
	// Review r1 中7, r2 低5: the files the verify blocks name, all of them
	// together, include the eight programs and FORMAT (测什么「每个文件（8 个程序
	// 加 `FORMAT`）照 README 的核法…都过」) — a block checking only the roots, or
	// leaving FORMAT out, is a gap. Checking SHA256SUMS as well is no gap:
	// whether the workflow attests it too is the workflow's business, and
	// the intent names the nine.
	var blocks []string
	for _, f := range bdFences(readme) {
		if strings.Contains(f.text, "gh attestation verify") {
			blocks = append(blocks, f.text)
		}
	}
	got := r2VerifiedFiles(blocks)
	if missing := slices.DeleteFunc(slices.Clone(wantNames), func(n string) bool { return n == sumsName || slices.Contains(got, n) }); len(missing) > 0 {
		p = append(p, fmt.Sprintf("the verify blocks leave out %q of the eight programs and FORMAT", missing))
	}
	if !strings.Contains(readme, "gh auth login") {
		p = append(p, "README does not say to log in to gh first (gh auth login)")
	}
	return p
}

// r2VerifiedFiles are the release's files the verify blocks name: a word
// that is a file name of the release, or a glob (* ?) matching some, as a
// shell or PowerShell loop over them would take them; sorted, each once.
func r2VerifiedFiles(blocks []string) []string {
	set := map[string]bool{}
	for _, b := range blocks {
		for _, tok := range strings.FieldsFunc(b, func(r rune) bool { return strings.ContainsRune(" \t\n;,()'\"`|&", r) }) {
			for _, n := range wantNames {
				if tok == n {
					set[n] = true
				} else if strings.ContainsAny(tok, "*?") {
					if ok, _ := filepath.Match(tok, n); ok {
						set[n] = true
					}
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(set))
}

// Intent 测什么「v0.1.0 带来源证明」:「每个文件（8 个程序加 `FORMAT`）照 README 的核法在四台上都过
// （`--signer-workflow` 指 `release.yml`，不指标签 ref）；改一个字节 → 过不了；README 写明核法要先登录
// gh」; 他要什么「README 写核法」. Whether the check passes on the real release, and
// fails on a changed byte, is seen only on GitHub (the smoke jobs and the
// main session); here, the text.
// Oracle: the judge accepts a hand-written right sample and refuses each
// mutation of it — no verify block, --repo dropped, --signer-workflow
// dropped, a tag ref added, the login line dropped, FORMAT or the
// installers or one system's root left out of the files checked — with
// exactly that problem, while checking SHA256SUMS as well passes; then
// README itself has no problem.
func TestReadmeSaysHowToCheckTheAttestationsAgainstTheReleaseWorkflow(t *testing.T) {
	good := "## Check where the files come from\n\nLog in to gh first: `gh auth login`.\n\n```sh\n" +
		"for f in mingos_* mingos-install_* FORMAT; do\n  gh attestation verify \"$f\" --repo mingosx/mingos --signer-workflow mingosx/mingos/.github/workflows/release.yml || break\ndone\n```\n"
	for name, right := range map[string]string{
		"the sample":                 good,
		"SHA256SUMS checked as well": strings.ReplaceAll(good, " FORMAT;", " FORMAT SHA256SUMS;"),
	} {
		if p := bdAttestProblems(right); len(p) != 0 {
			t.Fatalf("the judge refuses the right sample (%s): %q", name, p)
		}
	}
	for _, row := range []struct{ name, readme, want string }{
		{"no verify block", strings.ReplaceAll(good, "gh attestation verify", "echo"), "no code block runs gh attestation verify"},
		{"no --repo", strings.ReplaceAll(good, "--repo mingosx/mingos ", ""), "gh attestation verify without --repo mingosx/mingos"},
		{"no --signer-workflow", strings.ReplaceAll(good, " --signer-workflow mingosx/mingos/.github/workflows/release.yml", ""), "gh attestation verify without --signer-workflow mingosx/mingos/.github/workflows/release.yml"},
		{"a tag ref", strings.ReplaceAll(good, "release.yml", "release.yml@refs/tags/v0.1.0"), "README names a tag ref (@refs/tags/)"},
		{"no login", strings.ReplaceAll(good, "`gh auth login`", "nothing"), "README does not say to log in to gh first (gh auth login)"},
		{"FORMAT left out", strings.ReplaceAll(good, " FORMAT;", ";"), fmt.Sprintf("the verify blocks leave out %q of the eight programs and FORMAT", []string{"FORMAT"})},
		{"the installers left out", strings.ReplaceAll(good, " mingos-install_*", ""), fmt.Sprintf("the verify blocks leave out %q of the eight programs and FORMAT", []string{
			"mingos-install_darwin_arm64", "mingos-install_linux_amd64", "mingos-install_linux_arm64", "mingos-install_windows_amd64.exe"})},
		{"one system's root left out", strings.ReplaceAll(good, "mingos_* ", "mingos_darwin_arm64 mingos_linux_amd64 mingos_linux_arm64 "), fmt.Sprintf("the verify blocks leave out %q of the eight programs and FORMAT", []string{"mingos_windows_amd64.exe"})},
	} {
		if p := bdAttestProblems(row.readme); !slices.Equal(p, []string{row.want}) {
			t.Errorf("the judge on the sample %s says %q; want exactly %q", row.name, p, row.want)
		}
	}
	for _, p := range bdAttestProblems(bdReadme(t)) {
		t.Errorf("README: %s", p)
	}
}

// bdRunClaims are the ways README has said, per system, whether its
// programs or steps were ever run (README before intent 2026-12-18: 「Linux、
// Windows 的程序只编过、没在那两个系统上跑过」, "have never been run on those
// systems", "have not been run on Linux"); case is ignored.
var bdRunClaims = []string{"been run", "not run on", "只编过", "没跑过", "跑过"}

func bdRunClaimsIn(readme string) []string {
	var hits []string
	lower := strings.ToLower(readme)
	for _, c := range bdRunClaims {
		if strings.Contains(lower, c) {
			hits = append(hits, c)
		}
	}
	return hits
}

// Intent ⑧「README 不再写「只编过没跑过」这种随时会变的话，只写装法与核法——三系统冒烟是必过关、没跑过就公开
// 不了」, 测什么「⑧README 里没有逐系统「跑没跑过」的句子」.
// Oracle: the claims README carried before this intent (written out
// here) are each found; a clean install sentence holds none; README now
// holds none.
func TestReadmeMakesNoClaimAboutWhichSystemsWereRun(t *testing.T) {
	before := "- The Linux and Windows programs are built but have never been run on those\n  systems, and the Linux steps above have not been run on Linux.\n" +
		"- Linux、Windows 的程序只编过、没在那两个系统上跑过，上面 Linux 的步骤也没在 Linux 上跑过。\n"
	if got := bdRunClaimsIn(before); !slices.Equal(got, []string{"been run", "只编过", "跑过"}) {
		t.Fatalf("on README's old sentences the claims found are %q; want been run, 只编过, 跑过", got)
	}
	if got := bdRunClaimsIn("Paste the whole block at once; the installer says where the root went.\n"); len(got) != 0 {
		t.Fatalf("on a clean sentence the claims found are %q; want none", got)
	}
	if got := bdRunClaimsIn(bdReadme(t)); len(got) != 0 {
		t.Errorf("README still says which systems were run: %q", got)
	}
}

// Review r1 (code) 中3, review r12 中1 (the word-check judged a spelling,
// not the behaviour), review r14 中1 (the second report on how this test
// reaches the installer: rewriting README's own call to it, however
// spelled, can repair a broken README — so nothing of the block is
// rewritten now but the download prefix, as for the other README runs);
// intent 测什么「⑦Windows 那台照 README 里 Windows 那一段原文装成」, 不许弄坏「macOS、
// Linux、Windows 的冒烟任何一台红，都不摆给他」. PowerShell does not stop on a
// program's non-zero exit, and a script run with -File (pwsh here; the
// Windows smoke runs README's block with Windows PowerShell 5.1,
// powershell.exe — [裁] 18:12 ⑤) ends by its own last statement — so whether a
// failed install reads as a failure is a property of README's text, judged
// here by running it.
// Oracle: README's Windows block, its download prefix pointed at a local
// release page whose "installer" is a shell script that records it ran and
// exits with a given code, run with pwsh -NoProfile -NonInteractive
// -File, a home of its own and no way out but the local page: the script
// exiting 3 → pwsh exits non-zero; exiting 0 → pwsh exits 0 and the script
// ran (the control); FORMAT a byte off on the page → pwsh exits non-zero
// and the script never ran (the check before the installer). Without pwsh
// on PATH the test is skipped, which the entry lists as not processed.
//
// The test's own premise, not README's (review r15 中1): a download cannot
// make a file executable on macOS or Linux, so the "installer" is put in
// the download directory beforehand, empty and mode 0755, and the block's
// Invoke-WebRequest -OutFile overwrites its content and keeps its mode —
// .NET's behaviour on Unix, measured with pwsh 7.7.0 on macOS (darwin/arm64)
// on 2026-12-18; on the hosted Linux machines not measured. The download
// directory's name, mingos-download under the home, is a second copy of
// README's. After the run the test checks the premise held: the file put
// there (held by a second hard link, so a file deleted and made again is
// told apart even when the system hands out its old number) is still that
// file, still executable, and holds the bytes the page served — so a
// README that removes it first, downloads to another name, or uses another
// directory is reported as the premise broken, not as README wrong; adding
// chmod to README is no fix for that (Windows has none).
// What this test promises, and what not (reviews r15, r16 — the third
// report on this test, so its promise is drawn here instead of chasing
// each README a Unix machine runs differently): it judges that the block
// passes a failed install on, and stops before the installer when a check
// fails. Whether each step of the block works on Windows — a step only
// Unix has (an absolute /bin/chmod, .NET's SetUnixFileMode) passes here —
// is judged where it can be, by the Windows smoke of release.yml.
// Known blind spot (review r15 低1): were the premise to break, pwsh on
// macOS hands a non-executable file to the desktop's open(1), outside the
// test's home; nothing here opens .exe files today.
//
//mingos:tier 2
func TestReadmeWindowsBlockFailsWhenTheInstallerFails(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		// A missing premise, not a verdict (测试标准「测试入口」: 前提缺失 is
		// not processed; review r13 低2): the entry lists the skip.
		t.Skipf("pwsh is not on PATH: README's Windows block cannot be run here (%v)", err)
	}
	var block string
	for _, f := range bdFences(bdReadme(t)) {
		if strings.Contains(f.text, releasesURL+"latest/download/mingos_windows_amd64.exe") {
			block = f.text
		}
	}
	if block == "" {
		t.Fatal("README has no block downloading mingos_windows_amd64.exe")
	}
	for _, row := range []struct {
		name      string
		exit      int
		spoil     bool // FORMAT a byte off on the page
		wantOK    bool
		wantStart bool // the installer stand-in ran
	}{
		{"the installer exits 3: the block fails", 3, false, false, true},
		{"control: the installer exits 0: the block succeeds", 0, false, true, true},
		{"FORMAT a byte off: the block fails before the installer", 0, true, false, false},
	} {
		t.Run(row.name, func(t *testing.T) {
			dir := t.TempDir()
			marker := filepath.Join(dir, "installer-ran")
			files := map[string][]byte{
				"mingos_windows_amd64.exe":         []byte("root stand-in\n"),
				"mingos-install_windows_amd64.exe": []byte(fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" > %q\nexit %d\n", marker, row.exit)),
				"FORMAT":                           []byte("1\n"),
			}
			var lines []string
			for _, n := range names(files) {
				lines = append(lines, sha(files[n])+"  "+n)
			}
			files["SHA256SUMS"] = []byte(strings.Join(lines, "\n") + "\n")
			if row.spoil {
				files["FORMAT"] = []byte("2\n")
			}
			// Whether the page ever served the installer (review r17): only
			// then is the premise checked below; a README that stops before
			// the download, or checks before it downloads, is judged by its
			// exit and the stand-in alone.
			var installerServed atomic.Bool
			page := &releasePage{files: files, tag: "v0.1.0"}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/objects/mingos-install_windows_amd64.exe") {
					installerServed.Store(true)
				}
				page.ServeHTTP(w, r)
			}))
			defer srv.Close()
			home := filepath.Join(dir, "home")
			download := filepath.Join(home, "mingos-download")
			if err := os.MkdirAll(download, 0o755); err != nil {
				t.Fatal(err)
			}
			pre := filepath.Join(download, "mingos-install_windows_amd64.exe")
			if err := os.WriteFile(pre, nil, 0o755); err != nil {
				t.Fatal(err)
			}
			keep := filepath.Join(dir, "installer-kept")
			if err := os.Link(pre, keep); err != nil {
				t.Fatal(err)
			}
			// PATH holds a directory with pwsh alone in it.
			bin := filepath.Join(dir, "bin")
			if err := os.MkdirAll(bin, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(pwsh, filepath.Join(bin, "pwsh")); err != nil {
				t.Fatal(err)
			}
			script := filepath.Join(dir, "windows.ps1")
			if err := os.WriteFile(script, []byte(strings.ReplaceAll(block, releasesURL, srv.URL+"/")), 0o644); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, pwsh, "-NoProfile", "-NonInteractive", "-File", script)
			cmd.Dir = dir
			cmd.Env = []string{"HOME=" + home, "PATH=" + bin, "TMPDIR=" + dir, "POWERSHELL_TELEMETRY_OPTOUT=1", "POWERSHELL_UPDATECHECK=Off", "DOTNET_CLI_TELEMETRY_OPTOUT=1"}
			// No way out but the local page (review r13 低3): the proxies point
			// at a closed port, as for the other README runs.
			for _, k := range proxyVars {
				cmd.Env = append(cmd.Env, k+"="+closedProxy)
			}
			cmd.Env = append(cmd.Env, "NO_PROXY=127.0.0.1,localhost", "no_proxy=127.0.0.1,localhost")
			out, err := cmd.CombinedOutput()
			if ctx.Err() != nil {
				t.Fatalf("pwsh did not end within 90 seconds:\n%s", out)
			}
			// The premise (see above), on each row whose run fetched the
			// installer from the page.
			kept, kerr := os.Stat(keep)
			now, serr := os.Stat(pre)
			got, _ := os.ReadFile(keep)
			if installerServed.Load() && (kerr != nil || serr != nil || !os.SameFile(kept, now) || now.Mode().Perm()&0o111 == 0 || !bytes.Equal(got, files["mingos-install_windows_amd64.exe"])) {
				t.Fatalf("the test's premise broke, not necessarily README: %s is not the executable file put there before the block ran, holding what the page served (stat %v, %v); README removing it, downloading elsewhere or into another directory breaks it — chmod in README is no fix, Windows has none\n%s", pre, kerr, serr, out)
			}
			ok := err == nil
			var exitErr *exec.ExitError
			if err != nil && !errors.As(err, &exitErr) {
				t.Fatalf("pwsh could not be run: %v\n%s", err, out)
			}
			if ok != row.wantOK {
				t.Errorf("pwsh -File on README's Windows block exited ok=%v; want ok=%v\n%s", ok, row.wantOK, out)
			}
			if _, err := os.Stat(marker); (err == nil) != row.wantStart {
				t.Errorf("the installer stand-in ran: %v; want %v\n%s", err == nil, row.wantStart, out)
			}
		})
	}
}

// Intent [裁] 2026-12-18 18:12 ⑤「README 的 Windows 那一段要在 Windows PowerShell 5.1 上照样
// 成立（客户的桌面 Windows 一定有的是 5.1，7 要另装），失败用 `throw`、不用 `exit`（`exit` 会关
// 掉他粘贴进去的那扇窗）」. No Windows PowerShell 5.1 runs here; what is judged
// is README's PowerShell blocks as PowerShell's own parser reads them
// (System.Management.Automation.Language.Parser, by the pwsh on this
// machine — review r24: a text search over PowerShell was refused by
// aliases, comments, quoting and line continuations, the second time a
// text judge of shell meaning was reported, so the parser judges now):
//   - no exit statement, no [Environment]::Exit: both close the window he
//     pasted into; fail with throw
//   - none of the syntax PowerShell 7 added: the pipeline chain operators
//     && and ||, the ternary ? :, ?? and ??=, ?. and ?[]
//   - none of the parameters and commands PowerShell 7 added, by the
//     command they belong to (aliases resolved: iwr, curl, wget are
//     Invoke-WebRequest in 5.1): Invoke-WebRequest -SkipCertificateCheck,
//     -NoProxy, -Resume, -MaximumRetryCount, -RetryIntervalSec,
//     -SkipHttpErrorCheck; ForEach-Object -Parallel; ConvertFrom-Json
//     -AsHashtable; Test-Json; $PSNativeCommandUseErrorActionPreference
//   - every Invoke-WebRequest says -UseBasicParsing (not :$false): since
//     the 2025-12 security update for CVE-2025-54100, 5.1 asks for a
//     confirmation before parsing a page without it — a stop he cannot
//     answer in a pasted block
//   - $ProgressPreference is 'SilentlyContinue' (any quoting, any case)
//     when the first download starts, set by an assignment before it and
//     not set back: 5.1 redraws the bar per chunk and the program
//     downloads slow down many times over (the tester's choice the [裁]
//     left to the tree).
//
// The lists are what this judge knows, not every difference between the
// two versions; whether a block runs on 5.1 is judged by the Windows smoke,
// which runs README's text with powershell.exe
// (TestSmokeRunsReadmesWindowsBlockWithWindowsPowerShell). Without pwsh the
// test is skipped: the entry lists it as not processed.
// Oracle: the judge refuses hand-written blocks, each breaking one rule
// (review r24's spellings among them), and accepts right ones written
// several ways; then every PowerShell block of README has no problem.
//
//mingos:tier 2
func TestReadmeWindowsBlockIsWindowsPowerShell51AndFailsWithThrow(t *testing.T) {
	pwsh, err := exec.LookPath("pwsh")
	if err != nil {
		t.Skipf("pwsh is not on PATH: PowerShell's parser is not here (%v)", err)
	}
	judge := func(block string) []string {
		t.Helper()
		p, err := r24PS51Problems(pwsh, t.TempDir(), block)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	head := "& {\n  $ErrorActionPreference = 'Stop'\n"
	tail := "  .\\x.exe install --from \"$PWD\"\n  if ($LASTEXITCODE -ne 0) { throw \"the installer exited $LASTEXITCODE\" }\n}\n"
	dl := "  Invoke-WebRequest -UseBasicParsing -Uri https://example.invalid/a -OutFile a\n"
	off := "  $ProgressPreference = 'SilentlyContinue'\n"
	for name, good := range map[string]string{
		"plain":                              head + off + dl + tail,
		"double quotes, no space":            head + "  $progresspreference=\"silentlycontinue\"\n" + dl + tail,
		"an alias, a continuation":           head + off + "  iwr `\n    -UseBasicParsing -Uri https://example.invalid/a -OutFile a\n" + tail,
		"Group-Object -AsHashtable is 5.1's": head + off + dl + "  $h = Get-ChildItem | Group-Object Name -AsHashtable\n" + tail,
		"a comment naming exit":              head + off + dl + "  # don't exit here\n" + tail,
	} {
		if p := judge(good); len(p) != 0 {
			t.Errorf("the judge refuses the right sample %q: %q", name, p)
		}
	}
	for _, row := range []struct{ name, block, want string }{
		{"exit on failure", head + off + dl + "  .\\x.exe install --from \"$PWD\"\n  if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }\n}\n", "exit"},
		{"exit hard against a brace", head + off + dl + "  if ($LASTEXITCODE -ne 0) {exit}\n}\n", "exit"},
		{"[Environment]::Exit", head + off + dl + "  [Environment]::Exit(1)\n}\n", "Exit"},
		{"exit inside a string's subexpression", head + off + dl + "  \"$(exit 1)\"\n}\n", "exit"},
		{"||", head + off + dl + "  .\\x.exe install --from \"$PWD\" || throw 'x'\n}\n", "&&"},
		{"ternary", head + off + "  $u = $true ? 'a' : 'b'\n" + dl + tail, "ternary"},
		{"??", head + off + "  $u = $x ?? 'a'\n" + dl + tail, "??"},
		{"iwr without -UseBasicParsing", head + off + "  iwr -Uri https://example.invalid/a -OutFile a\n" + tail, "UseBasicParsing"},
		{"-UseBasicParsing:$false", head + off + "  Invoke-WebRequest -UseBasicParsing:$false -Uri https://example.invalid/a -OutFile a\n" + tail, "UseBasicParsing"},
		{"-MaximumRetryCount", head + off + "  Invoke-WebRequest -UseBasicParsing -MaximumRetryCount 3 -Uri https://example.invalid/a -OutFile a\n" + tail, "MaximumRetryCount"},
		{"ConvertFrom-Json -AsHashtable", head + off + dl + "  $j = Get-Content a | ConvertFrom-Json -AsHashtable\n" + tail, "AsHashtable"},
		{"the progress bar left on", head + dl + tail, "ProgressPreference"},
		{"the progress bar off only after the first download", head + dl + off + tail, "ProgressPreference"},
		{"the progress bar set to Continue", head + "  $ProgressPreference = 'Continue'\n" + dl + tail, "ProgressPreference"},
		{"the progress bar off behind a comment's apostrophe", head + "  # it's off below\n  # $ProgressPreference = 'SilentlyContinue'\n" + dl + tail, "ProgressPreference"},
	} {
		p := judge(row.block)
		if !slices.ContainsFunc(p, func(s string) bool { return strings.Contains(s, row.want) }) {
			t.Errorf("the judge on %s says %q; want a problem naming %q", row.name, p, row.want)
		}
	}
	n := 0
	for _, f := range bdFences(bdReadme(t)) {
		if strings.HasPrefix(strings.TrimSpace(f.info), "powershell") {
			n++
			for _, p := range judge(f.text) {
				t.Errorf("README's PowerShell block %d: %s", n, p)
			}
		}
	}
	if n == 0 {
		t.Error("README has no PowerShell block")
	}
}

// r24PS51Script reads the block at $args[0] with PowerShell's parser and
// prints one JSON object: parse errors, exit statements, calls of a static
// method named Exit, the node types of PowerShell 7 syntax found, every
// command (name, parameters with whether they were given $false, offset)
// and every assignment to a variable (name, the constant string assigned
// or null, offset).
const r24PS51Script = `
$errs = $null
$tokens = $null
$ast = [System.Management.Automation.Language.Parser]::ParseFile($args[0], [ref]$tokens, [ref]$errs)
$all = $ast.FindAll({ $true }, $true)
$seven = @()
foreach ($n in $all) {
  $t = $n.GetType().Name
  if ($t -eq 'PipelineChainAst') { $seven += '&& or ||' }
  if ($t -eq 'TernaryExpressionAst') { $seven += 'the ternary ? :' }
  if ($t -eq 'BinaryExpressionAst' -and $n.Operator -eq 'QuestionQuestion') { $seven += '??' }
  if ($t -eq 'AssignmentStatementAst' -and "$($n.Operator)" -eq 'QuestionQuestionEquals') { $seven += '??=' }
  if (($t -eq 'MemberExpressionAst' -or $t -eq 'InvokeMemberExpressionAst' -or $t -eq 'IndexExpressionAst') -and $n.NullConditional) { $seven += '?. or ?[]' }
}
$exits = @($all | Where-Object { $_.GetType().Name -eq 'ExitStatementAst' } | ForEach-Object { $_.Extent.Text })
$envExit = @($all | Where-Object { $_.GetType().Name -eq 'InvokeMemberExpressionAst' -and $_.Static -and "$($_.Member)" -eq 'Exit' } | ForEach-Object { $_.Extent.Text })
$cmds = @($all | Where-Object { $_.GetType().Name -eq 'CommandAst' } | ForEach-Object {
  $c = $_
  $params = @($c.CommandElements | Where-Object { $_.GetType().Name -eq 'CommandParameterAst' } | ForEach-Object {
    $false_ = $false
    if ($_.Argument -ne $null -and $_.Argument.Extent.Text -match '^\$false$') { $false_ = $true }
    @{ name = $_.ParameterName; false = $false_ }
  })
  @{ name = "$($c.GetCommandName())"; params = $params; offset = $c.Extent.StartOffset }
})
$vars = @($all | Where-Object { $_.GetType().Name -eq 'VariableExpressionAst' } | ForEach-Object { $_.VariablePath.UserPath })
$assigns = @($all | Where-Object { $_.GetType().Name -eq 'AssignmentStatementAst' -and $_.Left.GetType().Name -eq 'VariableExpressionAst' } | ForEach-Object {
  $v = $null
  $r = $_.Right
  if ($r.GetType().Name -eq 'CommandExpressionAst' -and $r.Expression.GetType().Name -eq 'StringConstantExpressionAst') { $v = $r.Expression.Value }
  @{ name = $_.Left.VariablePath.UserPath; value = $v; offset = $_.Extent.StartOffset }
})
@{ errors = @($errs | ForEach-Object { $_.Message }); exits = $exits; envExit = $envExit; seven = $seven; commands = $cmds; vars = $vars; assigns = $assigns } | ConvertTo-Json -Depth 6 -Compress
`

// r24PS51Problems judges block (see the test above) by what pwsh's parser
// reads in it.
func r24PS51Problems(pwsh, dir, block string) ([]string, error) {
	script := filepath.Join(dir, "judge.ps1")
	file := filepath.Join(dir, "block.ps1")
	if err := os.WriteFile(script, []byte(r24PS51Script), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(file, []byte(block), 0o644); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, pwsh, "-NoProfile", "-NonInteractive", "-File", script, file)
	cmd.Env = []string{"HOME=" + dir, "PATH=" + filepath.Dir(pwsh), "TMPDIR=" + dir, "POWERSHELL_TELEMETRY_OPTOUT=1", "POWERSHELL_UPDATECHECK=Off", "DOTNET_CLI_TELEMETRY_OPTOUT=1"}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("pwsh parsing the block: %v\n%s", err, out)
	}
	var r struct {
		Errors   []string `json:"errors"`
		Exits    []string `json:"exits"`
		EnvExit  []string `json:"envExit"`
		Seven    []string `json:"seven"`
		Commands []struct {
			Name   string `json:"name"`
			Params []struct {
				Name  string `json:"name"`
				False bool   `json:"false"`
			} `json:"params"`
			Offset int `json:"offset"`
		} `json:"commands"`
		Vars    []string `json:"vars"`
		Assigns []struct {
			Name   string  `json:"name"`
			Value  *string `json:"value"`
			Offset int     `json:"offset"`
		} `json:"assigns"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, fmt.Errorf("the parser's answer %q: %v", out, err)
	}
	var p []string
	for _, e := range r.Errors {
		p = append(p, "PowerShell cannot parse it: "+e)
	}
	for _, e := range r.Exits {
		p = append(p, "it has an exit statement ("+e+"), which closes the window he pasted it into: fail with throw")
	}
	for _, e := range r.EnvExit {
		p = append(p, "it calls "+e+", which closes the window he pasted it into: fail with throw")
	}
	for _, s := range r.Seven {
		p = append(p, "it uses "+s+", which Windows PowerShell 5.1 does not have")
	}
	for _, v := range r.Vars {
		if strings.EqualFold(v, "PSNativeCommandUseErrorActionPreference") {
			p = append(p, "it uses $PSNativeCommandUseErrorActionPreference, which Windows PowerShell 5.1 does not have")
		}
	}
	sevenParams := map[string][]string{
		"invoke-webrequest": {"SkipCertificateCheck", "NoProxy", "Resume", "MaximumRetryCount", "RetryIntervalSec", "SkipHttpErrorCheck"},
		"foreach-object":    {"Parallel"},
		"convertfrom-json":  {"AsHashtable"},
	}
	alias := map[string]string{"iwr": "invoke-webrequest", "curl": "invoke-webrequest", "wget": "invoke-webrequest", "%": "foreach-object", "foreach": "foreach-object"}
	firstDownload := -1
	for _, c := range r.Commands {
		name := strings.ToLower(c.Name)
		if a, ok := alias[name]; ok {
			name = a
		}
		if name == "test-json" {
			p = append(p, "it uses Test-Json, which Windows PowerShell 5.1 does not have")
		}
		for _, want := range sevenParams[name] {
			for _, pa := range c.Params {
				if len(pa.Name) >= 2 && strings.HasPrefix(strings.ToLower(want), strings.ToLower(pa.Name)) && !strings.EqualFold(pa.Name, "") && (strings.EqualFold(pa.Name, want) || len(pa.Name) >= 4) {
					p = append(p, "it passes "+c.Name+" -"+want+", which Windows PowerShell 5.1 does not have")
				}
			}
		}
		if name == "invoke-webrequest" {
			if firstDownload < 0 || c.Offset < firstDownload {
				firstDownload = c.Offset
			}
			basic := false
			for _, pa := range c.Params {
				if strings.EqualFold(pa.Name, "UseBasicParsing") && !pa.False {
					basic = true
				}
			}
			if !basic {
				p = append(p, "a call of "+c.Name+" without -UseBasicParsing")
			}
		}
	}
	if firstDownload >= 0 {
		var last *string
		for _, a := range r.Assigns {
			if strings.EqualFold(a.Name, "ProgressPreference") && a.Offset < firstDownload {
				last = a.Value
				if last == nil {
					empty := ""
					last = &empty
				}
			}
		}
		if last == nil || !strings.EqualFold(*last, "SilentlyContinue") {
			p = append(p, "$ProgressPreference is not 'SilentlyContinue' when the first download starts")
		}
	}
	return p, nil
}
