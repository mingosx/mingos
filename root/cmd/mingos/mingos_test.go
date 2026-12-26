//go:build unix

package main

// Command-boundary tests of the root: channels, exit codes, arguments, the
// environment it reads at start and hands on, in-place replacement. What a
// manifest means, how the registry resolves words and how the depth is
// counted are tested in contract, internal/registry and internal/dispatch.

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/mingosx/mingos/root/contract"
)

// Intent 测什么「`mingos --version` 报出版本号与代码提交号」:「输出带版本常量与内建提交号，不读组件
// 目录（组件目录读不出时照样退 0）」; plan 「五」第 4 样「`mingos --version` 先于读家目录」.
// Oracle: the version constant of this package and the HEAD of the copy
// the root was built from. The components path is a regular file, so it
// cannot be read as a directory — positive control in the same test: a
// forward in the same world fails with components_dir_unreadable, so the
// version run really had an unreadable directory in front of it.
func TestVersionReportsVersionAndCommitEvenWhenTheComponentsDirCannotBeRead(t *testing.T) {
	w := newWorld(t)
	if err := os.MkdirAll(filepath.Dir(w.components()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.components(), []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, env := range map[string][]string{
		"components dir unreadable": w.env(),
		"no HOME":                   {"PATH=/usr/bin:/bin", "TMPDIR=" + w.tmp},
	} {
		t.Run(name, func(t *testing.T) {
			w := w.with(t)
			r := w.run(env, "--version")
			if r.code != 0 {
				t.Fatalf("mingos --version exited %d; want 0\n%s%s", r.code, r.stdout, r.stderr)
			}
			carriesIdentity(t, r.one(t))
		})
	}

	r := w.run(w.env(), "anyword")
	r.errorObject(t, "components_dir_unreadable")
	r.exitsRegisteredFailure(t)
}

// Intent 测什么「`mingos --help` 列出装了哪些词」:「临时组件目录里放两张好清单，帮助的机读输出列出两家
// 的词、说明与认领者，退 0；不起任何组件进程」. Plan: help is the root's only
// self-description — exit codes and the manifest format with its version
// in it too (开发标准 3.5). Oracle: the manifests written here; the fake
// component's log stays empty — positive control: forwarding one of the
// words in the same world does write to it.
func TestHelpListsEveryWordWithItsClaimantAndStartsNoComponent(t *testing.T) {
	w := newWorld(t)
	w.manifest("alpha", built.fake, "x", "y")
	w.manifest("beta", built.fake, "z")
	h := w.help(w.env())
	carriesIdentity(t, h)
	words := decode[[]helpWord](t, h, "words")
	slices.SortFunc(words, func(a, b helpWord) int { return strings.Compare(a.Name, b.Name) })
	want := []helpWord{
		{"x", "x does things", "alpha"}, {"y", "y does things", "alpha"}, {"z", "z does things", "beta"},
	}
	if !reflect.DeepEqual(words, want) {
		t.Errorf("help words = %+v; want %+v", words, want)
	}
	if s := w.starts(); len(s) != 0 {
		t.Errorf("mingos --help started a component %d time(s); help must start none", len(s))
	}
	formats := decode[[]struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
	}](t, h, "formats")
	if !slices.ContainsFunc(formats, func(f struct {
		Name    string `json:"name"`
		Version int    `json:"version"`
	}) bool {
		return f.Name == "manifest" && f.Version == contract.FormatVersion
	}) {
		t.Errorf("help formats = %+v; want the manifest format at version %d", formats, contract.FormatVersion)
	}

	r := w.run(w.env("FAKE_EXIT=0"), "x")
	if r.code != 0 || len(w.starts()) != 1 {
		t.Errorf("control: mingos x exited %d and started the fake %d time(s); want 0 and once", r.code, len(w.starts()))
	}
}

// Intent 测什么「一个组件都没有……照样退 0」:「组件目录不存在与目录为空两种，各退 0、词列表为空」.
// Oracle: help exits 0 and keeps its shape — words is an empty list, not
// missing and not null (开发标准 3.8「空结果保持原有骨架」).
func TestHelpWithNoComponentsExitsZeroWithAnEmptyWordList(t *testing.T) {
	for _, name := range []string{"directory missing", "directory empty"} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			if name == "directory empty" {
				if err := os.MkdirAll(w.components(), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			h := w.help(w.env())
			if raw := strings.TrimSpace(string(h["words"])); raw != "[]" {
				t.Errorf("help words = %s; want []", raw)
			}
		})
	}
}

