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

	format "github.com/mingosx/mingos/install/contract"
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

// The keys a manifest may hold: metadata only. Every other key Claude Code
// knows brings in a component — hooks, mcpServers, lspServers, commands,
// agents, skills, outputStyles, monitors (review r1 H1: a command or an
// agent can be written inline in the manifest) — which the first version
// does not have (他要什么「第一版只有一个 skill、不带钩子」; 测什么「清单与条目里没有 `hooks`、
// `mcpServers` 键」). A list of what is allowed, not of what is not: a
// component key Claude Code adds later is refused too.
var (
	manifestKeys = []string{"$schema", "name", "version", "description", "author", "homepage", "repository", "license", "keywords"}
	entryKeys    = []string{"name", "source", "description", "author", "homepage", "repository", "license", "keywords", "category", "tags"}
)

// keyProblems reports each key of obj not in allowed.
func keyProblems(what string, obj map[string]json.RawMessage, allowed []string) []string {
	var p []string
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !slices.Contains(allowed, k) {
			p = append(p, fmt.Sprintf("%s has a %q key, not metadata", what, k))
		}
	}
	return p
}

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
	return append(p, keyProblems("the entry", e, append(slices.Clone(entryKeys), "version"))...)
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
		"commands in the entry":    strings.Replace(good, `"description"`, `"commands":["./c.md"],"description"`, 1),
		"strict false (the entry defines the components)": strings.Replace(good, `"description"`, `"strict":false,"description"`, 1),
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
	return append(p, keyProblems("the manifest", obj, manifestKeys)...)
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
		"commands inline":     strings.Replace(good, `"description"`, `"commands":{"x":{"content":"y"}},"description"`, 1),
		"agents":              strings.Replace(good, `"description"`, `"agents":["./a.md"],"description"`, 1),
		"monitors":            strings.Replace(good, `"description"`, `"monitors":"./m.json","description"`, 1),
		"skills":              strings.Replace(good, `"description"`, `"skills":["./more"],"description"`, 1),
	} {
		if p := pluginManifestProblems([]byte(bad)); len(p) == 0 {
			t.Errorf("the judge accepts a manifest with %s", name)
		}
	}
	for _, p := range pluginManifestProblems(readRepoFile(t, "plugins/luban/.claude-plugin/plugin.json")) {
		t.Errorf("plugins/luban/.claude-plugin/plugin.json: %s", p)
	}
}

// pluginTreeProblems judges the plugin's directory dir by what it may
// hold, not by what it may not (review r1 H1: monitors/, bin/, agents/ are
// components too, and Claude Code may add more): at the top only
// .claude-plugin and skills; .claude-plugin holds only plugin.json; skills
// holds only mingos, and it only SKILL.md (review r2 H1: a script or a
// reference file beside SKILL.md is a second place the way to install can
// be written down; the one place is README). Names .DS_Store are left out.
func pluginTreeProblems(dir string) []string {
	var p []string
	only := func(sub string, allowed ...string) {
		entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(sub)))
		if err != nil {
			p = append(p, fmt.Sprintf("%q cannot be read: %v", sub, err))
			return
		}
		for _, e := range entries {
			if e.Name() != ".DS_Store" && !slices.Contains(allowed, e.Name()) {
				p = append(p, fmt.Sprintf("the plugin holds %s/%s; at %q only %q may be", sub, e.Name(), sub, allowed))
			}
		}
	}
	only(".", ".claude-plugin", "skills")
	only(".claude-plugin", "plugin.json")
	only("skills", "mingos")
	only("skills/mingos", "SKILL.md")
	var skills []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == "SKILL.md" {
			rel, _ := filepath.Rel(dir, path)
			skills = append(skills, filepath.ToSlash(rel))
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
// Oracle: the intent's layout; Claude Code's plugin directory layout for
// what else a directory can bring in. Controls: a sample tree built here
// passes; the same with a second skill, a file beside SKILL.md,
// hooks, a .mcp.json, commands, agents, monitors, bin, or the skill
// elsewhere is reported.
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
	if p := pluginTreeProblems(mk(append(slices.Clone(base), ".DS_Store", "skills/mingos/.DS_Store")...)); len(p) != 0 {
		t.Fatalf("the judge refuses a tree with Finder's .DS_Store: %q", p)
	}
	for name, extra := range map[string][]string{
		"a second skill":              {"skills/other/SKILL.md"},
		"a second SKILL.md below":     {"skills/mingos/more/SKILL.md"},
		"a script beside SKILL.md":    {"skills/mingos/scripts/install-macos.sh"},
		"a reference beside SKILL.md": {"skills/mingos/reference.md"},
		"a README in the plugin":      {"README.md"},
		"hooks/hooks.json":            {"hooks/hooks.json"},
		"a .mcp.json":                 {".mcp.json"},
		"a commands directory":        {"commands/install.md"},
		"an agents directory":         {"agents/a.md"},
		"a monitors directory":        {"monitors/monitors.json"},
		"a bin directory":             {"bin/tool"},
		"a second file in the config": {".claude-plugin/marketplace.json"},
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
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue // a YAML comment (review r2 L4)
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

// skillFields are the frontmatter fields the skill may have: what names
// and describes it, and nothing that changes how it runs.
var skillFields = []string{"name", "description", "when_to_use", "argument-hint", "license", "metadata"}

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
	// What the model reads in the skill listing is the description with
	// when_to_use appended (Claude Code's skills page; review r1 M2): the
	// wording rules hold for both.
	listed := desc + " " + unquote(fields["when_to_use"])
	if rest := strings.ToLower(strings.ReplaceAll(listed, pluginFullName, "")); strings.Contains(rest, "luban") {
		p = append(p, fmt.Sprintf("the listed text holds luban outside %s: %q", pluginFullName, listed))
	}
	for _, w := range oldLubanWords {
		if strings.Contains(strings.ToLower(listed), w) {
			p = append(p, fmt.Sprintf("the listed text holds %q, a word of the old luban's skills", w))
		}
	}
	if n, ok := fields["name"]; ok && unquote(n) != "mingos" {
		p = append(p, fmt.Sprintf("the skill's name is %q; installed it must be luban:mingos", unquote(n)))
	}
	// What the frontmatter may hold, not what it may not (review r2 M2):
	// every other field Claude Code knows changes whether the model picks
	// the skill up by itself (disable-model-invocation, paths), who runs it
	// and where (context, agent, model, effort), what it may run
	// (allowed-tools, disallowed-tools, shell) or brings in a hook (hooks).
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !slices.Contains(skillFields, k) {
			p = append(p, fmt.Sprintf("the frontmatter has %s, not one of %q", k, skillFields))
		}
	}
	return p
}

