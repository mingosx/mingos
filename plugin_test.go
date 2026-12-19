package mingos

// The Claude Code plugin luban@mingosx that this repository is also a
// marketplace for (intent 2026-12-19「插件前门」): the marketplace and
// plugin manifests, the one skill and its wording, that the way to install
// mingos lives only in README (the skill names README's sections and does
// not copy their steps), README's opening sentence and command, the full
// names in every uninstall command, and the plugin's version against a
// fingerprint of its directory. The full paths the skill and README give
// are checked against the installer's own layout in
// install/cmd/mingos-install, which can import the installer's packages.
//
// Each judge here is one function, run on samples (a good one passes, a
// bad one is reported) and then on the real files, so a judge that has
// gone blind fails its own control.

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

const (
	pluginName      = "luban"
	marketplaceName = "mingosx"
	// pluginSource is the one spelling of the marketplace's source (怎么做
	// 「市场来源在 README 与 `plugins/` 里只用 `mingosx/mingos` 一种写法」).
	pluginSource   = "mingosx/mingos"
	pluginFullName = pluginName + "@" + marketplaceName
	repoHomepage   = "https://github.com/mingosx/mingos"
	// The fingerprint table (怎么做「一张『插件版本号 → 插件目录内容指纹』表」):
	// a data file outside the plugin's directory, so the table is not part
	// of what it fingerprints. One line per version: "<version> <sha256 in
	// 64 lowercase hex digits>"; blank lines and lines starting with # are
	// allowed.
	pluginVersionsFile = "plugins/luban-versions.txt"
)

// pluginDir is the plugin's directory below the repository root, the
// marketplace entry's source without its "./".
var pluginDir = filepath.Join("plugins", pluginName)

func readRepoFile(t *testing.T, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("%s cannot be read: %v", rel, err)
	}
	return data
}

// jsonObject decodes data as one JSON object, keeping every key as it is in
// the file (测试标准 1.3: a key's absence is judged on the raw output).
func jsonObject(data []byte) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(data, &obj); err != nil {
		return nil, err
	}
	if obj == nil {
		return nil, fmt.Errorf("not a JSON object")
	}
	return obj, nil
}

func jsonString(obj map[string]json.RawMessage, key string) (string, bool) {
	raw, ok := obj[key]
	if !ok {
		return "", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", false
	}
	return s, true
}

// componentKeys are manifest keys that bring in hooks or MCP servers, which
// the first version does not have (他要什么「第一版只有一个 skill、不带钩子」;
// 测什么「清单与条目里没有 `hooks`、`mcpServers` 键」).
var componentKeys = []string{"hooks", "mcpServers"}

// marketplaceProblems judges .claude-plugin/marketplace.json.
func marketplaceProblems(data []byte) []string {
	var p []string
	obj, err := jsonObject(data)
	if err != nil {
		return []string{fmt.Sprintf("not a JSON object: %v", err)}
	}
	if name, _ := jsonString(obj, "name"); name != marketplaceName {
		p = append(p, fmt.Sprintf("marketplace name is %q, want %q", name, marketplaceName))
	}
	var entries []map[string]json.RawMessage
	if err := json.Unmarshal(obj["plugins"], &entries); err != nil {
		return append(p, fmt.Sprintf("plugins is not a list of objects: %v", err))
	}
	if len(entries) != 1 {
		return append(p, fmt.Sprintf("plugins holds %d entries, want exactly one (%s)", len(entries), pluginName))
	}
	e := entries[0]
	if name, _ := jsonString(e, "name"); name != pluginName {
		p = append(p, fmt.Sprintf("the entry's name is %q, want %q", name, pluginName))
	}
	if src, ok := jsonString(e, "source"); !ok || src != "./plugins/"+pluginName {
		p = append(p, fmt.Sprintf("the entry's source is %s, want the string \"./plugins/%s\"", string(e["source"]), pluginName))
	}
	if _, ok := e["version"]; ok {
		p = append(p, "the entry writes a version; the plugin manifest is where the version lives")
	}
	for _, k := range componentKeys {
		if _, ok := e[k]; ok {
			p = append(p, fmt.Sprintf("the entry has a %q key", k))
		}
	}
	return p
}

// Intent 测什么「插件放在 mingosx/mingos」:「市场清单名 `mingosx`、恰一条 `luban`、`source` 是
// `./plugins/luban`、条目不写 `version`」; 测什么「第一版只有一个 skill」:「清单与条目里没有 `hooks`、
// `mcpServers` 键」.
// Oracle: the intent's own values. Controls: a good manifest passes; one
// bad in each of these ways is reported.
func TestMarketplaceManifestListsOnlyLubanFromItsSubdirectory(t *testing.T) {
	good := `{"name":"mingosx","owner":{"name":"Ming Studio"},"plugins":[{"name":"luban","source":"./plugins/luban","description":"d"}]}`
	if p := marketplaceProblems([]byte(good)); len(p) != 0 {
		t.Fatalf("the judge refuses a right manifest: %q", p)
	}
	for name, bad := range map[string]string{
		"another marketplace name": strings.Replace(good, `"name":"mingosx"`, `"name":"mingos"`, 1),
		"a second plugin":          strings.Replace(good, `}]}`, `},{"name":"other","source":"./plugins/other"}]}`, 1),
		"no plugin":                `{"name":"mingosx","plugins":[]}`,
		"another plugin name":      strings.Replace(good, `"name":"luban"`, `"name":"mingos"`, 1),
		"another source":           strings.Replace(good, `./plugins/luban`, `./plugins/luban/`, 1),
		"a source object":          strings.Replace(good, `"./plugins/luban"`, `{"source":"github","repo":"mingosx/mingos"}`, 1),
		"a version in the entry":   strings.Replace(good, `"description"`, `"version":"0.1.0","description"`, 1),
		"hooks in the entry":       strings.Replace(good, `"description"`, `"hooks":{},"description"`, 1),
		"mcpServers in the entry":  strings.Replace(good, `"description"`, `"mcpServers":{},"description"`, 1),
	} {
		if p := marketplaceProblems([]byte(bad)); len(p) == 0 {
			t.Errorf("the judge accepts a manifest with %s", name)
		}
	}
	for _, p := range marketplaceProblems(readRepoFile(t, ".claude-plugin/marketplace.json")) {
		t.Errorf(".claude-plugin/marketplace.json: %s", p)
	}
}