// Intent 测什么「`mingos <假词>` 转给它、退出码原样带回」:「假组件以 0、1、7 退出时根各原样退；参数与
// `--` 之后的原样转交」, and 「转交时 Mac 与 Linux 原地替换进程」. Oracle: the fake
// component's own record — its arguments (word first, then the rest
// untouched; a leading -- belongs to the root), its pid equal to the pid
// of the root process the test started (replaced in place, not a child),
// its exit code as the root's; stdout and stderr hold only what the fake
// wrote (the root adds nothing when it forwards).
func TestForwardReplacesTheRootAndPassesArgumentsAndExitCodeThrough(t *testing.T) {
	w := newWorld(t)
	w.manifest("fakecomp", built.fake, "fake")
	rows := []struct {
		name string
		args []string
		exit string
		want []string
	}{
		{"exit 0, no arguments", []string{"fake"}, "0", []string{"fake"}},
		{"exit 1", []string{"fake", "a"}, "1", []string{"fake", "a"}},
		{"exit 7, arguments and a later -- untouched", []string{"fake", "a", "-x", "--", "b", "--c"}, "7",
			[]string{"fake", "a", "-x", "--", "b", "--c"}},
		{"leading -- ends the root's options", []string{"--", "fake", "--help"}, "0", []string{"fake", "--help"}},
		{"empty, spaced and multi-line arguments arrive as they were", []string{"fake", "", "two words", "line\nbreak", " "}, "0",
			[]string{"fake", "", "two words", "line\nbreak", " "}},
		// 开发标准 3.5: help after the word is the component's to answer.
		{"--help after the word goes to the component", []string{"fake", "--help"}, "0", []string{"fake", "--help"}},
		{"--version after the word goes to the component", []string{"fake", "--version"}, "0", []string{"fake", "--version"}},
		// Plan 「根认什么」:「`mingos --help <词>`、`mingos --version <词>` 等同于把选项放到词后面，交给组件」.
		{"--help before a word is the word's --help", []string{"--help", "fake"}, "0", []string{"fake", "--help"}},
		{"--version before a word is the word's --version", []string{"--version", "fake"}, "0", []string{"fake", "--version"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			w := w.with(t)
			w.resetLog()
			res := w.run(w.env("FAKE_EXIT="+r.exit), r.args...)
			want, _ := strconv.Atoi(r.exit)
			if res.code != want {
				t.Errorf("mingos %q exited %d; want the component's %d\n%s%s", r.args, res.code, want, res.stdout, res.stderr)
			}
			if string(res.stdout) != "fake-out\n" || len(res.stderr) != 0 {
				t.Errorf("stdout %q, stderr %q; want only the component's own line fake-out and nothing from the root", res.stdout, res.stderr)
			}
			s := w.starts()
			if len(s) != 1 {
				t.Fatalf("the component started %d time(s); want once", len(s))
			}
			if !reflect.DeepEqual(s[0].Args, r.want) {
				t.Errorf("component got arguments %q; want %q", s[0].Args, r.want)
			}
			if s[0].Pid != res.pid {
				t.Errorf("component pid %d, root pid %d; the root must replace itself with the component", s[0].Pid, res.pid)
			}
		})
	}
}

