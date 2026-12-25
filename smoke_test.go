package mingos

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Intent 2026-12-26「安装链重做」怎么做「冒烟改成照 README 的行跑脚本」; 他要什么「每一行在 macOS、
// Linux、Windows 上照着跑都成」, 怎么做「Windows PowerShell 5.1 跑得动」: the release smoke runs
// all four scripts, and on the Windows machine with Windows PowerShell 5.1
// (powershell.exe), what a customer's desktop has, not with PowerShell 7
// (pwsh), which the hosted machine also has and a customer must install.
// What is judged here is the smoke script's text (.github/smoke.sh, which
// release.yml's smoke jobs run); shell comments do not count. A text judge
// of a shell script catches a slip, not a script written to get round it;
// whether the lines then pass is read on the hosted machines.
// Oracle: the judge (smokeProblems) accepts a script running the four with
// powershell.exe on Windows and refuses one starting pwsh, one starting no
// PowerShell, and one leaving out any of the four; then the real
// .github/smoke.sh has no problem.
func TestSmokeRunsTheFourScriptsAndWindowsOnesWithWindowsPowerShell(t *testing.T) {
	ok := "#!/bin/bash\n# pwsh is not what runs it\nps() {\n  powershell.exe -NoProfile -NonInteractive -Command \"$1\"\n}\n" +
		"sh -c 'curl -fsSL http://127.0.0.1/install.sh | sh'\nsh -c 'curl -fsSL http://127.0.0.1/uninstall.sh | sh'\n" +
		"ps 'irm http://127.0.0.1/install.ps1 | iex'\nps 'irm http://127.0.0.1/uninstall.ps1 | iex'\n"
	for name, right := range map[string]string{
		"powershell.exe -Command": ok,
		"powershell.exe -File":    strings.Replace(ok, `-Command "$1"`, `-ExecutionPolicy Bypass -File "$1"`, 1),
	} {
		if p := smokeProblems(right); len(p) != 0 {
			t.Fatalf("the judge refuses the right sample with %s: %q", name, p)
		}
	}
	for name, bad := range map[string]string{
		"pwsh runs the lines":                  strings.Replace(ok, "powershell.exe -NoProfile", "pwsh -NoProfile", 1),
		"pwsh runs beside powershell.exe":      ok + "pwsh -NoProfile -Command 'irm http://127.0.0.1/install.ps1 | iex'\n",
		"powershell.exe only named in an echo": strings.Replace(ok, "powershell.exe -NoProfile -NonInteractive -Command \"$1\"", "echo 'run it with powershell.exe'", 1),
		"no install.sh":                        strings.Replace(ok, "/install.sh", "/x", 1),
		"no uninstall.sh":                      strings.Replace(ok, "/uninstall.sh", "/x", 1),
		"no install.ps1":                       strings.Replace(ok, "/install.ps1", "/x", 1),
		"uninstall.ps1 only in a comment":      strings.Replace(ok, "ps 'irm http://127.0.0.1/uninstall.ps1", "# ps 'irm http://127.0.0.1/uninstall.ps1", 1),
	} {
		if p := smokeProblems(bad); len(p) == 0 {
			t.Errorf("the judge accepts a script where %s", name)
		}
	}
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "smoke.sh"))
	if err != nil {
		t.Fatalf("the smoke script cannot be read: %v", err)
	}
	for _, p := range smokeProblems(string(data)) {
		t.Errorf(".github/smoke.sh: %s", p)
	}
}

// smokeProblems judges a shell script, comments left out: it starts
// powershell.exe with -File or -Command, never pwsh, and names each of the
// four scripts.
func smokeProblems(script string) []string {
	var code []string
	for _, line := range strings.Split(script, "\n") {
		if t := strings.TrimSpace(line); !strings.HasPrefix(t, "#") {
			code = append(code, line)
		}
	}
	text := strings.Join(code, "\n")
	var p []string
	if regexp.MustCompile(`(^|[\s;(|&$])pwsh(\.exe)?(\s|$)`).MatchString(text) {
		p = append(p, "it starts pwsh (PowerShell 7); the Windows lines are run with Windows PowerShell 5.1, powershell.exe")
	}
	if !regexp.MustCompile(`(?i)(^|[\s;(|&$])powershell(\.exe)?\s[^\n]*-(File|Command)\s`).MatchString(text) {
		p = append(p, "it runs nothing with powershell.exe -File or -Command")
	}
	for _, name := range []string{"install.sh", "install.ps1", "uninstall.sh", "uninstall.ps1"} {
		if !regexp.MustCompile(`(^|[^A-Za-z0-9_-])` + regexp.QuoteMeta(name) + `([^A-Za-z0-9_-]|$)`).MatchString(text) {
			p = append(p, fmt.Sprintf("it never runs %s", name))
		}
	}
	return p
}