var pluginVersionShape = regexp.MustCompile(`^0\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// pluginManifestProblems judges plugins/luban/.claude-plugin/plugin.json.
func pluginManifestProblems(data []byte) []string {
	var p []string
	obj, err := jsonObject(data)
	if err != nil {
		return []string{fmt.Sprintf("not a JSON object: %v", err)}
	}
	if name, _ := jsonString(obj, "name"); name != pluginName {
		p = append(p, fmt.Sprintf("plugin name is %q, want %q, the marketplace entry's name", name, pluginName))
	}
	if v, ok := jsonString(obj, "version"); !ok || !pluginVersionShape.MatchString(v) {
		p = append(p, fmt.Sprintf("version is %s, want a string 0.x.y", string(obj["version"])))
	}
	if h, _ := jsonString(obj, "homepage"); h != repoHomepage {
		p = append(p, fmt.Sprintf("homepage is %q, want %q", h, repoHomepage))
	}
	for _, k := range componentKeys {
		if _, ok := obj[k]; ok {
			p = append(p, fmt.Sprintf("the manifest has a %q key", k))
		}
	}
	return p
}

// Intent 测什么「插件放在 mingosx/mingos」:「插件清单名与条目名相同、`version` 是 0.x.y、主页指仓库」;
// 测什么「第一版只有一个 skill」:「清单…里没有 `hooks`、`mcpServers` 键」.
// Oracle: the intent's values (0.x per the project's 0.x rule, homepage
// the GitHub repository). Controls as above.
func TestPluginManifestNamesLubanWithA0xVersionAndTheRepoAsHomepage(t *testing.T) {
	good := `{"name":"luban","version":"0.1.0","description":"d","homepage":"https://github.com/mingosx/mingos"}`
	if p := pluginManifestProblems([]byte(good)); len(p) != 0 {
		t.Fatalf("the judge refuses a right manifest: %q", p)
	}
	for name, bad := range map[string]string{
		"another name":        strings.Replace(good, `"luban"`, `"mingos"`, 1),
		"no version":          strings.Replace(good, `"version":"0.1.0",`, ``, 1),
		"version 1.0.0":       strings.Replace(good, `0.1.0`, `1.0.0`, 1),
		"version with suffix": strings.Replace(good, `0.1.0`, `0.1.0-beta`, 1),
		"version as a number": strings.Replace(good, `"0.1.0"`, `0.1`, 1),
		"another homepage":    strings.Replace(good, `mingosx/mingos"`, `mingosx/mingos/"`, 1),
		"no homepage":         `{"name":"luban","version":"0.1.0"}`,
		"hooks":               strings.Replace(good, `"description"`, `"hooks":"./h.json","description"`, 1),
		"mcpServers":          strings.Replace(good, `"description"`, `"mcpServers":{},"description"`, 1),
	} {
		if p := pluginManifestProblems([]byte(bad)); len(p) == 0 {
			t.Errorf("the judge accepts a manifest with %s", name)
		}
	}
	for _, p := range pluginManifestProblems(readRepoFile(t, "plugins/luban/.claude-plugin/plugin.json")) {
		t.Errorf("plugins/luban/.claude-plugin/plugin.json: %s", p)
	}
}

// pluginTreeProblems judges the plugin's directory dir: exactly one
// SKILL.md, at skills/mingos/SKILL.md; no hooks directory, no hooks.json,
// no .mcp.json; no commands directory (a command is one more thing the
// model can invoke, a second skill in all but name).
func pluginTreeProblems(dir string) []string {
	var p, skills []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir() && (rel == "hooks" || rel == "commands"):
			p = append(p, fmt.Sprintf("the plugin has a %s directory", rel))
		case !d.IsDir() && (d.Name() == "hooks.json" || d.Name() == ".mcp.json"):
			p = append(p, fmt.Sprintf("the plugin has %s", rel))
		case !d.IsDir() && d.Name() == "SKILL.md":
			skills = append(skills, rel)
		}
		return nil
	})
	if err != nil {
		return append(p, fmt.Sprintf("the plugin's directory cannot be read: %v", err))
	}
	if !slices.Equal(skills, []string{"skills/mingos/SKILL.md"}) {
		p = append(p, fmt.Sprintf("the plugin's skills are %q, want exactly skills/mingos/SKILL.md", skills))
	}
	return p
}

// Intent 测什么「第一版只有一个 skill、不带钩子」:「`skills/` 下恰一个 SKILL.md；没有 `hooks/`」;
// 怎么做「插件目录恰一个 skill、没有钩子、没有 MCP」「`plugins/luban/skills/mingos/SKILL.md` 一个 skill」.
// Oracle: the intent's layout. Controls: a sample tree built here passes;
// the same with a second skill, a hooks directory, a .mcp.json, a commands
// directory, or the skill elsewhere is reported.
func TestPluginHasExactlyTheMingosSkillAndNoHooksOrMCP(t *testing.T) {
	mk := func(files ...string) string {
		d := t.TempDir()
		for _, f := range files {
			path := filepath.Join(d, filepath.FromSlash(f))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return d
	}
	base := []string{".claude-plugin/plugin.json", "skills/mingos/SKILL.md"}
	if p := pluginTreeProblems(mk(base...)); len(p) != 0 {
		t.Fatalf("the judge refuses a right tree: %q", p)
	}
	for name, extra := range map[string][]string{
		"a second skill":       {"skills/other/SKILL.md"},
		"hooks/hooks.json":     {"hooks/hooks.json"},
		"a hooks directory":    {"hooks/run.sh"},
		"a .mcp.json":          {".mcp.json"},
		"a commands directory": {"commands/install.md"},
	} {
		if p := pluginTreeProblems(mk(append(slices.Clone(base), extra...)...)); len(p) == 0 {
			t.Errorf("the judge accepts a tree with %s", name)
		}
	}
	if p := pluginTreeProblems(mk(".claude-plugin/plugin.json", "skills/luban/SKILL.md")); len(p) == 0 {
		t.Errorf("the judge accepts the skill under another name")
	}
	for _, p := range pluginTreeProblems(filepath.Join(repoRoot(t), pluginDir)) {
		t.Errorf("%s: %s", pluginDir, p)
	}
}

// frontmatter splits a SKILL.md into its frontmatter fields and its body:
// the first line must be "---" (Claude Code reads frontmatter only from
// line 1), fields run to the next "---" line. A field is an unindented
// "key:" line; indented lines after it continue its value (YAML's folded
// and literal forms, and plain multi-line scalars). Values are trimmed and
// one layer of matching quotes is removed.
func frontmatter(text string) (fields map[string]string, body string, err error) {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	if len(lines) == 0 || lines[0] != "---" {
		return nil, "", fmt.Errorf("the first line is %q, not ---", first(lines))
	}
	fields = map[string]string{}
	key := ""
	for i := 1; i < len(lines); i++ {
		l := lines[i]
		if l == "---" {
			return fields, strings.Join(lines[i+1:], "\n"), nil
		}
		if l != "" && l[0] != ' ' && l[0] != '\t' {
			k, v, ok := strings.Cut(l, ":")
			if !ok {
				return nil, "", fmt.Errorf("frontmatter line %d is not a key: %q", i+1, l)
			}
			key = strings.TrimSpace(k)
			if _, dup := fields[key]; dup {
				return nil, "", fmt.Errorf("frontmatter key %q twice", key)
			}
			v = strings.TrimSpace(v)
			if v == ">" || v == "|" || v == ">-" || v == "|-" {
				v = ""
			}
			fields[key] = v
			continue
		}
		if key != "" {
			fields[key] = strings.TrimSpace(fields[key] + " " + strings.TrimSpace(l))
		}
	}
	return nil, "", fmt.Errorf("the frontmatter is not closed by ---")
}

func first(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return lines[0]
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

// oldLubanWords are words of the old luban's skills — its environment
// skill is about a fresh install and updates of the Luban environment —
// that the new skill's description must not hold, so that "luban" and
// these do not pull the model to the old skill or this one to the old
// requests (他要什么「新插件的 skill 描述里写 mingos 与 `luban@mingosx`，不单写「luban」两个字」;
// 怎么做「不写「环境、全新安装、更新」这类和旧 luban 抢的词」).
// mingosWord is mingos as a word of its own: not part of mingosx, of a
// path or of an address.
var mingosWord = regexp.MustCompile(`(^|[^A-Za-z0-9@/._-])mingos([^A-Za-z0-9@/._-]|$)`)

var oldLubanWords = []string{"环境", "全新安装", "更新", "environment", "update"}

// skillProblems judges the skill's SKILL.md text.
func skillProblems(text string) []string {
	fields, _, err := frontmatter(text)
	if err != nil {
		return []string{err.Error()}
	}
	var p []string
	desc := unquote(fields["description"])
	if !mingosWord.MatchString(strings.ReplaceAll(desc, pluginFullName, "")) {
		p = append(p, fmt.Sprintf("the description %q does not name mingos, the command, outside %s", desc, pluginFullName))
	}
	if !strings.Contains(desc, pluginFullName) {
		p = append(p, fmt.Sprintf("the description %q does not hold %s", desc, pluginFullName))
	}
	if rest := strings.ToLower(strings.ReplaceAll(desc, pluginFullName, "")); strings.Contains(rest, "luban") {
		p = append(p, fmt.Sprintf("the description holds luban outside %s: %q", pluginFullName, desc))
	}
	for _, w := range oldLubanWords {
		if strings.Contains(strings.ToLower(desc), w) {
			p = append(p, fmt.Sprintf("the description holds %q, a word of the old luban's skills", w))
		}
	}
	if n, ok := fields["name"]; ok && unquote(n) != "mingos" {
		p = append(p, fmt.Sprintf("the skill's name is %q; installed it must be luban:mingos", unquote(n)))
	}
	for _, k := range []string{"disable-model-invocation", "allowed-tools"} {
		if _, ok := fields[k]; ok {
			p = append(p, fmt.Sprintf("the frontmatter has %s", k))
		}
	}
	return p
}

// Intent 测什么「新插件的 skill 描述里写 mingos 与 `luban@mingosx`」:「frontmatter 从第 1 行起；描述含
// `mingos` 与 `luban@mingosx`；去掉 `luban@mingosx` 后不再有 `luban`；没有 `disable-model-invocation`」;
// 测什么「第一版只有一个 skill」:「frontmatter 里没有 `allowed-tools`」; 怎么做「不写「环境、全新安装、更新」
// 这类和旧 luban 抢的词」「装上后命令名 `luban:mingos`」.
// Oracle: the intent's wording rules. Controls: the intent's own example
// description passes; one bad in each way is reported.
func TestSkillDescriptionNamesMingosAndLubanAtMingosxOnly(t *testing.T) {
	good := "---\nname: mingos\ndescription: 查或装 mingos——luban@mingosx（github.com/mingosx/mingos）带的命令；装 mingos / mingos 装了没 / mingos 什么版本\n---\n\n# body\n"
	if p := skillProblems(good); len(p) != 0 {
		t.Fatalf("the judge refuses the intent's example: %q", p)
	}
	folded := "---\nname: mingos\ndescription: >\n  查或装 mingos，\n  luban@mingosx 带的命令\n---\nbody\n"
	if p := skillProblems(folded); len(p) != 0 {
		t.Fatalf("the judge refuses a folded description: %q", p)
	}
	for name, bad := range map[string]string{
		"a blank line before the frontmatter": "\n" + good,
		"mingos only inside names and paths":  "---\nname: mingos\ndescription: luban@mingosx（github.com/mingosx/mingos）带的命令\n---\n",
		"no luban@mingosx":                    strings.Replace(good, "luban@mingosx", "the plugin", 1),
		"a bare luban":                        strings.Replace(good, "带的命令", "luban 带的命令", 1),
		"a bare Luban":                        strings.Replace(good, "带的命令", "Luban 带的命令", 1),
		"luban in a folded line":              strings.Replace(folded, "带的命令", "luban 带的命令", 1),
		"环境":                                  strings.Replace(good, "带的命令", "带的环境命令", 1),
		"全新安装":                                strings.Replace(good, "带的命令", "全新安装", 1),
		"更新":                                  strings.Replace(good, "带的命令", "更新", 1),
		"disable-model-invocation":            strings.Replace(good, "name: mingos\n", "name: mingos\ndisable-model-invocation: false\n", 1),
		"allowed-tools":                       strings.Replace(good, "name: mingos\n", "name: mingos\nallowed-tools: Bash\n", 1),
		"another name":                        strings.Replace(good, "name: mingos", "name: luban", 1),
		"an unclosed frontmatter":             strings.Replace(good, "\n---\n\n", "\n\n", 1),
	} {
		if p := skillProblems(bad); len(p) == 0 {
			t.Errorf("the judge accepts a SKILL.md with %s", name)
		}
	}
	for _, p := range skillProblems(string(readRepoFile(t, "plugins/luban/skills/mingos/SKILL.md"))) {
		t.Errorf("SKILL.md: %s", p)
	}
}

// fencedBlocks returns the fenced code blocks of a Markdown text, each
// with its info string and lines.
type fenced struct {
	info  string
	lines []string
}

func fencedBlocks(text string) []fenced {
	var out []fenced
	var cur *fenced
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(l)
		switch {
		case cur == nil && strings.HasPrefix(t, "```"):
			cur = &fenced{info: strings.TrimSpace(strings.TrimPrefix(t, "```"))}
		case cur != nil && t == "```":
			out = append(out, *cur)
			cur = nil
		case cur != nil:
			cur.lines = append(cur.lines, l)
		}
	}
	if cur != nil {
		out = append(out, *cur)
	}
	return out
}

