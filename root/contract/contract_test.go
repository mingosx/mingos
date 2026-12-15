//go:build unix

package contract_test

// Tests of the manifest format and the dispatch variables, at their owner:
// the root's contract package (test standard 2.1). The manifests are
// written out byte for byte here; the "unparsable" one is a good manifest
// cut short, not a made-up shape (test standard 1.4).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/basedir"
)

const known = contract.FormatVersion

func manifestJSON(reader, writer int, program, extra string, words ...string) string {
	ws := ""
	for i, w := range words {
		if i > 0 {
			ws += ", "
		}
		ws += fmt.Sprintf(`{"name": %q, "description": "says %s"}`, w, w)
	}
	return fmt.Sprintf(`{"min_reader_version": %d, "min_writer_version": %d, "program": %q, "words": [%s]%s}`,
		reader, writer, program, ws, extra)
}

// Intent:「清单坏了只隔离那一张」(the manifest-level half) and plan 「五」第 1 样
// 「根怎么判一张清单」. Oracle: the rules as the plan words them — a good
// manifest decodes to its program and words; the others come back as a
// *contract.Error whose Problem is the literal code help will show.
func TestDecodeJudgesOneManifest(t *testing.T) {
	good := manifestJSON(known, known, "/opt/c/bin/c", "", "context", "a1")
	m, err := contract.Decode([]byte(good))
	if err != nil {
		t.Fatalf("good manifest: %v\n%s", err, good)
	}
	wantWords := []contract.Word{{Name: "context", Description: "says context"}, {Name: "a1", Description: "says a1"}}
	if m.Program != "/opt/c/bin/c" || !reflect.DeepEqual(m.Words, wantWords) {
		t.Errorf("good manifest decoded to %+v; want program /opt/c/bin/c and words %+v", m, wantWords)
	}

	rows := []struct {
		name string
		data string
		want contract.Problem
	}{
		{"cut short (an install interrupted half way) is unparsable", good[:len(good)/2], "unparsable"},
		{"empty file is unparsable", "", "unparsable"},
		// 开发标准 4.1「落盘格式带版本」: without its versions a manifest says
		// nothing about who can read it (review r2 L6).
		{"no version fields is unparsable", `{"program": "/opt/c/bin/c", "words": [{"name": "context", "description": "c"}]}`, "unparsable"},
		{"min_reader_version above the known version is too new",
			manifestJSON(known+1, known+1, "/opt/c/bin/c", "", "context"), "too_new"},
		// 开发标准 4.1「版本检查先于结构校验」: the version decides before the
		// shape does, so a newer format whose fields look wrong to us is
		// still "too new", not broken.
		{"too new wins over a structure this version cannot read",
			fmt.Sprintf(`{"min_reader_version": %d, "min_writer_version": %d, "program": 5, "words": "x"}`, known+1, known+1), "too_new"},
		{"unknown field in a manifest not written by a newer version",
			manifestJSON(known, known, "/opt/c/bin/c", `, "icon": "c.png"`, "context"), "unknown_field"},
		{"relative program", manifestJSON(known, known, "bin/c", "", "context"), "program_not_absolute"},
		// Intent 测什么「词只用小写字母加数字」:「大写开头、带连字符、带中文、数字开头的词各判坏」.
		{"word starting upper case", manifestJSON(known, known, "/opt/c/bin/c", "", "Context"), "invalid_word"},
		{"word with a hyphen", manifestJSON(known, known, "/opt/c/bin/c", "", "my-tool"), "invalid_word"},
		{"word in Chinese", manifestJSON(known, known, "/opt/c/bin/c", "", "上下文"), "invalid_word"},
		{"word starting with a digit", manifestJSON(known, known, "/opt/c/bin/c", "", "1st"), "invalid_word"},
		// Samples where the obvious wrong rule (first letter a-z, no hyphen,
		// ASCII only) and the right one disagree.
		{"word with an underscore", manifestJSON(known, known, "/opt/c/bin/c", "", "my_tool"), "invalid_word"},
		{"word with an upper-case letter inside", manifestJSON(known, known, "/opt/c/bin/c", "", "aB"), "invalid_word"},
		{"word with a dot", manifestJSON(known, known, "/opt/c/bin/c", "", "a.b"), "invalid_word"},
		{"empty word", manifestJSON(known, known, "/opt/c/bin/c", "", ""), "invalid_word"},
		{"one bad word among good ones", manifestJSON(known, known, "/opt/c/bin/c", "", "context", "Bad"), "invalid_word"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			_, err := contract.Decode([]byte(r.data))
			var e *contract.Error
			if !errors.As(err, &e) {
				t.Fatalf("Decode error %v (%T); want a *contract.Error with problem %q\n%s", err, err, r.want, r.data)
			}
			if e.Problem != r.want {
				t.Errorf("problem %q; want %q\n%s", e.Problem, r.want, r.data)
			}
		})
	}
}

