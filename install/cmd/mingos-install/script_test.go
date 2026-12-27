package main

// What the tests of the four scripts share on every system: the lines, and the
// page that stands in for the two addresses they and the scripts read. It
// serves the checkout's scripts and a release's files, its scripts among them,
// the two addresses in them replaced by its own — so a script spells both out in
// full. The release's it serves the way GitHub does: by a redirect, as
// application/octet-stream, and with the other systems' programs beside this
// one's (whole). The scripts run by a shell are in script_unix_test.go, by
// Windows PowerShell 5.1 in script_windows_test.go.

import (
	"maps"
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
	noexec  fault = "may not be run" // served whole: the test keeps the shell from starting it
)

type page struct {
	url    string
	mu     sync.Mutex
	asked  []string // in order, each by its name and by its directory with it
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
	s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		dir, name, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
		p.mu.Lock()
		p.asked = append(p.asked, name, dir+"/"+name)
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
			if data, found = files[name]; strings.HasSuffix(name, ".sh") || strings.HasSuffix(name, ".ps1") {
				data = []byte(p.local(string(data)))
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

// asPublic is a release as 0.2.0 is, which the old lines install until 0.3.0
// is public: no scripts, and a file FORMAT its installer cannot do without.
func asPublic(files map[string][]byte) map[string][]byte {
	out := maps.Clone(files)
	maps.DeleteFunc(out, func(name string, _ []byte) bool { return !strings.HasPrefix(name, rootProg) })
	out["FORMAT"] = []byte("1\n")
	sums := ""
	for _, name := range slices.Sorted(maps.Keys(out)) {
		sums += sha(out[name]) + "  " + name + "\n"
	}
	out[sumsName] = []byte(sums)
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