// Intent 测什么「转圈的，到第 8 层拦下」and [裁] 2026-12-15 01:30 ①④; plan
// 「转交」: the component gets the caller's environment plus the contract
// version and the depth, each exactly once, a stale value from the caller
// taken out; carrying 6 forwards with 7, carrying 7 is refused with the
// registered code and nothing started. Oracle: what the fake component
// recorded, read without the code under test — the environment as the
// kernel handed it over (each variable exactly once, whether the root put
// the new value before or after a stale one), and os.Environ for the value.
func TestForwardHandsOnTheEnvironmentWithVersionAndDepthOnce(t *testing.T) {
	w := newWorld(t)
	w.manifest("fakecomp", built.fake, "fake")
	rows := []struct {
		name  string
		extra []string
		depth string
	}{
		{"from a shell", nil, "1"},
		{"stale values from the caller replaced", []string{contract.EnvVersion + "=stale", contract.EnvDepth + "=2"}, "3"},
		{"carrying 6 forwards with 7", []string{contract.EnvDepth + "=6"}, "7"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			w := w.with(t)
			w.resetLog()
			res := w.run(w.env(append([]string{"FAKE_EXIT=0", "KEEP_ME=yes"}, r.extra...)...), "fake")
			if res.code != 0 {
				t.Fatalf("exit %d\n%s%s", res.code, res.stdout, res.stderr)
			}
			s := w.starts()
			if len(s) != 1 {
				t.Fatalf("component started %d time(s)", len(s))
			}
			if s[0].RawEnv == "" || strings.HasPrefix(s[0].RawEnv, "error:") {
				t.Fatalf("the fake could not read its raw environment: %q", s[0].RawEnv)
			}
			for _, key := range []string{contract.EnvDepth, contract.EnvVersion, "KEEP_ME"} {
				if n := s[0].rawCount(key); n != 1 {
					t.Errorf("%s appears %d times in the environment the component was handed; want exactly once\n%s", key, n, s[0].RawEnv)
				}
			}
			env := s[0].Env
			if v := envValues(env, contract.EnvDepth); !reflect.DeepEqual(v, []string{r.depth}) {
				t.Errorf("%s in the component = %q; want exactly [%s]", contract.EnvDepth, v, r.depth)
			}
			if v := envValues(env, contract.EnvVersion); !reflect.DeepEqual(v, []string{contract.Version}) {
				t.Errorf("%s in the component = %q; want exactly [%s]", contract.EnvVersion, v, contract.Version)
			}
			if v := envValues(env, "KEEP_ME"); !reflect.DeepEqual(v, []string{"yes"}) {
				t.Errorf("KEEP_ME in the component = %q; the caller's environment must pass through", v)
			}
		})
	}

	w.resetLog()
	res := w.run(w.env("FAKE_EXIT=0", contract.EnvDepth+"=7"), "fake")
	res.errorObject(t, "dispatch_depth_exceeded")
	res.exitsRegisteredFailure(t)
	if s := w.starts(); len(s) != 0 {
		t.Errorf("carrying depth 7 the root still started the component %d time(s)", len(s))
	}
}

