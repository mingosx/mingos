package mingos

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Intent [裁] 2026-12-18 18:12 ⑤「Windows 那台冒烟用 5.1 跑 README 原文」, 怎么做「四台
// 冒烟…把 README 里对应系统那一段原文只换下载地址前缀照跑」: on the Windows smoke
// machine README's PowerShell block is run by Windows PowerShell 5.1
// (powershell.exe), what a customer's desktop has, not by PowerShell 7
// (pwsh), which the hosted machine also has and a customer must install.
// What is judged here is the smoke script's text (.github/smoke.sh, which
// release.yml's smoke jobs run): every command it starts a PowerShell
// with is powershell.exe; none is pwsh. Shell comments do not count.
// Whether the block then passes on 5.1 is read on the first real run.
// Oracle: the judge (smokePSProblems) refuses a script starting pwsh and
// one starting no PowerShell at all, and accepts one starting
// powershell.exe; then the real .github/smoke.sh has no problem.
func TestSmokeRunsReadmesWindowsBlockWithWindowsPowerShell(t *testing.T) {
	ok := "#!/bin/bash\n# pwsh is not what runs it\nrun() {\n  powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File \"$1\"\n}\n"
	if p := smokePSProblems(ok); len(p) != 0 {
		t.Fatalf("the judge refuses the right sample: %q", p)
	}
	for name, bad := range map[string]string{
		"pwsh runs the block":  strings.Replace(ok, "powershell.exe -NoProfile", "pwsh -NoProfile", 1),
		"pwsh reads $HOME":     ok + "home=$(pwsh -NoProfile -Command '[Console]::Write($HOME)')\n",
		"no PowerShell at all": "#!/bin/bash\necho nothing\n",
	} {
		if p := smokePSProblems(bad); len(p) == 0 {
			t.Errorf("the judge accepts a script where %s", name)
		}
	}
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".github", "smoke.sh"))
	if err != nil {
		t.Fatalf("the smoke script cannot be read: %v", err)
	}
	for _, p := range smokePSProblems(string(data)) {
		t.Errorf(".github/smoke.sh: %s", p)
	}
}

// smokePSProblems judges a shell script: it starts powershell.exe, and
// never pwsh, outside comments.
func smokePSProblems(script string) []string {
	var code []string
	for _, line := range strings.Split(script, "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "#") {
			continue
		}
		code = append(code, line)
	}
	text := strings.Join(code, "\n")
	var p []string
	if regexp.MustCompile(`(^|[\s;(|&$])pwsh(\.exe)?(\s|$)`).MatchString(text) {
		p = append(p, "it starts pwsh (PowerShell 7); README's Windows block is run with Windows PowerShell 5.1, powershell.exe")
	}
	if !regexp.MustCompile(`(^|[\s;(|&$])powershell(\.exe)?\s`).MatchString(text) {
		p = append(p, "it starts no powershell.exe")
	}
	return p
}