// Intent 测什么「新插件的 skill 描述里写 mingos 与 `luban@mingosx`」:「frontmatter 从第 1 行起；描述含
// `mingos` 与 `luban@mingosx`；去掉 `luban@mingosx` 后不再有 `luban`；没有 `disable-model-invocation`」;
// 测什么「第一版只有一个 skill」:「frontmatter 里没有 `allowed-tools`」; 怎么做「不写「环境、全新安装、更新」
// 这类和旧 luban 抢的词」「装上后命令名 `luban:mingos`」.
// Oracle: the intent's wording rules; Claude Code's skills page for the
// fields that change what the model reads (when_to_use) and whether it
// picks the skill up by itself (disable-model-invocation, paths), and for
// a skill's own hooks. Controls: the intent's own example
// description passes; one bad in each way is reported.
func TestSkillDescriptionNamesMingosAndLubanAtMingosxOnly(t *testing.T) {
	good := "---\nname: mingos\ndescription: 查或装 mingos——luban@mingosx（github.com/mingosx/mingos）带的命令；装 mingos / mingos 装了没 / mingos 什么版本\n---\n\n# body\n"
	if p := skillProblems(good); len(p) != 0 {
		t.Fatalf("the judge refuses the intent's example: %q", p)
	}
	folded := "---\nname: mingos\n# the one skill of the plugin\ndescription: >\n  查或装 mingos，\n  luban@mingosx 带的命令\n---\nbody\n"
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
		"paths":                               strings.Replace(good, "name: mingos\n", "name: mingos\npaths: \"**/*.go\"\n", 1),
		"hooks":                               strings.Replace(good, "name: mingos\n", "name: mingos\nhooks:\n  PreToolUse:\n    - command: echo hi\n", 1),
		"luban in when_to_use":                strings.Replace(good, "name: mingos\n", "name: mingos\nwhen_to_use: luban 装了没\n", 1),
		"更新 in when_to_use":                   strings.Replace(good, "name: mingos\n", "name: mingos\nwhen_to_use: mingos 更新\n", 1),
		"context fork":                        strings.Replace(good, "name: mingos\n", "name: mingos\ncontext: fork\nagent: general-purpose\n", 1),
		"disallowed-tools":                    strings.Replace(good, "name: mingos\n", "name: mingos\ndisallowed-tools: Bash\n", 1),
		"model":                               strings.Replace(good, "name: mingos\n", "name: mingos\nmodel: haiku\n", 1),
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

// The judge of 「装法只有一份」 was reported twice (review r1 H2, r2 H1)
// while it was a list of the tools README's steps happen to use: a skill
// written with another tool went past it. It now stands on what any way
// of installing a release must name — the release's own files, from the
// release format (install/contract), the one place they are defined — and
// on structure: the skill's directory holds SKILL.md and nothing else
// (TestPluginHasExactlyTheMingosSkillAndNoHooksOrMCP), so there is no
// script to keep a second copy in. What it still cannot see is a way of
// installing that names no release file (a wildcard download); that is
// left to review.

// releaseFileWord matches any file of a release, as a word of its own:
// the root's and the installer's for every platform, SHA256SUMS, FORMAT.
var releaseFileWord = func() *regexp.Regexp {
	var alts []string
	for _, f := range format.Files() {
		alts = append(alts, regexp.QuoteMeta(f))
	}
	return regexp.MustCompile(`(^|[^A-Za-z0-9_-])(` + strings.Join(alts, "|") + `)([^A-Za-z0-9_-]|$)`)
}()

// stepTokens are pieces of a step that no file name shows: a release's
// download address, the installer started on a release directory.
var stepTokens = []string{"releases/download/", "releases/latest/download", "install --from"}

// squash collapses each run of white space in s to one space.
func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// readmeStepLines are the lines of the fenced blocks of README's install
// and check sections that do something (not a brace, not a change of
// directory, not a few characters), without the && | or \ that chains
// them: what a copied step would repeat.
func readmeStepLines(readme string) []string {
	var steps []string
	for _, sec := range strings.Split(readme, "\n## ") {
		h, _, _ := strings.Cut(sec, "\n")
		if "## "+h == frozenReadme[0].text || "## "+h == frozenReadme[1].text {
			steps = append(steps, sec)
		}
	}
	var out []string
	for _, b := range fencedBlocks(strings.Join(steps, "\n")) {
		for _, l := range b.lines {
			t := squash(strings.TrimRight(strings.TrimSpace(l), "&|\\ "))
			if len(t) < 16 || strings.HasPrefix(t, "cd ") || strings.HasPrefix(t, "Set-Location ") {
				continue
			}
			out = append(out, t)
		}
	}
	return out
}

// skillCopyProblems judges a SKILL.md text against README and the release
// format: it names no release file, holds no step token, and repeats no
// step line of README (white space squashed on both sides), in whatever
// Markdown form.
func skillCopyProblems(skill, readme string) []string {
	var p []string
	// A line that uninstalls may name the installer of the download
	// directory: on Windows it is the one that can uninstall (AGENTS.md,
	// the release smoke's installed(); review r3 M4).
	for _, l := range strings.Split(skill, "\n") {
		if regexp.MustCompile(`\buninstall\b`).MatchString(l) {
			continue
		}
		for _, m := range releaseFileWord.FindAllStringSubmatch(l, -1) {
			p = append(p, fmt.Sprintf("the skill names the release file %s; README is where the release's files are named", m[2]))
		}
	}
	for _, w := range stepTokens {
		if strings.Contains(skill, w) {
			p = append(p, fmt.Sprintf("the skill holds %q, a piece of README's steps", w))
		}
	}
	flat := squash(skill)
	for _, l := range readmeStepLines(readme) {
		if strings.Contains(flat, l) {
			p = append(p, fmt.Sprintf("the skill repeats README's step %q", l))
		}
	}
	return p
}

// Intent 他要什么「装法只有一份，就是 README；skill 里不抄步骤，只写照 README 那一段做」; 测什么「装法只有一份」:
// 「SKILL.md 里没有 `curl`、`Invoke-WebRequest`、`shasum` 这类步骤代码块」; 怎么做「skill 里没有下载、核对、安装
// 的代码块」「用 `curl` 取那个标签上的 raw README」「核不过要卸时先跑已装的 `mingos-install uninstall`、再删
// `~/mingos-download`」.
// Oracle: the release format's file list and README's own blocks; a skill
// naming a release file or holding a piece of README's steps, in any form,
// has written down a way to install. Controls: a skill that fetches the
// tag's README in a code block, points at README's sections, names
// `gh attestation verify` in running text and removes the download
// directory passes; a step copied as a fenced, a ~~~, an indented block,
// inline code, a README line pasted with its && dropped, and a way of
// installing written with other tools (gh release download, sha256sum
// --check) are reported.
func TestSkillCopiesNoInstallOrCheckStepFromReadme(t *testing.T) {
	readme := string(readRepoFile(t, "README.md"))
	good := "---\nname: mingos\ndescription: d\n---\n\nFind the latest tag and fetch its README:\n\n```sh\ncurl -fsSI https://github.com/mingosx/mingos/releases/latest | grep -i '^location:'\ncurl -fsSL \"https://raw.githubusercontent.com/mingosx/mingos/$tag/README.md\"\n```\n\nRun, as written, the block after your system's label in \"Install without the plugin\"; 核法那段里的 gh attestation verify 失败时卸掉：先用根的完整路径 uninstall，再 `cd ~/mingos-download` 之外删掉 `~/mingos-download`。\n\n```sh\n\"$HOME/.local/bin/mingos\" --version\n```\n"
	if p := skillCopyProblems(good, readme); len(p) != 0 {
		t.Fatalf("the judge refuses a skill that fetches README and points at it: %q", p)
	}
	if p := skillCopyProblems(good+"\nOn Windows: `& \"$HOME\\mingos-download\\mingos-install_windows_amd64.exe\" uninstall`\n", readme); len(p) != 0 {
		t.Errorf("the judge refuses the download directory's installer on an uninstall line: %q", p)
	}
	lines := readmeStepLines(readme)
	if len(lines) < 10 {
		t.Fatalf("README yields only %d step lines; the reading of it is broken", len(lines))
	}
	for name, bad := range map[string]string{
		"a fenced download":                good + "\n```sh\ncurl -fsSLO https://github.com/mingosx/mingos/releases/download/v0.1.0/x\n```\n",
		"an inline download":               good + "\nThen `curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/x`.\n",
		"a release file in ~~~":            good + "\n~~~powershell\nInvoke-WebRequest -Uri $u -OutFile mingos-install_windows_amd64.exe\n~~~\n",
		"an indented check":                good + "\n    shasum -a 256 -c --ignore-missing SHA256SUMS\n",
		"an inline check":                  good + "\nCheck with `sha256sum --check --ignore-missing SHA256SUMS`.\n",
		"another tool's download":          good + "\n    gh release download --repo mingosx/mingos --pattern 'mingos_darwin_arm64' --pattern FORMAT\n",
		"an installer step":                good + "\n    ./x install --from \"$PWD\"\n",
		"a README line without its &&":     good + "\nThen: " + lines[1] + "\n",
		"a README line spread over spaces": good + "\nThen:  " + strings.ReplaceAll(lines[len(lines)-1], " ", "   ") + "\n",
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

// readmeHeadings maps each way a skill can name a README "## " heading —
// the heading without "## ", and each half around " / " — to its line.
func readmeHeadings(readme string) map[string]string {
	names := map[string]string{}
	for _, l := range readmeLines(readme) {
		if h, ok := strings.CutPrefix(l, "## "); ok {
			names[h] = l
			for _, half := range strings.Split(h, " / ") {
				names[strings.TrimSpace(half)] = l
			}
		}
	}
	return names
}

var (
	// quotedSpans are the ways a skill quotes a name: backticks, straight
	// and curly double quotes, corner brackets.
	quotedSpans = regexp.MustCompile("`([^`\n]+)`|\"([^\"\n]+)\"|“([^”\n]+)”|「([^」\n]+)」|『([^』\n]+)』")
	// labelShaped is a system label as README writes them: a system's name
	// and something in brackets after it.
	labelShaped = regexp.MustCompile(`(?i)(macOS|Linux|Windows) ?[(（][^)）\n]{1,40}[)）]`)
)

// frozenHas says whether item, a README heading line or label, is frozen.
func frozenHas(item string) bool {
	return slices.ContainsFunc(frozenReadme, func(f struct {
		heading bool
		text    string
	}) bool {
		return f.text == item
	})
}

// skillNamesProblems judges a skill against README, from the skill's side
// (review r1 H3: a name README does not hold must count too, a misspelt
// label first of all):
//   - everything the skill writes in the shape of a system label — a
//     system's name and something in brackets after it — is a frozen
//     label, character for character. This judge was reported three
//     times (review r1 H3, r2 M3, r3 M1): telling a misspelt label
//     (Linux (amd64)) from a remark (Windows (PowerShell)) by its text is
//     not possible, so it is held in the plainest form, and a remark about
//     a system is written in another shape ("in PowerShell on Windows",
//     "Intel Macs");
//   - every quoted name in the skill that is a README heading (whole or a
//     half), or starts with "## ", is a frozen heading — a word that only
//     happens to be a heading's half, in running text, is not a name
//     (review r1 M3);
//   - the skill names the install section and the check section.
func skillNamesProblems(skill, readme string) []string {
	var p []string
	for _, l := range labelShaped.FindAllString(skill, -1) {
		if !slices.ContainsFunc(frozenReadme, func(f struct {
			heading bool
			text    string
		}) bool {
			return !f.heading && f.text == l
		}) {
			p = append(p, fmt.Sprintf("the skill writes %q, shaped like a system label but not a frozen one", l))
		}
	}
	headings := readmeHeadings(readme)
	for _, m := range quotedSpans.FindAllStringSubmatch(skill, -1) {
		q := strings.TrimSpace(strings.Join(m[1:], ""))
		if line, ok := headings[strings.TrimPrefix(q, "## ")]; ok {
			if !frozenHas(line) {
				p = append(p, fmt.Sprintf("the skill names %q (README's %q), which the frozen table does not hold", q, line))
			}
		} else if strings.HasPrefix(q, "## ") {
			p = append(p, fmt.Sprintf("the skill names the heading %q, which README does not hold", q))
		}
	}
	for _, h := range []string{frozenReadme[0].text, frozenReadme[1].text} {
		named := false
		for n, line := range headings {
			if line == h && len(n) >= 4 && strings.Contains(skill, n) {
				named = true
			}
		}
		if !named {
			p = append(p, fmt.Sprintf("the skill does not name README's %q", h))
		}
	}
	sort.Strings(p)
	return p
}

// smokeLabels are the labels .github/smoke.sh finds README's install blocks
// by, each with the kind of fenced block it takes (its label='…' and
// fence=… on one line).
func smokeLabels(script string) map[string]string {
	out := map[string]string{}
	for _, m := range regexp.MustCompile(`label='([^']+)'[^\n]*fence=(\w+)`).FindAllStringSubmatch(script, -1) {
		out[m[1]] = m[2]
	}
	return out
}

// smokeHeadings are the literal arguments of the smoke script's block calls.
func smokeHeadings(script string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`block ['"]([^'"$]+)['"]`).FindAllStringSubmatch(script, -1) {
		out = append(out, m[1])
	}
	return out
}

// blockAfterLabel says whether README holds, after the line starting with
// label and before the next "## " heading or the next line starting with
// another of labels, a fenced block of kind fence (review r1 L2: the label
// is not enough, the skill runs the block after it).
func blockAfterLabel(readme, label, fence string, labels []string) bool {
	lines := readmeLines(readme)
	for i, l := range lines {
		if !strings.HasPrefix(l, label) {
			continue
		}
		for _, n := range lines[i+1:] {
			if strings.HasPrefix(n, "## ") || slices.ContainsFunc(labels, func(o string) bool { return o != label && strings.HasPrefix(n, o) }) {
				break
			}
			if n == "```"+fence {
				return true
			}
		}
	}
	return false
}

// Intent 测什么「装法只有一份，就是 README」:「它点名的标题与系统标签全在冻结表里、冻结表每项都在 README 里（系统标签
// 按行首前缀认）、冻结表包含发版冒烟认的那几个标签；删掉 README 里冻结表的任一项 → 红」.
// Oracle: README itself for what is there; .github/smoke.sh for the labels
// the release smoke finds blocks by, and the kind of block each takes
// (they are what was proven to install). Controls: README with any one
// frozen item's line removed is reported; README with a label's block
// removed is reported; a skill naming a README heading that is not frozen,
// a misspelt label, a heading README does not hold, or neither section is
// reported; a word that is a heading's half, in running text, is not.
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
	script := string(readRepoFile(t, ".github/smoke.sh"))
	labels, heads := smokeLabels(script), smokeHeadings(script)
	if len(labels) < 4 || len(heads) < 1 {
		t.Fatalf("the smoke script yields labels %q and headings %q; the reading of it is broken", labels, heads)
	}
	var names []string
	for l := range labels {
		names = append(names, l)
	}
	sort.Strings(names)
	for _, l := range names {
		if !frozenHas(l) {
			t.Errorf("the release smoke finds README's blocks by %q, which the frozen table does not hold", l)
		}
		if !blockAfterLabel(readme, l, labels[l], names) {
			t.Errorf("README has no ```%s block after %q", labels[l], l)
		}
	}
	for _, h := range heads {
		if !slices.ContainsFunc(frozenReadme, func(f struct {
			heading bool
			text    string
		}) bool {
			return f.heading && strings.HasPrefix(f.text, h)
		}) {
			t.Errorf("the release smoke finds README's block by %q, which no frozen heading starts with", h)
		}
	}
	// The check section holds a block of each kind the labels take: the
	// smoke runs the first of that kind after its heading (review r2 L3).
	kinds := map[string]bool{}
	for _, k := range labels {
		kinds[k] = true
	}
	for k := range kinds {
		if !blockAfterLabel(readme, frozenReadme[1].text, k, nil) {
			t.Errorf("README has no ```%s block in %q", k, frozenReadme[1].text)
		}
	}
	// Control for blockAfterLabel: the first label's block cut out.
	cut := readme
	if i := strings.Index(cut, names[0]); i >= 0 {
		if j := strings.Index(cut[i:], "```"+labels[names[0]]); j >= 0 {
			cut = cut[:i+j] + strings.Replace(cut[i+j:], "```"+labels[names[0]], "```text", 1)
		}
	}
	if blockAfterLabel(cut, names[0], labels[names[0]], names) {
		t.Errorf("README with the block after %q changed to text is not reported", names[0])
	}

	good := "---\nname: mingos\ndescription: d\n---\nIn \"Install without the plugin\", run the block after `macOS (Apple silicon)`; then the block of 「核对文件从哪来」. 等他回一句许可; 问题反馈给他. In PowerShell on Windows save it as .ps1; on Intel Macs and on Windows on ARM there is no release: stop.\n"
	if p := skillNamesProblems(good, readme); len(p) != 0 {
		t.Fatalf("the judge refuses a skill naming frozen items: %q", p)
	}
	for name, bad := range map[string]string{
		"README's \"Running the tests\"":       good + "See \"Running the tests\".\n",
		"a misspelt label":                     good + "On Linux, the block after `Linux (x86_64)`.\n",
		"a label in another case":              good + "On `linux (arm64)` run it.\n",
		"a label in full-width brackets":       good + "On `Linux（x86-64）` run it.\n",
		"Linux (amd64)":                        good + "On `Linux (amd64)` run it.\n",
		"Linux (x64)":                          good + "On Linux (x64) run it.\n",
		"a remark in a label's shape":          good + "On Windows (PowerShell) run it.\n",
		"a heading README does not hold":       good + "See \"## Install in Claude Code\".\n",
		"the quoted half 许可, a heading's half": good + "See 「许可」.\n",
	} {
		if p := skillNamesProblems(bad, readme); len(p) == 0 {
			t.Errorf("the judge accepts a skill naming %s", name)
		}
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
	// What to do when the install command fails because a marketplace named
	// mingosx is already there from another source ([裁] 2026-12-19 13:02:
	// beside the command, in README's two languages; in session 1 the
	// skill is not there yet, and Claude Code's own error suggests removing
	// that marketplace, which would remove every plugin of it).
	nameTakenEN = "If it fails with name_taken (a marketplace named mingosx is already there from another source), stop: do not remove that marketplace"
	nameTakenZH = "报 name_taken（已有一个叫 mingosx 的市场来自别处）就停下，不去摘那个市场"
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
	// Backticks and line breaks are how README sets its text, not what it
	// says (review r2 M5, r3 M2): white space and backticks are dropped on
	// both sides before comparing.
	bare := func(s string) string { return strings.Join(strings.Fields(strings.ReplaceAll(s, "`", "")), "") }
	top, whole := bare(top), bare(readme)
	for _, s := range []string{openingSentence, installCommand, nameTakenEN, nameTakenZH} {
		if !strings.Contains(top, bare(s)) {
			p = append(p, fmt.Sprintf("README does not hold %q before %q", s, frozenReadme[0].text))
		}
	}
	if !strings.Contains(whole, bare(renameSentence)) {
		p = append(p, fmt.Sprintf("README does not hold %q", renameSentence))
	}
	return p
}

// Intent 测什么「README 加两段」「开口那一句带上插件地址」:「README 里有「装 mingos，插件在 mingosx/mingos」那句、
// `claude plugin install luban --marketplace mingosx/mingos` 原文、「暂名 mingos，以后改名 luban」那句」;
// 他要什么「README 最上面写同一句和对应的命令」; 他要什么「插件市场名 `mingosx` 已被别的来源登记时停下告诉他，
// 绝不顺手摘掉那个市场」with [裁] 2026-12-19 13:02 (README beside the command says so).
// Oracle: the intent's words, exactly. Control: the same README with the
// sentence moved below the first install section is reported.
func TestReadmeOpensWithTheSentenceAndTheInstallCommand(t *testing.T) {
	readme := string(readRepoFile(t, "README.md"))
	for _, p := range readmeTopProblems(readme) {
		t.Errorf("%s", p)
	}
	// Controls, each wrong in one way only (review r2 M1): all of it below
	// the section; one sentence missing; the same with names in backticks
	// passes.
	all := openingSentence + "\n\n    " + installCommand + "\n\n" + nameTakenEN + " " + nameTakenZH + "\n\n" + renameSentence + "\n"
	right := "# mingos\n\n" + all + "\n" + frozenReadme[0].text + "\n"
	if p := readmeTopProblems(right); len(p) != 0 {
		t.Fatalf("the judge refuses a right README: %q", p)
	}
	if p := readmeTopProblems(strings.ReplaceAll(right, "name_taken", "`name_taken`")); len(p) != 0 {
		t.Errorf("the judge refuses name_taken in backticks: %q", p)
	}
	wrapped := strings.Replace(strings.Replace(right, "from another source", "from another\nsource", 1), "就停下，", "就停下，\n", 1)
	if p := readmeTopProblems(wrapped); len(p) != 0 {
		t.Errorf("the judge refuses the sentences wrapped over lines: %q", p)
	}
	if p := readmeTopProblems("# mingos\n\n" + frozenReadme[0].text + "\n\n" + all); len(p) == 0 {
		t.Errorf("the judge accepts the sentences and command placed below %q", frozenReadme[0].text)
	}
	for _, missing := range []string{openingSentence, installCommand, nameTakenEN, nameTakenZH, renameSentence} {
		if p := readmeTopProblems(strings.Replace(right, missing, "", 1)); len(p) == 0 {
			t.Errorf("the judge accepts a README without %q", missing)
		}
	}
}

var (
	// sourceUses are the places a text gives a marketplace's source: the
	// --marketplace option of an install, and marketplace add (claude plugin
	// marketplace add, or /plugin marketplace add inside Claude Code).
	sourceUses = []*regexp.Regexp{
		regexp.MustCompile("--marketplace[ =]+[\"']?([^\\s`'\"]+)"),
		regexp.MustCompile("marketplace\\s+add\\s+(?:-\\S+\\s+)*[\"']?([^\\s`'\"]+)"),
	}
	// uninstalls and removals: claude plugin uninstall|remove <plugin>,
	// /plugin uninstall <plugin>; claude plugin marketplace remove|rm <name>,
	// /plugin marketplace remove|rm <name>. Options before the name skipped.
	pluginUninstall = regexp.MustCompile("plugins?\\s+(?:uninstall|remove)\\s+(?:-\\S+(?:\\s+(?:user|project|local))?\\s+)*[\"']?([^\\s`'\"]+)")
	marketRemove    = regexp.MustCompile("marketplace\\s+(?:remove|rm)\\s+(?:-\\S+\\s+)*[\"']?([^\\s`'\"]+)")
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
// reported, quoted or not (review r1 M4); the full names pass, quoted or
// not. Then README and every file below plugins/.
func TestReadmeAndPluginUseOneSourceSpellingAndFullNamesToUninstall(t *testing.T) {
	good := "`claude plugin install luban --marketplace mingosx/mingos`; `claude plugin marketplace add mingosx/mingos`; " +
		"`claude plugin uninstall luban@mingosx`; `claude plugin uninstall --scope user luban@mingosx`; " +
		"`claude plugin marketplace remove mingosx`; `/plugin uninstall luban@mingosx`; `claude plugin marketplace rm mingosx`; " +
		"claude plugin uninstall \"luban@mingosx\"; claude plugin install luban --marketplace 'mingosx/mingos'"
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
		"claude plugin install luban --marketplace \"https://github.com/mingosx/mingos\"",
		"claude plugin uninstall \"luban\"",
		"claude plugin uninstall 'luban'",
		"claude plugin marketplace remove \"otherluban\"",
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

// versionLess says whether 0.x.y version a is below b, by number.
func versionLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3 && i < len(pa) && i < len(pb); i++ {
		var x, y int
		fmt.Sscan(pa[i], &x)
		fmt.Sscan(pb[i], &y)
		if x != y {
			return x < y
		}
	}
	return false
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
	for v := range seen {
		if versionLess(version, v) {
			p = append(p, fmt.Sprintf("the table has version %s, above the plugin's %s: a version goes up, never back (review r1 L4)", v, version))
		}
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
	t.Run("a version above the plugin's is reported", func(t *testing.T) {
		higher := table + "\n0.10.0 " + strings.Repeat("0", 64) + "\n"
		if version == "0.10.0" || !pluginVersionShape.MatchString(version) {
			t.Skip("the plugin's version is not one this control is built for")
		}
		if p := pluginVersionProblems(higher, version, cp(t)); len(p) == 0 {
			t.Errorf("a table holding 0.10.0 above the plugin's %s is accepted", version)
		}
	})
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

	// The rule itself (review r1 L1): on the line naming the table, that
	// after a version is merged its line is only added to, never changed.
	rule := false
	for _, l := range strings.Split(string(readRepoFile(t, "AGENTS.md")), "\n") {
		merged := strings.Contains(l, "合进主干") || strings.Contains(l, "合回")
		onlyAdd := strings.Contains(l, "只许新加") || strings.Contains(l, "只追加") || strings.Contains(l, "只增不删")
		if strings.Contains(l, pluginVersionsFile) && merged && onlyAdd {
			rule = true
		}
	}
	if !rule {
		t.Errorf("AGENTS.md has no line naming %s with its rule (合进主干或合回…只许新加、只追加或只增不删) (怎么做「写进 `AGENTS.md` 当约定：合进主干之前的那一版可以改它那一行，合进之后只许新加」)", pluginVersionsFile)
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

// homePath is an absolute path into someone's home directory: /Users/<name>
// or /home/<name> (not the bare prefix a page may mention, "/Users/"), or
// a drive's \Users\<name>.
var homePath = regexp.MustCompile(`(^|[^A-Za-z0-9._-])/(Users|home)/[A-Za-z0-9._-]+|[A-Za-z]:(\\\\|\\)Users(\\\\|\\)[A-Za-z0-9._-]+`)

// Intent 测什么「安装程序吐出的结果原样不进意图页」:「意图页与提交里没有 `/Users/`、`/home/` 开头的路径」; 他要什么
// 「安装程序吐出的结果原样不进意图页（里面是带他家目录的绝对路径，意图页在公开仓），只记装到了哪几类位置、家目录写成
// `$HOME`」(review r1 M5).
// Oracle: the intent. Judged on every intent page in docs/intents; the
// pages of step ③ are written after this change is merged, and the
// verdict of the PR that carries them runs this. Commit messages are not
// judged here (the verdict's copy has no history); the push-time word
// scan of AGENTS.md「合回走 PR」 is their gate. Controls: the bare prefix
// in backticks and $HOME/… pass; a path below a named home, Unix or
// Windows, is reported. Samples are put together at run time.
func TestIntentPagesHoldNoPathIntoAHomeDirectory(t *testing.T) {
	sep := "/"
	for _, ok := range []string{"no `" + sep + "Users" + sep + "` or `" + sep + "home" + sep + "` path", "$HOME/.local/bin/mingos", "~/mingos-download"} {
		if homePath.MatchString(ok) {
			t.Errorf("the judge reports %q", ok)
		}
	}
	for _, bad := range []string{
		sep + "Users" + sep + "someone" + sep + ".local/bin/mingos",
		"root: " + sep + "home" + sep + "someone",
		`"C:\` + `Users\someone\AppData\Local\Programs\mingos\mingos.exe"`,
		`{"root":"C:\\` + `Users\\someone\\AppData"}`,
	} {
		if !homePath.MatchString(bad) {
			t.Errorf("the judge accepts %q", bad)
		}
	}
	dir := filepath.Join(repoRoot(t), "docs", "intents")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("docs/intents cannot be read: %v", err)
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		n++
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for i, l := range strings.Split(string(data), "\n") {
			if m := homePath.FindString(l); m != "" {
				t.Errorf("docs/intents/%s:%d holds a path into a home directory: %q", e.Name(), i+1, strings.TrimSpace(m))
			}
		}
	}
	if n == 0 {
		t.Errorf("docs/intents holds no intent page; the reading of it is broken")
	}
}

// The judge of 「AI 一律用完整路径调 mingos」 was reported twice (review
// r2 H2, r3 H1) while it listed ways of calling by the bare name. It is
// held now in the plainest form: in code — a fenced, ~~~ or indented
// block, or inline code — the names mingos and mingos-install never stand
// alone, whatever follows them; the installed installer is never on PATH
// (layout.Places.Installer) and the root may not be. In running text a
// call is still caught by its shape (an option or a subcommand after the
// name, or a PATH lookup); naming the command in running text is left
// free.

// codeParts returns the code of a Markdown text, one line per string: the
// lines of fenced (``` or ~~~) and indented blocks, and each inline code
// span.
func codeParts(text string) []string {
	var out []string
	fence := ""
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(l)
		switch {
		case fence == "" && (strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~")):
			fence = t[:3]
		case fence != "" && strings.HasPrefix(t, fence) && strings.Trim(t, fence[:1]) == "":
			fence = ""
		case fence != "":
			out = append(out, l)
		case strings.HasPrefix(l, "    ") || strings.HasPrefix(l, "\t"):
			out = append(out, l)
		default:
			for _, m := range regexp.MustCompile("`([^`\n]+)`").FindAllStringSubmatch(l, -1) {
				out = append(out, m[1])
			}
		}
	}
	return out
}

var (
	// bareInCode is mingos or mingos-install (.exe or not) standing alone:
	// not after a path character, : or @, not followed by more of a name.
	bareInCode = regexp.MustCompile(`(^|[^A-Za-z0-9_./\\$%~{}:@-])(mingos-install|mingos)(\.exe)?([^A-Za-z0-9_@./\\-]|$)`)
	// bareInText is a call by the bare name in running text: an option or
	// a subcommand after it, or a command that finds a program on PATH
	// before it.
	bareInText = regexp.MustCompile("(^|[^A-Za-z0-9_./\\\\$%~{}:@-])(mingos-install|mingos)\\s+(--?[A-Za-z]|uninstall\\b|install\\b|help\\b)|(command\\s+-v|which|type\\s+-[pP]|Get-Command|where\\.exe|where)\\s+[\"'`]?(mingos-install|mingos)([^A-Za-z0-9_.-]|$)")
)

// bareCallProblems judges a SKILL.md text.
func bareCallProblems(skill string) []string {
	var p []string
	for _, c := range codeParts(skill) {
		if m := bareInCode.FindStringSubmatch(c); m != nil {
			p = append(p, fmt.Sprintf("code calls %s by its bare name: %q", m[2], strings.TrimSpace(c)))
		}
	}
	for _, m := range bareInText.FindAllString(skill, -1) {
		p = append(p, fmt.Sprintf("the text calls mingos by its bare name: %q", strings.TrimSpace(m)))
	}
	return p
}

// Intent 他要什么「AI 一律用完整路径调 mingos」; 怎么做「先用完整路径…跑 `--version`」「最后跑一遍 `--version`
// 给他看，以后的事去问 `mingos --help`」「核不过要卸时先跑已装的 `mingos-install uninstall`」; 弃了的「先跑
// `command -v` 找 mingos（恰在不在 PATH 上时失灵）」(review r2 H2, r3 H1).
// Oracle: the intent. A skill that has the AI run mingos or the installer
// by a bare name, or look it up on PATH, fails on a machine whose PATH
// lacks the programs directory — the case on_path=false is about — and
// for the installer everywhere. Controls: full paths, quoted or not, the
// plugin's and the skill's names, the download directory and a release
// file name in code, and the bare name in running text pass; a bare name
// in code with any subcommand or none, quoted, as .exe, and a call or a
// PATH lookup in running text are reported.
func TestSkillRunsMingosOnlyByItsFullPath(t *testing.T) {
	for _, ok := range []string{
		"```sh\n\"$HOME/.local/bin/mingos\" --version\n\"$HOME/.local/bin/mingos\" uninstall\n```",
		"run `$HOME/.local/bin/mingos --help` for the rest",
		"`%LOCALAPPDATA%\\Programs\\mingos\\mingos.exe --version`",
		"`\"$HOME\\mingos-download\\mingos-install_windows_amd64.exe\" uninstall`",
		"`luban@mingosx`, `luban:mingos`, `~/mingos-download`, `mingosx/mingos`",
		"查或装 mingos：装 mingos / mingos 装了没 / mingos 什么版本",
	} {
		if p := bareCallProblems(ok); len(p) != 0 {
			t.Errorf("the judge reports %q: %q", ok, p)
		}
	}
	for _, bad := range []string{
		"```sh\nmingos --version\n```",
		"~~~\nmingos uninstall\n~~~",
		"以后的事去问 `mingos --help`",
		"    mingos -h",
		"`\"mingos\" --version`",
		"`mingos.exe --version`",
		"`mingos-install uninstall`",
		"then mingos uninstall it",
		"`command -v mingos`",
		"which mingos",
		"Get-Command mingos",
		"where.exe mingos",
	} {
		if p := bareCallProblems(bad); len(p) == 0 {
			t.Errorf("the judge accepts %q", bad)
		}
	}
	for _, p := range bareCallProblems(string(readRepoFile(t, "plugins/luban/skills/mingos/SKILL.md"))) {
		t.Errorf("SKILL.md: %s", p)
	}
}

// Intent 怎么做「先跟 `releases/latest` 的跳转拿到最新发布的标签，用 `curl` 取那个标签上的 raw README」; 弃了的
// 「引主干上的 README（可能领先于还没发的版本，冒烟证过能装上那一版的是发版那个提交上的那份）」(review r2 拿不准 3).
// Oracle: the intent. Judged: the skill names the latest-release address
// and the raw README address of the repository on a line that fetches it
// with curl (怎么做「用 `curl` 取…（不用网页摘要工具，它会转述命令）」), and no address of the
// README on a branch, a written-out tag or a commit. Controls: those
// spellings are reported; the tag in a variable is not.
func TestSkillReadsTheReadmeOfTheLatestReleasesTag(t *testing.T) {
	// A branch's README, or one release's written out (review r3 L1): the
	// skill outlives the release it was written at.
	branchReadme := regexp.MustCompile(`raw\.githubusercontent\.com/mingosx/mingos/(main/|master/|HEAD/|refs/|v[0-9]+\.[0-9]+\.[0-9]+/|[0-9a-f]{7,40}/)|github\.com/mingosx/mingos/blob/`)
	for _, bad := range []string{
		"https://raw.githubusercontent.com/mingosx/mingos/main/README.md",
		"https://raw.githubusercontent.com/mingosx/mingos/HEAD/README.md",
		"https://github.com/mingosx/mingos/blob/main/README.md",
		"https://raw.githubusercontent.com/mingosx/mingos/v0.1.0/README.md",
		"https://raw.githubusercontent.com/mingosx/mingos/refs/tags/v0.1.0/README.md",
		"https://raw.githubusercontent.com/mingosx/mingos/fa7a71e0123456789abcdef0123456789abcdef0/README.md",
	} {
		if !branchReadme.MatchString(bad) {
			t.Errorf("the judge accepts %q", bad)
		}
	}
	if branchReadme.MatchString("https://raw.githubusercontent.com/mingosx/mingos/$tag/README.md") {
		t.Errorf("the judge reports the tag's README")
	}
	skill := string(readRepoFile(t, "plugins/luban/skills/mingos/SKILL.md"))
	for _, want := range []string{"github.com/mingosx/mingos/releases/latest", "raw.githubusercontent.com/mingosx/mingos/"} {
		if !strings.Contains(skill, want) {
			t.Errorf("SKILL.md does not name %s", want)
		}
	}
	// Fetched with curl, as written (review r4 M2): a web summary tool
	// retells commands. Judged: a line of the skill holds both curl and
	// the raw README address.
	if !slices.ContainsFunc(strings.Split(skill, "\n"), func(l string) bool {
		return strings.Contains(l, "curl ") && strings.Contains(l, "raw.githubusercontent.com/mingosx/mingos/")
	}) {
		t.Errorf("SKILL.md has no line fetching the raw README with curl")
	}
	if m := branchReadme.FindString(skill); m != "" {
		t.Errorf("SKILL.md names the README of a branch: %q", m)
	}
}

// Intent 怎么做「核不过要卸时先跑已装的 `mingos-install uninstall`、再删 `~/mingos-download`」; 测什么「核来源证明照
// README 现在的顺序」:「核法那一段失败 → AI 卸掉刚装的并告诉他」(review r4 M1, r5 M1).
// Oracle: where the programs are. The installed installer's place moves
// with XDG_DATA_HOME, so a skill does not spell it out: on macOS and Linux
// the root, at its full path, uninstalls — it hands uninstall to the
// installed installer (the root's own tests and the release smoke uninstall
// that way); on Windows the root cannot delete a running program
// (AGENTS.md), so the installer of the download directory does — the
// directory README's Windows block makes, the file name the release format
// gives. This judge was reported twice (r4 M1, r5 M1): it is held in the
// plainest form — the two lines, each written one way, both there, and
// nothing else uninstalls: no root's uninstall on Windows, no installed
// installer's place; and the download directory, which is removed after,
// named. Controls: the right text passes; each line missing, the Windows
// root's uninstall, another download directory, another file name and the
// installed installer's place are reported.
func TestSkillUninstallsWithProgramsThatAreThere(t *testing.T) {
	readme := string(readRepoFile(t, "README.md"))
	dir := regexp.MustCompile(`"(\$HOME\\[A-Za-z0-9_.-]+)"`).FindStringSubmatch(readme)
	if dir == nil {
		t.Fatalf(`README's Windows block makes no "$HOME\…" download directory; the reading of it is broken`)
	}
	unixRoot := regexp.MustCompile("`~/([^`\\s]+/mingos)`").FindStringSubmatch(readme)
	if unixRoot == nil {
		t.Fatalf("README gives no `~/…/mingos` place for the root; the reading of it is broken")
	}
	var winInstaller string
	for _, pl := range format.Platforms {
		if pl.GOOS == "windows" {
			winInstaller = dir[1] + `\` + format.FileName(format.InstallerName, pl.GOOS, pl.GOARCH)
		}
	}
	if winInstaller == "" {
		t.Fatal("the release format has no Windows platform")
	}
	unixLine := `"$HOME/` + unixRoot[1] + `" uninstall`
	winLine := `& "` + winInstaller + `" uninstall`
	judge := func(skill string) []string {
		var p []string
		for _, want := range []string{unixLine, winLine, "~/mingos-download"} {
			if !strings.Contains(skill, want) {
				p = append(p, fmt.Sprintf("does not hold %s", want))
			}
		}
		for _, l := range strings.Split(skill, "\n") {
			if regexp.MustCompile(`(?i)programs[/\\]mingos-install`).MatchString(l) {
				p = append(p, fmt.Sprintf("names the installed installer's place, which moves with XDG_DATA_HOME: %q", strings.TrimSpace(l)))
			}
			if !regexp.MustCompile(`\buninstall\b`).MatchString(l) {
				continue
			}
			if strings.Contains(l, "mingos-install") && !strings.Contains(l, winLine) {
				p = append(p, fmt.Sprintf("uninstalls with an installer other than %s: %q", winLine, strings.TrimSpace(l)))
			}
			if regexp.MustCompile(`mingos\.exe["']?\s+uninstall`).MatchString(l) {
				p = append(p, fmt.Sprintf("uninstalls through the root on Windows, which cannot delete a running program: %q", strings.TrimSpace(l)))
			}
		}
		return p
	}
	good := "Then `" + unixLine + "`; on Windows `" + winLine + "`; then remove ~/mingos-download.\n"
	if p := judge(good); len(p) != 0 {
		t.Fatalf("the judge refuses the two uninstall lines: %q", p)
	}
	for _, bad := range []string{
		"Then `" + unixLine + "`; then remove ~/mingos-download.\n",
		"On Windows `" + winLine + "`; then remove ~/mingos-download.\n",
		"Then `" + unixLine + "`; on Windows `" + winLine + "`.\n",
		good + "Or `& \"$env:LOCALAPPDATA\\Programs\\mingos\\mingos.exe\" uninstall`.\n",
		good + "Or `& \"" + strings.Replace(winInstaller, "mingos-download", "Downloads", 1) + "\" uninstall`.\n",
		good + "Or `& \"" + strings.Replace(winInstaller, "windows_amd64", "windows_arm64", 1) + "\" uninstall`.\n",
		good + "Or `\"$HOME/.local/share/mingos/programs/mingos-install\" uninstall`.\n",
	} {
		if p := judge(bad); len(p) == 0 {
			t.Errorf("the judge accepts %q", bad)
		}
	}
	for _, p := range judge(string(readRepoFile(t, "plugins/luban/skills/mingos/SKILL.md"))) {
		t.Errorf("SKILL.md %s", p)
	}
}
