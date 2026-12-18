package mingos

// The gate's checks on the release workflow, .github/workflows/release.yml
// (intent 2026-12-18「发 v0.1.0：托管机器编草稿、三系统装过，他在会话里说「发」才公开」).
//
// 测什么「门测试：`.github/workflows/` 下多一个文件 → 红；`release.yml` 的每条判据各有一个
// 改坏的样本能让它红」; 怎么做「门测试：`.github/workflows/` 下只许 `ci.yml` 与 `release.yml` 两个
// 文件；`release.yml` 只认手动触发、顶层权限为空、写权限只在点名的那两个作业、secret 只在编的那
// 一步、每个外部 action 钉 40 位提交号、每个作业有时限、守门被其余作业依赖、没有叫 `gate` 的作业、
// 两个阶段同一并发组且不取消、不出现自动生成说明；每条判据先拿改坏的样本证明它会红」.
//
// The workflow is read with the reader of ci_test.go (readYAML: by keys, not
// indentation or line order; forms it does not take are refused, never
// read some other way) and judged by one function, rwJudgeReleaseWorkflow,
// that the real file and every sample go through (test standard 1.6「变异
// 对照调用正例用的同一个判定函数」). Whether the jobs really guard, build,
// prove, draft, install and publish is read on the real repository at the
// first run, which is production (测什么「首次运行即生产」); this gate only
// keeps a later edit from dropping one of the promises above.
//
// The shapes the Go side relies on — the inputs, the run's title, the
// artifact that hands the draft's id over — are those of the tester's
// contract for this intent (怎么做「输入 `stage`（`draft` 或 `publish`）与 `commit`…
// `publish` 另带 `sums`…与 `draft_id`」「运行标题写成阶段加提交号，守门按标题与运行记录认
// 趟次」「一个汇总作业只在四台都 success 时绿，交出草稿号」「作业之间传文件用运行内部的产物、
// 保留 1 天」).

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// rwCriteria ties every code of the judge to the criterion it keeps and
// the sentence of the intent it comes from.
//
// What the gate promises, and what it does not (review r2: the same rule
// reported a second time — the gate was judging shell meaning by its text;
// 指南.意图编写「三问」③: back to the structure). The gate judges the
// workflow's structure: triggers, permissions, needs, the conditions jobs
// and steps run on, and the four key steps (the ones running go tool
// mingos-release guard, build, draft and publish-draft), which are held to a
// whitelist — one line, the command first, no shell control operator, the
// runner's default shell — so the step fails whenever the command fails.
// Known limits, not judged here:
//   - what the scripts of the other steps mean: a smoke step written
//     `… || true`, or a pipe that swallows a failure, passes the gate. The
//     smoke and install jobs may not skip or excuse a step (no if, no
//     continue-on-error), but their shell is theirs; that is left to code
//     review and to the main session, which reads the four machines' logs
//     before it shows him the files (怎么做「④四台全过，主会话读日志…摆给他」).
//   - the environment a key step's shell starts with (BASH_ENV, SHELLOPTS
//     set at the job or the workflow), and a reusable workflow or a
//     composite action standing in for a job's steps: deliberate, not what
//     a later edit drops by slip.
//   - whether the guard's command really checks what it says: that is the
//     Go command's, tested on the stand-in gh (tools/mingos-release).
var rwCriteria = []struct {
	g, code, rule string
}{
	// 怎么做「只能手动触发」; 门测试「只认手动触发」.
	{"G2", "only_dispatch", "the workflow is started by hand only: workflow_dispatch and no other trigger"},
	// 怎么做「输入 `stage`（`draft` 或 `publish`）与 `commit`（40 位提交号），`publish` 另带 `sums`…与 `draft_id`」.
	{"G3", "inputs", "the inputs are exactly stage (a choice of draft and publish), commit, sums and draft_id"},
	// 怎么做「运行标题写成阶段加提交号，守门按标题与运行记录认趟次」.
	{"G4", "run_name", "the run's title is the stage and the commit"},
	// 门测试「顶层权限为空」.
	{"G5", "top_permissions", "the workflow's own permissions are empty"},
	// 门测试「写权限只在点名的那两个作业」; 怎么做「守门作业（作业级只给 `checks: read`、`actions:
	// read`）」「一个作业出来源证明（`actions/attest`，只这一个作业有 `id-token`、`attestations` 写权限）」
	// 「一个作业用 Go 子命令建草稿（只这一个作业有 `contents: write`）」. Named by job (review
	// r1 H5) and one per stage (review r2 L1): the job that drafts and the job
	// that publishes, each alone in its stage.
	{"G6", "write_jobs", "exactly one job runs mingos-release draft and exactly one runs publish-draft (never the same job: G19 keeps the publishing job to that one command), and only these two hold contents: write; id-token and attestations write only by jobs using actions/attest, at least one; no other job writes anything; the guard holds exactly checks: read and actions: read"},
	// 门测试「secret 只在编的那一步」; 怎么做「扫词表（词表 secret 只进这一步）」.
	{"G7", "secret_place", "the word list's secret is named once, in the env of the step that runs mingos-release build"},
	// 门测试「每个外部 action 钉 40 位提交号」.
	{"G8", "unpinned_action", "every action used is pinned to a 40-hex commit"},
	// 门测试「每个作业有时限」.
	{"G9", "no_timeout", "every job has a time limit"},
	// 门测试「守门被其余作业依赖」; 测什么「守门红，下游全部不跑，草稿数 0」.
	{"G10", "guard_bypassed", "exactly one job runs mingos-release guard, and every other job has it among the jobs it needs, directly or through others"},
	// What makes needs binding (review r1 H3, H4): a job whose if holds no
	// status function gets GitHub's implicit success(), so it runs only when
	// every job it needs succeeded. Any status function, in any letter case
	// (review r2 M1: the runner's expression parser ignores the case of a
	// function's name) — success() || …, Always() && …, !cancelled() &&
	// needs.x.result == 'success' — is refused, the last though equivalent
	// when written right: the gate keeps one shape it can judge (deliberately
	// stricter; review r1 L5).
	{"G10s", "status_function", "no job's if holds a status function (success, always, failure, cancelled, in any letter case), so a job runs only when every job it needs succeeded"},
	// 测什么「守门红，下游全部不跑」: a guard job that is green because its check was
	// skipped, or allowed to fail, guards nothing (review r1 B7); the same for
	// the build that scans, the draft and the publishing call.
	{"G10k", "step_skippable", "the steps running mingos-release guard, build, draft and publish-draft carry no if and no continue-on-error, and their jobs no continue-on-error"},
	// The same promise, for the step's own shell (review r2 H1): `| tee`,
	// `|| true`, another shell, a second line, a command substitution — each
	// lets the step pass when the command failed. A whitelist, not a list of
	// the ways around it: the step's run is one line starting with the
	// command (variable assignments before it allowed), with no shell
	// control operator, no ${{ }}, and the runner's default shell (bash -e:
	// no shell: on the step, no defaults.run.shell on its job or the
	// workflow). Every mention of one of the four commands anywhere in a run
	// must be such a step — a comment naming it counts as a breach, not as
	// the step.
	{"G10w", "key_step_shape", "every step mentioning mingos-release guard, build, draft or publish-draft runs it alone: one line, the command first, no shell control operator or ${{ }}, the default shell"},
	// 门测试「没有叫 `gate` 的作业」(the required check of the main branch is named gate).
	{"G11", "job_named_gate", "no job is named gate"},
	// 门测试「两个阶段同一并发组且不取消」; 测什么「`publish` 跑着时按 `draft`、或两次 `draft` 同时按 →
	// 后到的排队、正在跑的不被取消」. A fixed string (review r2 M2: an expression may
	// change with the run however it is spelled).
	{"G12", "concurrency", "both stages share one concurrency group, a fixed string without ${{ }}, that never cancels the run in progress"},
	// 门测试「不出现自动生成说明」; 怎么做「说明用固定模板」.
	{"G13", "generated_notes", "no automatically generated release notes"},
	// 测什么「四台冒烟任一台红（含 macOS 重跑后仍没领到机器）→ 汇总作业红」; 怎么做「一个汇总作业只在四台
	// 都 success 时绿，交出草稿号」. A step skipped by a condition of its own is a
	// step that may not run and let the job pass (review r2 H2).
	{"G14", "summary_not_strict", "exactly one job hands the draft's id over; it needs, directly or through others, the job running mingos-release draft and jobs on the four smoke machines, and none of the jobs it needs may be allowed to fail, nor any of their steps skipped by a condition of its own or allowed to fail"},
	// 测什么「运行内部传的文件保留 1 天」.
	{"G15", "retention", "every artifact of the run is kept one day"},
	// 测什么「有程序含词表里的词或家目录路径 → 停在出证明、建草稿之前」.
	{"G16", "scan_not_first", "a job runs mingos-release build and one runs mingos-release draft; the proof and the draft need the build, directly or through others"},
	// The proof goes into the public transparency log for good (他要什么「来源证明在
	// 建草稿那一刻就永久写进公开的透明日志、删不掉」); the draft is where a taken tag
	// stops the run (draft refuses tag_taken before any write), so the proof
	// comes after it: a refused run leaves nothing in the log.
	{"G18", "proof_before_draft", "the proof (actions/attest) needs, directly or through others, the job running mingos-release draft"},
	// 怎么做「结局只凭读回定…作为单独的作业输出交出，AI 读发布本身、不看整趟运行的红绿；随后四台照 README
	// 原文从 `releases/latest` 装一遍…这一步红了发布照样已公开」: read as the publishing
	// call being a job of its own — its outcome is that job's, apart from the
	// installs after it; the AI reads the release itself (review r2「拿不准」2:
	// job outputs cannot be read over REST, so none is asked for).
	{"G19", "publish_alone", "the job running mingos-release publish-draft holds no other step than checking out, setting up Go and that one command, and no matrix"},
	// Two stages in one file (review r2「拿不准」3): a job of the publish stage
	// that needs a job of the draft stage never runs; a job of the draft stage
	// without its condition runs in the publish run too — rebuilding,
	// deleting the draft he saw.
	{"G20", "stage_isolation", "every job but the guard runs on exactly one stage condition, inputs.stage == 'draft' or == 'publish', and nothing else; the build, the draft, the proof, the smoke and the summary are of the draft stage, the publishing call and the installs after it of the publish stage; no job needs one of the other stage"},
	// 怎么做「随后四台照 README 原文从 `releases/latest` 装一遍、核来源证明与 `gh release verify`」:
	// the same strictness as G14 for the installs after publishing.
	{"G21", "installed_not_strict", "jobs needing the publishing call run on the four smoke machines, and none of them, nor their steps, is skipped by a condition of its own or allowed to fail"},
	{"-", "workflow_shape", "the workflow is a mapping with jobs"},
}