// Intent 测什么「转圈的，到第 8 层拦下」:「清单指回根自己、软链、拷贝、转调 `mingos` 的脚本四种，都在
// 第 8 层拦下、报登记的 code」. Oracle: each loop ends (the harness kills a
// run at 20 s) with the registered runtime code and the error code
// dispatch_depth_exceeded; for the script, its own log shows how many
// times it was reached and with which depth: 1 to 7, then the root
// refuses the 8th forward.
func TestEveryKindOfLoopBackToTheRootIsStoppedWithTheDepthCode(t *testing.T) {
	w := newWorld(t)
	copyPath := filepath.Join(w.aux, "copy", "mingos")
	data, err := os.ReadFile(built.mingos)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(copyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyPath, data, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(w.aux, "link-to-mingos")
	if err := os.Symlink(built.mingos, link); err != nil {
		t.Fatal(err)
	}
	hops := filepath.Join(w.aux, "hops")
	script := filepath.Join(w.aux, "again.sh")
	body := "#!/bin/sh\nprintf '%s\\n' \"$" + contract.EnvDepth + "\" >> '" + hops + "'\nexec '" + built.mingos + "' \"$@\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	w.manifest("self", built.mingos, "self")
	w.manifest("viacopy", copyPath, "viacopy")
	w.manifest("vialink", link, "vialink")
	w.manifest("viascript", script, "viascript")

	for _, word := range []string{"self", "viacopy", "vialink", "viascript"} {
		t.Run(word, func(t *testing.T) {
			w := w.with(t)
			_ = os.Remove(hops)
			r := w.run(w.env(), word, "arg")
			r.errorObject(t, "dispatch_depth_exceeded")
			r.exitsRegisteredFailure(t)
			if word != "viascript" {
				return
			}
			got, _ := os.ReadFile(hops)
			if want := "1\n2\n3\n4\n5\n6\n7\n"; string(got) != want {
				t.Errorf("the looping script was reached with depths %q; want %q (seven forwards, the eighth refused)", got, want)
			}
		})
	}
}

// Intent 测什么「清单坏了只隔离那一张」:「…各一张，与一张好清单并存：好的照常转交，帮助里逐张列出坏在哪、
// 退 0」. Oracle: the four bad files are each listed with a problem, help
// exits 0, and the good word is forwarded.
func TestBrokenManifestsAreListedInHelpAndTheGoodOneStillForwards(t *testing.T) {
	w := newWorld(t)
	w.manifest("good", built.fake, "fine")
	good := manifestJSON(built.fake, "half")
	w.writeManifest("cut.json", good[:len(good)/2])
	w.writeManifest("newer.json", strings.Replace(manifestJSON(built.fake, "newer"),
		`"min_reader_version": `+strconv.Itoa(contract.FormatVersion), `"min_reader_version": `+strconv.Itoa(contract.FormatVersion+1), 1))
	w.manifest("relative", "bin/fakecomp", "rel")
	w.manifest("badword", built.fake, "Bad")
	// A program really sits at the relative path, seen from the root's
	// working directory: forwarding the broken manifest's word would run it
	// (review r4 L1; 开发标准 2.5 — the current directory is often a fresh clone).
	if err := os.MkdirAll(filepath.Join(w.cwd, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(built.fake); err != nil {
		t.Fatal(err)
	} else if err := os.WriteFile(filepath.Join(w.cwd, "bin", "fakecomp"), data, 0o755); err != nil {
		t.Fatal(err)
	}

	h := w.help(w.env())
	broken := decode[[]helpBroken](t, h, "broken")
	got := map[string]string{}
	for _, b := range broken {
		got[b.File] = b.Problem
	}
	// 他要什么「哪张清单坏了为什么」: each file with its own reason (review r2 M4).
	want := map[string]string{"cut.json": "unparsable", "newer.json": "too_new", "relative.json": "program_not_absolute", "badword.json": "invalid_word"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("help broken = %v; want %v", got, want)
	}
	r := w.run(w.env("FAKE_EXIT=0"), "fine")
	if r.code != 0 || len(w.starts()) != 1 {
		t.Errorf("mingos fine exited %d, component started %d time(s); the good manifest must still forward", r.code, len(w.starts()))
	}
	w.resetLog()
	r = w.run(w.env("FAKE_EXIT=0"), "rel")
	r.errorObject(t, "word_not_found")
	r.exitsRegisteredFailure(t)
	if s := w.starts(); len(s) != 0 {
		t.Errorf("the word of a broken manifest started its program %d time(s)", len(s))
	}
}

// Intent 测什么「两张清单抢同一个词」:「敲这个词退登记的运行期码、错误对象报出两家，别的词照常」.
// Oracle: the error object (code word_conflict) names both components; no
// component starts; the other word is forwarded.
func TestAWordTwoComponentsClaimIsRefusedNamingBoth(t *testing.T) {
	w := newWorld(t)
	w.manifest("alpha", built.fake, "dup", "solo")
	w.manifest("beta", built.fake, "dup")
	r := w.run(w.env("FAKE_EXIT=0"), "dup")
	obj := r.errorObject(t, "word_conflict")
	r.exitsRegisteredFailure(t)
	if d := string(obj["details"]); !strings.Contains(d, `"alpha"`) || !strings.Contains(d, `"beta"`) {
		t.Errorf("error details %s do not name both alpha and beta", d)
	}
	if s := w.starts(); len(s) != 0 {
		t.Errorf("a conflicting word started a component %d time(s)", len(s))
	}
	if r := w.run(w.env("FAKE_EXIT=0"), "solo"); r.code != 0 || len(w.starts()) != 1 {
		t.Errorf("mingos solo exited %d; the other word must forward as usual", r.code)
	}
	// Plan 「帮助」: help lists the conflicting words with both claimants.
	conflicts := decode[[]struct {
		Word       string   `json:"word"`
		Components []string `json:"components"`
	}](t, w.help(w.env()), "conflicts")
	if len(conflicts) != 1 || conflicts[0].Word != "dup" || !slices.Contains(conflicts[0].Components, "alpha") || !slices.Contains(conflicts[0].Components, "beta") {
		t.Errorf("help conflicts = %+v; want dup claimed by alpha and beta", conflicts)
	}
}

// Intent 测什么「认领了却起不来」:「清单指的程序不存在或不能执行，退登记的运行期码，清单本身不判坏」.
// Oracle: code component_start_failed for both, and help afterwards still
// lists the words and no broken manifest.
func TestAClaimedProgramThatCannotStartIsARuntimeErrorNotABrokenManifest(t *testing.T) {
	w := newWorld(t)
	notExec := filepath.Join(w.aux, "not-executable")
	if err := os.WriteFile(notExec, []byte("#!/bin/sh\nexit 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.manifest("ghost", filepath.Join(w.aux, "no", "such", "program"), "ghost")
	w.manifest("plain", notExec, "plain")
	for _, word := range []string{"ghost", "plain"} {
		t.Run(word, func(t *testing.T) {
			w := w.with(t)
			r := w.run(w.env(), word)
			r.errorObject(t, "component_start_failed")
			r.exitsRegisteredFailure(t)
		})
	}
	h := w.help(w.env())
	if b := strings.TrimSpace(string(h["broken"])); b != "[]" {
		t.Errorf("help broken = %s; a program that cannot start does not break its manifest", b)
	}
	names := map[string]bool{}
	for _, word := range decode[[]helpWord](t, h, "words") {
		names[word.Name] = true
	}
	if !names["ghost"] || !names["plain"] {
		t.Errorf("help words %v; want ghost and plain still listed", names)
	}
}

// Intent 测什么「裸 `mingos` 与不认识的选项是用法错」:「各退 2，一行说明加 help 指针，不倒整页用法」
// (开发标准 3.3, 3.6). Oracle: exit 2, one JSON error object with code usage
// on one line, a hint holding `mingos --help`, no help document in it
// (no words, no exit_codes), stderr silent, nothing started.
func TestBareCallAndUnknownOptionsAreUsageErrors(t *testing.T) {
	w := newWorld(t)
	w.manifest("fakecomp", built.fake, "fake")
	for _, args := range [][]string{{}, {"--frobnicate"}, {"-z"}, {"--version=1"}, {"--frobnicate", "fake"}} {
		t.Run(strings.Join(append([]string{"mingos"}, args...), " "), func(t *testing.T) {
			w := w.with(t)
			r := w.run(w.env(), args...)
			if r.code != 2 {
				t.Errorf("exit %d; want 2\n%s%s", r.code, r.stdout, r.stderr)
			}
			obj := r.errorObject(t, "usage")
			if !strings.Contains(str(t, obj, "hint"), "mingos --help") {
				t.Errorf("hint %s does not point to mingos --help", obj["hint"])
			}
			if strings.Contains(str(t, obj, "message"), "\n") {
				t.Errorf("message %s is more than one line", obj["message"])
			}
			for _, k := range []string{"words", "exit_codes"} {
				if _, ok := obj[k]; ok {
					t.Errorf("usage error carries %q: the whole help was dumped", k)
				}
			}
			if s := w.starts(); len(s) != 0 {
				t.Errorf("a usage error started a component")
			}
			// 开发标准 3.6「参数名拼错时，报错里给出全量可用清单」: the hint already
			// names --help, so --version is what shows the whole list is there.
			if len(args) > 0 && strings.HasPrefix(args[0], "-") && !strings.Contains(args[0], "=") {
				if j := string(r.stdout); !strings.Contains(j, "--version") {
					t.Errorf("an unknown option does not get the root's whole option list (--help, --version): %s", j)
				}
			}
		})
	}
}

// Plan 「五」第 1 样「退出码与错误」(intent:「做法照…第 1…样」): a word no manifest claims is a
// usage error (exit 2) when every manifest was read; with a broken or too
// new manifest in place it may be that one's word, so it is the
// registered runtime code. Both say word_not_found and echo the components
// directory (R2). Oracle: the exit code, the error code, the directory
// path in the error object; nothing started.
func TestAWordNobodyClaimsIsAUsageErrorUnlessAManifestIsBroken(t *testing.T) {
	w := newWorld(t)
	w.manifest("fakecomp", built.fake, "fake")
	r := w.run(w.env(), "nosuch")
	if r.code != 2 {
		t.Errorf("unclaimed word, every manifest readable: exit %d; want 2", r.code)
	}
	obj := r.errorObject(t, "word_not_found")
	if j := mustJSON(obj); !strings.Contains(j, w.components()) {
		t.Errorf("error object %s does not echo the components directory %s", j, w.components())
	}
	// 开发标准 3.5「`-h` / `--help` 在…`--` 之前…拦截」: after a leading --, --help is a
	// word like any other — here one nobody can claim — not the root's help.
	r = w.run(w.env(), "--", "--help")
	if r.code != 2 {
		t.Errorf("mingos -- --help exited %d; want 2 (a word nobody claims), not the root's help", r.code)
	}
	if _, isHelp := r.one(t)["exit_codes"]; isHelp {
		t.Errorf("mingos -- --help printed the root's help: %s", r.stdout)
	}
	w.writeManifest("cut.json", `{"min_reader_version": 1, "prog`)
	r = w.run(w.env(), "nosuch")
	r.errorObject(t, "word_not_found")
	r.exitsRegisteredFailure(t)
	if s := w.starts(); len(s) != 0 {
		t.Errorf("an unclaimed word started a component")
	}
}

// Plan 「五」第 1 样「根怎么取不到组件目录」: without HOME there is no
// components directory to read (basedir.ErrUnset in process). Oracle: a
// word then fails with components_dir_unreadable and the registered
// runtime code, not a silent guess.
func TestWithoutAnyHomeAWordFailsLoudly(t *testing.T) {
	w := newWorld(t)
	r := w.run([]string{"PATH=/usr/bin:/bin", "TMPDIR=" + w.tmp, "FAKE_LOG=" + w.log}, "anyword")
	r.errorObject(t, "components_dir_unreadable")
	r.exitsRegisteredFailure(t)
}

// 开发标准 3.5 「`-h` / `--help`…先于一切校验与副作用，退 0 到 stdout」 (intent:「根只认
// `-h`/`--help`」). Oracle: -h gives the same document as --help.
func TestShortHelpIsTheSameDocument(t *testing.T) {
	w := newWorld(t)
	w.manifest("alpha", built.fake, "x")
	long := w.help(w.env())
	r := w.run(w.env(), "-h")
	if r.code != 0 {
		t.Fatalf("mingos -h exited %d", r.code)
	}
	if short := r.one(t); !reflect.DeepEqual(short, long) {
		t.Errorf("mingos -h = %s\nmingos --help = %s", mustJSON(short), mustJSON(long))
	}
}

// 开发标准 2.3「能做进程替换的根做进程替换」and 3.1: the root replaces itself with
// the component, and what it changed in its own process for itself must not
// reach the component — here the handling of a broken pipe. Oracle: a real
// program, /usr/bin/yes, forwarded to and read until its reader goes away:
// it must end by SIGPIPE, as when started directly (code review r1: with the
// signal ignored it gets EPIPE instead, prints an error and exits 1).
func TestAForwardedComponentKeepsTheDefaultBrokenPipeHandling(t *testing.T) {
	if _, err := os.Stat("/usr/bin/yes"); err != nil {
		t.Fatalf("this test needs /usr/bin/yes: %v", err)
	}
	w := newWorld(t)
	w.manifest("yes", "/usr/bin/yes", "yes")
	cmd := exec.Command(built.mingos, "yes")
	cmd.Env = w.env()
	cmd.Dir = w.cwd
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var errb strings.Builder
	cmd.Stderr = &errb
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := out.Read(buf); err != nil {
		t.Fatalf("reading what yes writes: %v", err)
	}
	_ = out.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-time.After(20 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("yes did not end within 20s after its reader went away")
	}
	ws, ok := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !ok || !ws.Signaled() || ws.Signal() != syscall.SIGPIPE {
		t.Errorf("forwarded yes ended with %v (stderr %q); want it killed by SIGPIPE like yes started directly", err, errb.String())
	}
}

// 开发标准 4.3 of the tests and 「高频入口有机器量的预算」: every word typed goes
// through the root, which starts in milliseconds while it links little. Oracle:
// at most 100 packages, the root's own among them, as go list counts them for
// this system; the merge queue counts for each.
func TestTheRootLinksAtMostAHundredPackages(t *testing.T) {
	cmd := exec.Command(goBin(), "list", "-deps", ".")
	cmd.Env = goEnv(t.TempDir())
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if n := len(strings.Fields(string(out))); n < 10 || n > 100 {
		t.Errorf("the root links %d packages; want at most 100", n)
	}
}
