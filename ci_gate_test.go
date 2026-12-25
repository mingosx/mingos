//go:build unix

package mingos

// What the gate job of ci.yml answers, judged by running its steps with the
// real bash the way the hosted machine does, not by reading their text
// (intent 2026-12-26「安装链重做」怎么做「`gate` 在合并队列里要求每台都是 `success`、跳过算红；改动申
// 请上 `gate` 只报到并在日志写明这里没测，来自 fork 的直接红」). The gate runs on a Linux
// machine; here its steps run on macOS and Linux.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// gtCase is one run of the workflow as the gate sees it: the context values
// its expressions read, and each test job's result.
type gtCase struct {
	name    string
	context map[string]string // by the expression that reads it; one absent is ""
	results map[string]string // by job id
	green   bool
	says    string // what the log must hold, any letter case; "" for nothing
}

const gtRepo = "mingosx/mingos"

// gtCases are the cases of the intent for the test jobs of a workflow.
func gtCases(testJobs []string) []gtCase {
	all := func(result string) map[string]string {
		m := map[string]string{}
		for _, j := range testJobs {
			m[j] = result
		}
		return m
	}
	change := func(head, fork string) map[string]string {
		return map[string]string{
			"github.event_name": "pull_request", "github.repository": gtRepo,
			"github.event.pull_request.head.repo.full_name": head, "github.event.pull_request.head.repo.fork": fork,
		}
	}
	queue := map[string]string{"github.event_name": "merge_group", "github.repository": gtRepo}
	cases := []gtCase{
		{"the merge queue, every machine a success", queue, all("success"), true, ""},
		{"a change request of this repository", change(gtRepo, "false"), all("skipped"), true, "not tested"},
		{"a change request from a fork", change("someone/mingos", "true"), all("skipped"), false, ""},
		{"a change request whose head repository is gone", change("", ""), all("skipped"), false, ""},
	}
	for _, j := range testJobs {
		for _, r := range []string{"failure", "cancelled", "skipped", ""} {
			results := all("success")
			results[j] = r
			cases = append(cases, gtCase{fmt.Sprintf("the merge queue, %s %q", j, r), queue, results, false, ""})
		}
	}
	return cases
}

var (
	gtExpr     = regexp.MustCompile(`\$\{\{(.*?)\}\}`)
	gtJoin     = regexp.MustCompile(`^join\(\s*needs\.\*\.result\s*(?:,\s*'([^']*)'\s*)?\)$`)
	gtResult   = regexp.MustCompile(`^needs\.([A-Za-z0-9_-]+)\.result$`)
	gtLiteral  = regexp.MustCompile(`^'([^']*)'$`)
	gtCompared = regexp.MustCompile(`^(.+?)\s*(==|!=)\s*(.+)$`)
	gtContexts = []string{"github.event_name", "github.repository",
		"github.event.pull_request.head.repo.full_name", gtFork}
)

// gtFork is the one context value here that is a boolean, not a string.
const gtFork = "github.event.pull_request.head.repo.fork"

// gtEval is the value GitHub gives expression e in case c. It knows the
// expressions a gate needs; any other is an error naming it, never a guess.
func gtEval(e string, c gtCase, testJobs []string) (string, error) {
	e = strings.TrimSpace(e)
	if m := gtLiteral.FindStringSubmatch(e); m != nil {
		return m[1], nil
	}
	if slices.Contains(gtContexts, e) {
		return c.context[e], nil
	}
	if m := gtJoin.FindStringSubmatch(e); m != nil {
		sep := m[1]
		if !strings.Contains(e, "'") {
			sep = ","
		}
		var rs []string
		for _, j := range testJobs {
			rs = append(rs, c.results[j])
		}
		return strings.Join(rs, sep), nil
	}
	if m := gtResult.FindStringSubmatch(e); m != nil && slices.Contains(testJobs, m[1]) {
		return c.results[m[1]], nil
	}
	if m := gtCompared.FindStringSubmatch(e); m != nil {
		// GitHub compares a boolean with a string as numbers: fork is never
		// equal to 'true' nor to 'false'. A gate is not to rest on that.
		if slices.Contains([]string{strings.TrimSpace(m[1]), strings.TrimSpace(m[3])}, gtFork) {
			return "", fmt.Errorf("${{ %s }} compares the boolean %s; pass its value to the script, or compare head.repo.full_name with github.repository", e, gtFork)
		}
		l, err := gtEval(m[1], c, testJobs)
		if err != nil {
			return "", err
		}
		r, err := gtEval(m[3], c, testJobs)
		if err != nil {
			return "", err
		}
		return fmt.Sprint(strings.EqualFold(l, r) == (m[2] == "==")), nil // GitHub compares strings ignoring case
	}
	return "", fmt.Errorf("the expression ${{ %s }} is none this test knows the value of (it knows %q, join(needs.*.result, …), needs.<job>.result, a literal, == and !=)", e, gtContexts)
}

