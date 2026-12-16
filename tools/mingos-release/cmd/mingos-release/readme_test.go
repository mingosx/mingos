//go:build (darwin && arm64) || (linux && (amd64 || arm64))

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// releasesURL is where README's steps download from (他要什么「`mingosx/mingos` 的发布
// 页上有第一版 `v0.1.0`」): the release download paths below it are
// releases/download/<tag>/<name> and releases/latest/download/<name>.
const releasesURL = "https://github.com/mingosx/mingos/releases/"

// readmeRuns cuts README's shell steps for installing without the plugin
// out of its fenced code blocks (info string sh, bash, shell or zsh): a run
// starts at a block that downloads from the releases page and goes on,
// block by block, to the first block that starts the installer with
// `install --from` (the same block when it does both). Runs that name a
// platform of the release other than this machine's are left out (README
// may give one per system); a run naming none picks the platform itself.
func readmeRuns(readme, plat string) (runs [][]string, all int) {
	var blocks []string // a block of another kind is kept as "" so that it is skipped
	inside, keep := false, false
	var cur strings.Builder
	for _, line := range strings.Split(readme, "\n") {
		trimmed := strings.TrimSpace(line)
		if !inside {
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
			if keep {
				blocks = append(blocks, cur.String())
			} else {
				blocks = append(blocks, "")
			}
			continue
		}
		cur.WriteString(line + "\n")
	}
	others := []string{"darwin_arm64", "linux_amd64", "linux_arm64", "windows_amd64"}
	for i := 0; i < len(blocks); i++ {
		if !strings.Contains(blocks[i], releasesURL) {
			continue
		}
		var run []string
		for j := i; j < len(blocks); j++ {
			if blocks[j] == "" {
				continue
			}
			run = append(run, blocks[j])
			if strings.Contains(blocks[j], "install --from") {
				i = j
				break
			}
		}
		all++
		text := strings.Join(run, "\n")
		names := false
		for _, o := range others {
			names = names || strings.Contains(text, o)
		}
		if strings.Contains(text, plat) || !names {
			runs = append(runs, run)
		}
	}
	return runs, all
}

// Intent 他要什么「README 写清不经插件怎么装的三步（下载、核对校验和、让安装程序从下载目录装），AI 照着做与人照着做都装
// 得上」(not in 测什么's list; caught here as the dispatch asks); 怎么做「README 中英两种文字
// 照现有写法，加不经插件的三步装法」.
// Oracle: README's shell steps run as written on this machine — each run
// of blocks (see readmeRuns) is sourced block by block into one POSIX
// sh, stopping when a block's last command fails, as a careful person
// stops; the downloads come from a directory standing for the releases
// page (README's https://github.com/mingosx/mingos/releases/ rewritten to
// a file:// URL holding the tool's build of head under download/v0.1.0/
// and latest/download/, with SHA256SUMS listing all eight programs as the
// real release does); the network is closed (every proxy variable points
// at a closed local port); HOME is a fresh fake home, PATH /usr/bin:/bin,
// the working directory an empty one. Each run ends 0 and leaves the root
// at <home>/.local/bin/mingos answering --version with head's commit. At
// least one run must be for this machine.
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
	release := dirFiles(t, w.releaseDir())
	srv := filepath.Join(w.root, "releases")
	for _, sub := range []string{filepath.Join("download", "v0.1.0"), filepath.Join("latest", "download")} {
		for name, data := range release {
			w.write(filepath.Join(srv, sub, name), string(data))
		}
	}

	for i, run := range runs {
		t.Run(fmt.Sprint("run ", i+1), func(t *testing.T) {
			base := filepath.Join(w.root, fmt.Sprint("readme-", i))
			home, cwd, scripts := filepath.Join(base, "home"), filepath.Join(base, "cwd"), filepath.Join(base, "steps")
			for _, d := range []string{home, cwd, scripts} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			var driver strings.Builder
			for j, block := range run {
				p := filepath.Join(scripts, fmt.Sprintf("block%d.sh", j))
				w.write(p, strings.ReplaceAll(block, releasesURL, "file://"+srv+"/"))
				fmt.Fprintf(&driver, ". '%s' || { echo 'block %d failed' >&2; exit %d; }\n", p, j+1, 100+j)
			}
			driverPath := filepath.Join(scripts, "driver.sh")
			w.write(driverPath, driver.String())
			closed := "http://127.0.0.1:9"
			cmd := exec.Command("/bin/sh", driverPath)
			cmd.Dir = cwd
			cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TMPDIR=" + w.tmp, "LC_ALL=C",
				"http_proxy=" + closed, "https_proxy=" + closed, "HTTP_PROXY=" + closed, "HTTPS_PROXY=" + closed, "ALL_PROXY=" + closed, "all_proxy=" + closed}
			out, err := cmd.CombinedOutput()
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
		})
	}
}
