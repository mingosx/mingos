package record_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mingosx/mingos/tools/mingos-test/internal/record"
)

// rrWriteRun has a fresh store write in as one run record and returns the
// bytes of the file it left.
func rrWriteRun(t *testing.T, in record.RunRecord) []byte {
	t.Helper()
	s, _ := recordStore(t)
	if err := s.WriteRun(record.RunKey{Key: recordKey(), Tiers: []int{1, 2}}, in); err != nil {
		t.Fatalf("WriteRun: %v", err)
	}
	_, data := recordOnlyFile(t, s.Dir)
	return data
}

// rrRunInput is a run record with every field of the run set, written at a
// time other than the store's clock (recordT0).
func rrRunInput() record.RunRecord {
	return record.RunRecord{
		Written: recordT0.Add(-48 * time.Hour),
		Run: record.RunResult{
			RunID:            "zqv-run-one",
			Seed:             7,
			Parallelism:      3,
			Passed:           []record.Test{{Package: "sample.invalid/p", Test: "TestZqvA", Tier: 1}, {Package: "sample.invalid/p", Test: "TestZqvB", Tier: 2}},
			PlatformExcluded: []record.Test{{Package: "sample.invalid/p", Test: "TestZqvOnWindows", Tier: 1}},
			OutOfScope:       []record.Test{{Package: "sample.invalid/p", Test: "TestZqvDeep", Tier: 3}},
			SwitchedOff:      []record.SwitchedOff{{Package: "sample.invalid/p", Test: "TestZqvSwitched", Variable: "ZQV_SWITCH"}},
		},
	}
}

// rrDecodeRun is record.DecodeRun with a panic turned into an error, so one
// bad file does not take the package's other tests down with it.
func rrDecodeRun(data []byte) (r record.RunRecord, err error, panicked any) {
	defer func() { panicked = recover() }()
	r, err = record.DecodeRun(data)
	return r, err, nil
}