// rwSmokeLabels are the four smoke machines: 怎么做「四台冒烟（macos-15、ubuntu-24.04、
// ubuntu-24.04-arm、windows-2025）」.
var rwSmokeLabels = []string{"macos-15", "ubuntu-24.04", "ubuntu-24.04-arm", "windows-2025"}

var (
	rwReleaseCmd  = regexp.MustCompile(`mingos-release\s+([A-Za-z0-9_-]+)`)
	rwPinned      = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(/[A-Za-z0-9_./-]+)?@[0-9a-f]{40}$`)
	rwSecretRef   = regexp.MustCompile(`\bsecrets\b`)
	rwSecretPlace = regexp.MustCompile(`^\.jobs\.([^.\[]+)\.steps\[(\d+)\]\.env\.[^.]+$`)
	rwStatusFn    = regexp.MustCompile(`(?i)\b(success|always|failure|cancelled)\s*\(`)
	rwExpr        = regexp.MustCompile(`\$\{\{(.*?)\}\}`)
	// rwKeyLine is a key step's whole run: variable assignments, then the
	// command first, on one line (. never matches a newline, and $ is the
	// end of the text).
	rwKeyLine     = regexp.MustCompile(`^(?:[A-Za-z_][A-Za-z0-9_]*=\S*\s+)*go tool mingos-release (guard|build|draft|publish-draft)(?:\s.*)?$`)
	rwWantRunName = "${{inputs.stage}} ${{inputs.commit}}"
	// rwKeySteps are the tool's commands whose steps must run whenever their
	// job runs, and fail it when they fail.
	rwKeySteps = []string{"guard", "build", "draft", "publish-draft"}
	// rwShellControl is what lets a shell line end well though its command
	// failed, or run another command besides: pipes, lists, background, a
	// command or process substitution, a line continuation, an expression
	// GitHub pastes in before the shell reads the line.
	rwShellControl = []string{"|", "&", ";", "`", "$(", "<(", ">(", "\\", "${{"}
	// rwAttestUses are the actions that make the proof.
	rwAttestUses = []string{"actions/attest@", "actions/attest-build-provenance@"}
	// rwPublishUses are the only actions the publishing job may use.
	rwPublishUses = []string{"actions/checkout@", "actions/setup-go@"}
)

// rwIsUpload is whether an action reference is actions/upload-artifact or
// one of its sub-actions (actions/upload-artifact/merge, …), each of which
// keeps an artifact (review r1 L3).
func rwIsUpload(uses string) bool {
	return strings.HasPrefix(uses, "actions/upload-artifact@") || strings.HasPrefix(uses, "actions/upload-artifact/")
}

// rwStepRuns is whether a step's run invokes one of the tool's commands subs.
func rwStepRuns(step *yNode, subs ...string) bool {
	for _, m := range rwReleaseCmd.FindAllStringSubmatch(runOf(step), -1) {
		if slices.Contains(subs, m[1]) {
			return true
		}
	}
	return false
}

// rwJob is one job of the workflow, in file order.
type rwJob struct {
	id  string
	job *yNode
}

func rwJobsOf(wf *yNode) []rwJob {
	jobs := wf.get("jobs")
	if jobs == nil || jobs.kind != yMap {
		return nil
	}
	var out []rwJob
	for i, k := range jobs.keys {
		out = append(out, rwJob{k, jobs.vals[i]})
	}
	return out
}

// rwRuns is whether a step of job runs `mingos-release <sub>`.
func rwRuns(job *yNode, sub string) bool {
	for _, st := range stepsOf(job) {
		for _, m := range rwReleaseCmd.FindAllStringSubmatch(runOf(st), -1) {
			if m[1] == sub {
				return true
			}
		}
	}
	return false
}

// rwUses is whether a step of job uses an action whose reference starts
// with one of prefixes.
func rwUses(job *yNode, prefixes ...string) bool {
	for _, st := range stepsOf(job) {
		u, _ := st.get("uses").str()
		for _, p := range prefixes {
			if strings.HasPrefix(u, p) {
				return true
			}
		}
	}
	return false
}

func rwNeeds(job *yNode) []string {
	n := job.get("needs")
	if s, ok := n.str(); ok {
		return []string{s}
	}
	var out []string
	if n != nil && n.kind == ySeq {
		for _, it := range n.items {
			if s, ok := it.str(); ok {
				out = append(out, s)
			}
		}
	}
	return out
}

// rwClosure is every job id reached from id through needs, id excluded.
func rwClosure(jobs []rwJob, id string) map[string]bool {
	byID := map[string]*yNode{}
	for _, j := range jobs {
		byID[j.id] = j.job
	}
	seen := map[string]bool{}
	todo := rwNeeds(byID[id])
	for len(todo) > 0 {
		n := todo[0]
		todo = todo[1:]
		if seen[n] || n == id {
			continue
		}
		seen[n] = true
		if j, ok := byID[n]; ok {
			todo = append(todo, rwNeeds(j)...)
		}
	}
	return seen
}

// rwWrites lists the scopes a permissions node grants write on, sorted;
// all is true for write-all.
func rwWrites(p *yNode) (writes []string, all bool) {
	if s, ok := p.str(); ok {
		return nil, s == "write-all"
	}
	if p == nil || p.kind != yMap {
		return nil, false
	}
	for i, k := range p.keys {
		if v, _ := p.vals[i].str(); v == "write" {
			writes = append(writes, k)
		}
	}
	slices.Sort(writes)
	return writes, false
}

func rwIf(job *yNode) string { s, _ := job.get("if").str(); return s }

// rwStageOf is the stage a job's if names, when the if is exactly one stage
// condition — inputs.stage == 'draft' or == 'publish', with or without
// ${{ }}, either quote, any spacing; ok is false for anything else.
func rwStageOf(job *yNode) (stage string, ok bool) {
	cond := strings.TrimSpace(rwIf(job))
	if m := rwExpr.FindStringSubmatch(cond); m != nil && strings.TrimSpace(cond) == m[0] {
		cond = m[1]
	}
	cond = strings.ReplaceAll(strings.Join(strings.Fields(cond), ""), `"`, "'")
	for _, st := range []string{"draft", "publish"} {
		if cond == "inputs.stage=='"+st+"'" {
			return st, true
		}
	}
	return "", false
}

// rwKeyMentions are the key commands a step's run names, wherever.
func rwKeyMentions(step *yNode) []string {
	var out []string
	for _, m := range rwReleaseCmd.FindAllStringSubmatch(runOf(step), -1) {
		if slices.Contains(rwKeySteps, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// rwKeyStepShape says why a step naming a key command is not of the
// whitelisted shape (G10w); "" when it is, or names none.
func rwKeyStepShape(step *yNode) string {
	mentions := rwKeyMentions(step)
	if len(mentions) == 0 {
		return ""
	}
	run := strings.TrimSpace(runOf(step))
	switch {
	case len(mentions) > 1:
		return fmt.Sprintf("its run names the tool's key commands %d times", len(mentions))
	case !rwKeyLine.MatchString(run):
		return "its run is not one line starting with go tool mingos-release " + mentions[0]
	case step.get("shell") != nil:
		return "it names a shell of its own"
	}
	for _, c := range rwShellControl {
		if strings.Contains(run, c) {
			return fmt.Sprintf("its run holds %q", c)
		}
	}
	return ""
}

// rwDefaultShell is whether a node (the workflow, a job) sets
// defaults.run.shell.
func rwDefaultShell(n *yNode) bool { return n.get("defaults").get("run").get("shell") != nil }

// rwNormRunName writes every ${{ … }} without white space inside and the
// rest with single spaces, so equal titles written differently compare
// equal.
func rwNormRunName(s string) string {
	s = rwExpr.ReplaceAllStringFunc(s, func(e string) string {
		inner := rwExpr.FindStringSubmatch(e)[1]
		return "${{" + strings.Join(strings.Fields(inner), "") + "}}"
	})
	return strings.Join(strings.Fields(s), " ")
}

// rwJudgeReleaseWorkflow lists what the release workflow wf breaks of the
// criteria in rwCriteria; each problem is "code(where)".
func rwJudgeReleaseWorkflow(wf *yNode) []string {
	var out []string
	add := func(code, format string, a ...any) { out = append(out, code+"("+fmt.Sprintf(format, a...)+")") }
	if wf == nil || wf.kind != yMap {
		add("workflow_shape", "not a mapping")
		return out
	}
	jobs := rwJobsOf(wf)
	if len(jobs) == 0 {
		add("workflow_shape", "no jobs")
		return out
	}

	// G2, G3: by hand only, with the four inputs.
	on := wf.get("on")
	var dispatch *yNode
	switch {
	case on == nil:
		add("only_dispatch", "no on")
	case on.kind == yScalar:
		if on.value != "workflow_dispatch" {
			add("only_dispatch", "on: %s", on.value)
		}
	case on.kind == ySeq:
		if len(on.items) != 1 {
			add("only_dispatch", "on lists %d triggers", len(on.items))
		}
		for _, it := range on.items {
			if s, _ := it.str(); s != "workflow_dispatch" {
				add("only_dispatch", "on: %s", s)
			}
		}
	case on.kind == yMap:
		for i, k := range on.keys {
			if k != "workflow_dispatch" {
				add("only_dispatch", "on: %s", k)
			} else {
				dispatch = on.vals[i]
			}
		}
		if dispatch == nil && !slices.Contains(on.keys, "workflow_dispatch") {
			add("only_dispatch", "no workflow_dispatch")
		}
	}
	inputs := dispatch.get("inputs")
	var names []string
	if inputs != nil && inputs.kind == yMap {
		names = slices.Clone(inputs.keys)
	}
	slices.Sort(names)
	if want := []string{"commit", "draft_id", "stage", "sums"}; !slices.Equal(names, want) {
		add("inputs", "inputs are %v, not %v", names, want)
	}
	if stage := inputs.get("stage"); stage != nil {
		if typ, _ := stage.get("type").str(); typ != "choice" {
			add("inputs", "stage is of type %q, not choice", typ)
		}
		var opts []string
		if o := stage.get("options"); o != nil && o.kind == ySeq {
			for _, it := range o.items {
				s, _ := it.str()
				opts = append(opts, s)
			}
		}
		slices.Sort(opts)
		if !slices.Equal(opts, []string{"draft", "publish"}) {
			add("inputs", "stage's options are %v, not draft and publish", opts)
		}
	}

	// G4: the title.
	if rn, _ := wf.get("run-name").str(); rwNormRunName(rn) != rwWantRunName {
		add("run_name", "run-name is %q", rn)
	}

	// G5: no permission at the top.
	if p := wf.get("permissions"); p == nil || p.kind != yMap || len(p.keys) != 0 {
		add("top_permissions", "the workflow's permissions are not {}")
	}

	// G6: writes named by job, one contents writer per stage, and the
	// guard's two reads.
	proofJobs := 0
	var draftJobs, publishJobs []string
	for _, j := range jobs {
		writes, all := rwWrites(j.job.get("permissions"))
		drafts, publishes := rwRuns(j.job, "draft"), rwRuns(j.job, "publish-draft")
		drafter := drafts || publishes
		if drafts {
			draftJobs = append(draftJobs, j.id)
		}
		if publishes {
			publishJobs = append(publishJobs, j.id)
		}
		prover := rwUses(j.job, rwAttestUses...)
		switch {
		case all:
			add("write_jobs", "%s has write-all", j.id)
		case len(writes) == 0:
			if drafter {
				add("write_jobs", "%s runs mingos-release draft or publish-draft without contents: write", j.id)
			}
		case slices.Equal(writes, []string{"contents"}):
			if !drafter {
				add("write_jobs", "%s writes contents but runs neither mingos-release draft nor publish-draft", j.id)
			}
		case slices.Equal(writes, []string{"attestations", "id-token"}):
			if !prover {
				add("write_jobs", "%s writes id-token and attestations but does not use actions/attest", j.id)
			} else {
				proofJobs++
			}
		default:
			add("write_jobs", "%s writes %v", j.id, writes)
		}
	}
	if len(draftJobs) != 1 {
		add("write_jobs", "jobs running mingos-release draft: %v; want exactly one", draftJobs)
	}
	if len(publishJobs) != 1 {
		add("write_jobs", "jobs running mingos-release publish-draft: %v; want exactly one", publishJobs)
	}
	if proofJobs == 0 {
		add("write_jobs", "no job using actions/attest holds id-token and attestations write")
	}
	var guards []string
	for _, j := range jobs {
		if rwRuns(j.job, "guard") {
			guards = append(guards, j.id)
		}
	}
	for _, g := range guards {
		p := wf.get("jobs").get(g).get("permissions")
		ok := p != nil && p.kind == yMap && len(p.keys) == 2
		for _, k := range []string{"checks", "actions"} {
			if v, _ := p.get(k).str(); v != "read" {
				ok = false
			}
		}
		if !ok {
			add("write_jobs", "the guard %s does not hold exactly checks: read and actions: read", g)
		}
	}

	// G7: the secret, once, in the build step's env.
	var secretAt []string
	walkYAML(wf, "", func(path string, n *yNode) {
		if n.kind == yScalar {
			for range rwSecretRef.FindAllStringIndex(n.value, -1) {
				secretAt = append(secretAt, path)
			}
		}
	}, func(path, k string) {
		if rwSecretRef.MatchString(k) {
			secretAt = append(secretAt, path+"."+k)
		}
	})
	if len(secretAt) != 1 {
		add("secret_place", "secrets named %d times (%v); want once", len(secretAt), secretAt)
	}
	for _, at := range secretAt {
		m := rwSecretPlace.FindStringSubmatch(at)
		inBuild := false
		if m != nil {
			i, _ := strconv.Atoi(m[2])
			steps := stepsOf(wf.get("jobs").get(m[1]))
			if i < len(steps) {
				for _, c := range rwReleaseCmd.FindAllStringSubmatch(runOf(steps[i]), -1) {
					inBuild = inBuild || c[1] == "build"
				}
			}
		}
		if !inBuild {
			add("secret_place", "secrets at %s, not in the env of the step running mingos-release build", at)
		}
	}

	// G8: pinned actions.
	walkYAML(wf, "", func(path string, n *yNode) {
		if !strings.HasSuffix(path, ".uses") || !strings.HasPrefix(path, ".jobs.") {
			return
		}
		if s, _ := n.str(); !rwPinned.MatchString(s) {
			add("unpinned_action", "%s: %s", path, s)
		}
	}, func(string, string) {})

	// G9: time limits.
	for _, j := range jobs {
		s, _ := j.job.get("timeout-minutes").str()
		if v, err := strconv.ParseFloat(s, 64); err != nil || v <= 0 {
			add("no_timeout", "%s", j.id)
		}
	}

	// G10: the guard comes first.
	if len(guards) != 1 {
		add("guard_bypassed", "jobs running mingos-release guard: %v; want exactly one", guards)
	} else {
		g := guards[0]
		for _, j := range jobs {
			if j.id != g && !rwClosure(jobs, j.id)[g] {
				add("guard_bypassed", "%s does not depend on %s", j.id, g)
			}
		}
	}

	// G10s: no status function in any job's if.
	for _, j := range jobs {
		if cond := rwIf(j.job); rwStatusFn.MatchString(cond) {
			add("status_function", "%s runs on %q: it may run when a job it needs did not succeed", j.id, cond)
		}
	}

	// G10k: the key steps run whenever their job runs, and fail it.
	for _, j := range jobs {
		key := false
		for i, st := range stepsOf(j.job) {
			if !rwStepRuns(st, rwKeySteps...) {
				continue
			}
			key = true
			if st.get("if") != nil {
				add("step_skippable", "%s.steps[%d] runs the tool on a condition of its own", j.id, i)
			}
			if c := st.get("continue-on-error"); c != nil {
				if v, _ := c.str(); v != "false" {
					add("step_skippable", "%s.steps[%d] may fail and let the job pass", j.id, i)
				}
			}
		}
		if c := j.job.get("continue-on-error"); key && c != nil {
			if v, _ := c.str(); v != "false" {
				add("step_skippable", "%s may fail and let the run go on", j.id)
			}
		}
	}

	// G10w: the key steps' own shape.
	if rwDefaultShell(wf) {
		add("key_step_shape", "the workflow sets defaults.run.shell: the key steps run in the runner's default shell")
	}
	for _, j := range jobs {
		key := false
		for i, st := range stepsOf(j.job) {
			if len(rwKeyMentions(st)) > 0 {
				key = true
			}
			if why := rwKeyStepShape(st); why != "" {
				add("key_step_shape", "%s.steps[%d]: %s", j.id, i, why)
			}
		}
		if key && rwDefaultShell(j.job) {
			add("key_step_shape", "%s sets defaults.run.shell for its key step", j.id)
		}
	}

	// G11: no job named gate.
	for _, j := range jobs {
		name, _ := j.job.get("name").str()
		if strings.EqualFold(j.id, "gate") || strings.EqualFold(strings.TrimSpace(name), "gate") {
			add("job_named_gate", "%s", j.id)
		}
	}

	// G12: one group for both stages, never cancelling.
	switch c := wf.get("concurrency"); {
	case c == nil:
		add("concurrency", "no concurrency")
	default:
		group, _ := c.str()
		var cancel *yNode
		if c.kind == yMap {
			group, _ = c.get("group").str()
			cancel = c.get("cancel-in-progress")
		}
		if strings.TrimSpace(group) == "" {
			add("concurrency", "no group")
		}
		if strings.Contains(group, "${{") {
			add("concurrency", "the group %q is an expression, not a fixed string: it may change with the stage or the run", group)
		}
		if s, ok := cancel.str(); cancel != nil && (!ok || s != "false") {
			add("concurrency", "cancel-in-progress is not false")
		}
	}
	for _, j := range jobs {
		if j.job.get("concurrency") != nil {
			add("concurrency", "%s has a concurrency of its own", j.id)
		}
	}

	// G13: no generated notes.
	walkYAML(wf, "", func(path string, n *yNode) {
		if s, ok := n.str(); ok && (strings.Contains(strings.ToLower(s), "generate_release_notes") || strings.Contains(strings.ToLower(s), "generate-notes")) {
			add("generated_notes", "%s", path)
		}
	}, func(path, k string) {
		if strings.Contains(strings.ToLower(k), "generate_release_notes") || strings.Contains(strings.ToLower(k), "generate-notes") {
			add("generated_notes", "%s.%s", path, k)
		}
	})

	// G14: the job handing the draft's id over.
	var deliverers []string
	for _, j := range jobs {
		for _, st := range stepsOf(j.job) {
			u, _ := st.get("uses").str()
			if name, _ := st.get("with").get("name").str(); rwIsUpload(u) && name == "draft-id" {
				deliverers = append(deliverers, j.id)
				break
			}
		}
	}
	if len(deliverers) != 1 {
		add("summary_not_strict", "jobs uploading the artifact draft-id: %v; want exactly one", deliverers)
	}
	for _, d := range deliverers {
		closure := rwClosure(jobs, d)
		closure[d] = true
		var labels []string
		drafted := false
		for _, j := range jobs {
			if !closure[j.id] {
				continue
			}
			ls, _ := jobLabels(j.job)
			labels = append(labels, ls...)
			drafted = drafted || (j.id != d && rwRuns(j.job, "draft"))
			if truthy(j.job.get("continue-on-error")) {
				add("summary_not_strict", "%s may fail and let %s pass", j.id, d)
			}
			for i, st := range stepsOf(j.job) {
				if len(rwKeyMentions(st)) > 0 {
					continue // the key steps are G10k's
				}
				if truthy(st.get("continue-on-error")) {
					add("summary_not_strict", "%s.steps[%d] may fail and let %s pass", j.id, i, d)
				}
				if st.get("if") != nil {
					add("summary_not_strict", "%s.steps[%d] runs on a condition of its own: skipped, it lets %s pass", j.id, i, d)
				}
			}
		}
		for _, l := range rwSmokeLabels {
			if !slices.Contains(labels, l) {
				add("summary_not_strict", "%s does not wait for a job on %s", d, l)
			}
		}
		if !drafted {
			add("summary_not_strict", "%s does not wait for the job running mingos-release draft", d)
		}
	}

	// G15: artifacts kept one day.
	for _, j := range jobs {
		for i, st := range stepsOf(j.job) {
			u, _ := st.get("uses").str()
			if !rwIsUpload(u) {
				continue
			}
			if s, _ := st.get("with").get("retention-days").str(); s != "1" {
				add("retention", "%s.steps[%d] keeps its artifact %q days", j.id, i, s)
			}
		}
	}

	// G16: the build, which scans, before the proof and the draft.
	var builds []string
	for _, j := range jobs {
		if rwRuns(j.job, "build") {
			builds = append(builds, j.id)
		}
	}
	if len(builds) == 0 {
		add("scan_not_first", "no job runs mingos-release build")
	}
	drafts := 0
	for _, j := range jobs {
		isDraft := rwRuns(j.job, "draft")
		if isDraft {
			drafts++
		}
		if !isDraft && !rwUses(j.job, rwAttestUses...) {
			continue
		}
		closure := rwClosure(jobs, j.id)
		before := false
		for _, b := range builds {
			before = before || closure[b]
		}
		if !before {
			add("scan_not_first", "%s does not depend on the build", j.id)
		}
	}
	if drafts == 0 {
		add("scan_not_first", "no job runs mingos-release draft")
	}

	// G18: the proof after the draft.
	for _, j := range jobs {
		if !rwUses(j.job, rwAttestUses...) {
			continue
		}
		after := false
		for _, k := range jobs {
			after = after || (rwClosure(jobs, j.id)[k.id] && rwRuns(k.job, "draft"))
		}
		if !after {
			add("proof_before_draft", "%s does not wait for the job running mingos-release draft", j.id)
		}
	}

	// G19: the publishing call, a job of its own.
	for _, j := range jobs {
		if !rwRuns(j.job, "publish-draft") {
			continue
		}
		if j.job.get("strategy") != nil {
			add("publish_alone", "%s runs on a matrix", j.id)
		}
		for i, st := range stepsOf(j.job) {
			u, _ := st.get("uses").str()
			switch {
			case u != "":
				if !slices.ContainsFunc(rwPublishUses, func(p string) bool { return strings.HasPrefix(u, p) }) {
					add("publish_alone", "%s.steps[%d] uses %s", j.id, i, u)
				}
			case !slices.Equal(rwKeyMentions(st), []string{"publish-draft"}):
				add("publish_alone", "%s.steps[%d] runs something besides the publishing call", j.id, i)
			}
		}
	}

	// G20: the two stages kept apart.
	byID := map[string]*yNode{}
	for _, j := range jobs {
		byID[j.id] = j.job
	}
	guardID := ""
	if len(guards) == 1 {
		guardID = guards[0]
	}
	want := map[string]map[string]bool{"draft": {}, "publish": {}}
	for _, j := range jobs {
		if rwRuns(j.job, "build") || rwRuns(j.job, "draft") || rwUses(j.job, rwAttestUses...) {
			want["draft"][j.id] = true
		}
		if rwRuns(j.job, "publish-draft") {
			want["publish"][j.id] = true
		}
	}
	for _, d := range deliverers {
		want["draft"][d] = true
		for n := range rwClosure(jobs, d) {
			want["draft"][n] = true
		}
	}
	for _, j := range jobs {
		for _, p := range publishJobs {
			if rwClosure(jobs, j.id)[p] {
				want["publish"][j.id] = true
			}
		}
	}
	for _, j := range jobs {
		if j.id == guardID || rwStatusFn.MatchString(rwIf(j.job)) {
			continue // a status function is G10s's breach already; its if has no one stage to read
		}
		stage, ok := rwStageOf(j.job)
		if !ok {
			add("stage_isolation", "%s runs on %q, not on exactly one stage condition", j.id, rwIf(j.job))
			continue
		}
		for _, other := range []string{"draft", "publish"} {
			if other != stage && want[other][j.id] {
				add("stage_isolation", "%s is of the %s stage and runs on the %s stage", j.id, other, stage)
			}
		}
		for n := range rwClosure(jobs, j.id) {
			if n == guardID || byID[n] == nil {
				continue
			}
			if s2, ok2 := rwStageOf(byID[n]); ok2 && s2 != stage {
				add("stage_isolation", "%s (%s stage) needs %s (%s stage): it never runs", j.id, stage, n, s2)
			}
		}
	}

	// G21: the installs after publishing.
	var post []string
	for _, j := range jobs {
		if want["publish"][j.id] && !rwRuns(j.job, "publish-draft") {
			post = append(post, j.id)
		}
	}
	var postLabels []string
	for _, id := range post {
		ls, _ := jobLabels(byID[id])
		postLabels = append(postLabels, ls...)
		if truthy(byID[id].get("continue-on-error")) {
			add("installed_not_strict", "%s may fail and let the run pass", id)
		}
		for i, st := range stepsOf(byID[id]) {
			if truthy(st.get("continue-on-error")) {
				add("installed_not_strict", "%s.steps[%d] may fail and let the run pass", id, i)
			}
			if st.get("if") != nil {
				add("installed_not_strict", "%s.steps[%d] runs on a condition of its own", id, i)
			}
		}
	}
	for _, l := range rwSmokeLabels {
		if !slices.Contains(postLabels, l) {
			add("installed_not_strict", "no job after the publishing call installs on %s", l)
		}
	}
	return out
}

func rwCodes(problems []string) []string {
	var codes []string
	for _, p := range problems {
		if c := codeOf(p); !slices.Contains(codes, c) {
			codes = append(codes, c)
		}
	}
	slices.Sort(codes)
	return codes
}

// rwGoodWorkflow keeps every criterion: the shape the intent gives the
// release (怎么做「`draft` 一趟…」「`publish` 一趟…」), every job but the guard on one
// stage condition, no status function anywhere — a job of the other stage
// is skipped, and so are the jobs needing it, but never one of this stage —
// the draft and the publishing call each in a contents-writing job of its
// own, the proof after the draft, and the four key steps one line each,
// the command first. The proof is actions/attest v4.2.2: with no predicate
// it makes the build provenance (its action.yml: predicate-type is
// "Required when using predicate or predicate-path for custom
// attestations"; v3, daf44fb, required it always — review r2 M4). The build
// step hands the secret to the tool on its standard input (the list file
// is /dev/stdin), so the secret stays in that one step and its run stays
// one line. The smoke script is only a name here: the sample is for the
// gate to judge.
const rwGoodWorkflow = `# The release of mingos, started by hand only.
name: release
run-name: ${{ inputs.stage }} ${{ inputs.commit }}

on:
  workflow_dispatch:
    inputs:
      stage:
        description: draft, or publish the draft shown
        required: true
        type: choice
        options: [draft, publish]
      commit:
        description: the commit, 40 hex digits
        required: true
        type: string
      sums:
        description: the sha256 of the SHA256SUMS shown (publish)
        required: false
        type: string
      draft_id:
        description: the id of the draft shown (publish)
        required: false
        type: string

permissions: {}

concurrency:
  group: release
  cancel-in-progress: false

jobs:
  guard:
    runs-on: ubuntu-24.04
    timeout-minutes: 10
    permissions:
      checks: read
      actions: read
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
        with:
          persist-credentials: false
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5
        with:
          go-version: '1.27.4'
          cache: false
      - name: guard
        env:
          GH_TOKEN: ${{ github.token }}
          STAGE: ${{ inputs.stage }}
          COMMIT: ${{ inputs.commit }}
        run: go tool mingos-release guard --stage "$STAGE" --commit "$COMMIT"

  build:
    needs: [guard]
    if: inputs.stage == 'draft'
    runs-on: ubuntu-24.04
    timeout-minutes: 30
    permissions:
      contents: read
    outputs:
      tag: ${{ steps.tag.outputs.tag }}
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
        with:
          persist-credentials: false
          fetch-depth: 0
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5
        with:
          go-version: '1.27.4'
          cache: false
      - name: build
        env:
          FORBIDDEN_WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}
          MINGOS_FORBIDDEN_WORDS_FILE: /dev/stdin
        run: go tool mingos-release build "$GITHUB_SHA" --out "$RUNNER_TEMP/release" <<< "$FORBIDDEN_WORDS" > "$RUNNER_TEMP/build.json"
      - name: the tag
        id: tag
        run: echo "tag=$(jq -r .tag "$RUNNER_TEMP/build.json")" >> "$GITHUB_OUTPUT"
      - uses: actions/upload-artifact@ea165f8d65b6e75b540449e92b4886f43607fa02
        with:
          name: release
          path: ${{ runner.temp }}/release
          retention-days: 1

  draft:
    needs: [build]
    if: inputs.stage == 'draft'
    runs-on: ubuntu-24.04
    timeout-minutes: 30
    permissions:
      contents: write
    outputs:
      draft_id: ${{ steps.id.outputs.draft_id }}
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
        with:
          persist-credentials: false
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5
        with:
          go-version: '1.27.4'
          cache: false
      - uses: actions/download-artifact@d3f86a106a0bac45b974a628896c90dbdf5c8093
        with:
          name: release
          path: release
      - name: draft
        env:
          GH_TOKEN: ${{ github.token }}
          TAG: ${{ needs.build.outputs.tag }}
        run: go tool mingos-release draft --commit "$GITHUB_SHA" --tag "$TAG" --from release > draft.json
      - name: the draft's id
        id: id
        run: echo "draft_id=$(jq -r .draft_id draft.json)" >> "$GITHUB_OUTPUT"

  attest:
    needs: [draft]
    if: inputs.stage == 'draft'
    runs-on: ubuntu-24.04
    timeout-minutes: 10
    permissions:
      id-token: write
      attestations: write
    steps:
      - uses: actions/download-artifact@d3f86a106a0bac45b974a628896c90dbdf5c8093
        with:
          name: release
          path: release
      - uses: actions/attest@1e69f48acb82d1966a394da916b4c1698aa569d6
        with:
          subject-path: 'release/*'

  smoke:
    needs: [attest]
    if: inputs.stage == 'draft'
    strategy:
      fail-fast: false
      matrix:
        os: [macos-15, ubuntu-24.04, ubuntu-24.04-arm, windows-2025]
    runs-on: ${{ matrix.os }}
    timeout-minutes: 30
    permissions:
      contents: read
      attestations: read
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
        with:
          persist-credentials: false
      - uses: actions/download-artifact@d3f86a106a0bac45b974a628896c90dbdf5c8093
        with:
          name: release
          path: page
      - name: the README's steps for this system, from the run's files
        shell: bash
        env:
          GH_TOKEN: ${{ github.token }}
        run: |
          bash .github/smoke.sh page

  summary:
    needs: [draft, smoke]
    if: inputs.stage == 'draft'
    runs-on: ubuntu-24.04
    timeout-minutes: 5
    permissions: {}
    steps:
      - name: the draft's id
        env:
          DRAFT_ID: ${{ needs.draft.outputs.draft_id }}
        run: printf '%s\n' "$DRAFT_ID" > draft_id
      - uses: actions/upload-artifact@ea165f8d65b6e75b540449e92b4886f43607fa02
        with:
          name: draft-id
          path: draft_id
          retention-days: 1

  publish:
    needs: [guard]
    if: inputs.stage == 'publish'
    runs-on: ubuntu-24.04
    timeout-minutes: 30
    permissions:
      contents: write
      actions: read
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
        with:
          persist-credentials: false
      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5
        with:
          go-version: '1.27.4'
          cache: false
      - name: publish
        env:
          GH_TOKEN: ${{ github.token }}
          COMMIT: ${{ inputs.commit }}
          DRAFT_ID: ${{ inputs.draft_id }}
          SUMS: ${{ inputs.sums }}
        run: go tool mingos-release publish-draft --commit "$COMMIT" --draft-id "$DRAFT_ID" --sums "$SUMS" --yes

  installed:
    needs: [publish]
    if: inputs.stage == 'publish'
    strategy:
      fail-fast: false
      matrix:
        os: [macos-15, ubuntu-24.04, ubuntu-24.04-arm, windows-2025]
    runs-on: ${{ matrix.os }}
    timeout-minutes: 30
    permissions:
      contents: read
      attestations: read
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1
        with:
          persist-credentials: false
      - name: the README's steps for this system, from the latest release
        shell: bash
        env:
          GH_TOKEN: ${{ github.token }}
        run: |
          bash .github/smoke.sh latest
`

func rwSmokeJob(id, label string) string {
	return "  " + id + ":\n    needs: [attest]\n    if: inputs.stage == 'draft'\n    runs-on: " + label + "\n    timeout-minutes: 30\n    permissions:\n      contents: read\n" +
		"    steps:\n      - run: bash .github/smoke.sh page\n\n"
}

// rwEdit is one edit of rwGoodWorkflow: old, which must occur exactly once
// in the part edited — the block of job when job is set, else the whole
// file — becomes new.
type rwEdit struct{ job, old, new string }

func rwEd(job, old, new string) rwEdit { return rwEdit{job, old, new} }

// rwRow is one breach: the edits that make it, the code it must be reported
// with, and the codes it cannot help firing too (each with its reason at
// the row).
type rwRow struct {
	name  string
	edits []rwEdit
	want  string
	also  []string
}

// rwNextJob is the key line of a job (two spaces, a name, a colon).
var rwNextJob = regexp.MustCompile(`\n  [A-Za-z0-9_-]+:\n`)

// rwJobBlock is where the block of job id lies in src: from its key line
// to the next job's key line or the end.
func rwJobBlock(t *testing.T, src, id string) (start, end int) {
	t.Helper()
	key := "\n  " + id + ":\n"
	if strings.Count(src, key) != 1 {
		t.Fatalf("job %s: its key line found %d times in the sample", id, strings.Count(src, key))
	}
	start = strings.Index(src, key) + 1
	end = len(src)
	if m := rwNextJob.FindStringIndex(src[start+len(key)-1:]); m != nil {
		end = start + len(key) - 1 + m[0] + 1
	}
	return start, end
}

func rwApply(t *testing.T, edits []rwEdit) string {
	t.Helper()
	src := rwGoodWorkflow
	for _, e := range edits {
		start, end := 0, len(src)
		if e.job != "" {
			start, end = rwJobBlock(t, src, e.job)
		}
		part := src[start:end]
		if strings.Count(part, e.old) != 1 {
			t.Fatalf("edit %q in %q: found %d times; the sample must hold it once there", e.old, e.job, strings.Count(part, e.old))
		}
		src = src[:start] + strings.Replace(part, e.old, e.new, 1) + src[end:]
	}
	return src
}

// The judge's three states (test standard 1.6「修之后正例通过、修之后反例必报」; 开发标准
// 1.8「门落地时同批给出一个它必须拒绝的样本」): the good workflow and its equivalent
// writings pass; each breach, written by hand as an edit of rwGoodWorkflow,
// breaks one criterion and must be reported with that criterion's code and
// no other (「约束由几个独立条件合取时，每个条件要有一条只违反它的反例」). The breaches
// B1–B10 of review r1 and H1, H2, M1, M2, L1, P20, P21 of review r2 (written
// there against earlier samples) are each a row here, against this one. Oracle: the criteria of 怎么做「门测试：…」 and
// the edits, each named for the criterion it breaks.
func TestReleaseWorkflowGatePassesGoodWorkflowsAndReportsEachBreach(t *testing.T) {
	smokeStart, smokeEnd := rwJobBlock(t, rwGoodWorkflow, "smoke")
	fourJobs := rwSmokeJob("smoke-mac", "macos-15") + rwSmokeJob("smoke-linux", "ubuntu-24.04") +
		rwSmokeJob("smoke-arm", "ubuntu-24.04-arm") + rwSmokeJob("smoke-windows", "windows-2025")
	publishStart, publishEnd := rwJobBlock(t, rwGoodWorkflow, "publish")
	draftStart, draftEnd := rwJobBlock(t, rwGoodWorkflow, "draft")
	good := []struct {
		name  string
		edits []rwEdit
	}{
		{"the workflow as written", nil},
		// G14: four jobs instead of a matrix; the summary waiting through a
		// job in between.
		{"the smoke machines as four jobs, the summary needing them through a collecting job", []rwEdit{
			rwEd("", rwGoodWorkflow[smokeStart:smokeEnd],
				fourJobs+"  collect:\n    needs: [smoke-mac, smoke-linux, smoke-arm, smoke-windows]\n    if: inputs.stage == 'draft'\n    runs-on: ubuntu-24.04\n    timeout-minutes: 5\n    steps:\n      - run: echo all four\n\n"),
			rwEd("summary", "    needs: [draft, smoke]\n", "    needs: [draft, collect]\n"),
		}},
		// G6: the writing jobs' permissions as flow mappings, in another order.
		{"permissions written as flow mappings in another order", []rwEdit{
			rwEd("attest", "    permissions:\n      id-token: write\n      attestations: write\n", "    permissions: {attestations: write, id-token: write}\n"),
			rwEd("guard", "    permissions:\n      checks: read\n      actions: read\n", "    permissions: {actions: read, checks: read}\n"),
		}},
		// G10, G14, G16, G18, G20: needs as a single word, not a list.
		{"needs written as one word", []rwEdit{
			rwEd("attest", "    needs: [draft]\n", "    needs: draft\n"),
			rwEd("installed", "    needs: [publish]\n", "    needs: publish\n"),
		}},
		// G20: the stage condition within ${{ }}, in double quotes.
		{"a stage condition in an expression and double quotes", []rwEdit{
			rwEd("build", "    if: inputs.stage == 'draft'\n", "    if: ${{ inputs.stage == \"draft\" }}\n"),
			rwEd("publish", "    if: inputs.stage == 'publish'\n", "    if: ${{inputs.stage=='publish'}}\n"),
		}},
		// G10k: continue-on-error false said out loud is no breach.
		{"continue-on-error: false written out on the guard", []rwEdit{
			rwEd("guard", "      - name: guard\n", "      - name: guard\n        continue-on-error: false\n"),
		}},
		// G10w: a one-line literal block is one line; an assignment before the
		// command is no control operator.
		{"a key step's run as a one-line block, another with an assignment before the command", []rwEdit{
			rwEd("guard", "        run: go tool mingos-release guard --stage \"$STAGE\" --commit \"$COMMIT\"\n",
				"        run: |\n          go tool mingos-release guard --stage \"$STAGE\" --commit \"$COMMIT\"\n"),
			rwEd("publish", "        run: go tool mingos-release publish-draft", "        run: GH_PROMPT_DISABLED=1 go tool mingos-release publish-draft"),
		}},
		// G4: the title written with other white space.
		{"the title with other white space", []rwEdit{rwEd("", "run-name: ${{ inputs.stage }} ${{ inputs.commit }}", "run-name: '${{inputs.stage}}  ${{ inputs.commit}}'")}},
		// G12: the group as a plain string at the top.
		{"concurrency given as its group alone", []rwEdit{rwEd("", "concurrency:\n  group: release\n  cancel-in-progress: false\n", "concurrency: release-of-mingos\n")}},
	}
	for _, g := range good {
		t.Run("passes/"+g.name, func(t *testing.T) {
			wf, err := readYAML(rwApply(t, g.edits))
			if err != nil {
				t.Fatalf("readYAML: %v", err)
			}
			if got := rwJudgeReleaseWorkflow(wf); len(got) != 0 {
				t.Errorf("rwJudgeReleaseWorkflow = %q; a workflow keeping every criterion must pass", got)
			}
		})
	}

	rows := []rwRow{
		// G2
		{"a push trigger besides", []rwEdit{rwEd("", "on:\n  workflow_dispatch:\n", "on:\n  push:\n  workflow_dispatch:\n")}, "only_dispatch", nil},
		{"started on a schedule as well", []rwEdit{rwEd("", "on:\n  workflow_dispatch:\n", "on:\n  schedule:\n    - cron: '0 3 * * *'\n  workflow_dispatch:\n")}, "only_dispatch", nil},
		// G3
		{"no draft_id input", []rwEdit{rwEd("", "      draft_id:\n        description: the id of the draft shown (publish)\n        required: false\n        type: string\n", "")}, "inputs", nil},
		{"an input more", []rwEdit{rwEd("", "      sums:\n", "      force:\n        type: boolean\n      sums:\n")}, "inputs", nil},
		{"stage a free string", []rwEdit{rwEd("", "        type: choice\n        options: [draft, publish]\n", "        type: string\n")}, "inputs", nil},
		{"stage with a third option", []rwEdit{rwEd("", "options: [draft, publish]", "options: [draft, publish, both]")}, "inputs", nil},
		// G4
		{"the title without the commit", []rwEdit{rwEd("", "run-name: ${{ inputs.stage }} ${{ inputs.commit }}", "run-name: ${{ inputs.stage }}")}, "run_name", nil},
		{"no title", []rwEdit{rwEd("", "run-name: ${{ inputs.stage }} ${{ inputs.commit }}\n", "")}, "run_name", nil},
		{"the commit before the stage", []rwEdit{rwEd("", "run-name: ${{ inputs.stage }} ${{ inputs.commit }}", "run-name: ${{ inputs.commit }} ${{ inputs.stage }}")}, "run_name", nil},
		// G5
		{"contents: read at the top", []rwEdit{rwEd("", "permissions: {}\n\nconcurrency", "permissions:\n  contents: read\n\nconcurrency")}, "top_permissions", nil},
		{"no permissions at the top", []rwEdit{rwEd("", "permissions: {}\n\nconcurrency", "concurrency")}, "top_permissions", nil},
		// G6
		{"the proof job may write contents too", []rwEdit{rwEd("attest", "      attestations: write\n", "      attestations: write\n      contents: write\n")}, "write_jobs", nil},
		// B5 (review r1): the publishing job's contents: write moved to the job
		// installing the published release.
		{"B5 contents: write moved to the installing job", []rwEdit{
			rwEd("installed", "      contents: read\n", "      contents: write\n"),
			rwEd("publish", "      contents: write\n", "      contents: read\n")}, "write_jobs", nil},
		// B6 (review r1): the proof's writes moved to the smoke machines.
		{"B6 id-token and attestations write moved to the smoke machines", []rwEdit{
			rwEd("smoke", "      attestations: read\n", "      attestations: write\n      id-token: write\n"),
			rwEd("attest", "    permissions:\n      id-token: write\n      attestations: write\n", "    permissions:\n      contents: read\n")}, "write_jobs", nil},
		// The proof's writes on the smoke machines as well, the proof job keeping
		// its own: only the naming by job tells it.
		{"the smoke machines may mint a proof too", []rwEdit{rwEd("smoke", "      attestations: read\n", "      attestations: write\n      id-token: write\n")}, "write_jobs", nil},
		{"a smoke job may write contents", []rwEdit{rwEd("smoke", "      contents: read\n", "      contents: write\n")}, "write_jobs", nil},
		{"the summary with write-all", []rwEdit{rwEd("summary", "    permissions: {}\n", "    permissions: write-all\n")}, "write_jobs", nil},
		{"the draft job may also mint an OIDC token", []rwEdit{rwEd("draft", "      contents: write\n", "      contents: write\n      id-token: write\n")}, "write_jobs", nil},
		{"the publishing job without contents: write", []rwEdit{rwEd("publish", "      contents: write\n", "      contents: read\n")}, "write_jobs", nil},
		{"the guard may read contents too", []rwEdit{rwEd("guard", "      checks: read\n      actions: read\n", "      checks: read\n      actions: read\n      contents: read\n")}, "write_jobs", nil},
		{"the guard without actions: read", []rwEdit{rwEd("guard", "      checks: read\n      actions: read\n", "      checks: read\n      statuses: read\n")}, "write_jobs", nil},
		// Review r2 L1: one contents writer per stage, both there.
		{"a second job of the draft stage running the draft", []rwEdit{rwEd("summary", "      - uses: actions/upload-artifact@",
			"      - run: go tool mingos-release draft --commit \"$GITHUB_SHA\" --tag v0.1.0 --from release\n      - uses: actions/upload-artifact@")}, "write_jobs", nil},
		// With the publishing job gone, nothing installs after it either.
		{"no publishing job", []rwEdit{
			rwEd("", rwGoodWorkflow[publishStart:publishEnd], ""),
			rwEd("installed", "    needs: [publish]\n", "    needs: [guard]\n")}, "write_jobs", []string{"installed_not_strict"}},
		// With the draft job gone, the proof, the scan's order and the summary
		// lose the job they wait for as well.
		{"no draft job", []rwEdit{
			rwEd("", rwGoodWorkflow[draftStart:draftEnd], ""),
			rwEd("attest", "    needs: [draft]\n", "    needs: [build]\n"),
			rwEd("summary", "    needs: [draft, smoke]\n", "    needs: [build, smoke]\n")}, "write_jobs", []string{"proof_before_draft", "scan_not_first", "summary_not_strict"}},
		// G7
		{"the secret in the build job's env", []rwEdit{
			rwEd("build", "    outputs:\n      tag: ${{ steps.tag.outputs.tag }}\n", "    outputs:\n      tag: ${{ steps.tag.outputs.tag }}\n    env:\n      FORBIDDEN_WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n"),
			rwEd("build", "          FORBIDDEN_WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n", "")}, "secret_place", nil},
		{"the secret handed to the smoke as well", []rwEdit{rwEd("smoke", "          GH_TOKEN: ${{ github.token }}\n", "          GH_TOKEN: ${{ github.token }}\n          WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n")}, "secret_place", nil},
		{"the token taken from secrets instead of github.token", []rwEdit{rwEd("guard", "${{ github.token }}", "${{ secrets.GITHUB_TOKEN }}")}, "secret_place", nil},
		{"every secret dumped in a run", []rwEdit{rwEd("summary", "      - uses: actions/upload-artifact@", "      - run: echo '${{ toJSON(secrets) }}' > /dev/null\n      - uses: actions/upload-artifact@")}, "secret_place", nil},
		{"the secret given to an action's with", []rwEdit{rwEd("attest", "          subject-path: 'release/*'\n", "          subject-path: 'release/*'\n          words: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n")}, "secret_place", nil},
		{"no secret at all: the build gets no word list", []rwEdit{rwEd("build", "          FORBIDDEN_WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n", "")}, "secret_place", nil},
		{"the secret named twice in the build step", []rwEdit{rwEd("build", "          FORBIDDEN_WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n", "          FORBIDDEN_WORDS: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n          WORDS_AGAIN: ${{ secrets.MINGOS_FORBIDDEN_WORDS }}\n")}, "secret_place", nil},
		// G8
		{"checkout by a tag", []rwEdit{rwEd("guard", "actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1", "actions/checkout@v5")}, "unpinned_action", nil},
		{"attest by a short commit", []rwEdit{rwEd("attest", "actions/attest@1e69f48acb82d1966a394da916b4c1698aa569d6", "actions/attest@1e69f48")}, "unpinned_action", nil},
		{"a local action", []rwEdit{rwEd("smoke", "      - uses: actions/download-artifact@d3f86a106a0bac45b974a628896c90dbdf5c8093\n", "      - uses: ./.github/actions/fetch\n")}, "unpinned_action", nil},
		{"a container action", []rwEdit{rwEd("smoke", "      - uses: actions/download-artifact@d3f86a106a0bac45b974a628896c90dbdf5c8093\n", "      - uses: docker://alpine:3\n")}, "unpinned_action", nil},
		{"a commit in upper case", []rwEdit{rwEd("attest", "actions/attest@1e69f48acb82d1966a394da916b4c1698aa569d6", "actions/attest@1E69F48ACB82D1966A394DA916B4C1698AA569D6")}, "unpinned_action", nil},
		// G9
		{"the summary without a time limit", []rwEdit{rwEd("summary", "    timeout-minutes: 5\n", "")}, "no_timeout", nil},
		{"a time limit of zero", []rwEdit{rwEd("attest", "    timeout-minutes: 10\n", "    timeout-minutes: 0\n")}, "no_timeout", nil},
		{"a time limit from an expression", []rwEdit{rwEd("attest", "    timeout-minutes: 10\n", "    timeout-minutes: ${{ inputs.minutes }}\n")}, "no_timeout", nil},
		// G10
		{"the build not waiting for the guard", []rwEdit{rwEd("build", "    needs: [guard]\n", "")}, "guard_bypassed", nil},
		{"the publishing job not waiting for the guard", []rwEdit{rwEd("publish", "    needs: [guard]\n", "")}, "guard_bypassed", nil},
		// No guard found, the job that was it runs on no stage condition.
		{"no job running the guard", []rwEdit{rwEd("guard", "mingos-release guard", "mingos-release check")}, "guard_bypassed", []string{"stage_isolation"}},
		// G10s. B1: success() || … turns off the implicit success() too.
		{"B1 the build on success() or the stage", []rwEdit{rwEd("build", "    if: inputs.stage == 'draft'\n", "    if: ${{ success() || inputs.stage == 'draft' }}\n")}, "status_function", nil},
		// B2: the guard's result asked for, but or-ed away.
		{"B2 the publishing job on always() and the guard's success or the stage", []rwEdit{rwEd("publish", "    if: inputs.stage == 'publish'\n", "    if: ${{ always() && (needs.guard.result == 'success' || inputs.stage == 'publish') }}\n")}, "status_function", nil},
		// B3: the draft made after a failed build.
		{"B3 the draft on !failure() or the stage", []rwEdit{rwEd("draft", "    if: inputs.stage == 'draft'\n", "    if: ${{ !failure() || inputs.stage == 'draft' }}\n")}, "status_function", nil},
		// B4: the proof needing the guard's success only, not the draft's.
		{"B4 the proof on always() and the guard's success", []rwEdit{rwEd("attest", "    needs: [draft]\n    if: inputs.stage == 'draft'\n", "    needs: [guard, draft]\n    if: ${{ always() && needs.guard.result == 'success' }}\n")}, "status_function", nil},
		// B8: the draft's id handed over though a smoke machine is red.
		{"B8 the summary on success() or the stage", []rwEdit{rwEd("summary", "    if: inputs.stage == 'draft'\n", "    if: ${{ success() || inputs.stage == 'draft' }}\n")}, "status_function", nil},
		// B10: equivalent when written right, refused all the same — the gate
		// keeps one shape it can judge (deliberately stricter, review r1 L5).
		{"B10 the proof on !cancelled() and the draft's success", []rwEdit{rwEd("attest", "    if: inputs.stage == 'draft'\n", "    if: ${{ !cancelled() && needs.draft.result == 'success' }}\n")}, "status_function", nil},
		{"the install after publishing running always", []rwEdit{rwEd("installed", "    if: inputs.stage == 'publish'\n", "    if: always()\n")}, "status_function", nil},
		{"the summary on always() and the guard's success", []rwEdit{rwEd("summary", "    needs: [draft, smoke]\n    if: inputs.stage == 'draft'\n", "    needs: [guard, draft, smoke]\n    if: ${{ always() && needs.guard.result == 'success' }}\n")}, "status_function", nil},
		// Review r2 M1: a function's name in any letter case.
		{"the build on Always()", []rwEdit{rwEd("build", "    if: inputs.stage == 'draft'\n", "    if: ${{ Always() && inputs.stage == 'draft' }}\n")}, "status_function", nil},
		{"the summary on SUCCESS() or the stage", []rwEdit{rwEd("summary", "    if: inputs.stage == 'draft'\n", "    if: ${{ SUCCESS() || inputs.stage == 'draft' }}\n")}, "status_function", nil},
		{"the proof on !Cancelled()", []rwEdit{rwEd("attest", "    if: inputs.stage == 'draft'\n", "    if: ${{ !Cancelled() && inputs.stage == 'draft' }}\n")}, "status_function", nil},
		// G10k. B7: the guard job green, its check never run.
		{"B7 the guard's step skipped by a condition of its own", []rwEdit{rwEd("guard", "      - name: guard\n", "      - name: guard\n        if: inputs.stage == 'never'\n")}, "step_skippable", nil},
		{"the build's step on a condition of its own", []rwEdit{rwEd("build", "      - name: build\n", "      - name: build\n        if: github.ref == 'refs/heads/main'\n")}, "step_skippable", nil},
		{"the publishing step allowed to fail", []rwEdit{rwEd("publish", "      - name: publish\n", "      - name: publish\n        continue-on-error: true\n")}, "step_skippable", nil},
		{"the publishing job allowed to fail", []rwEdit{rwEd("publish", "    timeout-minutes: 30\n", "    timeout-minutes: 30\n    continue-on-error: true\n")}, "step_skippable", nil},
		{"the guard's step allowed to fail", []rwEdit{rwEd("guard", "      - name: guard\n", "      - name: guard\n        continue-on-error: true\n")}, "step_skippable", nil},
		// G10w (review r2 H1): each way a key step's shell lets it pass when the
		// command failed.
		{"the draft's output through tee", []rwEdit{rwEd("draft", "--from release > draft.json", "--from release | tee draft.json")}, "key_step_shape", nil},
		{"the build's failure or-ed with true", []rwEdit{rwEd("build", "> \"$RUNNER_TEMP/build.json\"\n", "> \"$RUNNER_TEMP/build.json\" || true\n")}, "key_step_shape", nil},
		{"the guard in a shell of its own", []rwEdit{rwEd("guard", "      - name: guard\n", "      - name: guard\n        shell: sh {0}\n")}, "key_step_shape", nil},
		{"a default shell for the whole workflow", []rwEdit{rwEd("", "permissions: {}\n\nconcurrency", "permissions: {}\n\ndefaults:\n  run:\n    shell: bash {0}\n\nconcurrency")}, "key_step_shape", nil},
		{"a default shell for the publishing job", []rwEdit{rwEd("publish", "    timeout-minutes: 30\n", "    timeout-minutes: 30\n    defaults:\n      run:\n        shell: bash {0}\n")}, "key_step_shape", nil},
		{"the publishing call after a second line turning -e off", []rwEdit{rwEd("publish", "        run: go tool mingos-release publish-draft", "        run: |\n          set +e\n          go tool mingos-release publish-draft")}, "key_step_shape", nil},
		{"the guard's commit from a command substitution", []rwEdit{rwEd("guard", "--commit \"$COMMIT\"", "--commit \"$(cat commit)\"")}, "key_step_shape", nil},
		{"the guard's commit pasted in by an expression", []rwEdit{rwEd("guard", "--commit \"$COMMIT\"", "--commit \"${{ inputs.commit }}\"")}, "key_step_shape", nil},
		// Two lines, the first the command: only the one-line rule tells it.
		{"the publishing call followed by a second line", []rwEdit{
			rwEd("publish", "        run: go tool mingos-release publish-draft", "        run: |\n          go tool mingos-release publish-draft"),
			rwEd("publish", "--sums \"$SUMS\" --yes\n", "--sums \"$SUMS\" --yes\n          echo done\n")}, "key_step_shape", nil},
		// One line without a control operator, the command not run at all.
		{"the guard's command only echoed", []rwEdit{rwEd("guard", "        run: go tool mingos-release guard", "        run: echo skipped go tool mingos-release guard")}, "key_step_shape", nil},
		{"the build run in the background", []rwEdit{rwEd("build", "> \"$RUNNER_TEMP/build.json\"\n", "> \"$RUNNER_TEMP/build.json\" &\n")}, "key_step_shape", nil},
		{"a comment naming the build passing for a key step", []rwEdit{rwEd("summary", "      - uses: actions/upload-artifact@", "      - run: |\n          echo done\n          # go tool mingos-release build\n      - uses: actions/upload-artifact@")}, "key_step_shape", nil},
		// G11
		{"a job with the id gate", []rwEdit{rwEd("", "  summary:\n    needs: [draft, smoke]\n", "  gate:\n    needs: [draft, smoke]\n")}, "job_named_gate", nil},
		{"a job named Gate", []rwEdit{rwEd("summary", "    needs: [draft, smoke]\n", "    name: Gate\n    needs: [draft, smoke]\n")}, "job_named_gate", nil},
		// G12
		{"a group per stage", []rwEdit{rwEd("", "  group: release\n", "  group: release-${{ inputs.stage }}\n")}, "concurrency", nil},
		{"a group per run", []rwEdit{rwEd("", "  group: release\n", "  group: release-${{ github.run_id }}\n")}, "concurrency", nil},
		// B12 (review r1): the event changes every run.
		{"B12 a group of the whole event", []rwEdit{rwEd("", "  group: release\n", "  group: release-${{ toJSON(github.event) }}\n")}, "concurrency", nil},
		// Review r2 M2: whatever the spelling, an expression is no fixed group.
		{"a group of the workflow's commit", []rwEdit{rwEd("", "  group: release\n", "  group: release-${{ github.workflow_sha }}\n")}, "concurrency", nil},
		{"a group of the commit in upper case", []rwEdit{rwEd("", "  group: release\n", "  group: release-${{ github.SHA }}\n")}, "concurrency", nil},
		{"a group of the stage in upper case", []rwEdit{rwEd("", "  group: release\n", "  group: release-${{ Inputs.stage }}\n")}, "concurrency", nil},
		{"cancelling the run in progress", []rwEdit{rwEd("", "  cancel-in-progress: false\n", "  cancel-in-progress: true\n")}, "concurrency", nil},
		{"cancelling by an expression", []rwEdit{rwEd("", "  cancel-in-progress: false\n", "  cancel-in-progress: ${{ inputs.stage == 'draft' }}\n")}, "concurrency", nil},
		{"no concurrency", []rwEdit{rwEd("", "concurrency:\n  group: release\n  cancel-in-progress: false\n", "")}, "concurrency", nil},
		{"a job with a group of its own", []rwEdit{rwEd("summary", "    timeout-minutes: 5\n", "    timeout-minutes: 5\n    concurrency: summary\n")}, "concurrency", nil},
		// G13
		{"notes generated by gh", []rwEdit{rwEd("installed", "          bash .github/smoke.sh latest\n", "          bash .github/smoke.sh latest\n          gh release edit v0.1.0 --generate-notes\n")}, "generated_notes", nil},
		{"notes generated by the API", []rwEdit{rwEd("attest", "          subject-path: 'release/*'\n", "          subject-path: 'release/*'\n          generate_release_notes: true\n")}, "generated_notes", nil},
		// G14
		{"the summary not waiting for the smoke", []rwEdit{rwEd("summary", "    needs: [draft, smoke]\n", "    needs: [draft]\n")}, "summary_not_strict", nil},
		{"no Windows among the smoke machines", []rwEdit{rwEd("smoke", "        os: [macos-15, ubuntu-24.04, ubuntu-24.04-arm, windows-2025]\n", "        os: [macos-15, ubuntu-24.04, ubuntu-24.04-arm]\n")}, "summary_not_strict", nil},
		{"another macOS instead of macos-15", []rwEdit{rwEd("smoke", "        os: [macos-15, ubuntu-24.04, ubuntu-24.04-arm, windows-2025]\n", "        os: [macos-26, ubuntu-24.04, ubuntu-24.04-arm, windows-2025]\n")}, "summary_not_strict", nil},
		{"a smoke machine allowed to fail", []rwEdit{rwEd("smoke", "    timeout-minutes: 30\n", "    continue-on-error: true\n    timeout-minutes: 30\n")}, "summary_not_strict", nil},
		{"the smoke's install step allowed to fail", []rwEdit{rwEd("smoke", "      - name: the README's steps for this system, from the run's files\n", "      - name: the README's steps for this system, from the run's files\n        continue-on-error: true\n")}, "summary_not_strict", nil},
		// Review r2 H2: Windows skipped by a condition of the step's own.
		{"the smoke's install step skipped on Windows", []rwEdit{rwEd("smoke", "      - name: the README's steps for this system, from the run's files\n", "      - name: the README's steps for this system, from the run's files\n        if: runner.os != 'Windows'\n")}, "summary_not_strict", nil},
		{"no job handing the draft's id over", []rwEdit{rwEd("summary", "          name: draft-id\n", "          name: draft\n")}, "summary_not_strict", nil},
		// G15
		{"the release kept three days", []rwEdit{rwEd("build", "          retention-days: 1\n", "          retention-days: 3\n")}, "retention", nil},
		{"the draft id kept the default time", []rwEdit{rwEd("summary", "          retention-days: 1\n", "")}, "retention", nil},
		// B9 (review r1): a sub-action of upload-artifact keeps an artifact as well.
		{"B9 a merged artifact kept ninety days", []rwEdit{rwEd("build", "          retention-days: 1\n", "          retention-days: 1\n      - uses: actions/upload-artifact/merge@ea165f8d65b6e75b540449e92b4886f43607fa02\n        with:\n          name: everything\n          retention-days: 90\n")}, "retention", nil},
		// G16
		{"the draft not waiting for the build", []rwEdit{rwEd("draft", "    needs: [build]\n", "    needs: [guard]\n")}, "scan_not_first", nil},
		// The secret is held to the build step, so a workflow without one
		// cannot place it right either.
		{"no job running the build", []rwEdit{rwEd("build", "go tool mingos-release build \"$GITHUB_SHA\"", "go tool mingos-release make \"$GITHUB_SHA\"")}, "scan_not_first", []string{"secret_place"}},
		// G18
		{"the proof made before the draft", []rwEdit{rwEd("attest", "    needs: [draft]\n", "    needs: [build]\n")}, "proof_before_draft", nil},
		// G19 (review r2「拿不准」2): the publishing call, a job of its own.
		{"the publishing job installing the release too", []rwEdit{rwEd("publish", "--sums \"$SUMS\" --yes\n", "--sums \"$SUMS\" --yes\n      - run: bash .github/smoke.sh latest\n")}, "publish_alone", nil},
		{"the publishing job fetching an artifact", []rwEdit{rwEd("publish", "      - name: publish\n", "      - uses: actions/download-artifact@d3f86a106a0bac45b974a628896c90dbdf5c8093\n        with:\n          name: release\n      - name: publish\n")}, "publish_alone", nil},
		// G20 (review r2「拿不准」3). P20: the publishing call waiting for the
		// draft stage's summary never runs.
		{"P20 the publishing job needing the summary", []rwEdit{rwEd("publish", "    needs: [guard]\n", "    needs: [guard, summary]\n")}, "stage_isolation", nil},
		// P21: a build without its stage condition runs in the publish run too.
		{"P21 the build without its stage condition", []rwEdit{rwEd("build", "    if: inputs.stage == 'draft'\n", "")}, "stage_isolation", nil},
		{"the build's stage condition with something more", []rwEdit{rwEd("build", "    if: inputs.stage == 'draft'\n", "    if: inputs.stage == 'draft' && github.ref == 'refs/heads/main'\n")}, "stage_isolation", nil},
		{"the smoke on the publish stage", []rwEdit{rwEd("smoke", "    if: inputs.stage == 'draft'\n", "    if: inputs.stage == 'publish'\n")}, "stage_isolation", nil},
		{"the install after publishing on the draft stage", []rwEdit{rwEd("installed", "    if: inputs.stage == 'publish'\n", "    if: inputs.stage == 'draft'\n")}, "stage_isolation", nil},
		// Each job on the stage of the job it needs, both on the wrong one:
		// only the stage a job's content puts it in tells it.
		{"the publishing call and the installs after it on the draft stage", []rwEdit{
			rwEd("publish", "    if: inputs.stage == 'publish'\n", "    if: inputs.stage == 'draft'\n"),
			rwEd("installed", "    if: inputs.stage == 'publish'\n", "    if: inputs.stage == 'draft'\n")}, "stage_isolation", nil},
		// G21
		{"the install after publishing skipped on Windows", []rwEdit{rwEd("installed", "      - name: the README's steps for this system, from the latest release\n", "      - name: the README's steps for this system, from the latest release\n        if: runner.os != 'Windows'\n")}, "installed_not_strict", nil},
		{"no Windows among the installs after publishing", []rwEdit{rwEd("installed", "        os: [macos-15, ubuntu-24.04, ubuntu-24.04-arm, windows-2025]\n", "        os: [macos-15, ubuntu-24.04, ubuntu-24.04-arm]\n")}, "installed_not_strict", nil},
		{"the install after publishing allowed to fail", []rwEdit{rwEd("installed", "    timeout-minutes: 30\n", "    timeout-minutes: 30\n    continue-on-error: true\n")}, "installed_not_strict", nil},
	}
	for _, r := range rows {
		t.Run(r.want+"/"+r.name, func(t *testing.T) {
			src := rwApply(t, r.edits)
			wf, err := readYAML(src)
			if err != nil {
				t.Fatalf("readYAML: %v", err)
			}
			got := rwJudgeReleaseWorkflow(wf)
			want := append([]string{r.want}, r.also...)
			slices.Sort(want)
			if codes := rwCodes(got); !slices.Equal(codes, want) {
				t.Errorf("rwJudgeReleaseWorkflow = %q; want it to report %v and nothing else", got, want)
			}
		})
	}

	// Every code of the criteria has a breach above that fires it (the
	// shape code aside, fired below).
	for _, c := range rwCriteria {
		if c.code == "workflow_shape" {
			continue
		}
		if !slices.ContainsFunc(rows, func(r rwRow) bool { return r.want == c.code }) {
			t.Errorf("criterion %s (%s) has no breach sample", c.g, c.code)
		}
	}
	for name, src := range map[string]string{"a list": "- a\n", "no jobs": "name: release\non: workflow_dispatch\n"} {
		wf, err := readYAML(src)
		if err != nil {
			t.Fatalf("readYAML(%s): %v", name, err)
		}
		if codes := rwCodes(rwJudgeReleaseWorkflow(wf)); !slices.Equal(codes, []string{"workflow_shape"}) {
			t.Errorf("rwJudgeReleaseWorkflow(%s) reports %v; want workflow_shape", name, codes)
		}
	}
}

// The real release workflow, judged criterion by criterion. Intent 怎么做「新加
// `.github/workflows/release.yml`」and each criterion's sentence (rwCriteria).
// Oracle: rwJudgeReleaseWorkflow, whose every code is shown to fire on a
// breach above.
func TestReleaseWorkflowKeepsEachPromiseOfTheGate(t *testing.T) {
	path := filepath.Join(repoRoot(t), ".github", "workflows", "release.yml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the release workflow .github/workflows/release.yml cannot be read: %v", err)
	}
	wf, err := readYAML(string(data))
	if err != nil {
		t.Fatalf(".github/workflows/release.yml cannot be read by the gate's reader (see readYAML in ci_test.go for the YAML it takes): %v", err)
	}
	got := rwJudgeReleaseWorkflow(wf)
	t.Logf("breaches: %q", got)
	for _, p := range got {
		if !slices.ContainsFunc(rwCriteria, func(c struct{ g, code, rule string }) bool { return c.code == codeOf(p) }) {
			t.Errorf("breach %s belongs to no criterion; it would go unreported", p)
		}
	}
	for _, c := range rwCriteria {
		t.Run(c.g+" "+c.rule, func(t *testing.T) {
			var mine []string
			for _, p := range got {
				if codeOf(p) == c.code {
					mine = append(mine, p)
				}
			}
			if len(mine) > 0 {
				t.Errorf(".github/workflows/release.yml breaks %q: %q", c.rule, mine)
			}
		})
	}
}

// rwWorkflowFiles judges the paths git tracks under .github/workflows/
// (relative to it): exactly ci.yml and release.yml.
func rwWorkflowFiles(paths []string) []string {
	got := slices.Clone(paths)
	slices.Sort(got)
	if want := []string{"ci.yml", "release.yml"}; !slices.Equal(got, want) {
		return []string{fmt.Sprintf("workflow_files(%v, not %v)", got, want)}
	}
	return nil
}

// 测什么「门测试：`.github/workflows/` 下多一个文件 → 红」; 怎么做「`.github/workflows/` 下
// 只许 `ci.yml` 与 `release.yml` 两个文件」. First the judge on lists written by
// hand (one more, one fewer, a near name, a file in a subdirectory: each red;
// the two: green), then on what git tracks there — what GitHub runs is
// what is committed, so an untracked file of this machine does not count.
// Oracle: the two names of the intent.
//
//mingos:tier 2
func TestWorkflowsDirectoryHoldsOnlyCIAndRelease(t *testing.T) {
	if got := rwWorkflowFiles([]string{"release.yml", "ci.yml"}); len(got) != 0 {
		t.Errorf("rwWorkflowFiles(ci.yml, release.yml) = %q; the two files must pass", got)
	}
	for name, paths := range map[string][]string{
		"one more":                 {"ci.yml", "release.yml", "nightly.yml"},
		"release missing":          {"ci.yml"},
		"release spelled .yaml":    {"ci.yml", "release.yaml"},
		"a file in a subdirectory": {"ci.yml", "release.yml", "old/release.yml"},
	} {
		if got := rwWorkflowFiles(paths); len(got) == 0 {
			t.Errorf("rwWorkflowFiles(%s: %v) passes; it must be red", name, paths)
		}
	}

	root := repoRoot(t)
	cmd := exec.Command(toolPath("git", "/usr/bin/git"), "-C", root, "ls-files", "-z", "--", ".github/workflows")
	cmd.Env = []string{"PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "HOME=" + t.TempDir()}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files .github/workflows: %v", err)
	}
	var paths []string
	for _, p := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		if p != "" {
			paths = append(paths, strings.TrimPrefix(p, ".github/workflows/"))
		}
	}
	if !slices.Contains(paths, "ci.yml") {
		t.Fatalf("git ls-files lists %v under .github/workflows/: not even ci.yml, so the listing itself is wrong", paths)
	}
	if got := rwWorkflowFiles(paths); len(got) != 0 {
		t.Errorf(".github/workflows/ holds what the intent does not allow: %q", got)
	}
}