// gtGateProblems runs the gate job of wf in every case and lists where it
// answers otherwise than the intent says.
func gtGateProblems(t *testing.T, wf *yNode) []string {
	t.Helper()
	jobs := wf.get("jobs")
	if jobs == nil || jobs.kind != yMap {
		return []string{"no jobs"}
	}
	var gate *yNode
	var testJobs []string
	for i, id := range jobs.keys {
		if checkName(id, jobs.vals[i]) == gateCheckName {
			gate = jobs.vals[i]
		} else {
			testJobs = append(testJobs, id)
		}
	}
	if gate == nil || len(stepsOf(gate)) == 0 {
		return []string{"no gate job with steps"}
	}
	var p []string
	for _, c := range gtCases(testJobs) {
		code, log, err := gtRunSteps(t, wf, gate, c, testJobs)
		switch {
		case err != nil:
			return append(p, err.Error())
		case (code == 0) != c.green:
			p = append(p, fmt.Sprintf("%s: the gate exits %d, want green %v; its log: %q", c.name, code, c.green, log))
		case !strings.Contains(strings.ToLower(log), c.says):
			p = append(p, fmt.Sprintf("%s: the gate's log does not say %q: %q", c.name, c.says, log))
		}
	}
	return p
}

// gtRunSteps runs the gate's steps one after another in case c, each script
// with its expressions filled in and the environment of the workflow, the
// job and the step, until one fails; it returns that exit code and what
// they printed.
func gtRunSteps(t *testing.T, wf, gate *yNode, c gtCase, testJobs []string) (int, string, error) {
	t.Helper()
	fill := func(s string) (string, error) {
		var bad error
		out := gtExpr.ReplaceAllStringFunc(s, func(m string) string {
			v, err := gtEval(gtExpr.FindStringSubmatch(m)[1], c, testJobs)
			if err != nil {
				bad = err
			}
			return v
		})
		return out, bad
	}
	dir := t.TempDir()
	log := ""
	for i, st := range stepsOf(gate) {
		script, ok := st.get("run").str()
		if !ok {
			return 0, "", fmt.Errorf("gate steps[%d] is no script; what it answers cannot be run here", i)
		}
		// GitHub's default shell on Linux, and what `shell: bash` stands for.
		args := []string{"-e"}
		sh, given := st.get("shell").str()
		if !given {
			sh = defaultShell(wf, gate)
		}
		switch sh {
		case "":
		case "bash":
			args = []string{"--noprofile", "--norc", "-eo", "pipefail"}
		default:
			return 0, "", fmt.Errorf("gate steps[%d] runs in the shell %q, not bash", i, sh)
		}
		env := []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "RUNNER_TEMP=" + dir, "GITHUB_STEP_SUMMARY=" + filepath.Join(dir, "summary"),
			"GITHUB_EVENT_NAME=" + c.context["github.event_name"], "GITHUB_REPOSITORY=" + c.context["github.repository"]}
		for _, n := range []*yNode{wf.get("env"), gate.get("env"), st.get("env")} {
			if n == nil || n.kind != yMap {
				continue
			}
			for j, k := range n.keys {
				raw, _ := n.vals[j].str()
				v, err := fill(raw)
				if err != nil {
					return 0, "", fmt.Errorf("gate steps[%d], env %s: %w", i, k, err)
				}
				env = append(env, k+"="+v)
			}
		}
		script, err := fill(script)
		if err != nil {
			return 0, "", fmt.Errorf("gate steps[%d], run: %w", i, err)
		}
		file := filepath.Join(dir, fmt.Sprintf("step%d.sh", i))
		if err := os.WriteFile(file, []byte(script), 0o644); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		cmd := exec.CommandContext(ctx, toolPath("bash", "/bin/bash"), append(args, file)...)
		cmd.Dir, cmd.Env = dir, env
		out, err := cmd.CombinedOutput()
		cancel()
		log += string(out)
		if ctx.Err() == context.DeadlineExceeded {
			return 0, "", fmt.Errorf("gate steps[%d] did not end within 20 s", i)
		}
		if cmd.ProcessState == nil {
			t.Fatalf("bash cannot be started: %v", err)
		}
		if code := cmd.ProcessState.ExitCode(); code != 0 {
			return code, log, nil
		}
	}
	return 0, log, nil
}

