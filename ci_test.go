package mingos

// The gate's checks on the workflow file and the files that go with it
// (intent 2026-12-17「门：改动申请经托管机器三个系统跑全量，全绿自动合进主干，主干上锁」;
// its machines narrowed by intent 2026-12-17「Windows 暂时拿出必过名单，Mac 与 Linux 照常把关」).
//
// 测什么「门测试按键名匹配、不锚缩进与行序；它只防以后改漏一处，「逻辑对不对」的判据是真仓上
// 的对照」: the workflow is read by its structure — keys, not indentation or
// line order — with a reader for the part of YAML a workflow needs (below),
// and judged by one function, judgeWorkflow, that both the real file and
// the controls go through (test standard 1.6「变异对照调用正例用的同一个判定函数」).
// Whether the jobs really run, fail, queue and merge is judged on the real
// repository by the main session.
//
// What the gate is for, and what it is not: it catches a later edit that
// misses one place — a filter added, a machine dropped, a step that can be
// skipped, the list echoed while debugging, a step slipped in after the
// verdict. It is no sandbox for a workflow written to defeat it: the intent
// says the rule against going around it is one the AI keeps (他要什么「挡得住手
// 滑、挡不住 AI，这一条只是 AI 必须守的规矩」), and whether the list ever reached a
// log is read on the real repository by scanning every run log with the
// real list (测什么「下载全部运行日志、拿真词表扫零命中」). Where a hole can be closed
// by structure — a whitelist of what a test job and its verdict step hold —
// it is; ways around that structure are not chased one by one.

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// A reader for the YAML a workflow file needs: block mappings and sequences
// (a sequence may sit at its key's indentation), one-line flow sequences and
// mappings of scalars, plain and quoted scalars, literal block scalars (|),
// comments and a leading "---". Anything else — anchors, aliases, tags,
// folded block scalars (>: GitHub joins their lines, review r1 中5),
// multi-line plain or quoted scalars, explicit indentation indicators,
// tabs in the indentation,
// repeated keys, nested flow collections — is refused with its line, never
// read some other way: a construct read wrongly could make a breach look
// like a pass.

type yKind int

const (
	yNull yKind = iota
	yScalar
	yMap
	ySeq
)

type yNode struct {
	kind  yKind
	value string   // yScalar
	keys  []string // yMap, in file order
	vals  []*yNode // yMap, parallel to keys
	items []*yNode // ySeq
	line  int
}

// get is the value of key in a mapping; nil for anything else.
func (n *yNode) get(key string) *yNode {
	if n == nil || n.kind != yMap {
		return nil
	}
	for i, k := range n.keys {
		if k == key {
			return n.vals[i]
		}
	}
	return nil
}

// str is a scalar's text.
func (n *yNode) str() (string, bool) {
	if n == nil || n.kind != yScalar {
		return "", false
	}
	return n.value, true
}

type yLine struct {
	n      int    // 1-based line number
	indent int    // leading spaces
	tab    bool   // a tab in the leading white space
	text   string // after the indentation, comment cut, trailing space trimmed; "" for a blank or comment-only line
	raw    string
}

type yReader struct {
	lines []yLine
	i     int
}

func readYAML(src string) (*yNode, error) {
	r := &yReader{}
	for i, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		// A line break this reader does not split on would join two lines
		// into one (review r2 中4): refused.
		if strings.ContainsAny(raw, "\r\u0085\u2028\u2029") {
			return nil, fmt.Errorf("line %d: a carriage return without a line feed, or another line break character", i+1)
		}
		body := strings.TrimLeft(raw, " ")
		lead := raw[:len(raw)-len(strings.TrimLeft(raw, " \t"))]
		r.lines = append(r.lines, yLine{n: i + 1, indent: len(raw) - len(body), tab: strings.Contains(lead, "\t"),
			text: stripYAMLComment(strings.TrimLeft(raw, " \t")), raw: raw})
	}
	if j, ok := r.peek(); ok && r.lines[j].text == "---" && r.lines[j].indent == 0 {
		r.i = j + 1
	}
	j, ok := r.peek()
	if !ok {
		return &yNode{kind: yNull}, nil
	}
	n, err := r.block(r.lines[j].indent)
	if err != nil {
		return nil, err
	}
	if j, ok := r.peek(); ok {
		return nil, fmt.Errorf("line %d: outside the document's structure (check its indentation)", r.lines[j].n)
	}
	return n, nil
}

// peek moves past blank and comment-only lines and gives the next line.
func (r *yReader) peek() (int, bool) {
	for r.i < len(r.lines) && r.lines[r.i].text == "" {
		r.i++
	}
	return r.i, r.i < len(r.lines)
}

func isSeqItem(t string) bool { return t == "-" || strings.HasPrefix(t, "- ") }

func (r *yReader) block(indent int) (*yNode, error) {
	j, _ := r.peek()
	if isSeqItem(r.lines[j].text) {
		return r.seq(indent)
	}
	return r.mapping(indent)
}

func (r *yReader) mapping(indent int) (*yNode, error) {
	j, _ := r.peek()
	n := &yNode{kind: yMap, line: r.lines[j].n}
	for {
		j, ok := r.peek()
		if !ok {
			return n, nil
		}
		l := r.lines[j]
		switch {
		case l.indent < indent:
			return n, nil
		case l.tab:
			return nil, fmt.Errorf("line %d: a tab in the indentation", l.n)
		case l.indent > indent:
			return nil, fmt.Errorf("line %d: indented deeper than the mapping it is in", l.n)
		case isSeqItem(l.text):
			return nil, fmt.Errorf("line %d: a sequence item among the keys of a mapping", l.n)
		}
		key, rest, ok := splitYAMLKey(l.text)
		if !ok {
			return nil, fmt.Errorf("line %d: %q is not a key and its value, or is a form this reader does not take", l.n, l.text)
		}
		if slices.Contains(n.keys, key) {
			return nil, fmt.Errorf("line %d: key %q given twice", l.n, key)
		}
		r.i = j + 1
		v, err := r.value(indent, rest, l.n)
		if err != nil {
			return nil, err
		}
		n.keys, n.vals = append(n.keys, key), append(n.vals, v)
	}
}

var blockIndicator = regexp.MustCompile(`^\|[-+]?$`)

// value reads what follows a key (or a sequence item's dash) at indent.
func (r *yReader) value(indent int, rest string, line int) (*yNode, error) {
	switch {
	case rest == "":
		j, ok := r.peek()
		switch {
		case ok && r.lines[j].indent > indent:
			return r.block(r.lines[j].indent)
		case ok && r.lines[j].indent == indent && isSeqItem(r.lines[j].text):
			return r.seq(indent)
		}
		return &yNode{kind: yNull, line: line}, nil
	case rest[0] == '|' || rest[0] == '>':
		if !blockIndicator.MatchString(rest) {
			return nil, fmt.Errorf("line %d: block scalar header %q is not one this reader takes", line, rest)
		}
		return r.blockScalar(indent, line), nil
	}
	n, err := yInline(rest, line)
	if err != nil {
		return nil, err
	}
	if j, ok := r.peek(); ok && r.lines[j].indent > indent {
		return nil, fmt.Errorf("line %d: the value of line %d goes on here (a multi-line plain or quoted scalar, or a block after a value), which this reader does not take", r.lines[j].n, line)
	}
	return n, nil
}

func (r *yReader) blockScalar(indent, line int) *yNode {
	var body []string
	content := -1
	for ; r.i < len(r.lines); r.i++ {
		raw := r.lines[r.i].raw
		if strings.TrimSpace(raw) == "" {
			body = append(body, "")
			continue
		}
		ind := len(raw) - len(strings.TrimLeft(raw, " "))
		if content < 0 {
			if ind <= indent {
				break
			}
			content = ind
		}
		if ind < content {
			break
		}
		body = append(body, raw[content:])
	}
	for len(body) > 0 && body[len(body)-1] == "" {
		body = body[:len(body)-1]
	}
	return &yNode{kind: yScalar, value: strings.Join(body, "\n"), line: line}
}

func (r *yReader) seq(indent int) (*yNode, error) {
	j, _ := r.peek()
	n := &yNode{kind: ySeq, line: r.lines[j].n}
	for {
		j, ok := r.peek()
		if !ok {
			return n, nil
		}
		l := &r.lines[j]
		switch {
		case l.indent < indent:
			return n, nil
		case l.tab:
			return nil, fmt.Errorf("line %d: a tab in the indentation", l.n)
		case l.indent > indent:
			return nil, fmt.Errorf("line %d: indented deeper than the sequence it is in", l.n)
		case !isSeqItem(l.text):
			return n, nil
		}
		content := strings.TrimLeft(l.text[1:], " ")
		var item *yNode
		var err error
		switch {
		case content == "":
			r.i = j + 1
			if k, ok := r.peek(); ok && r.lines[k].indent > indent {
				item, err = r.block(r.lines[k].indent)
			} else {
				item = &yNode{kind: yNull, line: l.n}
			}
		case isSeqItem(content) || isYAMLKeyLine(content):
			// The item is a block starting on the dash's line: read that
			// line again as the block's first line, at the column it starts.
			l.indent += len(l.text) - len(content)
			l.text = content
			item, err = r.block(l.indent)
		default:
			r.i = j + 1
			item, err = r.value(indent, content, l.n)
		}
		if err != nil {
			return nil, err
		}
		n.items = append(n.items, item)
	}
}

// stripYAMLComment cuts a comment: a # at the start or after white space,
// outside a quoted scalar.
func stripYAMLComment(s string) string {
	var quote byte
	canOpen := true
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '\'':
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
				} else {
					quote = 0
				}
			}
			continue
		case quote == '"':
			if c == '\\' {
				i++
			} else if c == '"' {
				quote = 0
			}
			continue
		case c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t'):
			return strings.TrimRight(s[:i], " \t")
		case (c == '\'' || c == '"') && canOpen:
			quote = c
			continue
		}
		canOpen = c == ' ' || c == '\t' || c == '[' || c == '{' || c == ','
	}
	return strings.TrimRight(s, " \t")
}

// closingQuote gives the index just past the quote that closes the quoted
// scalar s starts with, or -1.
func closingQuote(s string) int {
	q := s[0]
	for i := 1; i < len(s); i++ {
		switch {
		case q == '"' && s[i] == '\\':
			i++
		case s[i] == q && q == '\'' && i+1 < len(s) && s[i+1] == '\'':
			i++
		case s[i] == q:
			return i + 1
		}
	}
	return -1
}

func unquoteYAML(s string) (string, error) {
	inner := s[1 : len(s)-1]
	if s[0] == '\'' {
		return strings.ReplaceAll(inner, "''", "'"), nil
	}
	var b strings.Builder
	for i := 0; i < len(inner); i++ {
		if inner[i] != '\\' {
			b.WriteByte(inner[i])
			continue
		}
		if i+1 == len(inner) {
			return "", fmt.Errorf("a backslash ends %s", s)
		}
		i++
		switch inner[i] {
		case '\\', '"', '/':
			b.WriteByte(inner[i])
		case 'n':
			b.WriteByte('\n')
		case 't':
			b.WriteByte('\t')
		default:
			return "", fmt.Errorf("escape \\%c in %s is not one this reader takes", inner[i], s)
		}
	}
	return b.String(), nil
}

