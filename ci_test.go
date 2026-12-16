package mingos

// The gate's checks on the workflow file and the files that go with it
// (intent 2026-12-17「门：改动申请经托管机器三个系统跑全量，全绿自动合进主干，主干上锁」).
//
// 测什么「门测试按键名匹配、不锚缩进与行序；它只防以后改漏一处，「逻辑对不对」的判据是真仓上
// 的对照」: the workflow is read by its structure — keys, not indentation or
// line order — with a reader for the part of YAML a workflow needs (below),
// and judged by one function, judgeWorkflow, that both the real file and
// the controls go through (test standard 1.6「变异对照调用正例用的同一个判定函数」).
// Whether the jobs really run, fail, queue and merge is judged on the real
// repository by the main session.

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
// mappings of scalars, plain and quoted scalars, literal and folded block
// scalars (folded ones keep their line breaks), comments and a leading
// "---". Anything else — anchors, aliases, tags, multi-line plain or quoted
// scalars, explicit indentation indicators, tabs in the indentation,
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

var blockIndicator = regexp.MustCompile(`^[|>][-+]?$`)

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

// hostedLabels are the machines 怎么做 names:「`macos-15`、`macos-26`、托管 macOS
// 27 那个标签（首跑前核名字）、`ubuntu-24.04`、`ubuntu-24.04-arm`、`windows-2025`」.
// The macOS 27 label is matched by its prefix: its exact name is read on
// the real repository before the first run.
var hostedLabels = []string{"macos-15", "macos-26", "macos-27", "ubuntu-24.04", "ubuntu-24.04-arm", "windows-2025"}

func labelPresent(want string, have []string) bool {
	for _, h := range have {
		if h == want || (want == "macos-27" && strings.HasPrefix(h, "macos-27-")) {
			return true
		}
	}
	return false
}

