package basedir

import "strings"

// GitPaths covers a Windows session whose PATH predates Git's installation.
func GitPaths(env []string) []string {
	vars := make(map[string]string)
	for _, pair := range env {
		name, value, _ := strings.Cut(pair, "=")
		vars[strings.ToUpper(name)] = value
	}
	return []string{vars["PROGRAMFILES"] + `\Git\cmd`, vars[varLocalAppData] + `\Programs\Git\cmd`}
}
