package language

import "strings"

// System answers "zh" or "en", from the locale variables in env.
func System(env []string) string {
	vars := map[string]string{}
	for _, pair := range env {
		name, value, _ := strings.Cut(pair, "=")
		vars[name] = value
	}
	return fromLocale(vars["LC_ALL"], vars["LANG"])
}