// Intent 2026-12-26「安装链重做」他要什么「全量六台只在合并队列里跑，全绿才进主干这条不松」「改动申请上的绿
// 灯写明没测，外人（fork）来的一律不给绿」; 怎么做 as above.
// Oracle: the exit code and the log of the gate's own steps, run by bash
// in each case the intent names: in the merge queue green only when every
// test job is a success — a failure, a cancelled, a skipped or a missing
// result of any one is red; on a change request of this repository green,
// saying it was not tested; from a fork, or from a head repository since
// deleted (every value of it is then empty), red. Controls through the same
// judge: the two good workflows of ci_test.go pass; each gate broken in one
// way is reported. Then the real ci.yml.
//
//mingos:tier 2
func TestTheGateIsGreenOnlyForAWholeQueueRunAndSaysAChangeRequestWasNotTested(t *testing.T) {
	read := func(t *testing.T, src string) *yNode {
		t.Helper()
		wf, err := readYAML(src)
		if err != nil {
			t.Fatalf("readYAML: %v", err)
		}
		return wf
	}
	for name, src := range map[string]string{"goodWorkflow": goodWorkflow, "reorderedWorkflow": reorderedWorkflow} {
		if p := gtGateProblems(t, read(t, src)); len(p) != 0 {
			t.Fatalf("the judge refuses %s: %q", name, p)
		}
	}
	for _, r := range []struct{ name, src, old, new string }{
		{"only a failure is red", goodWorkflow, `}}" = success ]`, `}}" != failure ]`},
		{"a skipped machine passes", goodWorkflow, `          [ "${{ needs.test.result }}" = success ]`, `          [ "${{ needs.test.result }}" = success ] || [ "${{ needs.test.result }}" = skipped ]`},
		{"the results are not read", goodWorkflow, `"${{ needs.test.result }}"`, `success`},
		{"one job's result of two is not read", reorderedWorkflow, ` "${{ needs.other.result }}"`, ``},
		{"a fork is green", goodWorkflow, "            [ \"$HEAD_REPO\" = \"$REPO\" ] || exit 1\n", ""},
		{"a deleted head repository is green", goodWorkflow, `[ "$HEAD_REPO" = "$REPO" ]`, `[ -z "$HEAD_REPO" ] || [ "$HEAD_REPO" = "$REPO" ]`},
		{"a change request is green without a word", goodWorkflow, `echo "not tested here: the merge queue runs the six machines"`, `echo ok`},
		{"a change request is red", goodWorkflow, "            exit 0\n", "            exit 1\n"},
		{"a boolean is compared with a string, which GitHub never finds equal", strings.Replace(goodWorkflow, `[ "$HEAD_REPO" = "$REPO" ]`, `[ "$HEAD_REPO" = true ]`, 1),
			`${{ github.event.pull_request.head.repo.full_name }}`, `${{ github.event.pull_request.head.repo.fork == 'false' }}`},
		{"an expression nobody here knows", goodWorkflow, `${{ github.repository }}`, `${{ vars.REPO }}`},
	} {
		if !strings.Contains(r.src, r.old) {
			t.Fatalf("%s: the breach does not apply: %q is not in the sample", r.name, r.old)
		}
		if p := gtGateProblems(t, read(t, strings.Replace(r.src, r.old, r.new, 1))); len(p) == 0 {
			t.Errorf("the judge accepts a gate where %s", r.name)
		}
	}
	data, err := os.ReadFile(ciWorkflowPath(t))
	if err != nil {
		t.Fatalf("the workflow .github/workflows/ci.yml: %v", err)
	}
	for _, p := range gtGateProblems(t, read(t, string(data))) {
		t.Errorf(".github/workflows/ci.yml: %s", p)
	}
}