// stepWords are what a download, a check or an install step is made of
// (测什么「SKILL.md 里没有 `curl`、`Invoke-WebRequest`、`shasum` 这类步骤代码块」).
var stepWords = []string{"curl", "wget", "Invoke-WebRequest", "shasum", "sha256sum", "Get-FileHash", "gh attestation", "install --from", "chmod +x"}

// readmeStepLines are the lines of README's fenced blocks in the install
// and the check sections that are a step (not a brace, not a few
// characters): what a copied step would repeat.
func readmeStepLines(readme string) []string {
	var out []string
	for _, b := range fencedBlocks(readme) {
		for _, l := range b.lines {
			if t := strings.TrimSpace(l); len(t) >= 16 {
				out = append(out, t)
			}
		}
	}
	return out
}

// skillCopyProblems judges a SKILL.md text against README: no fenced block
// of it holds a step word; no line of README's blocks is repeated in it,
// in a block or not; it does not hold the release's download address.
func skillCopyProblems(skill, readme string) []string {
	var p []string
	for _, b := range fencedBlocks(skill) {
		for _, l := range b.lines {
			for _, w := range stepWords {
				if strings.Contains(l, w) {
					p = append(p, fmt.Sprintf("a code block of the skill holds %q: %q", w, strings.TrimSpace(l)))
				}
			}
		}
	}
	for _, l := range readmeStepLines(readme) {
		if strings.Contains(skill, l) {
			p = append(p, fmt.Sprintf("the skill repeats README's step %q", l))
		}
	}
	if strings.Contains(skill, "releases/latest/download") {
		p = append(p, "the skill holds the release's download address")
	}
	return p
}

