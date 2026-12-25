package mingos

// The Claude Code plugin luban@mingosx that this repository is also a
// marketplace for (intent 2026-12-19「插件前门」): the marketplace and
// plugin manifests, the one skill and its wording, that the one-line
// commands of README (both languages) and the skill are the same, the full
// names in every uninstall command, and the plugin's version against a
// fingerprint of its directory. The full paths the skill gives are checked
// against the installer's own layout in install/cmd/mingos-install, which
// can import the installer's packages.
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
// be written down). Names .DS_Store are left out.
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
// 怎么做「不写「环境、全新安装、更新」这类和旧 luban 抢的词」). 更新 and update left the
// list with intent 2026-12-26「安装链重做」: 他要什么「在 Claude Code 里说「装 mingos」
// 「更新 mingos」「卸载 mingos」都管用」, so the description may say 更新 mingos.
// mingosWord is mingos as a word of its own: not part of mingosx, of a
// path or of an address.
var mingosWord = regexp.MustCompile(`(^|[^A-Za-z0-9@/._-])mingos([^A-Za-z0-9@/._-]|$)`)

// skillFields are the frontmatter fields the skill may have: what names
// and describes it, and nothing that changes how it runs.
var skillFields = []string{"name", "description", "when_to_use", "argument-hint", "license", "metadata"}

var oldLubanWords = []string{"环境", "全新安装", "environment"}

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
// 测什么「第一版只有一个 skill」:「frontmatter 里没有 `allowed-tools`」; 怎么做「不写「环境、全新安装…」
// 这类和旧 luban 抢的词」「装上后命令名 `luban:mingos`」.
// Oracle: the intent's wording rules; Claude Code's skills page for the
// fields that change what the model reads (when_to_use) and whether it
// picks the skill up by itself (disable-model-invocation, paths), and for
// a skill's own hooks. Controls: the intent's own example
// description passes; one bad in each way is reported.
func TestSkillDescriptionNamesMingosAndLubanAtMingosxOnly(t *testing.T) {
	good := "---\nname: mingos\ndescription: 查或装 mingos——luban@mingosx（github.com/mingosx/mingos）带的命令；装 mingos / 更新 mingos / 卸载 mingos / mingos 装了没\n---\n\n# body\n"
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
		"disable-model-invocation":            strings.Replace(good, "name: mingos\n", "name: mingos\ndisable-model-invocation: false\n", 1),
		"allowed-tools":                       strings.Replace(good, "name: mingos\n", "name: mingos\nallowed-tools: Bash\n", 1),
		"paths":                               strings.Replace(good, "name: mingos\n", "name: mingos\npaths: \"**/*.go\"\n", 1),
		"hooks":                               strings.Replace(good, "name: mingos\n", "name: mingos\nhooks:\n  PreToolUse:\n    - command: echo hi\n", 1),
		"luban in when_to_use":                strings.Replace(good, "name: mingos\n", "name: mingos\nwhen_to_use: luban 装了没\n", 1),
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
// not. Then both READMEs and every file below plugins/.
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
	if data, err := os.ReadFile(filepath.Join(root, "README.zh-CN.md")); err == nil { // that it is there is the four lines' test to say
		texts["README.zh-CN.md"] = string(data)
	}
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

// gtLines are the four one-line commands, written out from intent
// 2026-12-26「安装链重做」他要什么: install on macOS and Linux, on Windows,
// uninstall on macOS and Linux, on Windows.
var gtLines = []string{
	"curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/install.sh | sh",
	"irm https://raw.githubusercontent.com/mingosx/mingos/main/install.ps1 | iex",
	"curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.sh | sh",
	"irm https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.ps1 | iex",
}

// gtLineProblems judges one text: it holds each of the four lines as they
// are, and with those taken out no other address of the repository's raw
// files or of a release's files is left — a second way to install or
// uninstall, or one of the lines spelled differently.
func gtLineProblems(text string) []string {
	var p []string
	rest := text
	for _, l := range gtLines {
		if !strings.Contains(text, l) {
			p = append(p, fmt.Sprintf("does not hold %q", l))
		}
		rest = strings.ReplaceAll(rest, l, "")
	}
	for _, addr := range []string{"raw.githubusercontent.com/mingosx/mingos", "releases/latest/download"} {
		if strings.Contains(rest, addr) {
			p = append(p, fmt.Sprintf("holds %s outside the four lines", addr))
		}
	}
	return p
}

// Intent 2026-12-26「安装链重做」测什么「两份内容一样」:「两份 README 与 skill 里的安装、卸载各行
// 逐字相同」; 他要什么「安装在 macOS 与 Linux 上是…，Windows 上是…」「卸载是…」.
// Oracle: the intent's own lines, character for character, in each of the
// three texts; what stands around them (wording, headings, the links
// between the languages) is not judged. Controls: a text holding the four
// passes; one without a line, one with a line spelled another way beside
// it, and one with a download address of its own are reported.
func TestBothReadmesAndTheSkillGiveTheSameInstallAndUninstallLines(t *testing.T) {
	good := "# x\n\n```sh\n" + gtLines[0] + "\n```\n\n`" + gtLines[1] + "`\n\n" + gtLines[2] + "\n" + gtLines[3] + "\n"
	if p := gtLineProblems(good); len(p) != 0 {
		t.Fatalf("the judge refuses a text with the four lines: %q", p)
	}
	for _, l := range gtLines {
		if p := gtLineProblems(strings.Replace(good, l, "", 1)); len(p) == 0 {
			t.Errorf("the judge accepts a text without %q", l)
		}
	}
	for _, more := range []string{
		"curl -sSL https://raw.githubusercontent.com/mingosx/mingos/main/install.sh | bash",
		"curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/SHA256SUMS",
	} {
		if p := gtLineProblems(good + more + "\n"); len(p) == 0 {
			t.Errorf("the judge accepts %q beside the four lines", more)
		}
	}
	for _, f := range []string{"README.md", "README.zh-CN.md", "plugins/luban/skills/mingos/SKILL.md"} {
		data, err := os.ReadFile(filepath.Join(repoRoot(t), filepath.FromSlash(f)))
		if err != nil {
			t.Errorf("%s cannot be read: %v", f, err)
			continue
		}
		for _, p := range gtLineProblems(string(data)) {
			t.Errorf("%s %s", f, p)
		}
	}
}
