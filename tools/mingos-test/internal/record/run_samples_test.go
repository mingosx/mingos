package record_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mingosx/mingos/tools/mingos-test/internal/record"
)

// Intent 怎么做「记录是别人会读的落盘数据：格式带版本、写进 `FORMAT.md`、在入口自述里报出」; 测什么
// 「格式带版本、写进 `FORMAT.md`、在入口自述里报出」. The tester ruled that the run
// record is published like the pass record, description plus samples (test
// standard 5.2「格式由它的主人发布——格式说明加样本，带版本」, dev standard 2.2):
// a format whose only description is one implementation leaves every other
// reader — and the next version of this program reading what this one left —
// to guess.
// Oracle: FORMAT.md names the run record format; every sample under
// samples/run is named after what reading it must give — ok*.json reads
// (a write time, a run_id, at least one passed test), unparsable*.json and
// too_new*.json are refused with that problem, the words the pass record's
// samples use — and each of the three is published at least once; the file
// the store itself writes for a run reads like an ok sample and gives back
// what was written (both sides of the format meet on the same reader). The
// self-description half (help's formats) is witnessed at the command
// boundary in cmd/mingos-test.
func TestPublishedRunSamplesReadAsTheirNamesSay(t *testing.T) {
	desc, err := os.ReadFile("FORMAT.md")
	if err != nil {
		t.Fatalf("the format description beside the package: %v", err)
	}
	if !strings.Contains(string(desc), record.RunFormatName) {
		t.Errorf("FORMAT.md does not name %q", record.RunFormatName)
	}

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
		r, err := record.DecodeRun(data)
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

	s, _ := recordStore(t)
	passed := []record.Test{{Package: "sample.invalid/p", Test: "TestZqvA", Tier: 1}, {Package: "sample.invalid/p", Test: "TestZqvB", Tier: 2}}
	in := record.RunRecord{Written: recordT0, Run: record.RunResult{RunID: "zqv-run-one", Seed: 7, Parallelism: 3, Passed: passed}}
	if err := s.WriteRun(record.RunKey{Key: recordKey(), Tiers: []int{1, 2}}, in); err != nil {
		t.Fatalf("WriteRun: %v", err)
	}
	_, data := recordOnlyFile(t, s.Dir)
	r, err := record.DecodeRun(data)
	if err != nil {
		t.Fatalf("the file WriteRun left does not read: %v\n%s", err, data)
	}
	if !r.Written.Equal(recordT0) || r.Run.RunID != "zqv-run-one" || r.Run.Seed != 7 || r.Run.Parallelism != 3 || !slices.Equal(r.Run.Passed, passed) {
		t.Errorf("the file WriteRun left reads as %+v; want Written %v, run_id zqv-run-one, seed 7, parallelism 3, passed %v", r, recordT0, passed)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("the file WriteRun left is not a JSON object: %v", err)
	}
	for _, f := range []string{"min_reader_version", "min_writer_version", "key", "written"} {
		if _, ok := fields[f]; !ok {
			t.Errorf("the file WriteRun left has no %q field: %s", f, data)
		}
	}
	var w int
	if err := json.Unmarshal(fields["min_writer_version"], &w); err != nil || w != record.RunFormatVersion {
		t.Errorf("min_writer_version %s; want %d", fields["min_writer_version"], record.RunFormatVersion)
	}
}