// Intent 他要什么「装法只有一份，就是 README；skill 里不抄步骤，只写照 README 那一段做」; 测什么「装法只有一份」:
// 「SKILL.md 里没有 `curl`、`Invoke-WebRequest`、`shasum` 这类步骤代码块」; 怎么做「skill 里没有下载、核对、安装
// 的代码块」.
// Oracle: README's own blocks are the steps; a skill holding one of their
// lines, or a code block made of step words, has copied them. Controls: a
// skill that only points at README passes (a curl named in running text,
// to fetch README, is not a code block); one with a code block of each
// kind, or a README line pasted in its text, is reported.
func TestSkillCopiesNoInstallOrCheckStepFromReadme(t *testing.T) {
	readme := string(readRepoFile(t, "README.md"))
	good := "---\nname: mingos\ndescription: d\n---\n\nFetch the tag's README with `curl -fsSL` and run, as written, the block after your system's label in \"Install without the plugin\".\n\n```sh\n\"$HOME/.local/bin/mingos\" --version\n```\n"
	if p := skillCopyProblems(good, readme); len(p) != 0 {
		t.Fatalf("the judge refuses a skill that points at README: %q", p)
	}
	for name, bad := range map[string]string{
		"a curl block":                good + "\n```sh\ncurl -fsSLO https://example.invalid/x\n```\n",
		"an Invoke-WebRequest block":  good + "\n```powershell\nInvoke-WebRequest -Uri x -OutFile y\n```\n",
		"a shasum block":              good + "\n```sh\nshasum -a 256 -c SHA256SUMS\n```\n",
		"a gh attestation block":      good + "\n```sh\ngh attestation verify f --repo r\n```\n",
		"an installer block":          good + "\n```sh\n./mingos-install_darwin_arm64 install --from \"$PWD\"\n```\n",
		"a README line in plain text": good + "\nThen: " + readmeStepLines(readme)[0] + "\n",
		"the download address":        good + "\nFiles are at https://github.com/mingosx/mingos/releases/latest/download/\n",
	} {
		if p := skillCopyProblems(bad, readme); len(p) == 0 {
			t.Errorf("the judge accepts a skill with %s", name)
		}
	}
	for _, p := range skillCopyProblems(string(readRepoFile(t, "plugins/luban/skills/mingos/SKILL.md")), readme) {
		t.Errorf("SKILL.md: %s", p)
	}
}

