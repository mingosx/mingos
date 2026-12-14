//go:build unix

package basedir_test

import (
	"path/filepath"
	"testing"

	"github.com/mingosx/mingos/shared/basedir"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

func lookup(env map[string]string) func(string) string {
	return func(k string) string { return env[k] }
}

// Intent:「取基准目录的小函数」——「Mac 与 Linux 那一格在 Mac 上就断言得了」.
// Oracle: XDG Base Directory spec — an absolute XDG_DATA_HOME / XDG_CACHE_HOME
// is the base, and the echoed source names the variable it came from.
func TestUnixCellTakesAbsoluteXDGValuesAndEchoesTheirSource(t *testing.T) {
	b, err := basedir.Resolve(lookup(map[string]string{
		"HOME":           "/home/sample",
		"XDG_DATA_HOME":  "/srv/sample-data",
		"XDG_CACHE_HOME": "/srv/sample-cache",
	}))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if b.Data.Path != "/srv/sample-data" || b.Data.Source != "XDG_DATA_HOME" {
		t.Errorf("Data = %+v; want path /srv/sample-data from XDG_DATA_HOME", b.Data)
	}
	if b.Cache.Path != "/srv/sample-cache" || b.Cache.Source != "XDG_CACHE_HOME" {
		t.Errorf("Cache = %+v; want path /srv/sample-cache from XDG_CACHE_HOME", b.Cache)
	}
}

// Intent:「`XDG_DATA_HOME` 是相对路径时照规范忽略并回显来源」.
// Oracle: XDG spec — "If an implementation encounters a relative path in any
// of these variables it should consider the path invalid and ignore it."
// Ignoring means the result equals what Resolve gives with the variable
// unset, and the echoed source no longer claims the variable. Same for the
// cache variable (same spec sentence, same function).
func TestUnixCellIgnoresRelativeXDGValuesAndSaysSo(t *testing.T) {
	unset, err := basedir.Resolve(lookup(map[string]string{"HOME": "/home/sample"}))
	if err != nil {
		t.Fatalf("Resolve with XDG unset: %v", err)
	}
	if unset.Data.Path == "" || unset.Cache.Path == "" {
		t.Fatalf("Resolve with XDG unset gave empty bases: %+v", unset)
	}
	rel, err := basedir.Resolve(lookup(map[string]string{
		"HOME":           "/home/sample",
		"XDG_DATA_HOME":  "relative/data",
		"XDG_CACHE_HOME": "relative/cache",
	}))
	if err != nil {
		t.Fatalf("Resolve with relative XDG values: %v", err)
	}
	if rel.Data.Path != unset.Data.Path || rel.Data.Source == "XDG_DATA_HOME" {
		t.Errorf("relative XDG_DATA_HOME: Data = %+v; want it ignored: %+v", rel.Data, unset.Data)
	}
	if rel.Cache.Path != unset.Cache.Path || rel.Cache.Source == "XDG_CACHE_HOME" {
		t.Errorf("relative XDG_CACHE_HOME: Cache = %+v; want it ignored: %+v", rel.Cache, unset.Cache)
	}
	if rel.Data.Source == "" || rel.Cache.Source == "" {
		t.Errorf("relative XDG values: sources %q / %q; want the source of the value actually used echoed", rel.Data.Source, rel.Cache.Source)
	}
}

// Intent:「交出数据与缓存两个基准」, and the same cell follows the XDG spec
// 「照规范」. Oracle: XDG Base Directory spec defaults — "$HOME/.local/share"
// for data and "$HOME/.cache" for cache when the variables are unset.
func TestUnixCellDefaultsFollowTheXDGSpec(t *testing.T) {
	b, err := basedir.Resolve(lookup(map[string]string{"HOME": "/home/sample"}))
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if b.Data.Path != filepath.Join("/home/sample", ".local", "share") {
		t.Errorf("Data = %+v; want /home/sample/.local/share (XDG default)", b.Data)
	}
	if b.Cache.Path != filepath.Join("/home/sample", ".cache") {
		t.Errorf("Cache = %+v; want /home/sample/.cache (XDG default)", b.Cache)
	}
	if b.Data.Source == "" || b.Data.Source == "XDG_DATA_HOME" || b.Cache.Source == "" || b.Cache.Source == "XDG_CACHE_HOME" {
		t.Errorf("default sources %q / %q; want a non-empty source that is not the unset variable", b.Data.Source, b.Cache.Source)
	}
}