// Plan 「五」第 1 样: 「写者版本高而读者版本不高的，照常用、不认识的项忽略」(开发标准 4.1).
// Oracle: a manifest written by a newer version that old readers may still
// read decodes, its unknown field ignored, its known fields intact — the
// same unknown field that the previous test showed is refused when the
// writer is not newer.
func TestNewerWriterUnknownFieldIsIgnored(t *testing.T) {
	data := manifestJSON(known, known+1, "/opt/c/bin/c", `, "icon": "c.png"`, "context")
	m, err := contract.Decode([]byte(data))
	if err != nil {
		t.Fatalf("Decode: %v\n%s", err, data)
	}
	if m.Program != "/opt/c/bin/c" || len(m.Words) != 1 || m.Words[0].Name != "context" {
		t.Errorf("decoded %+v; want program /opt/c/bin/c and the word context", m)
	}
}

// Plan 「五」第 1 样「去哪找」: Mac and Linux keep manifests in
// <XDG_DATA_HOME or ~/.local/share>/mingos/components; R2: the source of
// the base, and a relative XDG_DATA_HOME being ignored, are echoed.
// Oracle: paths written out by hand; the source fields come from the base
// directory unchanged.
func TestComponentsDirSitsUnderTheDataBase(t *testing.T) {
	rows := []struct {
		name string
		env  basedir.Env
		want basedir.Dir
	}{
		{"XDG_DATA_HOME set", basedir.Env{Home: "/home/u", XDGDataHome: "/srv/data"},
			basedir.Dir{Path: "/srv/data/mingos/components", Source: "XDG_DATA_HOME"}},
		{"relative XDG_DATA_HOME ignored", basedir.Env{Home: "/home/u", XDGDataHome: "rel"},
			basedir.Dir{Path: "/home/u/.local/share/mingos/components", Source: "HOME", Ignored: "XDG_DATA_HOME"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got, err := contract.ComponentsDir(r.env)
			if err != nil || got.Path != r.want.Path || got.Source != r.want.Source || got.Ignored != r.want.Ignored {
				t.Errorf("ComponentsDir(%+v) = %+v, %v; want %+v", r.env, got, err, r.want)
			}
		})
	}
}

// Intent 测什么「转圈的，到第 8 层拦下」:「组件进程里看不到层数与约定版本两个变量」; [裁]
// 2026-12-15 01:30 ①: the contract hands components a pure function that
// reads both and returns the environment without them. Oracle: R1 — a
// component reads the variables, then neither is left for what it starts;
// every other variable keeps its place.
func TestTakeReadsTheDispatchAndLeavesNeitherVariableBehind(t *testing.T) {
	env := []string{"A=1", contract.EnvDepth + "=3", "B=2", contract.EnvVersion + "=" + contract.Version, "C=x=y"}
	d, rest := contract.Take(env)
	if !d.Present || d.Depth != 3 || d.Version != contract.Version {
		t.Errorf("Take read %+v; want present, depth 3, version %s", d, contract.Version)
	}
	if wantRest := []string{"A=1", "B=2", "C=x=y"}; !reflect.DeepEqual(rest, wantRest) {
		t.Errorf("Take left %q; want %q (both dispatch variables gone, the rest in order)", rest, wantRest)
	}

	plain := []string{"A=1", "B=2"}
	d, rest = contract.Take(plain)
	if d.Present || !reflect.DeepEqual(rest, plain) {
		t.Errorf("Take on an environment the root did not set = %+v, %q; want the zero Dispatch and the environment unchanged", d, rest)
	}
}

// Intent 怎么做:「`contract/`（清单格式说明、样本、读写清单的那一段与组件目录位置，给以后的组件引用）」;
// 开发标准 2.2「契约 = 主人发布的机器可读格式说明…加一组主人发布的样本」. Oracle: the samples
// the format owner publishes in root/contract/samples/ say their own
// outcome by their name — ok*.json must decode, <problem>*.json must be
// refused with that problem — and there is at least one good sample and one
// for each problem this version knows.
func TestPublishedSamplesDecodeToTheOutcomeTheirNameStates(t *testing.T) {
	dir := filepath.Join("samples")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("the contract's published samples (root/contract/samples): %v", err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		outcome := strings.TrimSuffix(name, ".json")
		if i := strings.IndexAny(outcome, "-."); i >= 0 {
			outcome = outcome[:i]
		}
		seen[outcome] = true
		_, err = contract.Decode(data)
		var ce *contract.Error
		switch {
		case outcome == "ok":
			if err != nil {
				t.Errorf("sample %s is named ok but Decode refuses it: %v", name, err)
			}
		case errors.As(err, &ce):
			if string(ce.Problem) != outcome {
				t.Errorf("sample %s: problem %q; its name says %q", name, ce.Problem, outcome)
			}
		default:
			t.Errorf("sample %s: Decode returned %v; its name says it is refused with %q", name, err, outcome)
		}
	}
	for _, want := range []string{"ok", "unparsable", "too_new", "unknown_field", "program_not_absolute", "invalid_word"} {
		if !seen[want] {
			t.Errorf("no published sample for %q in root/contract/samples", want)
		}
	}
}