// frozenReadme are the README headings and system labels the skill may
// name: only added to, never removed (怎么做「冻结表只增不删」). A plugin does
// not update itself by default, so a skill already installed keeps
// naming them in every later README it fetches. A heading is a whole
// line; a label is the start of a line (Windows' runs on to the next line
// in README).
var frozenReadme = []struct {
	heading bool
	text    string
}{
	{true, "## Install without the plugin / 不经插件安装"},
	{true, "## Check where the files come from / 核对文件从哪来"},
	{false, "macOS (Apple silicon)"},
	{false, "Linux (x86-64)"},
	{false, "Linux (ARM64)"},
	{false, "Windows (x86-64)"},
}

// readmeLines splits README into lines.
func readmeLines(readme string) []string {
	return strings.Split(strings.ReplaceAll(readme, "\r\n", "\n"), "\n")
}

// frozenMissing returns the frozen items README no longer holds: a heading
// not a whole line of it, a label no line starts with.
func frozenMissing(readme string) []string {
	lines := readmeLines(readme)
	var miss []string
	for _, f := range frozenReadme {
		found := slices.ContainsFunc(lines, func(l string) bool {
			if f.heading {
				return l == f.text
			}
			return strings.HasPrefix(l, f.text)
		})
		if !found {
			miss = append(miss, f.text)
		}
	}
	return miss
}

// readmeNameables are what a skill can name in README: each "## " heading
// (as itself without "## ", and as each half around " / "), and each
// system label — the start, through its first ")", of a line followed by
// a fenced block before any other text line (a label's line may run on to
// a second line, as Windows' does).
func readmeNameables(readme string) map[string]string {
	lines := readmeLines(readme)
	names := map[string]string{} // name -> the README item it is part of
	for i, l := range lines {
		if strings.HasPrefix(l, "## ") {
			h := strings.TrimPrefix(l, "## ")
			names[h] = l
			for _, half := range strings.Split(h, " / ") {
				names[strings.TrimSpace(half)] = l
			}
			continue
		}
		if j := strings.Index(l, ")"); j > 0 && strings.Contains(l[:j], "(") && !strings.HasPrefix(l, "`") {
			for k := i + 1; k < len(lines) && k <= i+3; k++ {
				if strings.HasPrefix(lines[k], "```") {
					names[l[:j+1]] = l[:j+1]
					break
				}
			}
		}
	}
	return names
}

// frozenHas says whether item, a README heading line or label, is frozen.
func frozenHas(item string) bool {
	return slices.ContainsFunc(frozenReadme, func(f struct {
		heading bool
		text    string
	}) bool {
		return f.text == item
	})
}

// skillNamesProblems judges a skill against README: every README heading
// or label the skill names is frozen; the skill names the install section
// and the check section.
func skillNamesProblems(skill, readme string) []string {
	var p []string
	names := readmeNameables(readme)
	keys := make([]string, 0, len(names))
	for k := range names {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	named := map[string]bool{}
	for _, n := range keys {
		if len(n) < 4 || !strings.Contains(skill, n) {
			continue
		}
		named[names[n]] = true
		if !frozenHas(names[n]) {
			p = append(p, fmt.Sprintf("the skill names %q (README's %q), which the frozen table does not hold", n, names[n]))
		}
	}
	for _, h := range []string{frozenReadme[0].text, frozenReadme[1].text} {
		if !named[h] {
			p = append(p, fmt.Sprintf("the skill does not name README's %q", h))
		}
	}
	return p
}

// smokeNames are the README labels and headings .github/smoke.sh finds
// README's blocks by: its label='…' values and the literal arguments of
// its block calls.
func smokeNames(script string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`label='([^']+)'`).FindAllStringSubmatch(script, -1) {
		out = append(out, m[1])
	}
	for _, m := range regexp.MustCompile(`block ['"]([^'"$]+)['"]`).FindAllStringSubmatch(script, -1) {
		out = append(out, m[1])
	}
	return out
}