var (
	matrixRef       = regexp.MustCompile(`^\$\{\{\s*matrix\.([A-Za-z0-9_-]+)\s*\}\}$`)
	positiveInt     = regexp.MustCompile(`^[1-9][0-9]*$`)
	mingosTestCall  = regexp.MustCompile(`(^|\s)mingos-test(\s|$)`)
	secretsRef      = regexp.MustCompile(`\bsecrets\b`)
	traceInRun      = regexp.MustCompile(`(^|[\s;&|(])set\s+(-[a-zA-Z]*x|-o\s+xtrace)|(^|[\s;&|(])(bash|sh)\s+-[a-zA-Z]*x|Set-PSDebug\s+-Trace`)
	traceInShell    = regexp.MustCompile(`(^|\s)-[a-zA-Z]*x|xtrace`)
	readsOut        = regexp.MustCompile(`(^|[\s;&|(])(cat|head|tail|less|more|nl|od|xxd|hexdump|strings|tee|base64|type|printenv|Get-Content|gc)(\s|$)|(^|[\s;&|(])env\s*($|[|;&>])`)
	printsLine      = regexp.MustCompile(`(^|[\s;&|(])(echo|printf|Write-Output|Write-Host)(\s|$)`)
	stdoutRedirect  = regexp.MustCompile(`(^|[^0-9&>])>>?[^&>]`)
	singlePipe      = regexp.MustCompile(`(^|[^|])\|([^|]|$)`)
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
		if sub, calls := mingosTestSubcommand(line); calls && sub == "verdict" {
			return line, true
		}
	}
	return "", false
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
	if ro != nil && ro.kind == ySeq {
		var out []string
		for _, it := range ro.items {
			s, ok := it.str()
			if !ok || strings.Contains(s, "${{") {
				return nil, false
			}
			out = append(out, s)
		}
		return out, len(out) > 0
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
	for _, id := range testJobs {
		for _, st := range stepsOf(jobs.get(id)) {
			if _, ok := verdictLine(runOf(st)); !ok {
				continue
			}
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
			if line, ok := verdictLine(run); ok {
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
				call := mingosTestCall.FindStringIndex(line)
				if stdoutRedirect.MatchString(line) || singlePipe.MatchString(line) || strings.Contains(line[:call[0]], "$(") || strings.Contains(line[:call[0]], "`") {
					add("verdict_output_hidden", where)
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
			mac = mac || strings.HasPrefix(l, "macos-")
		}
		if mac && !swVers {
			add("mac_no_version_check", id)
		}
	}
	for _, want := range hostedLabels {
		if !labelPresent(want, labels) {
			add("label_missing", want)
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
		switch {
		case strings.HasSuffix(path, ".run"):
			if traceInRun.MatchString(s) {
				add("set_x", path)
			}
			if mentionsList(s) {
				if readsOut.MatchString(s) {
					add("prints_word_list", path)
				}
				for _, line := range strings.Split(s, "\n") {
					if printsLine.MatchString(line) && mentionsList(line) && !stdoutRedirect.MatchString(line) {
						add("prints_word_list", path)
					}
				}
			}
		case strings.HasSuffix(path, ".shell"):
			if traceInShell.MatchString(s) {
				add("set_x", path)
			}
		}
	}, func(path, k string) {
		if secretsRef.MatchString(k) {
			add("secret_outside_verdict_env", path+"."+k)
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
	// 测什么「矩阵含上面六个标签」.
	{"the matrix holds the six hosted labels", []string{"label_missing", "runs_on_unreadable"}},
	// 测什么「每个作业有 `timeout-minutes`」.
	{"every job has a time limit", []string{"no_timeout"}},
	// 测什么「每个测试作业跑的是 `verdict` 不是 `run`」; 怎么做「不用 `run --full`（缺词表时退 0、等于放
	// 行）」; and 他要什么「条数以首跑汇总里各台的选中数与平台排除数为准」— the verdict's summary
	// must reach the log (留痕).
	{"every test job runs verdict, never run, and its summary reaches the log",
		[]string{"no_test_jobs", "no_verdict", "runs_not_verdict", "verdict_output_hidden"}},
	// 他要什么「任何一个系统红、超时或被跳过，合不进」; 怎么做「不用 `if:` 跳过（被跳过的作业报成功，等于放
	// 行）」.
	{"no test job or verdict step can be skipped or let a red pass",
		[]string{"test_job_has_if", "verdict_step_has_if", "continue_on_error"}},
	// 测什么「`gate` 的 `needs` 盖住全部矩阵作业且带 `if: always()` 与逐个核 success」.
	{"gate needs every test job, always runs and checks each result is success",
		[]string{"gate_missing", "gate_twice", "gate_needs_missing", "gate_not_always", "gate_no_result_check", "gate_no_success"}},
	// 测什么「门测试核加密变量只出现在判决那一步的 `env` 里，工作流里没有 `set -x`、没有把词表文件打印出来
	// 的命令」.
	{"the word list comes from a secret only in the verdict step's env, with no set -x and nothing printing it",
		[]string{"secret_outside_verdict_env", "verdict_env_no_secret", "set_x", "prints_word_list"}},
	// 测什么「门测试核工作流里钉的 Go 版本等于 `docs/go-stack.md` 记的实测版本」; 怎么做「装 Go 时关掉
	// 缓存」.
	{"every test job installs the Go the stack record measured, with the cache off",
		[]string{"no_setup_go", "go_version_mismatch", "go_cache_on"}},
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
        os: [macos-15, macos-26, macos-27, ubuntu-24.04, ubuntu-24.04-arm, windows-2025]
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
          [ "${got%%.*}" = "${LABEL#macos-}" ] || { echo "macOS $got on $LABEL"; exit 1; }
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
                -   runner: windows-2025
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
                - macos-27
        timeout-minutes: 45
        steps:
        -   uses: actions/checkout@v5
        -   uses: actions/setup-go@v6
            with: {go-version: 1.27.4, cache: false}
        -   env: {RUNNER: "${{ matrix.runner }}"}
            run: |
                v=$(sw_vers -productVersion)
                test "${v%%.*}" = "${RUNNER#macos-}"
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
		want  string // a code the breach must be reported with
	}{
		{"no merge_group trigger", []edit{{"  merge_group:\n", ""}}, "trigger_missing(merge_group)"},
		{"no pull_request trigger", []edit{{"  pull_request:\n  merge_group:\n", "  merge_group:\n"}}, "trigger_missing(pull_request)"},
		{"paths on pull_request", []edit{{"  pull_request:\n", "  pull_request:\n    paths: ['**.go']\n"}}, "paths_filter(pull_request)"},
		{"paths-ignore on merge_group", []edit{{"  merge_group:\n", "  merge_group:\n    paths-ignore:\n      - docs/**\n"}}, "paths_filter(merge_group)"},
		{"pull_request_target as well", []edit{{"  merge_group:\n", "  merge_group:\n  pull_request_target:\n"}}, "pull_request_target(on)"},
		{"no Windows", []edit{{", windows-2025]", "]"}}, "label_missing(windows-2025)"},
		{"macOS 14 instead of 27", []edit{{"macos-27,", "macos-14,"}}, "label_missing(macos-27)"},
		{"no Linux on arm", []edit{{" ubuntu-24.04-arm,", ""}}, "label_missing(ubuntu-24.04-arm)"},
		{"runs-on names no matrix key", []edit{{"runs-on: ${{ matrix.os }}", "runs-on: ${{ matrix.runner }}"}}, "runs_on_unreadable(test)"},
		{"test job without a time limit", []edit{{"    timeout-minutes: 45\n", ""}}, "no_timeout(test)"},
		{"gate without a time limit", []edit{{"    timeout-minutes: 5\n", ""}}, "no_timeout(gate)"},
		{"a time limit of zero", []edit{{"timeout-minutes: 45", "timeout-minutes: 0"}}, "no_timeout(test)"},
		{"run --full instead of verdict", []edit{{"mingos-test verdict HEAD", "mingos-test run --full"}}, "runs_not_verdict(test.steps[3])"},
		{"a bare mingos-test (run) besides", []edit{{"      - uses: actions/checkout@v5\n", "      - uses: actions/checkout@v5\n      - run: go tool mingos-test\n"}}, "runs_not_verdict(test.steps[1])"},
		{"verdict output thrown away", []edit{{"verdict HEAD\n", "verdict HEAD > /dev/null\n"}}, "verdict_output_hidden(test.steps[3])"},
		{"verdict output cut by a pipe", []edit{{"verdict HEAD\n", "verdict HEAD | tail -n 1\n"}}, "verdict_output_hidden(test.steps[3])"},
		{"verdict output captured", []edit{{"MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool", "out=$(MINGOS_FORBIDDEN_WORDS_FILE=\"$RUNNER_TEMP/words.txt\" go tool"}, {"verdict HEAD\n", "verdict HEAD)\n"}}, "verdict_output_hidden(test.steps[3])"},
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
		{"the list file printed", []edit{{"verdict HEAD\n", "verdict HEAD\n          cat \"$RUNNER_TEMP/words.txt\"\n"}}, "prints_word_list(.jobs.test.steps[3].run)"},
		{"the list echoed", []edit{{"verdict HEAD\n", "verdict HEAD\n          echo \"$WORDS\"\n"}}, "prints_word_list(.jobs.test.steps[3].run)"},
		{"the list teed", []edit{{"printf '%s\\n' \"$WORDS\" > \"$RUNNER_TEMP/words.txt\"", "printf '%s\\n' \"$WORDS\" | tee \"$RUNNER_TEMP/words.txt\""}}, "prints_word_list(.jobs.test.steps[3].run)"},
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
			if got := judgeWorkflow(wf, goVersion); !slices.Contains(got, r.want) {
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
// Oracle: git itself. In a scratch repository holding a copy of the root
// .gitattributes, files of several kinds and places are committed, then
// checked out again with core.autocrlf=true (what Git for Windows sets, so
// what the Windows runner has); each must come back byte for byte. The
// control runs the same without the attributes and must see git convert at
// least one file — else the setup proves nothing.
//
//mingos:tier 2
func TestGitattributesKeepsCheckoutsByteForByteUnderAutocrlf(t *testing.T) {
	attrs, err := os.ReadFile(filepath.Join(repoRoot(t), ".gitattributes"))
	if err != nil {
		t.Fatalf(".gitattributes at the repository root: %v", err)
	}
	files := map[string]string{
		"main.go":                  "package main\n\nfunc main() {}\n",
		"docs/notes.md":            "# notes\n\nline\n",
		".github/workflows/ci.yml": "on:\n  pull_request:\n",
		"install/run":              "#!/bin/sh\necho hi\n",
		"samples/crlf.txt":         "kept\r\nas is\r\n",
	}
	checkout := func(t *testing.T, attributes []byte) map[string][]byte {
		dir := t.TempDir()
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			t.Fatalf("the scratch directory %s already holds a .git", dir)
		}
		git := func(args ...string) {
			t.Helper()
			cmd := exec.Command(toolPath("git", "/usr/bin/git"), args...)
			cmd.Dir = dir
			cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
				"GIT_DIR=" + filepath.Join(dir, ".git"), "GIT_WORK_TREE=" + dir,
				"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid"}
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
			}
		}
		git("init", "-q")
		write := func(p string, data []byte) {
			full := filepath.Join(dir, filepath.FromSlash(p))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if attributes != nil {
			write(".gitattributes", attributes)
		}
		for p, c := range files {
			write(p, []byte(c))
		}
		git("add", "-A")
		git("commit", "-q", "-m", "x")
		git("config", "core.autocrlf", "true")
		for p := range files {
			if err := os.Remove(filepath.Join(dir, filepath.FromSlash(p))); err != nil {
				t.Fatal(err)
			}
		}
		git("checkout", "--", ".")
		got := map[string][]byte{}
		for p := range files {
			data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
			if err != nil {
				t.Fatalf("after checkout: %v", err)
			}
			got[p] = data
		}
		return got
	}

	converted := 0
	for p, data := range checkout(t, nil) {
		if !bytes.Equal(data, []byte(files[p])) {
			converted++
		}
	}
	if converted == 0 {
		t.Fatalf("control: without .gitattributes, core.autocrlf=true changed no file on checkout; the setup cannot tell a conversion")
	}
	for p, data := range checkout(t, attrs) {
		if !bytes.Equal(data, []byte(files[p])) {
			t.Errorf("with the root .gitattributes, %s came back as %q from a commit of %q; every file must check out byte for byte", p, data, files[p])
		}
	}
}
