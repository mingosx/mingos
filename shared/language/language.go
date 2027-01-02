// Package language answers which of mingos's two languages the computer is set
// to.
package language

// System answers "zh" or "en".
func System(env []string) string { return "" }

// fromApple reads what defaults read -g AppleLanguages prints.
func fromApple(out string) string { return "" }

// fromLocale reads the values of LC_ALL and LANG.
func fromLocale(lcAll, lang string) string { return "" }