// splitYAMLKey splits "key: value" (or "key:"); ok is false when t is not
// a key and its value.
func splitYAMLKey(t string) (key, rest string, ok bool) {
	if t == "" {
		return "", "", false
	}
	switch t[0] {
	case '"', '\'':
		end := closingQuote(t)
		if end < 0 {
			return "", "", false
		}
		after := strings.TrimLeft(t[end:], " ")
		if !strings.HasPrefix(after, ":") || (len(after) > 1 && after[1] != ' ') {
			return "", "", false
		}
		k, err := unquoteYAML(t[:end])
		if err != nil {
			return "", "", false
		}
		return k, strings.TrimSpace(after[1:]), true
	case '[', '{', '&', '*', '!', '|', '>', '?', '%', '@', '`', '#', '-':
		if t[0] != '-' || isSeqItem(t) || t == "---" {
			return "", "", false
		}
	}
	for i := 0; i < len(t); i++ {
		if t[i] == ':' && (i+1 == len(t) || t[i+1] == ' ') {
			if k := strings.TrimSpace(t[:i]); k != "" {
				return k, strings.TrimSpace(t[i+1:]), true
			}
			return "", "", false
		}
	}
	return "", "", false
}

func isYAMLKeyLine(t string) bool { _, _, ok := splitYAMLKey(t); return ok }

// yInline reads a value written on its key's line.
func yInline(s string, line int) (*yNode, error) {
	switch s[0] {
	case '[', '{':
		closer := map[byte]string{'[': "]", '{': "}"}[s[0]]
		if !strings.HasSuffix(s, closer) {
			return nil, fmt.Errorf("line %d: a flow collection must close on its line", line)
		}
		parts, err := splitFlow(s[1:len(s)-1], line)
		if err != nil {
			return nil, err
		}
		if s[0] == '[' {
			n := &yNode{kind: ySeq, line: line}
			for _, p := range parts {
				item, err := yScalarOf(p, line)
				if err != nil {
					return nil, err
				}
				n.items = append(n.items, item)
			}
			return n, nil
		}
		n := &yNode{kind: yMap, line: line}
		for _, p := range parts {
			k, v, ok := splitYAMLKey(p)
			if !ok {
				return nil, fmt.Errorf("line %d: %q in a flow mapping is not a key and its value", line, p)
			}
			if slices.Contains(n.keys, k) {
				return nil, fmt.Errorf("line %d: key %q given twice", line, k)
			}
			item := &yNode{kind: yNull, line: line}
			if v != "" {
				if item, err = yScalarOf(v, line); err != nil {
					return nil, err
				}
			}
			n.keys, n.vals = append(n.keys, k), append(n.vals, item)
		}
		return n, nil
	}
	return yScalarOf(s, line)
}

// splitFlow splits the inside of a one-line flow collection at its commas.
func splitFlow(inner string, line int) ([]string, error) {
	var parts []string
	start := 0
	for i := 0; i < len(inner); i++ {
		switch c := inner[i]; {
		case c == '"' || c == '\'':
			if before := strings.TrimSpace(inner[start:i]); before != "" && !strings.HasSuffix(before, ":") {
				continue // a quote inside a plain scalar
			}
			end := closingQuote(inner[i:])
			if end < 0 {
				return nil, fmt.Errorf("line %d: a quoted scalar does not close", line)
			}
			i += end - 1
		case c == '[' || c == '{':
			return nil, fmt.Errorf("line %d: a flow collection inside a flow collection, which this reader does not take", line)
		case c == ',':
			parts = append(parts, strings.TrimSpace(inner[start:i]))
			start = i + 1
		}
	}
	if last := strings.TrimSpace(inner[start:]); last != "" {
		parts = append(parts, last)
	}
	for _, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("line %d: an empty entry in a flow collection", line)
		}
	}
	return parts, nil
}

func yScalarOf(s string, line int) (*yNode, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "" || s == "~" || s == "null":
		return &yNode{kind: yNull, line: line}, nil
	case s[0] == '"' || s[0] == '\'':
		if end := closingQuote(s); end != len(s) {
			return nil, fmt.Errorf("line %d: %s is not one whole quoted scalar", line, s)
		}
		v, err := unquoteYAML(s)
		if err != nil {
			return nil, fmt.Errorf("line %d: %v", line, err)
		}
		return &yNode{kind: yScalar, value: v, line: line}, nil
	case strings.ContainsRune("[]{}&*!%@`|>", rune(s[0])):
		return nil, fmt.Errorf("line %d: %q starts with %q, a form this reader does not take", line, s, s[0])
	}
	return &yNode{kind: yScalar, value: s, line: line}, nil
}

