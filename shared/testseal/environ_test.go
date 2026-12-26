//go:build unix

package testseal_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
)

// envCell is one test-process environment as a lookup that ignores the
// case of names (Windows does), plus every name that occurs more than once
// regardless of case.
type envCell struct {
	values map[string]string // upper-cased name → value
	twice  []string
}

func readCell(env []string) envCell {
	c := envCell{values: map[string]string{}}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		up := strings.ToUpper(k)
		if _, dup := c.values[up]; dup {
			c.twice = append(c.twice, k)
		}
		c.values[up] = v
	}
	return c
}

func (c envCell) get(name string) (string, bool) {
	v, ok := c.values[strings.ToUpper(name)]
	return v, ok
}

// starter returns a lookup over the given environment. On Windows the
// system ignores the case of names, so a process asking for PATH finds the
// Path the system set; the fake does the same when told to.
func starter(given map[string]string, ignoreCase bool) func(string) (string, bool) {
	return func(k string) (string, bool) {
		for name, v := range given {
			if name == k || (ignoreCase && strings.EqualFold(name, k)) {
				return v, true
			}
		}
		return "", false
	}
}

// sessionVariables are what a host puts into the environment of whatever
// it starts — the AI host, the terminal, the CI runner, the Windows logon —
// none of them on the whitelist. Names made up or generic, values fake.
var sessionVariables = map[string]string{
	"CLAUDECODE":            "1",
	"TERM_SESSION_ID":       "w0t0p0:fake",
	"ACTIONS_RUNTIME_TOKEN": "fake-runtime-token",
	"GITHUB_TOKEN":          "fake-token",
	"APPDATA":               `C:\Users\someone\AppData\Roaming`,
	"USERNAME":              "someone",
	"HOMEDRIVE":             "C:",
	"HOMEPATH":              `\Users\someone`,
}