// Intent 测什么「装法只有一份，就是 README」:「它点名的标题与系统标签全在冻结表里、冻结表每项都在 README 里（系统标签
// 按行首前缀认）、冻结表包含发版冒烟认的那几个标签；删掉 README 里冻结表的任一项 → 红」.
// Oracle: README itself for what is there; .github/smoke.sh for the labels
// the release smoke finds blocks by (they are what was proven to install).
// Controls: README with any one frozen item's line removed is reported;
// a skill naming a README heading that is not frozen is reported; a skill
// that names neither section is reported.
func TestSkillNamesOnlyFrozenReadmeHeadingsAndLabels(t *testing.T) {
	readme := string(readRepoFile(t, "README.md"))
	if miss := frozenMissing(readme); len(miss) != 0 {
		t.Errorf("README no longer holds the frozen %q", miss)
	}
	for _, f := range frozenReadme {
		var kept []string
		for _, l := range readmeLines(readme) {
			if (f.heading && l == f.text) || (!f.heading && strings.HasPrefix(l, f.text)) {
				continue
			}
			kept = append(kept, l)
		}
		if miss := frozenMissing(strings.Join(kept, "\n")); !slices.Contains(miss, f.text) {
			t.Errorf("README without %q is not reported", f.text)
		}
	}
	smoke := smokeNames(string(readRepoFile(t, ".github/smoke.sh")))
	if len(smoke) < 5 {
		t.Fatalf("the smoke script yields only %q; the reading of it is broken", smoke)
	}
	for _, s := range smoke {
		if !slices.ContainsFunc(frozenReadme, func(f struct {
			heading bool
			text    string
		}) bool {
			return f.text == s || (f.heading && strings.HasPrefix(f.text, s))
		}) {
			t.Errorf("the release smoke finds README's blocks by %q, which the frozen table does not hold", s)
		}
	}
	good := "---\nname: mingos\ndescription: d\n---\nIn \"Install without the plugin\", run the block after `macOS (Apple silicon)`; then the block of \"Check where the files come from\".\n"
	if p := skillNamesProblems(good, readme); len(p) != 0 {
		t.Fatalf("the judge refuses a skill naming frozen items: %q", p)
	}
	if p := skillNamesProblems(good+"See \"Running the tests\".\n", readme); len(p) == 0 {
		t.Errorf("the judge accepts a skill naming README's \"Running the tests\", not frozen")
	}
	if p := skillNamesProblems("---\nname: mingos\ndescription: d\n---\nFollow README.\n", readme); len(p) == 0 {
		t.Errorf("the judge accepts a skill naming neither section")
	}
	for _, p := range skillNamesProblems(string(readRepoFile(t, "plugins/luban/skills/mingos/SKILL.md")), readme) {
		t.Errorf("SKILL.md: %s", p)
	}
}

// smokeWindowsStart is how .github/smoke.sh starts README's Windows block:
// the words from powershell.exe through -File on its line.
func smokeWindowsStart(script string) string {
	m := regexp.MustCompile(`powershell\.exe [^\n"]*?-File`).FindString(script)
	return m
}

// Intent 怎么做「Windows 把代码块存成 `.ps1`，逐字照发版冒烟的起法 `powershell.exe -NoProfile
// -NonInteractive -ExecutionPolicy Bypass -File` 起（桌面版 Windows 默认禁止跑脚本）」.
// Oracle: the release smoke script, which ran README's Windows block that
// way on the hosted Windows; the skill holds the same words.
func TestSkillStartsTheWindowsBlockTheWayTheReleaseSmokeDoes(t *testing.T) {
	start := smokeWindowsStart(string(readRepoFile(t, ".github/smoke.sh")))
	if !strings.Contains(start, "-ExecutionPolicy Bypass") {
		t.Fatalf("the smoke script's start of the Windows block reads %q; the reading of it is broken", start)
	}
	skill := string(readRepoFile(t, "plugins/luban/skills/mingos/SKILL.md"))
	if !strings.Contains(skill, start) {
		t.Errorf("SKILL.md does not start the Windows block with %q", start)
	}
	if !strings.Contains(skill, ".ps1") {
		t.Errorf("SKILL.md does not have the Windows block saved as a .ps1 file")
	}
}

// Intent 他要什么「他说装，报结果时写明「来源证明没核」，不许说成核过」.
// Oracle: the intent's phrase. The skill is the only place that tells the
// AI what to report; it must hold the phrase it is to report.
func TestSkillTellsToReportTheAttestationAsNotChecked(t *testing.T) {
	skill := string(readRepoFile(t, "plugins/luban/skills/mingos/SKILL.md"))
	if !strings.Contains(skill, "来源证明没核") {
		t.Errorf("SKILL.md does not hold 「来源证明没核」, what the AI reports when it installs on the checksum alone")
	}
}

const (
	openingSentence = "装 mingos，插件在 mingosx/mingos"
	installCommand  = "claude plugin install luban --marketplace mingosx/mingos"
	renameSentence  = "暂名 mingos，以后改名 luban"
)

// readmeTopProblems judges README's opening: the sentence and the command
// stand before the install-without-the-plugin section, and the rename
// sentence is somewhere in README.
func readmeTopProblems(readme string) []string {
	var p []string
	top, _, ok := strings.Cut(readme, "\n"+frozenReadme[0].text+"\n")
	if !ok {
		return []string{fmt.Sprintf("README has no %q line", frozenReadme[0].text)}
	}
	for _, s := range []string{openingSentence, installCommand} {
		if !strings.Contains(top, s) {
			p = append(p, fmt.Sprintf("README does not hold %q before %q", s, frozenReadme[0].text))
		}
	}
	if !strings.Contains(readme, renameSentence) {
		p = append(p, fmt.Sprintf("README does not hold %q", renameSentence))
	}
	return p
}

// Intent 测什么「README 加两段」「开口那一句带上插件地址」:「README 里有「装 mingos，插件在 mingosx/mingos」那句、
// `claude plugin install luban --marketplace mingosx/mingos` 原文、「暂名 mingos，以后改名 luban」那句」;
// 他要什么「README 最上面写同一句和对应的命令」.
// Oracle: the intent's words, exactly. Control: the same README with the
// sentence moved below the first install section is reported.
func TestReadmeOpensWithTheSentenceAndTheInstallCommand(t *testing.T) {
	readme := string(readRepoFile(t, "README.md"))
	for _, p := range readmeTopProblems(readme) {
		t.Errorf("%s", p)
	}
	moved := "# mingos\n\n" + frozenReadme[0].text + "\n\n" + openingSentence + "\n\n    " + installCommand + "\n\n" + renameSentence + "\n"
	if p := readmeTopProblems(moved); len(p) == 0 {
		t.Errorf("the judge accepts the sentence and command placed below %q", frozenReadme[0].text)
	}
}

