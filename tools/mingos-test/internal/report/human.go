package report

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/tools/mingos-test/internal/command"
	"github.com/mingosx/mingos/tools/mingos-test/internal/run"
)

// Human renders for a person: the result on stdout, what happens on the
// way and error explanations on stderr. Only ✓ and ✗ are coloured, and
// only when Color is set.
type Human struct {
	Out, Err io.Writer
	Color    bool // stdout draws colour and NO_COLOR is not set and TERM is not dumb
	Redraw   bool // stderr is a terminal: the progress counter is redrawn in place

	total, done int
	seed        int64
}

const (
	verbWidth = 12 // column of the text after an in-progress verb
	listLimit = 20 // non-passing tests listed before "… and N more"
	outLines  = 8  // lines of a failing test's output shown under it
)

func (h *Human) mark(ok bool) string {
	switch {
	case ok && h.Color:
		return "\x1b[32m✓\x1b[0m"
	case ok:
		return "✓"
	case h.Color:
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

func (h *Human) Help(d command.HelpDoc) { fmt.Fprint(h.Out, d.Text()) }

func (h *Human) Version(v string) { fmt.Fprintf(h.Out, "%s %s\n", command.Name, v) }

func (h *Human) Start(s Start) error {
	h.total, h.seed = s.Selected, s.Seed
	step(h.Err, "运行", fmt.Sprintf("%d 条测试 · %s · 种子 %d · 并行 %d", s.Selected, scopeText(s.Scope), s.Seed, s.Parallelism))
	return nil
}

func (h *Human) Progress(Progress) error {
	h.done++
	if h.Redraw {
		fmt.Fprintf(h.Err, "\r  %s%s%d/%d", "跑完", strings.Repeat(" ", verbWidth-width("跑完")), h.done, h.total)
	}
	return nil
}

func (h *Human) Summary(s Summary) {
	if h.Redraw && h.done > 0 {
		fmt.Fprintln(h.Err)
	}
	ok := s.Counts.Selected > 0 && s.Counts.Passed == s.Counts.Selected
	if !ok {
		h.block(s)
	}
	fmt.Fprintf(h.Out, "范围        %s%s\n", scopeText(s.Scope), asides(s))
	listed, shown := 0, ""
	for _, o := range s.Outcomes {
		if o.Outcome == run.Pass {
			continue
		}
		if listed == listLimit {
			fmt.Fprintf(h.Out, "  …… 还有 %d 条没通过的没列出（机读输出里有全部）\n", s.Counts.Failed+s.Counts.Unprocessed-listed)
			break
		}
		listed++
		fmt.Fprintf(h.Out, "%s %s  %s  %s\n", h.mark(false), o.Package, o.Test, reasonText(o.Reason))
		if o.Output == shown {
			continue // the same package output, already shown under the previous test
		}
		shown = o.Output
		for _, l := range lastLines(o.Output, outLines) {
			fmt.Fprintf(h.Out, "      %s\n", l)
		}
	}
	took := (time.Duration(s.DurationMS) * time.Millisecond).Round(100 * time.Millisecond)
	switch {
	case ok:
		fmt.Fprintf(h.Out, "%s %d 条全部通过（用时 %v）\n", h.mark(true), s.Counts.Selected, took)
	case s.Counts.Selected == 0:
		fmt.Fprintf(h.Out, "%s 没有选中任何测试（用时 %v）\n", h.mark(false), took)
	default:
		fmt.Fprintf(h.Out, "%s 失败 %d 条，没处理完 %d 条，通过 %d 条（共 %d 条，用时 %v）\n", h.mark(false),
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
	fmt.Fprintf(h.Err, "      %s --seed %d\n", command.Invocation, s.Seed)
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

func (h *Human) Error(e *cli.Error) {
	fmt.Fprintf(h.Err, "终止：%s\n", e.Message)
	if e.Hint != "" {
		fmt.Fprintf(h.Err, "提示：%s\n", e.Hint)
	}
	if e.Code != "usage" {
		fmt.Fprintf(h.Err, "%s 没跑成（%s）\n", h.mark(false), e.Code)
	}
}

func scopeText(s run.Scope) string {
	switch {
	case len(s.Named) > 0:
		return "点名 " + strings.Join(s.Named, " ")
	case s.Full:
		return "全部三档（--full）"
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
	if len(parts) == 0 {
		return ""
	}
	return " · " + strings.Join(parts, " · ")
}

var reasons = map[string]string{
	run.ReasonFailed:           "失败",
	run.ReasonTimeout:          "失败：超时，整个包被收掉",
	run.ReasonProcessEnded:     "失败：测试进程中途退出",
	run.ReasonSkipped:          "没处理完：自己跳过了",
	run.ReasonSubtestSkipped:   "没处理完：有子测试跳过了",
	run.ReasonBuildFailed:      "没处理完：所在的包编不过",
	run.ReasonNotStarted:       "没处理完：没开跑",
	run.ReasonNoResult:         "没处理完：开跑了但没有结果",
	run.ReasonStopped:          "没处理完：运行被停下",
	run.ReasonPlatformExcluded: "没处理完：只在别的系统上编",
	run.ReasonNotFound:         "没处理完：没有这个名字的测试",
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