// Intent 怎么做:「`contract/`（清单格式说明、样本…）」; plan 第 1 样「给组件的四句要求（写进格式
// 说明）」and R1: a component reads the depth and the contract version and
// removes them (Take) — without that sentence the first component's author
// does not know, and nested sessions pile the depth up to the limit (review
// r3 L8). Oracle: the format description root/contract/FORMAT.md exists and
// names both variables, the version fields and Take.
func TestFormatDescriptionTellsComponentsTheRules(t *testing.T) {
	data, err := os.ReadFile("FORMAT.md")
	if err != nil {
		t.Fatalf("the manifest format description root/contract/FORMAT.md: %v", err)
	}
	for _, must := range []string{contract.EnvDepth, contract.EnvVersion, "min_reader_version", "min_writer_version", "Take"} {
		if !strings.Contains(string(data), must) {
			t.Errorf("FORMAT.md does not mention %s", must)
		}
	}
}

// Plan 第 1 样「`words`（它认领的词与各一句话说明，可以为空）」(review r4 L2). Oracle: a
// manifest claiming no word decodes, with no words.
func TestAManifestClaimingNoWordIsGood(t *testing.T) {
	m, err := contract.Decode([]byte(manifestJSON(known, known, "/opt/c/bin/c", "")))
	if err != nil || len(m.Words) != 0 || m.Program != "/opt/c/bin/c" {
		t.Errorf("a manifest claiming no words: %+v, %v; want it decoded with its program and no words", m, err)
	}
}

// 开发标准 4.1「跨语言交换的 JSON…写方不产生重复键，读方入口遇到即拒」(code review r2
// 低3; test reviews r9–r11 found one cell missing after another, so the
// cells are generated, not listed): which copy wins differs between
// readers, so a manifest holding any key twice is unparsable. Oracle: a
// good manifest, and for each key it holds below the version fields — at
// the top and inside a word — the same manifest with that key once more at
// the end of its object (after words, too), with another valid value;
// written by this version and by a newer one, whose manifests are otherwise
// read. Control: the manifests without the repeat decode. Repeated version
// fields are not covered: whether they are too new or unparsable is not
// settled.
func TestAKeyTwiceAnywhereIsUnparsable(t *testing.T) {
	type field struct{ key, value string }
	build := func(writer int, top, word []field) string {
		var ws []string
		for _, f := range word {
			ws = append(ws, fmt.Sprintf("%q: %s", f.key, f.value))
		}
		parts := []string{
			fmt.Sprintf(`"min_reader_version": %d`, known), fmt.Sprintf(`"min_writer_version": %d`, writer),
		}
		for i, f := range top {
			v := f.value
			if f.key == "words" && i < 2 {
				v = "[{" + strings.Join(ws, ", ") + "}]" // the first words holds the word; a repeat keeps its own value
			}
			parts = append(parts, fmt.Sprintf("%q: %s", f.key, v))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	top := []field{{"program", `"/opt/c/bin/c"`}, {"words", ""}}
	word := []field{{"name", `"context"`}, {"description", `"says context"`}}
	again := map[string]string{"program": `"/opt/other/bin/o"`, "words": `[]`, "name": `"other"`, "description": `"says other"`}
	for _, writer := range []int{known, known + 1} {
		if _, err := contract.Decode([]byte(build(writer, top, word))); err != nil {
			t.Fatalf("control: the manifest without a repeat (writer %d) is refused: %v", writer, err)
		}
		for _, f := range top {
			data := build(writer, append(slices.Clone(top), field{f.key, again[f.key]}), word)
			expectProblem(t, fmt.Sprintf("writer %d, %q twice at the top", writer, f.key), data, "unparsable")
		}
		for _, f := range word {
			data := build(writer, top, append(slices.Clone(word), field{f.key, again[f.key]}))
			expectProblem(t, fmt.Sprintf("writer %d, %q twice inside a word", writer, f.key), data, "unparsable")
		}
		// A repeat whose value the later checks would refuse on its own: the
		// repeat is still what is wrong, and what help must say (review r12).
		data := build(writer, append(slices.Clone(top), field{"program", `"rel"`}), word)
		expectProblem(t, fmt.Sprintf("writer %d, program twice, the second relative", writer), data, "unparsable")
	}
}

func expectProblem(t *testing.T, name, data string, want contract.Problem) {
	t.Helper()
	_, err := contract.Decode([]byte(data))
	var e *contract.Error
	if !errors.As(err, &e) || e.Problem != want {
		t.Errorf("%s: Decode error %v; want problem %q\n%s", name, err, want, data)
	}
}