var (
	// sourceUses are the places a text gives a marketplace's source: the
	// --marketplace option of an install, and marketplace add (claude plugin
	// marketplace add, or /plugin marketplace add inside Claude Code).
	sourceUses = []*regexp.Regexp{
		regexp.MustCompile("--marketplace[ =]+([^\\s`'\"]+)"),
		regexp.MustCompile("marketplace\\s+add\\s+(?:-\\S+\\s+)*([^\\s`'\"]+)"),
	}
	// uninstalls and removals: claude plugin uninstall|remove <plugin>,
	// /plugin uninstall <plugin>; claude plugin marketplace remove|rm <name>,
	// /plugin marketplace remove|rm <name>. Options before the name skipped.
	pluginUninstall = regexp.MustCompile("plugins?\\s+(?:uninstall|remove)\\s+(?:-\\S+(?:\\s+(?:user|project|local))?\\s+)*([^\\s`'\"]+)")
	marketRemove    = regexp.MustCompile("marketplace\\s+(?:remove|rm)\\s+(?:-\\S+\\s+)*([^\\s`'\"]+)")
)

// trimName cuts the punctuation that may follow a name in running text.
func trimName(s string) string { return strings.TrimRight(s, ".,;:)）。，；：") }

// sourceAndNameProblems judges one text: every marketplace source it gives
// is mingosx/mingos; every plugin it uninstalls is named luban@mingosx;
// every marketplace it removes is named mingosx.
func sourceAndNameProblems(text string) []string {
	var p []string
	for _, re := range sourceUses {
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			if trimName(m[1]) != pluginSource {
				p = append(p, fmt.Sprintf("%q gives the source as %q, not %q", m[0], m[1], pluginSource))
			}
		}
	}
	for _, m := range pluginUninstall.FindAllStringSubmatch(text, -1) {
		if trimName(m[1]) != pluginFullName {
			p = append(p, fmt.Sprintf("%q uninstalls %q, not by the full name %s", m[0], m[1], pluginFullName))
		}
	}
	for _, m := range marketRemove.FindAllStringSubmatch(text, -1) {
		if trimName(m[1]) != marketplaceName {
			p = append(p, fmt.Sprintf("%q removes %q, not the marketplace %s", m[0], m[1], marketplaceName))
		}
	}
	return p
}

