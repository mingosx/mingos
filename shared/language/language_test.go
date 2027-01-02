package language

import (
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// Someone with a Chinese computer must get Chinese folder names and nobody
// else may: only the first language counts, and what cannot be told means
// English. Oracle: what the systems print, written out by hand.
func TestOnlyTheFirstLanguageDecides(t *testing.T) {
	// defaults prints a list and quotes only what needs it.
	for out, want := range map[string]string{
		"(\n    \"zh-Hans-CN\",\n    \"en-CN\"\n)\n": "zh",
		"(\n    \"zh-Hant-TW\"\n)\n":                 "zh",
		"(\n    \"en-CN\",\n    \"zh-Hans-CN\"\n)\n": "en",
		"(\n    en,\n    \"zh-Hans-CN\"\n)\n":        "en",
		"":                                           "en",
	} {
		if got := fromApple(out); got != want {
			t.Errorf("macOS %q: %q; want %q", out, got, want)
		}
	}
	// On Linux LC_ALL overrides LANG.
	for _, c := range []struct{ lcAll, lang, want string }{
		{"", "zh_CN.UTF-8", "zh"},
		{"zh_TW.UTF-8", "en_US.UTF-8", "zh"},
		{"en_US.UTF-8", "zh_CN.UTF-8", "en"},
		{"", "", "en"},
	} {
		if got := fromLocale(c.lcAll, c.lang); got != c.want {
			t.Errorf("Linux LC_ALL=%q LANG=%q: %q; want %q", c.lcAll, c.lang, got, c.want)
		}
	}
}
