package main

// What the tests of the four scripts at the repository root share on every
// system (intent 2026-12-26「安装链重做」): README's lines, and the page that
// stands in for the two addresses they and the scripts read (替身「发布页与主干
// 脚本用测试里的本机小服务器顶（能中途断开、能回 404）」「脚本里不留测试开关」). The page
// serves the checkout's scripts with the two addresses replaced by its own
// — so a script spells both out in full — and a release's files, these the
// way GitHub does: by a redirect, as application/octet-stream. The
// scripts run by a shell are in script_unix_test.go, by Windows PowerShell
// 5.1 in script_windows_test.go.

import (
	"net/http"
	"net/http/httptest"
	"os"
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

// fault is what the page does instead of serving a file whole.
type fault string

const (
	missing fault = "answers 404"
	cut     fault = "breaks off half way"
	empty   fault = "is empty"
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
	root := projectRoot(t)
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
			data, found = files[name]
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
			panic(http.ErrAbortHandler) // the connection closes with half still owed
		case f == empty:
		default:
			_, _ = rw.Write(data)
		}
	}))
	t.Cleanup(s.Close)
	p.url = s.URL
	return p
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