// renderYAML writes a node in one canonical line, for the reader's own test.
func renderYAML(n *yNode) string {
	switch n.kind {
	case yScalar:
		return strconv.Quote(n.value)
	case ySeq:
		var parts []string
		for _, it := range n.items {
			parts = append(parts, renderYAML(it))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case yMap:
		var parts []string
		for i, k := range n.keys {
			parts = append(parts, k+": "+renderYAML(n.vals[i]))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return "null"
}

// ---------------------------------------------------------------------------
// The judge. Each breach is "code(where)"; the codes are grouped below by
// the sentence of the intent they keep.

// hostedLabels are the machines the matrix holds, exactly: intent「Windows 暂时
// 拿出必过名单」测什么「门测试核矩阵恰好是五个标签（`macos-15`、`macos-26`、`xcode-27`、
// `ubuntu-24.04`、`ubuntu-24.04-arm`），没有任何 Windows 标签」— the gate's intent
// named a sixth, `windows-2025`, taken out until the repair that intent
// leaves to another puts it back (他要什么「专修那张修好后把 Windows 放回矩阵即可」).
// The hosted macOS 27 machine is published as `xcode-27` (actions/
// runner-images README, read 2026-12-17: "Xcode 27 | arm64 | `xcode-27` or
// `xcode-27-xlarge`"; review r3 高1); no `macos-27` is published (review r4
// 中1), so it is refused like any other label of no hosted machine. Labels
// are matched whole: the larger and the Intel machines (-large, -xlarge,
// -intel) are other machines and do not count (review r1 拿不准4).
var hostedLabels = [][]string{{"macos-15"}, {"macos-26"}, {"xcode-27"}, {"ubuntu-24.04"}, {"ubuntu-24.04-arm"}}

// isWindowsLabel is whether a label names a Windows machine: every hosted
// Windows label (actions/runner-images README, read 2026-12-17: windows-latest,
// -2025, -2025-vs2026, -2022, -11-arm, -11-vs2026-arm) starts with the word.
// Case is ignored here to err on the side of reporting: GitHub's docs say
// "Labels are case-insensitive" for self-hosted runners only, and say
// nothing about case for hosted ones (review r1 低2).
func isWindowsLabel(l string) bool {
	return strings.HasPrefix(strings.ToLower(l), "windows")
}

func labelPresent(want []string, have []string) bool {
	for _, h := range have {
		if slices.Contains(want, h) {
			return true
		}
	}
	return false
}

// isMacLabel is whether a hosted label names a macOS machine.
func isMacLabel(l string) bool {
	return strings.HasPrefix(l, "macos-") || strings.HasPrefix(l, "xcode-")
}

var (
	matrixRef      = regexp.MustCompile(`^\$\{\{\s*matrix\.([A-Za-z0-9_-]+)\s*\}\}$`)
	positiveInt    = regexp.MustCompile(`^[1-9][0-9]*$`)
	mingosTestCall = regexp.MustCompile(`(^|\s)mingos-test(\s|$)`)
	secretsRef     = regexp.MustCompile(`\bsecrets\b`)
	traceInRun     = regexp.MustCompile(`(^|[\s;&|('"])set(\s+[-+][a-zA-Z]+)*\s+(-[a-zA-Z]*x|-o\s+xtrace)|(^|[\s;&|('"])(bash|sh)(\s+-[a-zA-Z]+)*\s+(-[a-zA-Z]*x|-o\s+xtrace)|Set-PSDebug\s+-Trace`)
	traceInShell   = regexp.MustCompile(`(^|\s)-[a-zA-Z]*x|xtrace`)
	tempDirRef     = regexp.MustCompile(`RUNNER_TEMP|runner\.temp`)
	secretValue    = regexp.MustCompile(`^\$\{\{\s*secrets\.[A-Za-z0-9_]+\s*\}\}$`)
	setLine        = regexp.MustCompile(`^set(\s+(-[euo]+|pipefail))+$`)
	verdictCommand = "go tool mingos-test verdict HEAD"
	// shellEnvName: variables bash reads to change how every script runs —
	// SHELLOPTS=noexec runs nothing and exits 0, SHELLOPTS=xtrace traces
	// (review r2 高1); given in an env or written into GITHUB_ENV by a script.
	shellEnvName    = regexp.MustCompile(`(^|[^A-Za-z0-9_])\$?(SHELLOPTS|BASHOPTS|BASH_ENV|ENV)\b`)
	verdictListVar  = "MINGOS_FORBIDDEN_WORDS_FILE"
	gateCheckName   = "gate"
	setupGoPrefix   = "actions/setup-go@"
	alwaysCondition = "always()"
)

// mingosTestSubcommand is, for a line calling mingos-test, the first word
// after it that is no option ("" when there is none — that is run).
func mingosTestSubcommand(line string) (sub string, calls bool) {
	loc := mingosTestCall.FindStringIndex(line)
	if loc == nil {
		return "", false
	}
	for _, f := range strings.Fields(line[loc[1]:]) {
		f = strings.TrimRight(f, ";&|)")
		if f == "" || strings.HasPrefix(f, "-") {
			continue
		}
		return f, true
	}
	return "", true
}

// verdictLine is the line of a run text that calls mingos-test verdict.
func verdictLine(run string) (string, bool) {
	for _, line := range strings.Split(run, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue // a shell comment runs nothing (review r1 高2)
		}
		if sub, calls := mingosTestSubcommand(line); calls && sub == "verdict" {
			return line, true
		}
	}
	return "", false
}

// verdictStepShape lists how a verdict step leaves the one shape 怎么做 gives
// it:「私有词表只在判决那一步的环境里从加密变量取、`shell: bash` 用 `printf` 写进
// `$RUNNER_TEMP`，任何一步不 `cat` 它、不开 `set -x`」and「跑 `go tool mingos-test
// verdict HEAD`」. The step's script is held to a whitelist (review r1 高2,
// 高3, 中7: a list of ways to leak or to ignore the verdict is never
// complete): `set` lines of e, u, o pipefail only; exactly one printf of a
// secret's variable into a file under $RUNNER_TEMP; optionally the export
// of MINGOS_FORBIDDEN_WORDS_FILE naming that file; and last — so the
// verdict's exit code is the step's and its summary reaches the log — the
// verdict, alone on its line or after that assignment. Comment lines and
// blank lines are skipped. The step's shell is bash, nothing added; every
// secret in its env is one secret by name.
func verdictStepShape(st *yNode, defaultShell string) []string {
	var why []string
	sh, ok := st.get("shell").str()
	if !ok {
		sh = defaultShell
	}
	if sh != "bash" {
		why = append(why, "shell is not bash")
	}
	var secretVars []string
	if env := st.get("env"); env != nil && env.kind == yMap {
		for i, k := range env.keys {
			if v, ok := env.vals[i].str(); ok && secretsRef.MatchString(v) {
				if !secretValue.MatchString(v) {
					why = append(why, "env "+k+" holds more than one secret by name")
				}
				secretVars = append(secretVars, regexp.QuoteMeta(k))
			}
		}
	}
	var lines []string
	for _, l := range strings.Split(runOf(st), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return append(why, "no script")
	}
	vars := "(?:" + strings.Join(append(secretVars, "\\x00"), "|") + ")"
	printfRe := regexp.MustCompile(`^printf\s+('[^']*'|"[^"]*")\s+"\$\{?` + vars + `\}?"\s*>\s*"(\$\{?RUNNER_TEMP\}?/[^"$]+)"$`)
	underTemp := func(target string) bool {
		_, rest, _ := strings.Cut(target, "/")
		return !slices.Contains(strings.Split(rest, "/"), "..")
	}
	target, handed := "", false
	for _, l := range lines[:len(lines)-1] {
		switch m := printfRe.FindStringSubmatch(l); {
		case m != nil && target == "" && underTemp(m[2]):
			target = m[2]
		case setLine.MatchString(l):
		case target != "" && l == "export "+verdictListVar+"=\""+target+"\"":
			handed = true
		default:
			why = append(why, fmt.Sprintf("line %q is not one the verdict step may hold", l))
		}
	}
	last := lines[len(lines)-1]
	switch {
	case target == "":
		why = append(why, "no printf of the secret into a file under $RUNNER_TEMP before the verdict")
	case last == verdictListVar+"=\""+target+"\" "+verdictCommand:
	case last == verdictCommand && handed:
	case last == verdictCommand:
		why = append(why, verdictListVar+" is not set to the file the list was written to")
	default:
		why = append(why, fmt.Sprintf("the last line %q is not %q (alone, or after setting %s)", last, verdictCommand, verdictListVar))
	}
	return why
}

func stepsOf(job *yNode) []*yNode {
	if s := job.get("steps"); s != nil && s.kind == ySeq {
		return s.items
	}
	return nil
}

func runOf(step *yNode) string { s, _ := step.get("run").str(); return s }

// checkName is the name a job's check run carries: its name, else its id.
func checkName(id string, job *yNode) string {
	if s, ok := job.get("name").str(); ok {
		return s
	}
	return id
}

func jobLabels(job *yNode) ([]string, bool) {
	ro := job.get("runs-on")
	if s, ok := ro.str(); ok {
		if m := matrixRef.FindStringSubmatch(s); m != nil {
			matrix := job.get("strategy").get("matrix")
			if matrix == nil || matrix.get("exclude") != nil {
				return nil, false
			}
			var out []string
			switch v := matrix.get(m[1]); {
			case v == nil:
			case v.kind == ySeq:
				for _, it := range v.items {
					s, ok := it.str()
					if !ok {
						return nil, false
					}
					out = append(out, s)
				}
			case v.kind == yScalar:
				out = append(out, v.value)
			default:
				return nil, false
			}
			if inc := matrix.get("include"); inc != nil {
				if inc.kind != ySeq {
					return nil, false
				}
				for _, it := range inc.items {
					if s, ok := it.get(m[1]).str(); ok {
						out = append(out, s)
					}
				}
			}
			return out, len(out) > 0
		}
		if strings.Contains(s, "${{") {
			return nil, false
		}
		return []string{s}, true
	}
	// A list is one machine carrying every label of it (GitHub docs: "any
	// runner that matches all of the specified runs-on values"), not a list
	// of machines (review r3 低5): only a one-label list is read.
	if ro != nil && ro.kind == ySeq && len(ro.items) == 1 {
		if s, ok := ro.items[0].str(); ok && !strings.Contains(s, "${{") {
			return []string{s}, true
		}
	}
	return nil, false
}

// truthy is whether a continue-on-error value may let a failure pass:
// anything but a literal false.
func truthy(n *yNode) bool {
	if n == nil {
		return false
	}
	s, ok := n.str()
	return !ok || s != "false"
}

func unwrapExpr(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "${{") && strings.HasSuffix(s, "}}") {
		s = strings.TrimSpace(s[3 : len(s)-2])
	}
	return strings.Join(strings.Fields(s), "")
}

// collectScalars appends every scalar value below n.
func collectScalars(n *yNode, out *[]string) {
	if n == nil {
		return
	}
	switch n.kind {
	case yScalar:
		*out = append(*out, n.value)
	case yMap:
		for _, v := range n.vals {
			collectScalars(v, out)
		}
	case ySeq:
		for _, it := range n.items {
			collectScalars(it, out)
		}
	}
}

// walkYAML visits every node below n, with its path; keys are reported to
// key.
func walkYAML(n *yNode, path string, node func(path string, n *yNode), key func(path, k string)) {
	if n == nil {
		return
	}
	node(path, n)
	switch n.kind {
	case yMap:
		for i, k := range n.keys {
			key(path, k)
			walkYAML(n.vals[i], path+"."+k, node, key)
		}
	case ySeq:
		for i, it := range n.items {
			walkYAML(it, fmt.Sprintf("%s[%d]", path, i), node, key)
		}
	}
}

// defaultShell is the shell a step without its own gets: the job's
// defaults.run.shell, else the workflow's (review r3 低3).
func defaultShell(wf, job *yNode) string {
	if s, ok := job.get("defaults").get("run").get("shell").str(); ok {
		return s
	}
	s, _ := wf.get("defaults").get("run").get("shell").str()
	return s
}

// testJobSequence lists how a test job's steps leave the sequence 怎么做
// gives every machine:「每台装钉死版本的 Go（…装 Go 时关掉缓存，判决之前工作区里一个文件都不写），
// 每台 Mac 先核系统主版本与标签对得上、对不上即红，跑 `go tool mingos-test verdict HEAD`」—
// the checkout GitHub gives (actions/checkout, no other commit, repository
// or place) once, setup-go once, at most one step checking the macOS
// version (the one that runs sw_vers), and the verdict once, last; no
// other step. The intent orders only the verdict after the rest; the order
// of the others is left free (review r3 低3). (review r2 中2: setup-go
// skipped or after the verdict; 中3: a later step reading the list;
// 拿不准2: another commit judged.)
func testJobSequence(job *yNode) []string {
	var why []string
	steps := stepsOf(job)
	kinds := make([]string, len(steps))
	for i, st := range steps {
		uses, _ := st.get("uses").str()
		_, verdict := verdictLine(runOf(st))
		switch {
		case strings.HasPrefix(uses, "actions/checkout@"):
			kinds[i] = "checkout"
			if with := st.get("with"); with != nil && with.kind == yMap {
				for _, k := range with.keys {
					if k != "persist-credentials" && k != "fetch-depth" {
						why = append(why, fmt.Sprintf("steps[%d] checks out with %s", i, k))
					}
				}
			}
		case strings.HasPrefix(uses, setupGoPrefix):
			kinds[i] = "setup-go"
			if st.get("if") != nil {
				why = append(why, fmt.Sprintf("steps[%d] (setup-go) can be skipped", i))
			}
		case verdict:
			kinds[i] = "verdict"
		case strings.Contains(runOf(st), "sw_vers"):
			kinds[i] = "macos-check"
		default:
			kinds[i] = "other"
			why = append(why, fmt.Sprintf("steps[%d] is none of checkout, setup-go, the macOS check, the verdict", i))
		}
	}
	count := map[string]int{}
	for _, k := range kinds {
		count[k]++
	}
	if count["checkout"] != 1 || count["setup-go"] != 1 || count["verdict"] != 1 || count["macos-check"] > 1 ||
		len(kinds) == 0 || kinds[len(kinds)-1] != "verdict" {
		why = append(why, fmt.Sprintf("steps run as %s; want checkout, setup-go and the verdict once each, at most one macOS check, the verdict last", strings.Join(kinds, ",")))
	}
	return why
}

// judgeWorkflow lists what the workflow wf breaks of the intent's promises
// (see the groups below); goVersion is the Go the stack record measured.
func judgeWorkflow(wf *yNode, goVersion string) []string {
	var out []string
	add := func(code, where string) { out = append(out, code+"("+where+")") }
	if wf == nil || wf.kind != yMap {
		add("not_a_mapping", "workflow")
		return out
	}

	// Triggers.
	events := map[string]*yNode{}
	switch on := wf.get("on"); {
	case on == nil:
	case on.kind == yScalar:
		events[on.value] = nil
	case on.kind == ySeq:
		for _, it := range on.items {
			if s, ok := it.str(); ok {
				events[s] = nil
			}
		}
	case on.kind == yMap:
		for i, k := range on.keys {
			events[k] = on.vals[i]
		}
	}
	for _, e := range []string{"pull_request", "merge_group"} {
		if _, ok := events[e]; !ok {
			add("trigger_missing", e)
		}
	}
	if _, ok := events["pull_request_target"]; ok {
		add("pull_request_target", "on")
	}
	for _, e := range slices.Sorted(maps.Keys(events)) {
		if cfg := events[e]; cfg.get("paths") != nil || cfg.get("paths-ignore") != nil {
			add("paths_filter", e)
		}
	}

	// Permissions.
	if s, ok := wf.get("permissions").get("contents").str(); !ok || s != "read" {
		add("permissions_contents_read_missing", "permissions")
	}
	permWrites := func(p *yNode, where string) {
		if s, ok := p.str(); ok && s == "write-all" {
			add("permission_write", where)
		}
		if p != nil && p.kind == yMap {
			for i, k := range p.keys {
				if s, _ := p.vals[i].str(); s == "write" {
					add("permission_write", where+"."+k)
				}
			}
		}
	}
	permWrites(wf.get("permissions"), "permissions")

	jobs := wf.get("jobs")
	if jobs == nil || jobs.kind != yMap || len(jobs.keys) == 0 {
		add("no_jobs", "jobs")
		return out
	}
	gate := ""
	var testJobs []string
	for i, id := range jobs.keys {
		permWrites(jobs.vals[i].get("permissions"), "jobs."+id+".permissions")
		if checkName(id, jobs.vals[i]) == gateCheckName {
			if gate != "" {
				add("gate_twice", id)
			}
			gate = id
			continue
		}
		testJobs = append(testJobs, id)
	}
	if len(testJobs) == 0 {
		add("no_test_jobs", "jobs")
	}

	// The verdict steps and the names the word list goes by.
	allowedSecret := map[*yNode]bool{}
	listNames := []string{verdictListVar}
	var verdictPaths []string
	for _, id := range testJobs {
		for i, st := range stepsOf(jobs.get(id)) {
			if _, ok := verdictLine(runOf(st)); !ok {
				continue
			}
			verdictPaths = append(verdictPaths, fmt.Sprintf(".jobs.%s.steps[%d]", id, i))
			if env := st.get("env"); env != nil && env.kind == yMap {
				for i, k := range env.keys {
					if s, ok := env.vals[i].str(); ok && secretsRef.MatchString(s) {
						allowedSecret[env.vals[i]] = true
						listNames = append(listNames, k)
					}
				}
			}
		}
	}

	// Every test job.
	var labels []string
	for _, id := range testJobs {
		job := jobs.get(id)
		if ls, ok := jobLabels(job); ok {
			labels = append(labels, ls...)
		} else {
			add("runs_on_unreadable", id)
		}
		var named []string
		collectScalars(job.get("runs-on"), &named)
		collectScalars(job.get("strategy").get("matrix"), &named)
		for _, l := range named {
			if strings.EqualFold(l, "self-hosted") {
				add("label_self_hosted", id)
			}
		}
		for _, w := range testJobSequence(job) {
			add("test_job_steps", id+": "+w)
		}
		if job.get("if") != nil {
			add("test_job_has_if", id)
		}
		if truthy(job.get("continue-on-error")) {
			add("continue_on_error", id)
		}
		verdicts, setupGo, swVers := 0, 0, false
		for i, st := range stepsOf(job) {
			where := fmt.Sprintf("%s.steps[%d]", id, i)
			if truthy(st.get("continue-on-error")) {
				add("continue_on_error", where)
			}
			run := runOf(st)
			if strings.Contains(run, "sw_vers") {
				swVers = true
			}
			for _, line := range strings.Split(run, "\n") {
				if sub, calls := mingosTestSubcommand(line); calls && sub != "verdict" {
					add("runs_not_verdict", where)
				}
			}
			if _, ok := verdictLine(run); ok {
				verdicts++
				if st.get("if") != nil {
					add("verdict_step_has_if", where)
				}
				hasSecret := false
				if env := st.get("env"); env != nil {
					for _, v := range env.vals {
						hasSecret = hasSecret || allowedSecret[v]
					}
				}
				if !hasSecret {
					add("verdict_env_no_secret", where)
				}
				for _, w := range verdictStepShape(st, defaultShell(wf, job)) {
					add("verdict_step_shape", where+": "+w)
				}
			}
			if uses, _ := st.get("uses").str(); strings.HasPrefix(uses, setupGoPrefix) {
				setupGo++
				with := st.get("with")
				if v, ok := with.get("go-version").str(); !ok || v != goVersion || with.get("go-version-file") != nil {
					add("go_version_mismatch", where)
				}
				if c, ok := with.get("cache").str(); !ok || c != "false" {
					add("go_cache_on", where)
				}
				if with != nil && with.kind == yMap {
					for _, k := range with.keys {
						if k != "go-version" && k != "cache" && k != "go-version-file" {
							add("go_setup_input", where+"."+k)
						}
					}
				}
			}
		}
		if verdicts == 0 {
			add("no_verdict", id)
		}
		if setupGo == 0 {
			add("no_setup_go", id)
		}
		mac := false
		for _, l := range labelsOrNone(job) {
			mac = mac || isMacLabel(l)
		}
		if mac && !swVers {
			add("mac_no_version_check", id)
		}
	}
	for _, want := range hostedLabels {
		if !labelPresent(want, labels) {
			add("label_missing", want[0])
		}
	}
	// Exactly those five: a Windows machine is named as such (测什么「没有任何
	// Windows 标签」); any other label is one machine too many.
	for _, l := range labels {
		switch {
		case isWindowsLabel(l):
			add("label_windows", l)
		case !slices.ContainsFunc(hostedLabels, func(want []string) bool { return slices.Contains(want, l) }):
			add("label_unexpected", l)
		}
	}

	// Time limits: every job, the gate too.
	for _, id := range jobs.keys {
		if s, ok := jobs.get(id).get("timeout-minutes").str(); !ok || !positiveInt.MatchString(s) {
			add("no_timeout", id)
		}
	}

	// The gate.
	if gate == "" {
		add("gate_missing", "jobs")
	} else {
		g := jobs.get(gate)
		needs := map[string]bool{}
		switch n := g.get("needs"); {
		case n == nil:
		case n.kind == yScalar:
			needs[n.value] = true
		case n.kind == ySeq:
			for _, it := range n.items {
				if s, ok := it.str(); ok {
					needs[s] = true
				}
			}
		}
		for _, id := range testJobs {
			if !needs[id] {
				add("gate_needs_missing", id)
			}
		}
		if s, ok := g.get("if").str(); !ok || unwrapExpr(s) != alwaysCondition {
			add("gate_not_always", gate)
		}
		if truthy(g.get("continue-on-error")) {
			add("continue_on_error", gate)
		}
		for i, st := range stepsOf(g) {
			if st.get("if") != nil || truthy(st.get("continue-on-error")) {
				add("gate_step_skippable", fmt.Sprintf("%s.steps[%d]", gate, i))
			}
		}
		var texts []string
		collectScalars(g.get("steps"), &texts)
		text := strings.Join(texts, "\n")
		squeezed := strings.Join(strings.Fields(text), "")
		for _, id := range testJobs {
			if !strings.Contains(squeezed, "needs."+id+".result") && !strings.Contains(squeezed, "needs.*.result") &&
				!strings.Contains(squeezed, "toJSON(needs)") && !strings.Contains(squeezed, "toJson(needs)") {
				add("gate_no_result_check", id)
			}
		}
		if !strings.Contains(text, "success") {
			add("gate_no_success", gate)
		}
	}

	// Secrets, tracing, printing the list: anywhere in the file.
	nameRes := make([]*regexp.Regexp, 0, len(listNames))
	for _, n := range listNames {
		nameRes = append(nameRes, regexp.MustCompile(`\b`+regexp.QuoteMeta(n)+`\b`))
	}
	mentionsList := func(s string) bool {
		for _, re := range nameRes {
			if re.MatchString(s) {
				return true
			}
		}
		return tempDirRef.MatchString(s)
	}
	inVerdictStep := func(path string) bool {
		for _, v := range verdictPaths {
			if strings.HasPrefix(path, v+".") {
				return true
			}
		}
		return false
	}
	walkYAML(wf, "", func(path string, n *yNode) {
		s, ok := n.str()
		if !ok {
			return
		}
		if secretsRef.MatchString(s) && !allowedSecret[n] {
			add("secret_outside_verdict_env", path)
		}
		// Outside the verdict step nothing names the list, its variables or
		// the temporary area it is written to (review r1 高3: another step
		// reading the file, an upload of runner.temp).
		if !inVerdictStep(path) && mentionsList(s) {
			add("list_touched_elsewhere", path)
		}
		switch {
		case strings.HasSuffix(path, ".run"):
			if traceInRun.MatchString(s) {
				add("set_x", path)
			}
		case strings.HasSuffix(path, ".shell"):
			if traceInShell.MatchString(s) {
				add("set_x", path)
			}
		}
		if strings.HasSuffix(path, ".run") && shellEnvName.MatchString(s) {
			add("shell_env", path)
		}
	}, func(path, k string) {
		if secretsRef.MatchString(k) {
			add("secret_outside_verdict_env", path+"."+k)
		}
		if (strings.HasSuffix(path, ".env") || path == ".env") && shellEnvName.MatchString("$"+k) {
			add("shell_env", path+"."+k)
		}
	})
	return out
}

func labelsOrNone(job *yNode) []string { ls, _ := jobLabels(job); return ls }

// workflowGroups ties every code to the sentence of the intent it keeps.
var workflowGroups = []struct {
	rule  string
	codes []string
}{
	// 测什么「两处跑同一个矩阵，不加路径过滤」:「两个触发都在、没有 `paths` 过滤」; 怎么做「两个触发：改
	// 动申请（`pull_request`）与合并队列（`merge_group`）…不加路径过滤」; and 怎么做「fork 来的改动申请
	// 拿不到加密变量」— pull_request_target hands secrets to fork code.
	{"pull_request and merge_group trigger it, with no path filter and no pull_request_target",
		[]string{"trigger_missing", "paths_filter", "pull_request_target"}},
	// Intent「Windows 暂时拿出必过名单」测什么「门测试核矩阵恰好是五个标签…，没有任何 Windows 标签」
	// (it replaces the gate's 测什么「矩阵含上面六个标签」); no self-hosted machine.
	// It reads the test jobs' runs-on, not the gate's (review r1 低1): the gate
	// only reads results and runs no test.
	{"the test jobs run on exactly the five hosted labels: no Windows, no other machine, no self-hosted machine",
		[]string{"label_missing", "label_windows", "label_unexpected", "runs_on_unreadable", "label_self_hosted"}},
	// 怎么做「每台装钉死版本的 Go…判决之前工作区里一个文件都不写），每台 Mac 先核系统主版本…，跑 `go tool
	// mingos-test verdict HEAD`」: the steps of a test job, and nothing else.
	{"every test job runs checkout, setup-go, at most a macOS check, and the verdict last, nothing else",
		[]string{"test_job_steps"}},
	// 测什么「每个作业有 `timeout-minutes`」.
	{"every job has a time limit", []string{"no_timeout"}},
	// 测什么「每个测试作业跑的是 `verdict` 不是 `run`」; 怎么做「不用 `run --full`（缺词表时退 0、等于放
	// 行）」. A commented-out verdict does not count. (That the verdict's exit
	// code is the step's and its summary reaches the log is part of the
	// verdict step's shape, below.)
	{"every test job runs verdict, never run",
		[]string{"no_test_jobs", "no_verdict", "runs_not_verdict"}},
	// 他要什么「任何一个系统红、超时或被跳过，合不进」; 怎么做「不用 `if:` 跳过（被跳过的作业报成功，等于放
	// 行）」.
	{"no test job or verdict step can be skipped or let a red pass",
		[]string{"test_job_has_if", "verdict_step_has_if", "continue_on_error"}},
	// 测什么「`gate` 的 `needs` 盖住全部矩阵作业且带 `if: always()` 与逐个核 success」; 他要什么
	// 「任何一个系统红、超时或被跳过，合不进」— no step of the gate can be skipped or
	// let a failure pass (review r1 高1). Whether the gate's script really
	// judges each result is read on the real repository; here its steps are
	// only held to name every result and the word success (review r1 低9).
	{"gate needs every test job, always runs every step, and its steps name each result and success",
		[]string{"gate_missing", "gate_twice", "gate_needs_missing", "gate_not_always", "gate_step_skippable", "gate_no_result_check", "gate_no_success"}},
	// 测什么「门测试核加密变量只出现在判决那一步的 `env` 里，工作流里没有 `set -x`、没有把词表文件打印出来
	// 的命令」; 怎么做「私有词表只在判决那一步的环境里从加密变量取、`shell: bash` 用 `printf` 写进
	// `$RUNNER_TEMP`，任何一步不 `cat` 它、不开 `set -x`」— the verdict step is held to that
	// shape (verdictStepShape) and no other step names the list or the
	// temporary area (review r1 高3).
	{"the word list comes from one secret, only in a verdict step of the given shape; no set -x; no other step touches it",
		[]string{"secret_outside_verdict_env", "verdict_env_no_secret", "set_x", "shell_env", "verdict_step_shape", "list_touched_elsewhere"}},
	// 测什么「门测试核工作流里钉的 Go 版本等于 `docs/go-stack.md` 记的实测版本」; 怎么做「装 Go 时关掉
	// 缓存」.
	{"every test job installs the Go the stack record measured, with the cache off",
		[]string{"no_setup_go", "go_version_mismatch", "go_cache_on", "go_setup_input"}},
	// 测什么「每台 Mac 作业有核系统主版本的那一步」.
	{"every macOS job checks the system's major version", []string{"mac_no_version_check"}},
	// 怎么做「工作流写明 `permissions: contents: read`」.
	{"the workflow's token can only read the contents", []string{"permissions_contents_read_missing", "permission_write"}},
	{"the workflow is a mapping with jobs", []string{"not_a_mapping", "no_jobs"}},
}

func codeOf(problem string) string { c, _, _ := strings.Cut(problem, "("); return c }

// ---------------------------------------------------------------------------
// The record of the measured Go.

var goVersionInText = regexp.MustCompile(`\bGo (\d+)\.(\d+)\.(\d+)\b`)

// highestGoVersion is the newest Go x.y.z a text names: after an upgrade,
// facts measured again carry the new version and the others keep the old.
func highestGoVersion(text string) (string, bool) {
	best, bestNums := "", []int(nil)
	for _, m := range goVersionInText.FindAllStringSubmatch(text, -1) {
		nums := []int{}
		for _, p := range m[1:] {
			v, _ := strconv.Atoi(p)
			nums = append(nums, v)
		}
		if bestNums == nil || slices.Compare(nums, bestNums) > 0 {
			best, bestNums = m[1]+"."+m[2]+"."+m[3], nums
		}
	}
	return best, bestNums != nil
}

// ---------------------------------------------------------------------------
// Tests.

// Oracle for the reader the gate stands on: a sample holding each form a
// workflow uses, and the tree written out by hand; then forms it must
// refuse rather than read some other way (a construct read wrongly could
// turn a breach into a pass).
func TestWorkflowReaderReadsItsPartOfYAMLAndRefusesTheRest(t *testing.T) {
	src := "---\n# a comment\nname: ci # trailing\non: [pull_request, 'merge_group']\n" +
		"jobs:\n  a:\n    with: {go-version: '1.27.4', cache: false}\n    steps:\n    - uses: x@v1\n      with:\n        k: \"a \\\"b\\\" # not a comment\"\n" +
		"    -   run: |\n          one # kept\n\n          two\n        name: s\n    - plain\n    -\n      - nested\n    list:\n      - 'it''s'\n      -\n    empty:\n  b: ~\n"
	want := `{name: "ci", on: ["pull_request", "merge_group"], jobs: {a: {with: {go-version: "1.27.4", cache: "false"}, steps: [{uses: "x@v1", with: {k: "a \"b\" # not a comment"}}, {run: "one # kept\n\ntwo", name: "s"}, "plain", ["nested"]], list: ["it's", null], empty: null}, b: null}}`
	n, err := readYAML(src)
	if err != nil {
		t.Fatalf("readYAML(sample) failed: %v", err)
	}
	if got := renderYAML(n); got != want {
		t.Errorf("readYAML(sample) =\n  %s\nwant\n  %s", got, want)
	}

	for name, bad := range map[string]string{
		"an anchor":                     "a: &x 1\n",
		"an alias":                      "a: *x\n",
		"a tag":                         "a: !!str 1\n",
		"a multi-line plain scalar":     "a: one\n  two\n",
		"a multi-line quoted scalar":    "a: \"one\n  two\"\n",
		"a flow sequence over lines":    "a: [x,\n  y]\n",
		"a nested flow collection":      "a: [x, [y]]\n",
		"a tab in the indentation":      "a:\n\tb: 1\n",
		"a key given twice":             "a: 1\na: 2\n",
		"a line indented too deep":      "a: 1\n   b: 2\n",
		"a sequence item among keys":    "a: 1\n- b\n",
		"an indentation indicator":      "a: |2\n  x\n",
		"text after a quoted scalar":    "a: 'x' y\n",
		"a second document":             "a: 1\n---\nb: 2\n",
		"a line that is no key":         "a:\n  just text\n",
		"a block after an inline value": "a: x\n  b: y\n",
		"a folded block scalar":         "a: >\n  echo\n  go tool mingos-test verdict HEAD\n",
		"a lone carriage return":        "a:\n  - name: check\r    if: false\n",
		"a next-line character":         "a:\n  - name: check\u0085    if: false\n",
		"a line separator":              "a:\n  - name: check\u2028    if: false\n",
		"a paragraph separator":         "a:\n  - name: check\u2029    if: false\n",
	} {
		t.Run(name, func(t *testing.T) {
			if n, err := readYAML(bad); err == nil {
				t.Errorf("readYAML(%q) = %s and no error; the reader must refuse it", bad, renderYAML(n))
			}
		})
	}
}

// Oracle for highestGoVersion: texts written by hand; numbers compare as
// numbers (1.9.10 is older than 1.27.4), a version without its patch does
// not count (the record names patch versions).
func TestHighestGoVersionComparesNumbers(t *testing.T) {
	if v, ok := highestGoVersion("(Go 1.27.4, measured) (Go 1.9.10) (Go 1.28.1, measured again) Go 1.30"); !ok || v != "1.28.1" {
		t.Errorf("highestGoVersion = %q, %v; want 1.28.1", v, ok)
	}
	if v, ok := highestGoVersion("Go 1.27 only, and go 1.27.4 in lower case"); ok {
		t.Errorf("highestGoVersion = %q; want none (no \"Go x.y.z\")", v)
	}
}

// goodWorkflow passes every check: the controls below break it one
// promise at a time.
const goodWorkflow = `name: ci
on:
  pull_request:
  merge_group:
permissions:
  contents: read
concurrency:
  group: ci-${{ github.event.pull_request.number || github.sha }}
  cancel-in-progress: ${{ github.event_name == 'pull_request' }}
jobs:
  test:
    strategy:
      fail-fast: false
      matrix:
        os: [macos-15, macos-26, xcode-27, ubuntu-24.04, ubuntu-24.04-arm]
    runs-on: ${{ matrix.os }}
    timeout-minutes: 45
    steps:
      - uses: actions/checkout@v5
      - uses: actions/setup-go@v6
        with:
          go-version: '1.27.4'
          cache: false
      - name: the macOS major version is the label's
        if: runner.os == 'macOS'
        shell: bash
        env:
          LABEL: ${{ matrix.os }}
        run: |
          got="$(sw_vers -productVersion)"
          [ "${got%%.*}" = "${LABEL##*-}" ] || { echo "macOS $got on $LABEL"; exit 1; }
      - name: verdict
        shell: bash
        env:
          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}
        run: |
          printf '%s\n' "$WORDS" > "$RUNNER_TEMP/words.txt"
          MINGOS_FORBIDDEN_WORDS_FILE="$RUNNER_TEMP/words.txt" go tool mingos-test verdict HEAD
  gate:
    needs: [test]
    if: always()
    runs-on: ubuntu-24.04
    timeout-minutes: 5
    steps:
      - run: |
          [ "${{ needs.test.result }}" = success ]
`

// reorderedWorkflow keeps the same promises written another way: four
// spaces, keys in another order, the triggers as a list, the machines in
// two jobs through include, the gate reading needs.*.result —「不锚缩进与行
// 序」.
const reorderedWorkflow = `jobs:
    gate:
        runs-on: ubuntu-24.04
        steps:
        -   name: every leg passed
            run: |
                for r in ${{ join(needs.*.result, ' ') }}; do
                  [ "$r" = success ] || exit 1
                done
        timeout-minutes: 3
        if: ${{ always() }}
        needs:
        - mac
        - other
    other:
        timeout-minutes: 45
        runs-on: ${{ matrix.runner }}
        strategy:
            matrix:
                include:
                -   runner: ubuntu-24.04
                -   runner: ubuntu-24.04-arm
        steps:
        -   uses: actions/checkout@v5
        -   with:
                cache: 'false'
                go-version: "1.27.4"
            uses: actions/setup-go@v6
        -   env:
                MINGOS_WORDS: ${{ secrets.WORD_LIST }}
            shell: bash
            run: |
                printf '%s' "$MINGOS_WORDS" >"$RUNNER_TEMP/w"
                export MINGOS_FORBIDDEN_WORDS_FILE="$RUNNER_TEMP/w"
                go tool mingos-test verdict HEAD
    mac:
        runs-on: ${{ matrix.runner }}
        strategy:
            matrix:
                runner:
                - macos-15
                - macos-26
                - xcode-27
        timeout-minutes: 45
        steps:
        -   uses: actions/checkout@v5
        -   uses: actions/setup-go@v6
            with: {go-version: 1.27.4, cache: false}
        -   env: {RUNNER: "${{ matrix.runner }}"}
            run: |
                v=$(sw_vers -productVersion)
                test "${v%%.*}" = "${RUNNER##*-}"
        -   name: verdict
            env:
                MINGOS_WORDS: ${{ secrets.WORD_LIST }}
            run: |
                printf '%s' "$MINGOS_WORDS" >"$RUNNER_TEMP/w"
                MINGOS_FORBIDDEN_WORDS_FILE="$RUNNER_TEMP/w" go tool mingos-test verdict HEAD
            shell: bash
permissions: {contents: read}
on: [merge_group, pull_request]
name: ci
`

// The gate's three states (test standard 1.6「修之后正例通过、修之后反例必报」; 开发标准 1.8
// 「门落地时同批给出一个它必须拒绝的样本」): the two good workflows pass; each breach
// below breaks one promise of the intent (the group it names) and must be
// reported with its code — 「约束由几个独立条件合取时，每个条件要有一条只违反它的反例」.
// Oracle: the breaches, written by hand as edits of goodWorkflow.
func TestWorkflowGatePassesGoodWorkflowsAndReportsEachBreach(t *testing.T) {
	const goVersion = "1.27.4"
	for name, src := range map[string]string{"goodWorkflow": goodWorkflow, "reorderedWorkflow": reorderedWorkflow} {
		wf, err := readYAML(src)
		if err != nil {
			t.Fatalf("readYAML(%s): %v", name, err)
		}
		if got := judgeWorkflow(wf, goVersion); len(got) != 0 {
			t.Errorf("judgeWorkflow(%s) = %q; a workflow keeping every promise must pass", name, got)
		}
	}

	type edit struct{ old, new string }
	rows := []struct {
		name  string
		edits []edit
		want  string // what the breach must be reported as: code(where), or a code alone when its detail is a reason; "" for no breach at all
	}{
		{"no merge_group trigger", []edit{{"  merge_group:\n", ""}}, "trigger_missing(merge_group)"},
		{"no pull_request trigger", []edit{{"  pull_request:\n  merge_group:\n", "  merge_group:\n"}}, "trigger_missing(pull_request)"},
		{"paths on pull_request", []edit{{"  pull_request:\n", "  pull_request:\n    paths: ['**.go']\n"}}, "paths_filter(pull_request)"},
		{"paths-ignore on merge_group", []edit{{"  merge_group:\n", "  merge_group:\n    paths-ignore:\n      - docs/**\n"}}, "paths_filter(merge_group)"},
		{"pull_request_target as well", []edit{{"  merge_group:\n", "  merge_group:\n  pull_request_target:\n"}}, "pull_request_target(on)"},
		{"Windows back in the matrix", []edit{{", ubuntu-24.04-arm]", ", ubuntu-24.04-arm, windows-2025]"}}, "label_windows(windows-2025)"},
		{"another Windows machine in the matrix", []edit{{", ubuntu-24.04-arm]", ", ubuntu-24.04-arm, windows-2022]"}}, "label_windows(windows-2022)"},
		{"Windows by its latest label", []edit{{", ubuntu-24.04-arm]", ", ubuntu-24.04-arm, windows-latest]"}}, "label_windows(windows-latest)"},
		{"Windows on arm", []edit{{", ubuntu-24.04-arm]", ", ubuntu-24.04-arm, windows-11-arm]"}}, "label_windows(windows-11-arm)"},
		{"Windows written in capitals", []edit{{", ubuntu-24.04-arm]", ", ubuntu-24.04-arm, Windows-2025]"}}, "label_windows(Windows-2025)"},
		{"Windows brought in through include", []edit{{"        os: [macos-15", "        include:\n          - os: windows-2025\n        os: [macos-15"}}, "label_windows(windows-2025)"},
		{"Windows instead of Linux on arm", []edit{{", ubuntu-24.04-arm]", ", windows-11-arm]"}}, "label_windows(windows-11-arm)"},
		{"Windows in a job of its own", []edit{{"  gate:\n", "  win:\n    runs-on: windows-2025\n    timeout-minutes: 45\n    steps:\n      - uses: actions/checkout@v5\n      - uses: actions/setup-go@v6\n        with:\n          go-version: '1.27.4'\n          cache: false\n      - name: verdict\n        shell: bash\n        env:\n          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n        run: |\n          printf '%s\\n' \"$WORDS\" > \"$RUNNER_TEMP/words.txt\"\n          MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool mingos-test verdict HEAD\n  gate:\n"}, {"needs: [test]", "needs: [test, win]"}, {"needs.test.result }}\" = success ]", "needs.test.result }}\" = success ] && [ \"${{ needs.win.result }}\" = success ]"}}, "label_windows(windows-2025)"},
		{"Windows in a one-label runs-on list", []edit{{"  gate:\n", "  win:\n    runs-on: [windows-2025]\n    timeout-minutes: 45\n    steps:\n      - uses: actions/checkout@v5\n      - uses: actions/setup-go@v6\n        with:\n          go-version: '1.27.4'\n          cache: false\n      - name: verdict\n        shell: bash\n        env:\n          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n        run: |\n          printf '%s\\n' \"$WORDS\" > \"$RUNNER_TEMP/words.txt\"\n          MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool mingos-test verdict HEAD\n  gate:\n"}, {"needs: [test]", "needs: [test, win]"}, {"needs.test.result }}\" = success ]", "needs.test.result }}\" = success ] && [ \"${{ needs.win.result }}\" = success ]"}}, "label_windows(windows-2025)"},
		{"a sixth machine besides the five", []edit{{", ubuntu-24.04-arm]", ", ubuntu-24.04-arm, ubuntu-22.04]"}}, "label_unexpected(ubuntu-22.04)"},
		{"macOS 14 instead of 27", []edit{{"xcode-27,", "macos-14,"}}, "label_missing(xcode-27)"},
		{"no Linux on arm", []edit{{", ubuntu-24.04-arm]", "]"}}, "label_missing(ubuntu-24.04-arm)"},
		{"runs-on names no matrix key", []edit{{"runs-on: ${{ matrix.os }}", "runs-on: ${{ matrix.runner }}"}}, "runs_on_unreadable(test)"},
		{"test job without a time limit", []edit{{"    timeout-minutes: 45\n", ""}}, "no_timeout(test)"},
		{"gate without a time limit", []edit{{"    timeout-minutes: 5\n", ""}}, "no_timeout(gate)"},
		{"a time limit of zero", []edit{{"timeout-minutes: 45", "timeout-minutes: 0"}}, "no_timeout(test)"},
		{"run --full instead of verdict", []edit{{"mingos-test verdict HEAD", "mingos-test run --full"}}, "runs_not_verdict(test.steps[3])"},
		{"a bare mingos-test (run) besides", []edit{{"      - uses: actions/checkout@v5\n", "      - uses: actions/checkout@v5\n      - run: go tool mingos-test\n"}}, "runs_not_verdict(test.steps[1])"},
		{"verdict output thrown away", []edit{{"verdict HEAD\n", "verdict HEAD > /dev/null\n"}}, "verdict_step_shape"},
		{"verdict output thrown away with &>", []edit{{"verdict HEAD\n", "verdict HEAD &>/dev/null\n"}}, "verdict_step_shape"},
		{"verdict output cut by a pipe", []edit{{"verdict HEAD\n", "verdict HEAD | tail -n 1\n"}}, "verdict_step_shape"},
		{"verdict output captured", []edit{{"MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool", "out=$(MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool"}, {"verdict HEAD\n", "verdict HEAD)\n"}}, "verdict_step_shape"},
		{"all output sent away before the verdict", []edit{{"          MINGOS_FORBIDDEN_WORDS_FILE=", "          exec >/dev/null 2>&1\n          MINGOS_FORBIDDEN_WORDS_FILE="}}, "verdict_step_shape"},
		{"verdict result ignored", []edit{{"verdict HEAD\n", "verdict HEAD || true\n"}}, "verdict_step_shape"},
		{"something runs after the verdict", []edit{{"verdict HEAD\n", "verdict HEAD\n          true\n"}}, "verdict_step_shape"},
		{"the verdict commented out", []edit{{"          MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool", "          # MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool"}}, "no_verdict(test)"},
		{"the list file not handed to the verdict", []edit{{"MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool", "go tool"}}, "verdict_step_shape"},
		{"the list file printed in the verdict step", []edit{{"          MINGOS_FORBIDDEN_WORDS_FILE=", "          cat \"$RUNNER_TEMP/words.txt\"\n          MINGOS_FORBIDDEN_WORDS_FILE="}}, "verdict_step_shape"},
		{"the list echoed", []edit{{"          MINGOS_FORBIDDEN_WORDS_FILE=", "          echo \"$WORDS\"\n          MINGOS_FORBIDDEN_WORDS_FILE="}}, "verdict_step_shape"},
		{"the list teed", []edit{{"printf '%s\\n' \"$WORDS\" > \"$RUNNER_TEMP/words.txt\"", "printf '%s\\n' \"$WORDS\" | tee \"$RUNNER_TEMP/words.txt\""}}, "verdict_step_shape"},
		{"the list into the step summary", []edit{{"          MINGOS_FORBIDDEN_WORDS_FILE=", "          printf '%s' \"$WORDS\" >> \"$GITHUB_STEP_SUMMARY\"\n          MINGOS_FORBIDDEN_WORDS_FILE="}}, "verdict_step_shape"},
		{"the list into every later step's env", []edit{{"          MINGOS_FORBIDDEN_WORDS_FILE=", "          printf 'W=%s' \"$WORDS\" >> \"$GITHUB_ENV\"\n          MINGOS_FORBIDDEN_WORDS_FILE="}}, "verdict_step_shape"},
		{"the dump of the environment", []edit{{"          MINGOS_FORBIDDEN_WORDS_FILE=", "          env\n          MINGOS_FORBIDDEN_WORDS_FILE="}}, "verdict_step_shape"},
		{"every secret handed to the verdict", []edit{{"WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}", "WORDS: ${{ toJSON(secrets) }}"}}, "verdict_step_shape"},
		{"the verdict step on another shell", []edit{{"        shell: bash\n        env:\n          WORDS", "        shell: pwsh\n        env:\n          WORDS"}}, "verdict_step_shape"},
		{"the list file read by a later step", []edit{{"  gate:\n", "      - run: sort \"$RUNNER_TEMP/words.txt\"\n  gate:\n"}}, "list_touched_elsewhere(.jobs.test.steps[4].run)"},
		{"the temporary area uploaded", []edit{{"  gate:\n", "      - uses: actions/upload-artifact@v4\n        with:\n          path: ${{ runner.temp }}\n  gate:\n"}}, "list_touched_elsewhere(.jobs.test.steps[4].with.path)"},
		{"the list file named in another step's env", []edit{{"          LABEL: ${{ matrix.os }}\n", "          LABEL: ${{ matrix.os }}\n          F: $MINGOS_FORBIDDEN_WORDS_FILE\n"}}, "list_touched_elsewhere(.jobs.test.steps[2].env.F)"},
		{"set -e -x in the verdict step", []edit{{"          printf '%s\\n'", "          set -e -x\n          printf '%s\\n'"}}, "set_x(.jobs.test.steps[3].run)"},
		{"set -o xtrace", []edit{{"          printf '%s\\n'", "          set -o xtrace\n          printf '%s\\n'"}}, "set_x(.jobs.test.steps[3].run)"},
		{"bash -c 'set -x' in another step", []edit{{"          got=\"$(sw_vers", "          bash -c 'set -x; true'\n          got=\"$(sw_vers"}}, "set_x(.jobs.test.steps[2].run)"},
		{"bash -x running a script", []edit{{"          got=\"$(sw_vers", "          bash -x ./check.sh\n          got=\"$(sw_vers"}}, "set_x(.jobs.test.steps[2].run)"},
		{"a step of the gate may fail", []edit{{"      - run: |\n          [ \"${{ needs", "      - continue-on-error: true\n        run: |\n          [ \"${{ needs"}}, "gate_step_skippable(gate.steps[0])"},
		{"a step of the gate skipped in the queue", []edit{{"      - run: |\n          [ \"${{ needs", "      - if: github.event_name == 'pull_request'\n        run: |\n          [ \"${{ needs"}}, "gate_step_skippable(gate.steps[0])"},
		{"two jobs named gate", []edit{{"  gate:\n", "  other:\n    name: gate\n    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n      - run: echo hi\n  gate:\n"}}, "gate_twice(gate)"},
		{"continue-on-error by expression", []edit{{"    runs-on: ${{ matrix.os }}\n", "    runs-on: ${{ matrix.os }}\n    continue-on-error: ${{ matrix.os == 'xcode-27' }}\n"}}, "continue_on_error(test)"},
		{"a machine listed but excluded", []edit{{"        os: [macos-15", "        exclude:\n          - os: ubuntu-24.04\n        os: [macos-15"}}, "runs_on_unreadable(test)"},
		{"Linux on arm only, no x64", []edit{{" ubuntu-24.04, ubuntu-24.04-arm]", " ubuntu-24.04-arm]"}}, "label_missing(ubuntu-24.04)"},
		{"the larger macOS 27 machine", []edit{{"xcode-27,", "xcode-27-xlarge,"}}, "label_missing(xcode-27)"},
		{"set -n: the script read, nothing run", []edit{{"          printf '%s\\n'", "          set -n\n          printf '%s\\n'"}}, "verdict_step_shape"},
		{"the list written into the step summary by printf", []edit{{"> \"$RUNNER_TEMP/words.txt\"", "> \"$GITHUB_STEP_SUMMARY\""}, {"MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\"", "MINGOS_FORBIDDEN_WORDS_FILE=\"$GITHUB_STEP_SUMMARY\""}}, "verdict_step_shape"},
		{"the list written out of RUNNER_TEMP with ..", []edit{{"> \"$RUNNER_TEMP/words.txt\"", "> \"$RUNNER_TEMP/../words.txt\""}, {"MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\"", "MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/../words.txt\""}}, "verdict_step_shape"},
		{"a decoy list instead of the secret", []edit{{"printf '%s\\n' \"$WORDS\"", "printf '%s\\n' \"$DECOY\""}}, "verdict_step_shape"},
		{"the export line carrying more", []edit{{"          MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool mingos-test verdict HEAD\n", "          export MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\"; cat \"$RUNNER_TEMP/words.txt\"\n          go tool mingos-test verdict HEAD\n"}}, "verdict_step_shape"},
		{"the list file set but not exported", []edit{{"          MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool mingos-test verdict HEAD\n", "          MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\"\n          go tool mingos-test verdict HEAD\n"}}, "verdict_step_shape"},
		{"the gate job may fail", []edit{{"    if: always()\n", "    if: always()\n    continue-on-error: true\n"}}, "continue_on_error(gate)"},
		{"the secret's variable echoed in another step", []edit{{"          got=\"$(sw_vers", "          echo \"$WORDS\"\n          got=\"$(sw_vers"}}, "list_touched_elsewhere(.jobs.test.steps[2].run)"},
		{"secrets: inherit", []edit{{"    timeout-minutes: 5\n", "    timeout-minutes: 5\n    secrets: inherit\n"}}, "secret_outside_verdict_env(.jobs.gate.secrets)"},
		{"PowerShell tracing", []edit{{"          got=\"$(sw_vers", "          Set-PSDebug -Trace 1\n          got=\"$(sw_vers"}}, "set_x(.jobs.test.steps[2].run)"},
		{"a macos-27 prefix of another machine", []edit{{"xcode-27,", "macos-27-large,"}}, "label_missing(xcode-27)"},
		{"the Intel macOS 27", []edit{{"xcode-27,", "macos-27-intel,"}}, "label_missing(xcode-27)"},
		{"a self-hosted machine", []edit{{"runs-on: ${{ matrix.os }}", "runs-on: [self-hosted, macos-15]"}}, "label_self_hosted(test)"},
		{"SHELLOPTS in the workflow's env", []edit{{"permissions:\n", "env:\n  SHELLOPTS: noexec\npermissions:\n"}}, "shell_env(.env.SHELLOPTS)"},
		{"SHELLOPTS in the verdict step's env", []edit{{"          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n", "          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n          SHELLOPTS: xtrace\n"}}, "shell_env(.jobs.test.steps[3].env.SHELLOPTS)"},
		{"BASH_ENV written into GITHUB_ENV", []edit{{"          got=\"$(sw_vers", "          echo \"BASH_ENV=/tmp/x\" >> \"$GITHUB_ENV\"\n          got=\"$(sw_vers"}}, "shell_env(.jobs.test.steps[2].run)"},
		{"setup-go skipped on Windows", []edit{{"      - uses: actions/setup-go@v6\n", "      - uses: actions/setup-go@v6\n        if: runner.os != 'Windows'\n"}}, "test_job_steps"},
		{"setup-go after the verdict", []edit{{"      - uses: actions/setup-go@v6\n        with:\n          go-version: '1.27.4'\n          cache: false\n", ""}, {"  gate:\n", "      - uses: actions/setup-go@v6\n        with:\n          go-version: '1.27.4'\n          cache: false\n  gate:\n"}}, "test_job_steps"},
		{"another commit checked out", []edit{{"      - uses: actions/checkout@v5\n", "      - uses: actions/checkout@v5\n        with:\n          ref: main\n"}}, "test_job_steps"},
		{"a step moving HEAD before the verdict", []edit{{"      - name: verdict\n", "      - run: git checkout -q HEAD~1\n      - name: verdict\n"}}, "test_job_steps"},
		{"Go for another architecture", []edit{{"          cache: false\n", "          cache: false\n          architecture: x64\n"}}, "go_setup_input(test.steps[1].architecture)"},
		{"macos-27, a label no hosted machine has", []edit{{"xcode-27,", "macos-27,"}}, "label_missing(xcode-27)"},
		{"xcode-26 instead of xcode-27", []edit{{"xcode-27,", "xcode-26,"}}, "label_missing(xcode-27)"},
		{"checkout twice", []edit{{"      - uses: actions/checkout@v5\n", "      - uses: actions/checkout@v5\n      - uses: actions/checkout@v5\n"}}, "test_job_steps"},
		{"the verdict twice", []edit{{"      - name: verdict\n", "      - shell: bash\n        env:\n          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n        run: |\n          printf '%s\\n' \"$WORDS\" > \"$RUNNER_TEMP/words.txt\"\n          MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool mingos-test verdict HEAD\n      - name: verdict\n"}}, "test_job_steps"},
		{"the macOS check twice", []edit{{"      - name: verdict\n", "      - if: runner.os == 'macOS'\n        run: sw_vers -productVersion\n      - name: verdict\n"}}, "test_job_steps"},
		{"the job's defaults override the workflow's bash", []edit{{"        shell: bash\n        env:\n          WORDS", "        env:\n          WORDS"}, {"permissions:\n", "defaults:\n  run:\n    shell: bash\npermissions:\n"}, {"    timeout-minutes: 45\n", "    timeout-minutes: 45\n    defaults:\n      run:\n        shell: pwsh\n"}}, "verdict_step_shape"},
		{"a self-hosted machine in the matrix", []edit{{", ubuntu-24.04-arm]", ", ubuntu-24.04-arm, self-hosted]"}}, "label_self_hosted(test)"},
		// The next three rows (want "") are written otherwise and still keep
		// every promise: no breach. The rows after them are breaches again.
		{"the macOS check first", []edit{{"      - name: the macOS major version is the label's\n        if: runner.os == 'macOS'\n        shell: bash\n        env:\n          LABEL: ${{ matrix.os }}\n        run: |\n          got=\"$(sw_vers -productVersion)\"\n          [ \"${got%%.*}\" = \"${LABEL##*-}\" ] || { echo \"macOS $got on $LABEL\"; exit 1; }\n", ""}, {"    steps:\n      - uses: actions/checkout@v5\n", "    steps:\n      - if: runner.os == 'macOS'\n        env:\n          LABEL: ${{ matrix.os }}\n        run: |\n          got=\"$(sw_vers -productVersion)\"\n          [ \"${got%%.*}\" = \"${LABEL##*-}\" ]\n      - uses: actions/checkout@v5\n"}}, ""},
		{"setup-go before checkout", []edit{{"      - uses: actions/checkout@v5\n", ""}, {"          cache: false\n", "          cache: false\n      - uses: actions/checkout@v5\n"}}, ""},
		{"bash from the workflow's defaults", []edit{{"        shell: bash\n        env:\n          WORDS", "        env:\n          WORDS"}, {"permissions:\n", "defaults:\n  run:\n    shell: bash\npermissions:\n"}}, ""},
		{"gate needs one test job of two", []edit{{"  gate:\n", "  other:\n    runs-on: xcode-27\n    timeout-minutes: 45\n    steps:\n      - uses: actions/checkout@v5\n      - uses: actions/setup-go@v6\n        with:\n          go-version: '1.27.4'\n          cache: false\n      - run: sw_vers -productVersion\n      - name: verdict\n        shell: bash\n        env:\n          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n        run: |\n          printf '%s\\n' \"$WORDS\" > \"$RUNNER_TEMP/words.txt\"\n          MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool mingos-test verdict HEAD\n  gate:\n"}, {"needs.test.result }}\" = success ]", "needs.test.result }}\" = success ] && [ \"${{ needs.other.result }}\" = success ]"}}, "gate_needs_missing(other)"},
		{"gate reads one result of two", []edit{{"  gate:\n", "  other:\n    runs-on: xcode-27\n    timeout-minutes: 45\n    steps:\n      - uses: actions/checkout@v5\n      - uses: actions/setup-go@v6\n        with:\n          go-version: '1.27.4'\n          cache: false\n      - run: sw_vers -productVersion\n      - name: verdict\n        shell: bash\n        env:\n          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n        run: |\n          printf '%s\\n' \"$WORDS\" > \"$RUNNER_TEMP/words.txt\"\n          MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool mingos-test verdict HEAD\n  gate:\n"}, {"needs: [test]", "needs: [test, other]"}}, "gate_no_result_check(other)"},
		{"the macOS 27 machine in a job of its own, without the version check", []edit{{"xcode-27, ", ""}, {"  gate:\n", "  mac27:\n    runs-on: xcode-27\n    timeout-minutes: 45\n    steps:\n      - uses: actions/checkout@v5\n      - uses: actions/setup-go@v6\n        with:\n          go-version: '1.27.4'\n          cache: false\n      - name: verdict\n        shell: bash\n        env:\n          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n        run: |\n          printf '%s\\n' \"$WORDS\" > \"$RUNNER_TEMP/words.txt\"\n          MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool mingos-test verdict HEAD\n  gate:\n"}, {"needs: [test]", "needs: [test, mac27]"}, {"needs.test.result }}\" = success ]", "needs.test.result }}\" = success ] && [ \"${{ needs.mac27.result }}\" = success ]"}}, "mac_no_version_check(mac27)"},
		{"the machines as one runs-on list", []edit{{"runs-on: ${{ matrix.os }}", "runs-on: [macos-15, macos-26, xcode-27, ubuntu-24.04, ubuntu-24.04-arm]"}}, "runs_on_unreadable(test)"},
		{"a plain step after the verdict", []edit{{"  gate:\n", "      - run: go env\n  gate:\n"}}, "test_job_steps"},
		{"the macOS check after the verdict", []edit{{"      - name: the macOS major version is the label's\n        if: runner.os == 'macOS'\n        shell: bash\n        env:\n          LABEL: ${{ matrix.os }}\n        run: |\n          got=\"$(sw_vers -productVersion)\"\n          [ \"${got%%.*}\" = \"${LABEL##*-}\" ] || { echo \"macOS $got on $LABEL\"; exit 1; }\n", ""}, {"  gate:\n", "      - if: runner.os == 'macOS'\n        run: sw_vers -productVersion\n  gate:\n"}}, "test_job_steps"},
		{"setup-go twice", []edit{{"      - name: verdict\n", "      - uses: actions/setup-go@v6\n        with:\n          go-version: '1.27.4'\n          cache: false\n      - name: verdict\n"}}, "test_job_steps"},
		{"a lookalike checkout", []edit{{"actions/checkout@v5", "someone/actions/checkout@v5"}}, "test_job_steps"},
		{"the verdict reads another list file", []edit{{"MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool", "MINGOS_FORBIDDEN_WORDS_FILE=\"docs/words.txt\" go tool"}}, "verdict_step_shape"},
		{"the export names another file", []edit{{"          MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool mingos-test verdict HEAD\n", "          export MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/other.txt\"\n          go tool mingos-test verdict HEAD\n"}}, "verdict_step_shape"},
		{"a second printf of the secret", []edit{{"          MINGOS_FORBIDDEN_WORDS_FILE=", "          printf '%s' \"$WORDS\" > \"$RUNNER_TEMP/again.txt\"\n          MINGOS_FORBIDDEN_WORDS_FILE="}}, "verdict_step_shape"},
		{"BASHOPTS in a job's env", []edit{{"    timeout-minutes: 45\n", "    timeout-minutes: 45\n    env:\n      BASHOPTS: extdebug\n"}}, "shell_env(.jobs.test.env.BASHOPTS)"},
		{"ENV in the workflow's env", []edit{{"permissions:\n", "env:\n  ENV: /tmp/x\npermissions:\n"}}, "shell_env(.env.ENV)"},
		{"a shell tracing by option name", []edit{{"        shell: bash\n        env:\n          WORDS", "        shell: bash -o xtrace {0}\n        env:\n          WORDS"}}, "set_x(.jobs.test.steps[3].shell)"},
		{"sh -x running a script", []edit{{"          got=\"$(sw_vers", "          sh -x ./check.sh\n          got=\"$(sw_vers"}}, "set_x(.jobs.test.steps[2].run)"},
		{"the shell from the job's defaults, not bash", []edit{{"        shell: bash\n        env:\n          WORDS", "        env:\n          WORDS"}, {"    timeout-minutes: 45\n", "    timeout-minutes: 45\n    defaults:\n      run:\n        shell: pwsh\n"}}, "verdict_step_shape"},
		{"test job skipped by if", []edit{{"    runs-on: ${{ matrix.os }}\n", "    runs-on: ${{ matrix.os }}\n    if: github.event_name == 'merge_group'\n"}}, "test_job_has_if(test)"},
		{"verdict step skipped for forks", []edit{{"      - name: verdict\n", "      - name: verdict\n        if: github.event.pull_request.head.repo.fork == false\n"}}, "verdict_step_has_if(test.steps[3])"},
		{"test job may fail", []edit{{"    runs-on: ${{ matrix.os }}\n", "    runs-on: ${{ matrix.os }}\n    continue-on-error: true\n"}}, "continue_on_error(test)"},
		{"the macOS check may fail", []edit{{"        if: runner.os == 'macOS'\n", "        if: runner.os == 'macOS'\n        continue-on-error: true\n"}}, "continue_on_error(test.steps[2])"},
		{"gate needs nothing", []edit{{"needs: [test]", "needs: []"}}, "gate_needs_missing(test)"},
		{"gate without if", []edit{{"    if: always()\n", ""}}, "gate_not_always(gate)"},
		{"gate if narrowed", []edit{{"if: always()", "if: always() && github.event_name == 'merge_group'"}}, "gate_not_always(gate)"},
		{"gate checks only for failure", []edit{{"= success ]", "!= failure ]"}}, "gate_no_success(gate)"},
		{"gate does not read the result", []edit{{"\"${{ needs.test.result }}\"", "\"success\""}}, "gate_no_result_check(test)"},
		{"no gate job", []edit{{"  gate:\n", "  summary:\n"}}, "gate_missing(jobs)"},
		{"secret in the job's env", []edit{{"        env:\n          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n", ""}, {"    timeout-minutes: 45\n", "    timeout-minutes: 45\n    env:\n      WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n"}}, "secret_outside_verdict_env(.jobs.test.env.WORDS)"},
		{"secret in the job's env leaves the verdict without it", []edit{{"        env:\n          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n", ""}, {"    timeout-minutes: 45\n", "    timeout-minutes: 45\n    env:\n      WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n"}}, "verdict_env_no_secret(test.steps[3])"},
		{"secret written into the script", []edit{{"printf '%s\\n' \"$WORDS\"", "printf '%s\\n' \"${{ secrets.MINGOS_FORBIDDEN_WORDS }}\""}}, "secret_outside_verdict_env(.jobs.test.steps[3].run)"},
		{"every secret in another step", []edit{{"          LABEL: ${{ matrix.os }}\n", "          LABEL: ${{ matrix.os }}\n          ALL: ${{ toJSON(secrets) }}\n"}}, "secret_outside_verdict_env(.jobs.test.steps[2].env.ALL)"},
		{"set -x in the verdict step", []edit{{"          printf '%s\\n'", "          set -x\n          printf '%s\\n'"}}, "set_x(.jobs.test.steps[3].run)"},
		{"set -eux in the verdict step", []edit{{"          printf '%s\\n'", "          set -eux\n          printf '%s\\n'"}}, "set_x(.jobs.test.steps[3].run)"},
		{"a tracing shell", []edit{{"        shell: bash\n        env:\n          WORDS", "        shell: bash -x {0}\n        env:\n          WORDS"}}, "set_x(.jobs.test.steps[3].shell)"},
		{"another patch of Go", []edit{{"go-version: '1.27.4'", "go-version: '1.27.3'"}}, "go_version_mismatch(test.steps[1])"},
		{"Go pinned to its minor only", []edit{{"go-version: '1.27.4'", "go-version: '1.27'"}}, "go_version_mismatch(test.steps[1])"},
		{"Go read from go.mod", []edit{{"          go-version: '1.27.4'\n", "          go-version-file: go.mod\n"}}, "go_version_mismatch(test.steps[1])"},
		{"Go cache on", []edit{{"cache: false", "cache: true"}}, "go_cache_on(test.steps[1])"},
		{"Go cache left at its default", []edit{{"          cache: false\n", ""}}, "go_cache_on(test.steps[1])"},
		{"no setup-go", []edit{{"      - uses: actions/setup-go@v6\n        with:\n          go-version: '1.27.4'\n          cache: false\n", ""}}, "no_setup_go(test)"},
		{"no macOS version check", []edit{{"sw_vers -productVersion", "uname -r"}}, "mac_no_version_check(test)"},
		{"no permissions", []edit{{"permissions:\n  contents: read\n", ""}}, "permissions_contents_read_missing(permissions)"},
		{"contents write", []edit{{"  contents: read\n", "  contents: write\n"}}, "permission_write(permissions.contents)"},
		{"write-all", []edit{{"permissions:\n  contents: read\n", "permissions: write-all\n"}}, "permission_write(permissions)"},
		{"a job may write statuses", []edit{{"    runs-on: ubuntu-24.04\n", "    runs-on: ubuntu-24.04\n    permissions:\n      statuses: write\n"}}, "permission_write(jobs.gate.permissions.statuses)"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			src := goodWorkflow
			for _, e := range r.edits {
				if !strings.Contains(src, e.old) {
					t.Fatalf("the breach does not apply: %q is not in goodWorkflow", e.old)
				}
				src = strings.Replace(src, e.old, e.new, 1)
			}
			wf, err := readYAML(src)
			if err != nil {
				t.Fatalf("readYAML(breach): %v", err)
			}
			got := judgeWorkflow(wf, goVersion)
			if r.want == "" {
				if len(got) != 0 {
					t.Errorf("judgeWorkflow(%s) = %q; this way of writing keeps every promise and must pass", r.name, got)
				}
				return
			}
			if !slices.ContainsFunc(got, func(p string) bool {
				return p == r.want || (!strings.Contains(r.want, "(") && codeOf(p) == r.want)
			}) {
				t.Errorf("judgeWorkflow(%s) = %q; want it to report %s", r.name, got, r.want)
			}
		})
	}
}