// Intent 怎么做「记录是别人会读的落盘数据：格式带版本、写进 `FORMAT.md`、在入口自述里报出」; 测什么
// 「格式带版本、写进 `FORMAT.md`、在入口自述里报出」. The tester ruled that the run
// record is published like the pass record, description plus samples (test
// standard 5.2「格式由它的主人发布——格式说明加样本，带版本」, dev standard 2.2):
// a format whose only description is one implementation leaves every other
// reader — and the next version of this program reading what this one left —
// to guess.
// Oracle: every sample under samples/run is named after what reading it
// must give — ok*.json reads (a write time, a run_id, at least one passed
// test), unparsable*.json and too_new*.json are refused with that problem,
// the words the pass record's samples use — and each of the three is
// published at least once. The file the store itself writes for a run reads
// like an ok sample and gives back all it was given, every list included,
// stamped by the store's clock, not with the time the caller passed (WriteRun:
// "stamped with s.Now()"; review r6 L1, L2). FORMAT.md states the version
// the writer really writes — in its list of formats (「`<name>`, version N」,
// as help's formats pairs name and version) and in the heading of the run
// record's own section — and that section names every field the writer
// writes, at the top and in run (review r6 M2: the version and the fields
// are compared with the written file, not with the program's constant).
// The self-description half (help's formats) is witnessed at the command
// boundary in cmd/mingos-test.
func TestPublishedRunSamplesReadAsTheirNamesSay(t *testing.T) {
	dir := filepath.Join("samples", "run")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("%s: %v", dir, err)
	}
	seen := map[string]int{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		r, err, p := rrDecodeRun(data)
		if p != nil {
			t.Errorf("%s: DecodeRun panicked: %v", name, p)
			continue
		}
		var re *record.Error
		switch {
		case strings.HasPrefix(name, "ok"):
			seen["ok"]++
			if err != nil {
				t.Errorf("%s: %v; want it read", name, err)
			} else if r.Written.IsZero() || r.Run.RunID == "" || len(r.Run.Passed) == 0 {
				t.Errorf("%s read as %+v; want a write time, a run_id and at least one passed test", name, r)
			}
		case strings.HasPrefix(name, string(record.ProblemTooNew)):
			seen["too_new"]++
			if !errors.As(err, &re) || re.Problem != record.ProblemTooNew {
				t.Errorf("%s: error %v; want problem %s", name, err, record.ProblemTooNew)
			}
		case strings.HasPrefix(name, string(record.ProblemUnparsable)):
			seen["unparsable"]++
			if !errors.As(err, &re) || re.Problem != record.ProblemUnparsable {
				t.Errorf("%s: error %v; want problem %s", name, err, record.ProblemUnparsable)
			}
		default:
			t.Errorf("sample %s is not named after an outcome (ok*, %s*, %s*)", name, record.ProblemUnparsable, record.ProblemTooNew)
		}
	}
	for _, class := range []string{"ok", "unparsable", "too_new"} {
		if seen[class] == 0 {
			t.Errorf("no %s sample published under %s", class, dir)
		}
	}

	in := rrRunInput()
	data := rrWriteRun(t, in)
	r, err := record.DecodeRun(data)
	if err != nil {
		t.Fatalf("the file WriteRun left does not read: %v\n%s", err, data)
	}
	if !r.Written.Equal(recordT0) {
		t.Errorf("the file WriteRun left was written at %v; want the store's clock %v, not the %v the caller passed", r.Written, recordT0, in.Written)
	}
	got, want := r.Run, rrRunInput().Run // a fresh copy: a writer that changed what it was handed in place must not change the answer too (review r7 L1)
	if got.RunID != want.RunID || got.Seed != want.Seed || got.Parallelism != want.Parallelism ||
		!slices.Equal(got.Passed, want.Passed) || !slices.Equal(got.PlatformExcluded, want.PlatformExcluded) ||
		!slices.Equal(got.OutOfScope, want.OutOfScope) || !slices.Equal(got.SwitchedOff, want.SwitchedOff) {
		t.Errorf("the file WriteRun left reads back as\n%+v\nwant what was written\n%+v", got, want)
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("the file WriteRun left is not a JSON object: %v", err)
	}
	for _, f := range []string{"min_reader_version", "min_writer_version", "key", "written", "run"} {
		if _, ok := fields[f]; !ok {
			t.Errorf("the file WriteRun left has no %q field: %s", f, data)
		}
	}
	var runFields map[string]json.RawMessage
	if err := json.Unmarshal(fields["run"], &runFields); err != nil {
		t.Fatalf("the file WriteRun left has no run object: %v\n%s", err, data)
	}
	var w int
	if err := json.Unmarshal(fields["min_writer_version"], &w); err != nil || w < 1 {
		t.Fatalf("min_writer_version %s; want an integer of at least 1", fields["min_writer_version"])
	}

	descBytes, err := os.ReadFile("FORMAT.md")
	if err != nil {
		t.Fatalf("the format description beside the package: %v", err)
	}
	desc := string(descBytes)
	listed := regexp.MustCompile("`" + regexp.QuoteMeta(record.RunFormatName) + "`, version ([0-9]+)").FindStringSubmatch(desc)
	if listed == nil {
		t.Errorf("FORMAT.md does not list `%s`, version N among its formats", record.RunFormatName)
	} else if n, _ := strconv.Atoi(listed[1]); n != w {
		t.Errorf("FORMAT.md lists `%s`, version %d; the writer writes min_writer_version %d", record.RunFormatName, n, w)
	}
	section, heading := "", ""
	lines := strings.Split(desc, "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "## ") && strings.Contains(strings.ToLower(l), "run record") {
			heading = l
			end := len(lines)
			for j := i + 1; j < len(lines); j++ {
				if strings.HasPrefix(lines[j], "## ") {
					end = j
					break
				}
			}
			section = strings.Join(lines[i+1:end], "\n")
			break
		}
	}
	if heading == "" {
		t.Fatalf("FORMAT.md has no section (## …) on the run record")
	}
	if m := regexp.MustCompile(`format version ([0-9]+)`).FindStringSubmatch(heading); m == nil {
		t.Errorf("FORMAT.md's run record section is headed %q; want it to say format version %d, the version the writer writes", heading, w)
	} else if n, _ := strconv.Atoi(m[1]); n != w {
		t.Errorf("FORMAT.md's run record section is headed %q, format version %d; the writer writes min_writer_version %d (review r7 L2)", heading, n, w)
	}
	for _, f := range slices.Concat(slices.Sorted(maps.Keys(fields)), slices.Sorted(maps.Keys(runFields))) {
		if !strings.Contains(section, "`"+f+"`") {
			t.Errorf("FORMAT.md's run record section does not name the field `%s` the writer writes", f)
		}
	}
}

