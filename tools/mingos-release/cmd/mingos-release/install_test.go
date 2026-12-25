//go:build (linux && (amd64 || arm64)) || (darwin && arm64 && releasetests)

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Intent 测什么「发布格式……共用一份」:「build 出的目录交给真的安装程序 `install --from`，在假家目录里装得上」;
// 怎么做「发布格式（平台表、文件名、`SHA256SUMS` 的读写、标签写法）挪进新建的 `install/contract`，发版工具与
// 安装程序共用一份」; intent 2026-12-18 测什么「⑥…开发机 `build` 编出的目录也带 `FORMAT`、照装得上」.
// Only on the systems a release holds a program for.
// Oracle: the tool builds head into the fixed release directory, which
// then holds FORMAT with the bytes "1\n" and a SHA256SUMS line vouching
// for it (so the installer that reads FORMAT meets one); this
// machine's installer from that directory, started as a first install is
// (`<dir>/mingos-install_<goos>_<goarch> install --from <dir>`) in another
// fake home with PATH /usr/bin:/bin, exits 0; the root it put at
// <home>/.local/bin/mingos answers --version with head's commit.
//
//mingos:tier 2
func TestTheBuiltReleaseInstallsWithTheRealInstaller(t *testing.T) {
	t.Parallel()
	w := newWorld(t, "plain")
	w.run(w.env(), "build", w.seed.head).ok(t)
	dir := w.releaseDir()
	plat := runtime.GOOS + "_" + runtime.GOARCH
	format, err := os.ReadFile(filepath.Join(dir, bdFormatName))
	if err != nil || string(format) != bdFormatContent {
		t.Errorf("the built release directory's FORMAT is %q (%v); want %q", format, err, bdFormatContent)
	}
	sums, err := os.ReadFile(filepath.Join(dir, sumsName))
	if err != nil || !strings.Contains(string(sums), sha([]byte(bdFormatContent))+"  "+bdFormatName+"\n") {
		t.Errorf("the built release directory's SHA256SUMS holds no line for FORMAT:\n%s", sums)
	}

	customer := filepath.Join(w.root, "customer")
	if err := os.MkdirAll(customer, 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"HOME=" + customer, "PATH=/usr/bin:/bin", "TMPDIR=" + w.tmp}
	r := w.runWith(runOpts{bin: filepath.Join(dir, "mingos-install_"+plat), dir: customer}, env, "install", "--from", dir)
	if r.code != 0 {
		t.Fatalf("the release's installer exited %d\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	out, err := exec.Command(filepath.Join(customer, ".local", "bin", "mingos"), "--version").Output()
	if err != nil {
		t.Fatalf("the installed root's --version: %v", err)
	}
	var id struct {
		Commit string `json:"commit"`
	}
	if err := json.Unmarshal(out, &id); err != nil || id.Commit != w.seed.head {
		t.Errorf("the installed root says %s; want commit %s", out, w.seed.head)
	}
}