func ciWorkflowPath(t *testing.T) string {
	return filepath.Join(repoRoot(t), ".github", "workflows", "ci.yml")
}

// The real workflow, judged rule by rule. Intent 怎么做「工作流
// `.github/workflows/ci.yml`」and each group's sentence (see workflowGroups);
// the Go version is the newest the stack record docs/go-stack.md names
// (测什么「钉的 Go 版本等于 `docs/go-stack.md` 记的实测版本」). Oracle: judgeWorkflow,
// whose every code is shown to fire on a breach above.
func TestCIWorkflowKeepsEachPromiseOfTheGate(t *testing.T) {
	stack, err := os.ReadFile(filepath.Join(repoRoot(t), "docs", "go-stack.md"))
	if err != nil {
		t.Fatalf("the Go stack record docs/go-stack.md: %v", err)
	}
	goVersion, ok := highestGoVersion(string(stack))
	if !ok {
		t.Fatalf("docs/go-stack.md names no Go x.y.z: the measured version cannot be read")
	}
	data, err := os.ReadFile(ciWorkflowPath(t))
	if err != nil {
		t.Fatalf("the workflow .github/workflows/ci.yml: %v", err)
	}
	wf, err := readYAML(string(data))
	if err != nil {
		t.Fatalf(".github/workflows/ci.yml cannot be read by the gate's reader (see readYAML for the YAML it takes): %v", err)
	}
	got := judgeWorkflow(wf, goVersion)
	t.Logf("the stack record's Go: %s; breaches: %q", goVersion, got)
	for _, p := range got {
		grouped := false
		for _, g := range workflowGroups {
			grouped = grouped || slices.Contains(g.codes, codeOf(p))
		}
		if !grouped {
			t.Errorf("breach %s belongs to no group of workflowGroups; it would go unreported", p)
		}
	}
	for _, g := range workflowGroups {
		t.Run(g.rule, func(t *testing.T) {
			var mine []string
			for _, p := range got {
				if slices.Contains(g.codes, codeOf(p)) {
					mine = append(mine, p)
				}
			}
			if len(mine) > 0 {
				t.Errorf(".github/workflows/ci.yml breaks %q: %q", g.rule, mine)
			}
		})
	}
}

