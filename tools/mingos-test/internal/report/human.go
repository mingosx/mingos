package report

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-test/internal/command"
	"github.com/mingosx/mingos/tools/mingos-test/internal/run"
)

// Human renders for a person: the result on stdout, what happens on the
// way and error explanations on stderr. Only ✓ and ✗ are coloured, and
// only on a stream whose colour switch is on.
type Human struct {
	Out, Err io.Writer
	ColorOut bool // colour on stdout: it draws colour, NO_COLOR is not set, TERM is not dumb
	ColorErr bool // the same for stderr
	Redraw   bool // stderr is a terminal: the progress counter is redrawn in place

	total, done int
	seed        int64
}

const (
	verbWidth = 12 // column of the text after an in-progress verb
	listLimit = 20 // non-passing tests listed before "… and N more"
	outLines  = 8  // lines of a failing test's output shown under it
)

// mark is ✓ or ✗, coloured when the stream it goes to takes colour.
func mark(ok, color bool) string {
	switch {
	case ok && color:
		return "\x1b[32m✓\x1b[0m"
	case ok:
		return "✓"
	case color:
		return "\x1b[31m✗\x1b[0m"
	}
	return "✗"
}

func step(w io.Writer, verb, text string) {
	fmt.Fprintf(w, "  %s%s%s\n", verb, strings.Repeat(" ", max(1, verbWidth-width(verb))), text)
}