// Intent 怎么做「白名单改法：`SystemRoot` 原样放行；`TEMP`、`TMP` 指向 `-exec` 那层给每个
// 测试进程的临时目录；`USERPROFILE`、`LOCALAPPDATA` 像 `HOME` 一样改写成建不出来的路径——它
// 们在 Windows 上就是真家目录与它下面的缓存」; 测什么「封死在 Windows 上的环境是一份按系统给
// 的数据，Mac 上断言 Windows 那一格：`SystemRoot` 原样、`TEMP`、`TMP` 指向测试进程自己的临
// 时目录、`USERPROFILE`、`LOCALAPPDATA` 与 `HOME` 一样是建不出来的路径、会话变量不放行」.
//
// Oracle: a Windows starter environment written by hand (names in the
// casing Windows uses, looked up the way Windows looks them up: case
// ignored), computed here on a Mac. SystemRoot comes through as given, and
// so does SystemDrive (intent 2026-12-26「拆两台自造工具」怎么做「放行 Windows 的
// `SystemDrive`」: without it Windows PowerShell makes a directory named
// %SystemDrive% where it is started);
// TEMP and TMP are the directory handed in; USERPROFILE and LOCALAPPDATA
// are HOME's sealed value or a path below it (no ".." step climbing out,
// review r1 低8) — whatever cannot be created
// under HOME cannot be created there either (whether HOME itself cannot be
// created on Windows is the positive control's to say, on Windows); HOME is
// none of the real home paths; the whitelisted variables still pass; the
// session variables do not; no name occurs twice (Windows would pick one).
// The passes and the refusals are judged in one assertion, so an empty
// environment cannot pass the refusals alone.
func TestEnvironForWindowsKeepsSystemRootPointsTempAtTheProcessDirectoryAndSealsTheHomes(t *testing.T) {
	const tmp = `C:\a\mingos-run\t-41`
	given := map[string]string{
		"Path":                        `C:\Windows\system32;C:\hostedtoolcache\go\bin`,
		"SystemRoot":                  `C:\Windows`,
		"SystemDrive":                 `C:`,
		"TEMP":                        `C:\Users\someone\AppData\Local\Temp`,
		"TMP":                         `C:\Users\someone\AppData\Local\Temp`,
		"USERPROFILE":                 `C:\Users\someone`,
		"LOCALAPPDATA":                `C:\Users\someone\AppData\Local`,
		"HOME":                        `C:\Users\someone`,
		"GOCACHE":                     `C:\a\gocache`,
		"GOCOVERDIR":                  `C:\a\cover`,
		"MINGOS_FORBIDDEN_WORDS_FILE": `C:\a\_temp\words.txt`,
	}
	for k, v := range sessionVariables {
		given[k] = v
	}

	env := testseal.EnvironFor("windows", tmp, starter(given, true))
	c := readCell(env)

	var wrong []string
	want := func(name, value string) {
		if got, ok := c.get(name); !ok || got != value {
			wrong = append(wrong, fmt.Sprintf("%s = %q (present: %v); want %q", name, got, ok, value))
		}
	}
	want("SystemRoot", `C:\Windows`)
	want("SystemDrive", `C:`)
	want("TEMP", tmp)
	want("TMP", tmp)
	want("PATH", given["Path"])
	want("GOCACHE", given["GOCACHE"])
	want("GOCOVERDIR", given["GOCOVERDIR"])
	want("MINGOS_FORBIDDEN_WORDS_FILE", given["MINGOS_FORBIDDEN_WORDS_FILE"])
	want("TZ", testseal.Zone)

	home, ok := c.get("HOME")
	switch {
	case !ok || home == "":
		wrong = append(wrong, "HOME is missing or empty; want the sealed home")
	case strings.EqualFold(home, given["HOME"]) || strings.EqualFold(home, given["USERPROFILE"]) || strings.EqualFold(home, given["LOCALAPPDATA"]):
		wrong = append(wrong, fmt.Sprintf("HOME = %q, a real home path; want the sealed home", home))
	default:
		for _, name := range []string{"USERPROFILE", "LOCALAPPDATA"} {
			v, ok := c.get(name)
			below := strings.HasPrefix(v, home+`\`) && !slices.Contains(strings.Split(v[len(home)+1:], `\`), "..")
			if !ok || !(v == home || below) {
				wrong = append(wrong, fmt.Sprintf("%s = %q (present: %v); want HOME's sealed value %q or a path below it", name, v, ok, home))
			}
		}
	}
	for name := range sessionVariables {
		if v, ok := c.get(name); ok {
			wrong = append(wrong, fmt.Sprintf("session variable %s = %q passed through; it is not on the whitelist", name, v))
		}
	}
	if len(c.twice) > 0 {
		wrong = append(wrong, fmt.Sprintf("names given twice (case ignored, as Windows does): %q", c.twice))
	}
	if len(wrong) > 0 {
		t.Errorf("EnvironFor(windows) = %q:\n  %s", env, strings.Join(wrong, "\n  "))
	}
}

// The same rule seen from the other side ([test standard 1.6]「一条规矩管着几个方向、几个对象
// 的，按方向乘对象逐格配见证」): the Windows additions belong to the Windows cell
// only. Intent 他要什么「不许弄坏的：…已收货的四张…的行为」——on macOS and Linux the
// sealed environment stays what it was: TMPDIR is the directory handed in,
// HOME the sealed home (testseal.Home), TZ pinned to testseal.Zone, the
// whitelisted variables pass. Oracle: a starter environment holding the
// Windows names too (a Unix host may well have them) — on these systems
// they are not on the whitelist and must not come through, nor must the
// session variables; judged in one assertion with the passes.
func TestEnvironForUnixKeepsTheSealedEnvironmentAndNoWindowsVariables(t *testing.T) {
	const tmp = "/private/var/folders/xy/mingos-run/t-7"
	given := map[string]string{
		"PATH":                        "/usr/local/go/bin:/usr/bin:/bin",
		"HOME":                        "/Users/someone",
		"TMPDIR":                      "/private/var/folders/xy/T/",
		"GOCACHE":                     "/Users/someone/Library/Caches/go-build",
		"GOCOVERDIR":                  "/somewhere/cover",
		"MINGOS_FORBIDDEN_WORDS_FILE": "/somewhere/words.txt",
		"SystemRoot":                  `C:\Windows`,
		"SystemDrive":                 `C:`,
		"TEMP":                        "/somewhere/temp",
		"TMP":                         "/somewhere/tmp",
		"USERPROFILE":                 "/Users/someone",
		"LOCALAPPDATA":                "/Users/someone/AppData/Local",
	}
	for k, v := range sessionVariables {
		given[k] = v
	}
	for _, goos := range []string{"darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			env := testseal.EnvironFor(goos, tmp, starter(given, false))
			got := map[string]string{}
			var twice []string
			for _, kv := range env {
				k, v, _ := strings.Cut(kv, "=")
				if _, dup := got[k]; dup {
					twice = append(twice, k)
				}
				got[k] = v
			}

			var wrong []string
			for name, value := range map[string]string{
				"TMPDIR":                      tmp,
				"HOME":                        testseal.Home(),
				"TZ":                          testseal.Zone,
				"PATH":                        given["PATH"],
				"GOCACHE":                     given["GOCACHE"],
				"GOCOVERDIR":                  given["GOCOVERDIR"],
				"MINGOS_FORBIDDEN_WORDS_FILE": given["MINGOS_FORBIDDEN_WORDS_FILE"],
			} {
				if v, ok := got[name]; !ok || v != value {
					wrong = append(wrong, fmt.Sprintf("%s = %q (present: %v); want %q", name, v, ok, value))
				}
			}
			refused := []string{"SystemRoot", "SystemDrive", "TEMP", "TMP", "USERPROFILE", "LOCALAPPDATA"}
			for name := range sessionVariables {
				refused = append(refused, name)
			}
			for _, name := range refused {
				for k, v := range got {
					if strings.EqualFold(k, name) {
						wrong = append(wrong, fmt.Sprintf("%s = %q passed through; it is not on the %s whitelist", k, v, goos))
					}
				}
			}
			if len(twice) > 0 {
				wrong = append(wrong, fmt.Sprintf("names given twice: %q", twice))
			}
			if len(wrong) > 0 {
				t.Errorf("EnvironFor(%s) = %q:\n  %s", goos, env, strings.Join(wrong, "\n  "))
			}
		})
	}
}
