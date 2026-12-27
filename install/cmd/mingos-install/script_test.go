package main

// What the tests of the four scripts at the repository root share on every
// system (intent 2026-12-26「安装链重做」): the lines, and the page that
// stands in for the two addresses they and the scripts read (替身「发布页与主干
// 脚本用测试里的本机小服务器顶（能中途断开、能回 404）」「脚本里不留测试开关」). The page
// serves the checkout's scripts with the two addresses replaced by its own
// — so a script spells both out in full — and a release's files, its scripts
// among them, these the
// way GitHub does: by a redirect, as application/octet-stream, and with
// the other systems' programs beside this one's (whole). The
// scripts run by a shell are in script_unix_test.go, by Windows PowerShell
// 5.1 in script_windows_test.go.

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The two addresses the lines and the scripts read.
const (
	mainPage    = "https://raw.githubusercontent.com/mingosx/mingos/main/"
	releasePage = "https://github.com/mingosx/mingos/releases/latest/download/"
)

// scripts is a directory with the four scripts of a release, made once.
func scripts(t *testing.T) string {
	t.Helper()
	if err := scriptsMade(); err != nil {
		t.Fatal(err)
	}
	dir, _ := buildDir()
	return filepath.Join(dir, "scripts")
}

var scriptsMade = sync.OnceValue(func() error {
	dir, err := buildDir()
	return errors.Join(err, makeScripts("../../..", filepath.Join(dir, "scripts")))
})

// makeScripts has what builds a release make them, of the scripts in from
// (intent 2026-12-27 贴一行就真装上 怎么做「用同一段派生代码」).
func makeScripts(from, dir string) error {
	root, err := projectRoot()
	if err != nil {
		return err
	}
	cmd := exec.Command("bash", filepath.ToSlash(filepath.Join(root, ".github", "build.sh")), "--scripts", filepath.ToSlash(dir))
	cmd.Dir = from
	said, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("build.sh --scripts: %v\n%s", err, said)
	}
	return nil
}

// fault is what the page does instead of serving a file whole.
type fault string

const (
	missing fault = "answers 404"
	cut     fault = "breaks off half way"
	empty   fault = "is empty"
	noexec  fault = "may not be run" // it ends as the shell does then
)

type page struct {
	url    string
	mu     sync.Mutex
	asked  []string // the names asked for, in order
	onSums func()   // called while SHA256SUMS is being served
}

func (p *page) askedFor() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.asked)
}

// newPage serves the scripts and files, faults on some names.
func newPage(t *testing.T, files map[string][]byte, faults map[string]fault) *page {
	t.Helper()
	p := &page{}
	files = whole(files)
	root, err := projectRoot()
	if err != nil {
		t.Fatal(err)
	}
	made := scripts(t)
	s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		dir, name, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		p.mu.Lock()
		p.asked = append(p.asked, name)
		p.mu.Unlock()
		var data []byte
		found := false
		switch dir {
		case "main":
			text, err := os.ReadFile(filepath.Join(root, filepath.Base(name)))
			data, found = []byte(p.local(string(text))), err == nil
			rw.Header().Set("Content-Type", "text/plain; charset=utf-8")
		case "release":
			http.Redirect(rw, r, "/asset/"+name, http.StatusFound)
			return
		case "asset":
			if data, found = files[name]; !found && (strings.HasSuffix(name, ".sh") || strings.HasSuffix(name, ".ps1")) {
				text, err := os.ReadFile(filepath.Join(made, filepath.Base(name)))
				data, found = []byte(p.local(string(text))), err == nil
			}
			rw.Header().Set("Content-Type", "application/octet-stream")
		}
		if name == sumsName && p.onSums != nil {
			p.onSums()
		}
		switch f := faults[name]; {
		case !found || f == missing:
			http.NotFound(rw, r)
		case f == cut:
			rw.Header().Set("Content-Length", strconv.Itoa(len(data)))
			_, _ = rw.Write(data[:len(data)/2])
			rw.(http.Flusher).Flush()
			panic(http.ErrAbortHandler) // the connection closes with half still owed
		case f == empty:
		case f == noexec:
			_, _ = rw.Write([]byte("#!/bin/sh\nexit 126\n"))
		default:
			_, _ = rw.Write(data)
		}
	}))
	t.Cleanup(s.Close)
	p.url = s.URL
	return p
}

// whole is a release of this machine's two programs as the release page
// holds it: both programs of all four systems, SHA256SUMS listing them all.
// The other systems' are not programs; nobody here asks for them.
func whole(files map[string][]byte) map[string][]byte {
	out := maps.Clone(files)
	sums := strings.SplitAfter(strings.TrimSuffix(string(files[sumsName]), "\n"), "\n")
	sums[len(sums)-1] += "\n"
	for _, system := range []string{"darwin_arm64", "linux_amd64", "linux_arm64", "windows_amd64.exe"} {
		for _, program := range []string{rootProg, installerProg} {
			if name := program + "_" + system; name != relName(program) {
				out[name] = []byte(name + " of another system\n")
				sums = append(sums, sha(out[name])+"  "+name+"\n")
			}
		}
	}
	slices.SortFunc(sums, func(a, b string) int { return strings.Compare(a[64:], b[64:]) })
	out[sumsName] = []byte(strings.Join(sums, ""))
	return out
}

// onlyOwn checks the page was asked for no program but this system's two.
func (p *page) onlyOwn(t *testing.T) {
	t.Helper()
	for _, name := range p.askedFor() {
		if strings.HasPrefix(name, rootProg) && name != relName(rootProg) && name != relName(installerProg) {
			t.Errorf("%s was downloaded, another system's program", name)
		}
	}
}

// local is text with the two addresses replaced by the page's own.
func (p *page) local(text string) string {
	return strings.NewReplacer(mainPage, p.url+"/main/", releasePage, p.url+"/release/").Replace(text)
}

// flipLast is data with its last byte changed.
func flipLast(data []byte) []byte {
	out := slices.Clone(data)
	out[len(out)-1] ^= 1
	return out
}

// withFile is files with one of them replaced.
func withFile(files map[string][]byte, name string, data []byte) map[string][]byte {
	out := map[string][]byte{name: data}
	for k, v := range files {
		if k != name {
			out[k] = v
		}
	}
	return out
}