// width counts display columns: CJK characters take two.
func width(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x1100 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func (h *Human) Help(d command.HelpDoc) error {
	_, err := fmt.Fprint(h.Out, d.Text())
	return err
}

func (h *Human) Version(v string) error {
	_, err := fmt.Fprintf(h.Out, "%s %s\n", command.Name, v)
	return err
}

func (h *Human) Start(s Start) error {
	h.total, h.seed = s.Selected, s.Seed
	if s.SeedSource == SeedFromRecord {
		step(h.Err, "认账", fmt.Sprintf("%d 条测试的记录 · %s · 这次一条不跑", s.Selected, scopeText(s.Scope)))
		return nil
	}
	step(h.Err, "运行", fmt.Sprintf("%d 条测试 · %s · 种子 %d · 并行 %d", s.Selected, scopeText(s.Scope), s.Seed, s.Parallelism))
	return nil
}

// Progress counts tests as they end, so the counter moves while a package
// is still running.
func (h *Human) Progress(p Progress) error {
	if p.Stage != run.StageTestEnded {
		return nil
	}
	h.done++
	if h.Redraw {
		fmt.Fprintf(h.Err, "\r  %s%s%d/%d", "跑完", strings.Repeat(" ", verbWidth-width("跑完")), h.done, h.total)
	}
	return nil
}

func (h *Human) Summary(s Summary) error {
	out := &stickyWriter{w: h.Out}
	h.summary(s, out)
	return out.err
}

func (h *Human) summary(s Summary, out io.Writer) {
	if h.Redraw && h.done > 0 {
		fmt.Fprintln(h.Err)
	}
	ok := s.Counts.Selected > 0 && s.Counts.Passed == s.Counts.Selected
	if !ok {
		h.block(s)
	}
	fmt.Fprintf(out, "范围        %s%s\n", scopeText(s.Scope), asides(s))
	if s.Verdict != nil {
		fmt.Fprintf(out, "判决        %s\n", verdictText(*s.Verdict))
	}
	if s.RunRecord != nil {
		fmt.Fprintf(out, "记账        %s\n", runRecordText(*s.RunRecord))
	}
	listed, shown := 0, ""
	for _, o := range s.Outcomes {
		if o.Outcome == run.Pass {
			continue
		}
		if listed == listLimit {
			fmt.Fprintf(out, "  …… 还有 %d 条没通过的没列出（机读输出里有全部）\n", s.Counts.Failed+s.Counts.Unprocessed-listed)
			break
		}
		listed++
		name := o.Test
		if name == "" {
			name = o.File // a test file that does not parse: its tests have no names
		}
		fmt.Fprintf(out, "%s %s  %s  %s\n", mark(false, h.ColorOut), o.Package, name, reasonText(o.Reason))
		if o.Output == shown {
			continue // the same package output, already shown under the previous test
		}
		shown = o.Output
		for _, l := range lastLines(o.Output, outLines) {
			fmt.Fprintf(out, "      %s\n", l)
		}
	}
	took := (time.Duration(s.DurationMS) * time.Millisecond).Round(100 * time.Millisecond)
	switch {
	case ok && s.SeedSource == SeedFromRecord:
		fmt.Fprintf(out, "%s %d 条全部通过——是记录里那一趟的结果，这次一条没跑（用时 %v）\n", mark(true, h.ColorOut), s.Counts.Selected, took)
	case ok:
		fmt.Fprintf(out, "%s %d 条全部通过（用时 %v）\n", mark(true, h.ColorOut), s.Counts.Selected, took)
	case s.Counts.Selected == 0:
		fmt.Fprintf(out, "%s 没有选中任何测试（用时 %v）\n", mark(false, h.ColorOut), took)
	default:
		fmt.Fprintf(out, "%s 失败 %d 条，没处理完 %d 条，通过 %d 条（共 %d 条，用时 %v）\n", mark(false, h.ColorOut),
			s.Counts.Failed, s.Counts.Unprocessed, s.Counts.Passed, s.Counts.Selected, took)
	}
}

// block is the piece a person copies back when asking for help, plus the
// command that replays the same order.
func (h *Human) block(s Summary) {
	fmt.Fprintln(h.Err)
	if s.Stopped {
		fmt.Fprintln(h.Err, "警告：运行中途被停下，没跑完的记为没处理完")
	}
	fmt.Fprintln(h.Err, "提示：按同一顺序重跑，用下面这一行")
	fmt.Fprintf(h.Err, "      %s\n", command.Rerun(replayArgs(s)))
	commit := "取不到"
	if s.Commit != nil {
		commit = *s.Commit
	}
	fmt.Fprintf(h.Err, "\n    版本  %s    种子  %d    并行  %d\n    提交  %s\n", s.Version, s.Seed, s.Parallelism, commit)
	if s.RunnerOutput != "" {
		for _, l := range lastLines(s.RunnerOutput, outLines) {
			fmt.Fprintf(h.Err, "    读到  %s\n", l)
		}
	}
	fmt.Fprintln(h.Err)
}

func (h *Human) Error(e *cli.Error) error {
	_, err := fmt.Fprintf(h.Err, "终止：%s\n", e.Message)
	if e.Hint != "" {
		fmt.Fprintf(h.Err, "提示：%s\n", e.Hint)
	}
	if e.Code != "usage" {
		fmt.Fprintf(h.Err, "%s 没跑成（%s）\n", mark(false, h.ColorErr), e.Code)
	}
	return err
}

// stickyWriter keeps the first write error, so a rendering of many lines
// reports whether all of it got out.
type stickyWriter struct {
	w   io.Writer
	err error
}

func (s *stickyWriter) Write(p []byte) (int, error) {
	if s.err != nil {
		return 0, s.err
	}
	n, err := s.w.Write(p)
	s.err = err
	return n, err
}

// verdictText says which commit was judged and what became of its record.
func verdictText(v Verdict) string {
	text := "提交 " + v.Commit
	switch {
	case v.Reused:
		text += " · 认了 " + v.RecordWritten + " 写下的通过记录，没跑测试"
	case v.Recorded:
		text += fmt.Sprintf(" · 真跑第 %d 趟 · 已落通过记录", v.Attempt)
	default:
		text += fmt.Sprintf(" · 真跑第 %d 趟 · 没落记录", v.Attempt)
	}
	if why, ok := rerunReasons[v.RerunReason]; ok {
		text += " · " + why
	}
	if v.RecordError != "" {
		text += " · 记录写不进：" + v.RecordError
	}
	return text + " · 记录目录 " + v.Records.Path + "（取自 " + v.Records.Source + "）"
}

// runRecordText says what a plain run did with its run record.
func runRecordText(r RunRecord) string {
	var text string
	switch {
	case r.Reused:
		text = "认了 " + r.RecordWritten + " 写下的记录（那一趟 " + r.RunID + "），没跑测试"
	case r.Recorded:
		text = "已落记录（" + r.RecordWritten + "）"
	case r.NotRecorded != nil:
		text = "没认也没记（" + r.NotRecorded.Code + "）：" + r.NotRecorded.Message
	}
	if why, ok := rerunReasons[r.RerunReason]; ok {
		text += " · " + why
	}
	if r.Records != nil {
		text += " · 记录目录 " + r.Records.Path + "（取自 " + r.Records.Source + "）"
	}
	return text
}

var rerunReasons = map[string]string{
	"expired": "旧记录过了 7 天",
	"broken":  "旧记录坏了，已丢弃",
	"too_new": "旧记录是更新的格式写的，原样留着",
}

// replayArgs are the arguments that run this run again in the same order:
// its seed, its scope and its time limit.
func replayArgs(s Summary) []string {
	args := []string{"--seed", strconv.FormatInt(s.Seed, 10)}
	if s.Verdict != nil {
		args = append([]string{command.CommandVerdict}, args...)
	}
	if s.Scope.Full && s.Verdict == nil {
		args = append(args, "--full")
	}
	if s.Timeout.Source == "--timeout" {
		args = append(args, "--timeout", s.Timeout.Package)
	}
	if len(s.Scope.Named) > 0 {
		args = append(append(args, "--"), s.Scope.Named...)
	}
	if s.Verdict != nil {
		args = append(args, "--", s.Verdict.Commit)
	}
	return args
}

func scopeText(s run.Scope) string {
	switch {
	case len(s.Named) > 0:
		return "点名 " + strings.Join(s.Named, " ")
	case s.Full:
		return "全部三档"
	}
	return "一、二档（默认）"
}

func asides(s Summary) string {
	var parts []string
	if n := len(s.OutOfScope); n > 0 {
		parts = append(parts, fmt.Sprintf("范围外 %d 条", n))
	}
	if n := len(s.PlatformExcluded); n > 0 {
		parts = append(parts, fmt.Sprintf("只在别的系统上编 %d 条", n))
	}
	if n := len(s.SwitchedOff); n > 0 {
		parts = append(parts, fmt.Sprintf("开关关着 %d 条", n))
	}
	if len(parts) == 0 {
		return ""
	}
	return " · " + strings.Join(parts, " · ")
}

var reasons = map[string]string{
	run.ReasonFailed:           "失败",
	run.ReasonTimeout:          "失败：超时，整个包被收掉",
	run.ReasonProcessEnded:     "失败：测试进程中途退出",
	run.ReasonPackageFailed:    "失败：测试本身过了，所在的测试进程随后失败（多半是 TestMain 收尾）",
	run.ReasonSkipped:          "没处理完：自己跳过了",
	run.ReasonSubtestSkipped:   "没处理完：有子测试跳过了",
	run.ReasonBuildFailed:      "没处理完：所在的包编不过",
	run.ReasonUnparsable:       "没处理完：测试文件有语法错误，所在的包编不过",
	run.ReasonNotStarted:       "没处理完：没开跑",
	run.ReasonNoResult:         "没处理完：开跑了但没有结果",
	run.ReasonStopped:          "没处理完：运行被停下",
	run.ReasonPlatformExcluded: "没处理完：只在别的系统上编",
	run.ReasonNotFound:         "没处理完：没有这个名字的测试",
	run.ReasonSwitchedOff:      "没处理完：点了名，但它的开关关着（变量没给）",
}

func reasonText(r string) string {
	if t, ok := reasons[r]; ok {
		return t
	}
	return r
}

func lastLines(s string, n int) []string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}