// Intent 测什么「README 加两段」:「README 与 `plugins/` 里的市场来源只有 `mingosx/mingos` 一种写法；README 与
// skill 里所有卸插件、摘市场的命令都带全名」; 他要什么「任何卸插件、摘市场的命令一律写全名（`luban@mingosx`、
// `mingosx`），不写裸 luban——同名插件并存时按短名卸会卸到别人的」（持单人 12:36 实测：短名卸掉的是别人的那个）.
// Oracle: the intent's names. Controls: each wrong spelling of a source,
// a short name in each uninstall form, and another marketplace removed are
// reported; the full names pass. Then README and every file below plugins/.
func TestReadmeAndPluginUseOneSourceSpellingAndFullNamesToUninstall(t *testing.T) {
	good := "`claude plugin install luban --marketplace mingosx/mingos`; `claude plugin marketplace add mingosx/mingos`; " +
		"`claude plugin uninstall luban@mingosx`; `claude plugin uninstall --scope user luban@mingosx`; " +
		"`claude plugin marketplace remove mingosx`; `/plugin uninstall luban@mingosx`; `claude plugin marketplace rm mingosx`"
	if p := sourceAndNameProblems(good); len(p) != 0 {
		t.Fatalf("the judge refuses the full names: %q", p)
	}
	for _, bad := range []string{
		"claude plugin install luban --marketplace https://github.com/mingosx/mingos",
		"claude plugin install luban --marketplace=mingosx/mingos.git",
		"claude plugin marketplace add github.com/mingosx/mingos",
		"/plugin marketplace add https://github.com/mingosx/mingos.git",
		"claude plugin uninstall luban",
		"claude plugin remove luban",
		"claude plugin uninstall --scope user luban",
		"claude plugins uninstall -y luban",
		"/plugin uninstall luban",
		"claude plugin marketplace remove otherluban",
		"claude plugin marketplace rm mingos",
	} {
		if p := sourceAndNameProblems(bad); len(p) == 0 {
			t.Errorf("the judge accepts %q", bad)
		}
	}
	root := repoRoot(t)
	texts := map[string]string{"README.md": string(readRepoFile(t, "README.md"))}
	err := filepath.WalkDir(filepath.Join(root, "plugins"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		texts[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatalf("plugins/ cannot be read: %v", err)
	}
	if _, ok := texts["plugins/luban/skills/mingos/SKILL.md"]; !ok {
		t.Errorf("plugins/ holds no plugins/luban/skills/mingos/SKILL.md")
	}
	for name, text := range texts {
		for _, p := range sourceAndNameProblems(text) {
			t.Errorf("%s: %s", name, p)
		}
	}
}

// pluginFingerprint is the fingerprint of a plugin directory's content: the
// sha256 of one line per regular file, in byte order of the slash path
// below dir — "<path>\x00<sha256 of its bytes in hex>\n". Names .DS_Store
// (Finder's, kept out of git) are left out; anything that is neither a
// directory nor a regular file is an error.
func pluginFingerprint(dir string) (string, error) {
	type entry struct{ path, sum string }
	var files []entry
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() == ".DS_Store" {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		s := sha256.Sum256(data)
		files = append(files, entry{filepath.ToSlash(rel), hex.EncodeToString(s[:])})
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", fmt.Errorf("%s holds no file", dir)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	var b bytes.Buffer
	for _, f := range files {
		fmt.Fprintf(&b, "%s\x00%s\n", f.path, f.sum)
	}
	s := sha256.Sum256(b.Bytes())
	return hex.EncodeToString(s[:]), nil
}

var versionLine = regexp.MustCompile(`^(\S+) ([0-9a-f]{64})$`)

// pluginVersionProblems judges the fingerprint table against the plugin
// directory dir at version: every line well formed, no version twice, and
// the line of version holding dir's fingerprint.
func pluginVersionProblems(table, version, dir string) []string {
	var p []string
	seen := map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(table))
	n := 0
	for sc.Scan() {
		n++
		l := sc.Text()
		if strings.TrimSpace(l) == "" || strings.HasPrefix(l, "#") {
			continue
		}
		m := versionLine.FindStringSubmatch(l)
		if m == nil || !pluginVersionShape.MatchString(m[1]) {
			p = append(p, fmt.Sprintf("line %d %q is not \"<0.x.y> <64 hex digits>\"", n, l))
			continue
		}
		if _, dup := seen[m[1]]; dup {
			p = append(p, fmt.Sprintf("version %s is in the table twice", m[1]))
		}
		seen[m[1]] = m[2]
	}
	got, err := pluginFingerprint(dir)
	if err != nil {
		return append(p, fmt.Sprintf("the plugin's fingerprint: %v", err))
	}
	want, ok := seen[version]
	switch {
	case !ok:
		p = append(p, fmt.Sprintf("the table has no line for the plugin's version %s (its content's fingerprint is %s)", version, got))
	case want != got:
		p = append(p, fmt.Sprintf("the plugin's content is not that of version %s: fingerprint %s, the table's %s — raise the version and add a line", version, got, want))
	}
	return p
}

// Intent 测什么「插件写明自己的版本号」:「插件目录内容改一字节、当前版本那一行的指纹没跟着对上 → 红；表里有重复的
// 版本号 → 红；当前内容对得上当前版本那一行 → 绿」; 他要什么「插件写明自己的版本号，从 0.1.0 起照 0.x 规矩抬」.
// Oracle: the table is the record of what each version shipped; content
// that differs from its version's line is a changed plugin under an old
// version, which installed users never see (a third-party marketplace does
// not update by default). Controls on copies of the real plugin directory,
// judged by the same function: one byte changed, a file renamed and a file
// added are reported against the real table; the real table with its
// current line doubled is reported. That the table only ever grows cannot
// be judged here (the verdict's copy has no history): AGENTS.md carries
// it as a rule, checked below by name.
func TestPluginVersionMatchesItsFingerprintLine(t *testing.T) {
	root := repoRoot(t)
	dir := filepath.Join(root, pluginDir)
	obj, err := jsonObject(readRepoFile(t, "plugins/luban/.claude-plugin/plugin.json"))
	if err != nil {
		t.Fatalf("plugin.json: %v", err)
	}
	version, _ := jsonString(obj, "version")
	table := string(readRepoFile(t, pluginVersionsFile))
	for _, p := range pluginVersionProblems(table, version, dir) {
		t.Errorf("%s: %s", pluginVersionsFile, p)
	}

	cp := func(t *testing.T) string {
		d := t.TempDir()
		err := filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(dir, path)
			if e.IsDir() {
				return os.MkdirAll(filepath.Join(d, rel), 0o755)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(d, rel), data, 0o644)
		})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	skillIn := func(d string) string { return filepath.Join(d, "skills", "mingos", "SKILL.md") }
	t.Run("the copy as it is matches", func(t *testing.T) {
		if p := pluginVersionProblems(table, version, cp(t)); len(p) != 0 {
			t.Errorf("an unchanged copy is reported: %q", p)
		}
	})
	for name, change := range map[string]func(t *testing.T, d string){
		"one byte changed": func(t *testing.T, d string) {
			data, err := os.ReadFile(skillIn(d))
			if err != nil || len(data) == 0 {
				t.Fatalf("the copy's SKILL.md: %v", err)
			}
			data[len(data)-1] ^= 0x01
			if err := os.WriteFile(skillIn(d), data, 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"a file renamed": func(t *testing.T, d string) {
			if err := os.Rename(skillIn(d), skillIn(d)+".md"); err != nil {
				t.Fatal(err)
			}
		},
		"a file added": func(t *testing.T, d string) {
			if err := os.WriteFile(filepath.Join(d, "NOTES"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name+" is reported", func(t *testing.T) {
			d := cp(t)
			change(t, d)
			if p := pluginVersionProblems(table, version, d); len(p) == 0 {
				t.Errorf("a plugin copy with %s matches version %s's line", name, version)
			}
		})
	}
	t.Run("a version twice is reported", func(t *testing.T) {
		var line string
		for _, l := range strings.Split(table, "\n") {
			if strings.HasPrefix(l, version+" ") {
				line = l
			}
		}
		if line == "" {
			t.Skip("no line for the current version; reported above")
		}
		doubled := table + "\n" + line + "\n"
		if p := pluginVersionProblems(doubled, version, cp(t)); len(p) == 0 {
			t.Errorf("a table with %s twice is accepted", version)
		}
	})

	agents := string(readRepoFile(t, "AGENTS.md"))
	if !strings.Contains(agents, pluginVersionsFile) {
		t.Errorf("AGENTS.md does not name %s, the table it is to carry the rule for (怎么做「写进 `AGENTS.md` 当约定」)", pluginVersionsFile)
	}
}

// Intent 怎么做「`AGENTS.md` 加一句：改了 `plugins/` 的 PR，合回前在本机跑一遍这几条读数」; 怎么做「真的 `claude`
// 不进门测试」.
// Oracle: the intent. The readings with the real claude are not a test
// here (no hosted machine has claude); AGENTS.md is where the rule that
// they are run lives. Judged: AGENTS.md names plugins/ together with
// claude plugin validate, the first of those readings.
func TestAgentNotesSayToRunTheClaudeReadingsForAPluginChange(t *testing.T) {
	agents := string(readRepoFile(t, "AGENTS.md"))
	found := false
	for _, para := range strings.Split(agents, "\n") {
		if strings.Contains(para, "plugins/") && strings.Contains(para, "claude plugin validate") {
			found = true
		}
	}
	if !found {
		t.Errorf("AGENTS.md has no line naming plugins/ together with `claude plugin validate`")
	}
}
