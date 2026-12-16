//go:build (darwin && arm64) || (linux && (amd64 || arm64))

package main

import (
	"encoding/json"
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
// block (preparation such as mkdir and cd included), must reach a block
// that downloads from the releases page, and ends at the first block from
// there that starts the installer with `install --from`. Runs that name a
// platform of the release other than this machine's are left out (README
// may give one per system); a run naming none picks the platform itself.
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
	for i := 0; i < len(blocks); i++ {
		if !strings.Contains(blocks[i].text, releasesURL) {
			continue
		}
		start := i
		for start > 0 && blocks[start-1].section == blocks[i].section {
			start--
		}
		var run []string
		for j := start; j < len(blocks); j++ {
			if blocks[j].text == "" {
				continue
			}
			run = append(run, blocks[j].text)
			if j >= i && strings.Contains(blocks[j].text, "install --from") {
				i = j
				break
			}
		}
		all++
		text := strings.Join(run, "\n")
		named := false
		for _, o := range others {
			named = named || strings.Contains(text, o)
		}
		if strings.Contains(text, plat) || !named {
			runs = append(runs, run)
		}
	}
	return runs, all
}

// releasePage stands for GitHub's release download paths: like GitHub,
// releases/download/<tag>/<name> answers 302 to where the file lies, and
// releases/latest/download/<name> answers 302 to the tag's path; a client
// that does not follow redirects gets no file.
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
	case len(parts) == 3 && parts[0] == "download":
		http.Redirect(w, r, "/objects/"+parts[2], http.StatusFound)
	case len(parts) == 2 && parts[0] == "objects" && p.files[parts[1]] != nil:
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(p.files[parts[1]])
	default:
		http.NotFound(w, r)
	}
}

// userShell is the shell a person on this system pastes README's steps
// into: zsh on macOS, bash on Linux — without start-up files.
func userShell() []string {
	if runtime.GOOS == "darwin" {
		return []string{"/bin/zsh", "-f"}
	}
	return []string{"/bin/bash", "--noprofile", "--norc"}
}

// runSteps runs one run of README's blocks in the user's shell, errexit
// on — any step that fails stops the run, as a person stops at an error —
// with the releases page served by page, a fresh home, an empty working
// directory and the network closed to everything but the page.
func runSteps(t *testing.T, w *world, dir string, run []string, pageURL string) ([]byte, error, string) {
	t.Helper()
	home, cwd, scripts := filepath.Join(dir, "home"), filepath.Join(dir, "cwd"), filepath.Join(dir, "steps")
	for _, d := range []string{home, cwd, scripts} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	driver := "set -e\n"
	for j, block := range run {
		p := filepath.Join(scripts, fmt.Sprintf("block%d.sh", j))
		w.write(p, strings.ReplaceAll(block, releasesURL, pageURL+"/"))
		driver += ". '" + p + "'\n"
	}
	driverPath := filepath.Join(scripts, "driver.sh")
	w.write(driverPath, driver)
	sh := userShell()
	cmd := exec.Command(sh[0], append(sh[1:], driverPath)...)
	cmd.Dir = cwd
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TMPDIR=" + w.tmp, "LC_ALL=C", "no_proxy=127.0.0.1,localhost", "NO_PROXY=127.0.0.1,localhost"}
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
// blocks (see readmeRuns) sourced in one shell with errexit on. The
// downloads come from a local server standing for the releases page —
// README's https://github.com/mingosx/mingos/releases/ rewritten to its
// http://127.0.0.1 address; it answers with 302 redirects as GitHub does
// and serves the tool's build of head, SHA256SUMS listing all eight
// programs as the real release does. The network is closed to anything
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
	w.run(w.env(), "build", w.seed.head).ok(t)
	page := &releasePage{files: dirFiles(t, w.releaseDir()), tag: "v" + w.seed.version}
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
			if err == nil {
				t.Errorf("README's steps ended 0 with an installer SHA256SUMS does not vouch for\n--- output ---\n%s", out)
			}
			if exists(marker) {
				t.Errorf("README's steps ran an installer before checking it against SHA256SUMS")
			}
			if exists(filepath.Join(home, ".local", "bin", "mingos")) {
				t.Errorf("README's steps installed from a release that does not check out")
			}
		})
	}
}