// Intent 怎么做「记录过期不认；记录坏了不认、照跑，照判决现有的处置留痕」(测什么「记录坏了不认、照跑」);
// FORMAT.md「any listed field missing」is unparsable.
// Oracle: test standard 1.6「约束由几个独立条件合取时，每个条件要有一条只违反它的反例」and 1.4
// 「坏样本从真数据破坏出来」(review r6 M1): take the file the store itself wrote
// and break exactly one of these parts of it — an envelope field
// (min_reader_version, min_writer_version, key, written), run, its run_id,
// passed, platform_excluded, out_of_scope, switched_off: gone or null, run_id
// or passed empty — and DecodeRun refuses it as unparsable, without a
// panic (a reader that falls over on a bad record does not run instead).
// Not covered here (review r7 M1, ruled out of this card): a scalar inside
// run (seed, parallelism) or inside a list entry (package, test, tier,
// variable) gone, or a null list entry.
// The unbroken file reads, so each row fails only for what it broke.
func TestRunRecordMissingAnEnvelopeFieldTheRunItsIDOrAListIsUnparsable(t *testing.T) {
	data := rrWriteRun(t, rrRunInput())
	if _, err := record.DecodeRun(data); err != nil {
		t.Fatalf("the unbroken file does not read: %v\n%s", err, data)
	}
	edit := func(t *testing.T, change func(top, run map[string]any)) []byte {
		t.Helper()
		var top map[string]any
		if err := json.Unmarshal(data, &top); err != nil {
			t.Fatal(err)
		}
		run, _ := top["run"].(map[string]any)
		change(top, run)
		out, err := json.Marshal(top)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	rows := []struct {
		name   string
		change func(top, run map[string]any)
	}{
		{"min_reader_version missing", func(top, _ map[string]any) { delete(top, "min_reader_version") }},
		{"min_writer_version missing", func(top, _ map[string]any) { delete(top, "min_writer_version") }},
		{"key missing", func(top, _ map[string]any) { delete(top, "key") }},
		{"written missing", func(top, _ map[string]any) { delete(top, "written") }},
		{"run missing", func(top, _ map[string]any) { delete(top, "run") }},
		{"run null", func(top, _ map[string]any) { top["run"] = nil }},
		{"run_id missing", func(_, run map[string]any) { delete(run, "run_id") }},
		{"run_id empty", func(_, run map[string]any) { run["run_id"] = "" }},
		{"passed missing", func(_, run map[string]any) { delete(run, "passed") }},
		{"passed empty", func(_, run map[string]any) { run["passed"] = []any{} }},
		{"passed null", func(_, run map[string]any) { run["passed"] = nil }},
		{"platform_excluded missing", func(_, run map[string]any) { delete(run, "platform_excluded") }},
		{"platform_excluded null", func(_, run map[string]any) { run["platform_excluded"] = nil }},
		{"out_of_scope missing", func(_, run map[string]any) { delete(run, "out_of_scope") }},
		{"out_of_scope null", func(_, run map[string]any) { run["out_of_scope"] = nil }},
		{"switched_off missing", func(_, run map[string]any) { delete(run, "switched_off") }},
		{"switched_off null", func(_, run map[string]any) { run["switched_off"] = nil }},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			broken := edit(t, row.change)
			_, err, p := rrDecodeRun(broken)
			if p != nil {
				t.Fatalf("DecodeRun panicked: %v\n%s", p, broken)
			}
			var re *record.Error
			if !errors.As(err, &re) || re.Problem != record.ProblemUnparsable {
				t.Errorf("error %v; want problem %s\n%s", err, record.ProblemUnparsable, broken)
			}
		})
	}
}