// Intent 怎么做「Windows：仓里加 `.gitattributes`（`* -text`），检出就是提交的原字节，判决才不会
// 报工作区不干净」; 测什么「门测试核 `.gitattributes` 存在且对全部文件关掉换行转换」.
// Oracle: git itself, in a scratch repository holding a copy of the root
// .gitattributes (system and global configuration shut out).
//   - Every path this repository tracks, and a few kinds it may track later,
//     is asked of git check-attr in this repository, so attribute files
//     below the root count too: text must be unset (under -text an eol has no effect, review r5 低1) —
//     「对全部文件」, not a sample (review r1 中4: `* -text` plus `*.mod text`
//     passed a sample and would check go.mod out as CRLF on Windows).
//   - Files of several kinds and places are committed, then checked out again
//     with core.autocrlf=true (what Git for Windows sets, so what the Windows
//     runner has); each must come back as the bytes the commit stores, read
//     with git cat-file (review r1 中4: not the bytes written before the
//     commit). The control runs the same without the attributes and must see
//     git convert at least one file — else the setup proves nothing.
//
//mingos:tier 2
func TestGitattributesKeepsCheckoutsByteForByteUnderAutocrlf(t *testing.T) {
	root := repoRoot(t)
	attrs, err := os.ReadFile(filepath.Join(root, ".gitattributes"))
	if err != nil {
		t.Fatalf(".gitattributes at the repository root: %v", err)
	}
	files := map[string]string{
		"main.go":                  "package main\n\nfunc main() {}\n",
		"go.mod":                   "module example.invalid/m\n\ngo 1.27\n",
		"docs/notes.md":            "# notes\n\nline\n",
		".github/workflows/ci.yml": "on:\n  pull_request:\n",
		"install/run":              "#!/bin/sh\necho hi\n",
		"samples/crlf.txt":         "kept\r\nas is\r\n",
		"samples/mixed.json":       "{\r\n\"a\": 1\n}\n",
	}
	gitEnv := func(dir string) []string {
		env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid"}
		if dir != "" {
			env = append(env, "GIT_DIR="+filepath.Join(dir, ".git"), "GIT_WORK_TREE="+dir)
		}
		return env
	}
	git := func(t *testing.T, dir string, stdin []byte, args ...string) []byte {
		t.Helper()
		cmd := exec.Command(toolPath("git", "/usr/bin/git"), args...)
		cmd.Dir = dir
		cmd.Env = gitEnv(dir)
		cmd.Stdin = bytes.NewReader(stdin)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, stderr.Bytes())
		}
		return out
	}
	scratch := func(t *testing.T, attributes []byte) string {
		dir := t.TempDir()
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			t.Fatalf("the scratch directory %s already holds a .git", dir)
		}
		git(t, dir, nil, "init", "-q")
		if attributes != nil {
			if err := os.WriteFile(filepath.Join(dir, ".gitattributes"), attributes, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}

	t.Run("every tracked path has text unset", func(t *testing.T) {
		ls := exec.Command(toolPath("git", "/usr/bin/git"), "-C", root, "ls-files", "-z")
		ls.Env = gitEnv("") // the repository's own git directory; ls-files only reads
		tracked, err := ls.Output()
		if err != nil {
			t.Fatalf("git ls-files: %v", err)
		}
		paths := strings.Split(strings.TrimRight(string(tracked), "\x00"), "\x00")
		if len(paths) < 2 {
			t.Fatalf("git ls-files listed %d path(s); expected the whole repository", len(paths))
		}
		for p := range files {
			paths = append(paths, p)
		}
		paths = append(paths, "a.bat", "a.ps1", "a.sh", "a.yaml", "a.sum", "LICENSE", "deep/er/x.go")
		// Asked of this repository itself, so every attribute file in it —
		// the root one and any below (review r2 中5) — has its say.
		ca := exec.Command(toolPath("git", "/usr/bin/git"), "-C", root, "check-attr", "-z", "--stdin", "text")
		ca.Env = gitEnv("")
		ca.Stdin = strings.NewReader(strings.Join(paths, "\x00") + "\x00")
		out, err := ca.Output()
		if err != nil {
			t.Fatalf("git check-attr: %v", err)
		}
		fields := strings.Split(strings.TrimRight(string(out), "\x00"), "\x00")
		if len(fields) != 3*len(paths) {
			t.Fatalf("git check-attr gave %d fields for %d paths; want %d", len(fields), len(paths), 3*len(paths))
		}
		for i := 0; i < len(fields); i += 3 {
			path, attr, info := fields[i], fields[i+1], fields[i+2]
			if attr != "text" || info != "unset" {
				t.Errorf("with the repository's attribute files, %s has %s %s; want text unset for every file", path, attr, info)
			}
		}
	})

	checkout := func(t *testing.T, attributes []byte) (got, stored map[string][]byte) {
		dir := scratch(t, attributes)
		for p, c := range files {
			full := filepath.Join(dir, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		git(t, dir, nil, "add", "-A")
		git(t, dir, nil, "commit", "-q", "-m", "x")
		git(t, dir, nil, "config", "core.autocrlf", "true")
		for p := range files {
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(p))); err != nil {
				t.Fatal(err)
			}
		}
		git(t, dir, nil, "checkout", "--", ".")
		got, stored = map[string][]byte{}, map[string][]byte{}
		for p := range files {
			data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
			if err != nil {
				t.Fatalf("after checkout: %v", err)
			}
			got[p] = data
			stored[p] = git(t, dir, nil, "cat-file", "blob", "HEAD:"+p)
		}
		return got, stored
	}

	t.Run("a checkout under core.autocrlf=true is the committed bytes", func(t *testing.T) {
		got, stored := checkout(t, nil)
		converted := 0
		for p := range files {
			if !bytes.Equal(got[p], stored[p]) {
				converted++
			}
		}
		if converted == 0 {
			t.Fatalf("control: without .gitattributes, core.autocrlf=true changed no file on checkout; the setup cannot tell a conversion")
		}
		got, stored = checkout(t, attrs)
		for p := range files {
			if !bytes.Equal(got[p], stored[p]) {
				t.Errorf("with the root .gitattributes, %s checked out as %q while the commit stores %q; every file must check out as committed", p, got[p], stored[p])
			}
			if !bytes.Equal(stored[p], []byte(files[p])) {
				t.Errorf("with the root .gitattributes, %s was committed as %q from %q; nothing may be converted on the way in either", p, stored[p], files[p])
			}
		}
	})
}
