// Package language answers which of mingos's two languages the computer is set
// to. Each system is asked in its own way (System); what cannot be told is
// English.
package language

import (
	"cmp"
	"strings"
)

// of is the one of the two that the language tag, zh-Hans-CN or zh_CN.UTF-8,
// stands for.
func of(tag string) string {
	if strings.HasPrefix(tag, "zh") {
		return "zh"
	}
	return "en"
}

// fromApple reads what defaults read -g AppleLanguages prints: the user's
// languages in order, of which only the first counts.
func fromApple(out string) string { return of(strings.TrimLeft(out, "( \n\"")) }

// fromLocale reads the values of LC_ALL and LANG.
func fromLocale(lcAll, lang string) string { return of(cmp.Or(lcAll, lang)) }
