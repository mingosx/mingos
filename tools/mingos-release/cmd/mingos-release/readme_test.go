//go:build (darwin && arm64) || (linux && (amd64 || arm64))

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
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
// marker, no root. At least one run must be for this machine. A README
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
		})
	}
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
// downloading three files, checking them, starting the installer. curlFlags
// lets the control break it.
func sampleReadme(curlFlags string) string {
	block := func(plat string) string {
		return "```sh\nmkdir -p ~/mingos-download && cd ~/mingos-download\n" +
			"curl " + curlFlags + " " + releasesURL + "download/v0.1.0/mingos_" + plat + "\n" +
			"curl " + curlFlags + " " + releasesURL + "download/v0.1.0/mingos-install_" + plat + "\n" +
			"curl " + curlFlags + " " + releasesURL + "download/v0.1.0/SHA256SUMS\n" +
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
// the same README without curl's -L (redirects not followed) fails; the
// judgement on tampered runs (refusedTampered) speaks on each of its three
// conditions alone.
//
//mingos:tier 2
func TestHarnessReadmeOracleJudgesRightAndWrongReadmes(t *testing.T) {
	setup(t)
	plat := runtime.GOOS + "_" + runtime.GOARCH
	runs, all := readmeRuns(sampleReadme("-fsSLO"), plat)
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
	bad, _ := readmeRuns(sampleReadme("-fsSO"), plat)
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
