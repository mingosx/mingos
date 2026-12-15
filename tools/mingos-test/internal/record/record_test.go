package record_test

// Tests of the pass record at its owner, in process (test standard 2.1):
// the store's key, its clock, what it leaves on disk, and the published
// format. The verdict's own use of it (rerun, readings) is witnessed at the
// command boundary in cmd/mingos-test.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mingosx/mingos/shared/testseal"
	"github.com/mingosx/mingos/tools/mingos-test/internal/record"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// recordT0 lies well before any real clock this runs on: a store that went
// by the file's modification time instead of the time the record holds
// would see a record written "in the future" and never let it expire.
var recordT0 = time.Date(2020, 1, 1, 12, 0, 0, 0, time.UTC)

type recordClock struct{ now time.Time }

func (c *recordClock) Now() time.Time { return c.now }

// recordGoEnv stands for go's settings as the key takes them (the [裁] that
// replaced 12:58): GOVERSION, GOOS and GOARCH, then the whole of
// `go env -changed -json` as Go 1.27.4 prints it on a Mac when the caller
// gave GOCACHE (with GOTOOLCHAIN as the entry pins it). How the verdict
// lays the four out is its own business; the store takes the bytes.
const recordGoEnv = `go1.27.4 darwin arm64
{
	"GOCACHE": "/tmp/cache",
	"GOFLAGS": "",
	"GOTOOLCHAIN": "local"
}
`

func recordKey() record.Key {
	return record.Key{
		Tree:       "3b18e512dba79e4c8300dd08aeb37f8e728b8dad",
		GoEnv:      []byte(recordGoEnv),
		Env:        map[string]string{"PATH": "/usr/bin:/bin", "GOCACHE": "/tmp/cache"},
		WordsGiven: true,
		Words:      []byte("zqfakeone\nzqfaketwo\n"),
	}
}

func recordStore(t *testing.T) (record.Store, *recordClock) {
	t.Helper()
	c := &recordClock{now: recordT0}
	return record.Store{Dir: filepath.Join(t.TempDir(), "mingos", "test"), Now: c.Now}, c
}

func recordFind(t *testing.T, s record.Store, k record.Key) record.Found {
	t.Helper()
	f, err := s.Find(k)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	return f
}

// recordFiles lists the regular files under dir, by path.
func recordFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			files[p] = data
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("walking %s: %v", dir, err)
	}
	return files
}

// recordOnlyFile returns the one file a single Write left.
func recordOnlyFile(t *testing.T, dir string) (string, []byte) {
	t.Helper()
	files := recordFiles(t, dir)
	if len(files) != 1 {
		names := slices.Sorted(maps.Keys(files))
		t.Fatalf("store holds %d files after one Write; want exactly one (one file per record): %v", len(files), names)
	}
	for p, d := range files {
		return p, d
	}
	return "", nil
}

// Intent 测什么「有期限（7 天）」:「记录写下的时刻早于 7 天的（时钟由测试传入）不认、重跑；7 天
// 以内的认」; 怎么做「带它自己写下的时刻，超过 7 天不再认」.
// Oracle: test standard 5.2「按记录自己写下的时刻算」— the store's clock stamps
// the record; Find by the same clock counts the age. Margins of an hour
// either side of seven days: the boundary itself is not promised. An
// expired record still says which attempt it was, so the next real run can
// number itself.
func TestRecordIsRecognisedForSevenDaysByTheClockPassedIn(t *testing.T) {
	s, c := recordStore(t)
	k := recordKey()
	if err := s.Write(k, record.Record{Attempt: 1}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	// Review r1 of the code, mutation M6: a record that says it was written
	// after now cannot tell its age; taken as fresh it would outlive the
	// seven days by however far ahead the writer's clock was.
	c.now = recordT0.Add(-time.Hour)
	if f := recordFind(t, s, k); f.Status == record.Hit {
		t.Errorf("a record written an hour after now: status Hit; want it not recognised")
	}
	c.now = recordT0.Add(record.MaxAge - time.Hour)
	f := recordFind(t, s, k)
	if f.Status != record.Hit {
		t.Fatalf("an hour short of seven days: status %v; want Hit", f.Status)
	}
	if !f.Record.Written.Equal(recordT0) || f.Record.Attempt != 1 {
		t.Errorf("found record %+v; want Written %v (the store's clock at Write) and Attempt 1", f.Record, recordT0)
	}
	if record.MaxAge != 7*24*time.Hour {
		t.Errorf("MaxAge %v; want seven days (intent: 有期限（7 天）)", record.MaxAge)
	}
	c.now = recordT0.Add(record.MaxAge + time.Hour)
	f = recordFind(t, s, k)
	if f.Status != record.Expired {
		t.Fatalf("an hour past seven days: status %v; want Expired", f.Status)
	}
	if f.Record.Attempt != 1 {
		t.Errorf("expired record attempt %d; want 1, as written", f.Record.Attempt)
	}
}

// Intent 怎么做「通过记录的键：候选提交的树对象号……、Go 版本与目标系统、环境白名单里各值的
// 指纹……、私有词表内容的指纹（没给词表记为没给）……；种子不进键」, with the [裁] that
// replaced 12:58 (go's settings: GOVERSION, GOOS, GOARCH and the whole of
// go env -changed -json); 他要什么「通过记录的键要含私有词表的内容」.
// Oracle: test standard 5.2「键盖住测试真读的全部输入」— a key that differs in
// any one input finds no record of the base key; the same inputs find it.
// The pairs that a naive encoding confuses are here on purpose (test
// standard 1.4「样本取在正确的算法与最容易写出的错算法结果不同的地方」): fields run
// together, "k=v" lines that collide, values swapped between names, an
// empty list against none. Records of different keys live side by side:
// after all of them were written, the base key still finds its own.
func TestRecordKeyCoversEveryInputAndKeepsKeysApart(t *testing.T) {
	s, _ := recordStore(t)
	base := recordKey()
	if err := s.Write(base, record.Record{Attempt: 1}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	same := recordKey()
	same.Env = map[string]string{"GOCACHE": "/tmp/cache", "PATH": "/usr/bin:/bin"}
	if f := recordFind(t, s, same); f.Status != record.Hit {
		t.Fatalf("the same inputs: status %v; want Hit", f.Status)
	}
	rows := []struct {
		name string
		edit func(*record.Key)
	}{
		{"another tree", func(k *record.Key) { k.Tree = "4c29f623ecb80a5f9411ee19bfc48a9f839c9ebe" }},
		{"another Go version", func(k *record.Key) {
			k.GoEnv = []byte(strings.Replace(recordGoEnv, "go1.27.4", "go1.27.5", 1))
		}},
		{"another system", func(k *record.Key) {
			k.GoEnv = []byte(strings.Replace(recordGoEnv, "darwin", "linux", 1))
		}},
		{"a build tag in GOFLAGS", func(k *record.Key) {
			k.GoEnv = []byte(strings.Replace(recordGoEnv, `"GOFLAGS": ""`, `"GOFLAGS": "-tags=zqtag"`, 1))
		}},
		{"a whitelisted value changed", func(k *record.Key) { k.Env["PATH"] = "/usr/bin:/bin:/opt/x" }},
		{"a whitelisted variable added", func(k *record.Key) { k.Env["GOCOVERDIR"] = "/tmp/cover" }},
		{"a whitelisted variable gone", func(k *record.Key) { delete(k.Env, "GOCACHE") }},
		{"values swapped between two names", func(k *record.Key) {
			k.Env = map[string]string{"PATH": "/tmp/cache", "GOCACHE": "/usr/bin:/bin"}
		}},
		// Sorted "name=value" lines joined by newlines give the same text.
		{"one value holding what were two variables", func(k *record.Key) {
			k.Env = map[string]string{"GOCACHE": "/tmp/cache\nPATH=/usr/bin:/bin"}
		}},
		{"the word list content changed", func(k *record.Key) { k.Words = []byte("zqfakeone\nzqfakethree\n") }},
		{"no word list given", func(k *record.Key) { k.WordsGiven, k.Words = false, nil }},
		{"tree and go settings run together differently", func(k *record.Key) {
			k.Tree, k.GoEnv = base.Tree+recordGoEnv[:1], []byte(recordGoEnv[1:])
		}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			k := recordKey()
			r.edit(&k)
			if f := recordFind(t, s, k); f.Status == record.Hit {
				t.Errorf("key %+v found the record of %+v; want no Hit", k, base)
			}
			if err := s.Write(k, record.Record{Attempt: 1}); err != nil {
				t.Fatalf("Write: %v", err)
			}
		})
	}
	// An empty list given and no list at all are two keys. A store of its
	// own: the "no word list given" row above already wrote that key here
	// (the developer's stop, 2026-12-15: the first version asked for it in
	// this store and could never pass).
	{
		apart, _ := recordStore(t)
		empty, none := recordKey(), recordKey()
		empty.Words = nil
		none.WordsGiven, none.Words = false, nil
		if err := apart.Write(empty, record.Record{Attempt: 1}); err != nil {
			t.Fatalf("Write: %v", err)
		}
		if f := recordFind(t, apart, none); f.Status == record.Hit {
			t.Errorf("no word list found the record of an empty word list; want no Hit")
		}
		if f := recordFind(t, apart, empty); f.Status != record.Hit {
			t.Errorf("control: the empty word list's own key: status %v; want Hit", f.Status)
		}
	}
	if f := recordFind(t, s, base); f.Status != record.Hit {
		t.Errorf("after the other keys were written, the base key: status %v; want Hit (records of different keys live side by side)", f.Status)
	}
}

// Intent 怎么做「环境白名单里各值的指纹（不落明文）」and the private word list,
// which never goes into the public repository; the [裁] on go's settings
// 「不落明文」. Oracle: the bytes the store leaves under its
// directory hold none of the values the key was built from — not the
// whitelisted values, not the go settings, not one word of the list.
func TestRecordOnDiskHoldsNoPlainValueOfItsKey(t *testing.T) {
	s, _ := recordStore(t)
	k := recordKey()
	k.Env = map[string]string{"PATH": "/opt/zqplainpath/bin", "GOCACHE": "/zqplaincache"}
	k.Words = []byte("zqwordone\nzqwordtwo\n")
	k.GoEnv = []byte(strings.Replace(recordGoEnv, `"GOFLAGS": ""`, `"GOFLAGS": "-tags=zqgoflagtag"`, 1))
	if err := s.Write(k, record.Record{Attempt: 1}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	files := recordFiles(t, s.Dir)
	if len(files) == 0 {
		t.Fatalf("Write left no file under %s", s.Dir)
	}
	for p, data := range files {
		for _, secret := range []string{"zqplainpath", "zqplaincache", "zqwordone", "zqwordtwo", "zqgoflagtag"} {
			if bytes.Contains(data, []byte(secret)) || strings.Contains(p, secret) {
				t.Errorf("%s holds %q in plain text", p, secret)
			}
		}
	}
}

// Intent 测什么「把记录删掉，下一次照常重跑」:「记录被截断或改坏时丢弃重跑；记录格式版本比本程序新的
// 不删、不认、重跑」; 怎么做「记录坏了丢弃重跑，格式版本比本程序新的只读不删」.
// Oracle: test standard 5.2「坏了或对不上就丢弃重跑，格式版本比本程序新的只读、不丢」and dev
// standard 4.1 (a newer reader version is refused, a newer writer version is
// read only, never written back). Each row damages the one file a Write
// left, through the published fields only, then asks again: a broken one is
// Broken and a new Write makes the key found again; a newer one is Newer and
// a new Write leaves its bytes as they were (whether this program then keeps
// a record of its own beside it is not promised).
func TestRecordThatIsBrokenOrNewerIsNotTrusted(t *testing.T) {
	setField := func(field string, v any) func([]byte) []byte {
		return func(data []byte) []byte {
			var m map[string]any
			if err := json.Unmarshal(data, &m); err != nil {
				panic("the record is not a JSON object: " + err.Error())
			}
			m[field] = v
			out, _ := json.Marshal(m)
			return out
		}
	}
	rows := []struct {
		name   string
		damage func([]byte) []byte
		want   record.Status
	}{
		{"cut short", func(d []byte) []byte { return d[:len(d)/2] }, record.Broken},
		{"emptied", func([]byte) []byte { return nil }, record.Broken},
		{"another key in the file", setField("key", "sha256:0000000000000000000000000000000000000000000000000000000000000000"), record.Broken},
		{"newer writer version", setField("min_writer_version", record.FormatVersion+98), record.Newer},
		{"newer reader and writer version", func(d []byte) []byte {
			return setField("min_writer_version", record.FormatVersion+98)(setField("min_reader_version", record.FormatVersion+98)(d))
		}, record.Newer},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			s, _ := recordStore(t)
			k := recordKey()
			if err := s.Write(k, record.Record{Attempt: 1}); err != nil {
				t.Fatalf("Write: %v", err)
			}
			p, data := recordOnlyFile(t, s.Dir)
			damaged := r.damage(data)
			if err := os.WriteFile(p, damaged, 0o600); err != nil {
				t.Fatal(err)
			}
			if f := recordFind(t, s, k); f.Status != r.want {
				t.Fatalf("status %v; want %v", f.Status, r.want)
			}
			werr := s.Write(k, record.Record{Attempt: 1})
			switch r.want {
			case record.Broken:
				if werr != nil {
					t.Fatalf("Write over a broken record: %v", werr)
				}
				if f := recordFind(t, s, k); f.Status != record.Hit {
					t.Errorf("after a new Write over the broken record: status %v; want Hit", f.Status)
				}
			case record.Newer:
				now, err := os.ReadFile(p)
				if err != nil || !bytes.Equal(now, damaged) {
					t.Errorf("the newer record was changed or removed by Write (err %v): now %q; want it left as %q", err, now, damaged)
				}
			}
		})
	}
}

// Intent 怎么做「记录的格式由测试入口发布格式说明与样本、在自描述里报出（开发标准「2.2」「4.1」）」.
// Oracle: dev standard 2.2 — the owner publishes a description and samples;
// every sample is named after what reading it must give (ok*.json reads,
// unparsable*.json and too_new*.json are refused with that problem — the
// words root/contract uses for its manifests), and
// the file the store itself writes reads like an ok sample (both sides of
// the format meet on the same reader). The self-description half is
// witnessed at the command boundary.
func TestPublishedSamplesReadAsTheirNamesSay(t *testing.T) {
	desc, err := os.ReadFile("FORMAT.md")
	if err != nil {
		t.Fatalf("the format description beside the package: %v", err)
	}
	for _, want := range []string{record.FormatName, "min_reader_version", "min_writer_version", "written"} {
		if !bytes.Contains(desc, []byte(want)) {
			t.Errorf("FORMAT.md does not name %q", want)
		}
	}
	entries, err := os.ReadDir("samples")
	if err != nil {
		t.Fatalf("samples: %v", err)
	}
	seen := map[string]int{}
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join("samples", name))
		if err != nil {
			t.Fatal(err)
		}
		r, err := record.Decode(data)
		var re *record.Error
		switch {
		case strings.HasPrefix(name, "ok"):
			seen["ok"]++
			if err != nil {
				t.Errorf("%s: %v; want it read", name, err)
			} else if r.Written.IsZero() || r.Attempt < 1 {
				t.Errorf("%s read as %+v; want a write time and an attempt of at least 1", name, r)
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
			t.Errorf("no %s sample published under samples/", class)
		}
	}

	s, _ := recordStore(t)
	if err := s.Write(recordKey(), record.Record{Attempt: 2}); err != nil {
		t.Fatalf("Write: %v", err)
	}
	_, data := recordOnlyFile(t, s.Dir)
	r, err := record.Decode(data)
	if err != nil {
		t.Fatalf("the file Write left does not read: %v\n%s", err, data)
	}
	if !r.Written.Equal(recordT0) || r.Attempt != 2 {
		t.Errorf("the file Write left reads as %+v; want Written %v and Attempt 2", r, recordT0)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatalf("the file Write left is not a JSON object: %v", err)
	}
	for _, f := range []string{"min_reader_version", "min_writer_version", "key", "written", "attempt"} {
		if _, ok := fields[f]; !ok {
			t.Errorf("the file Write left has no %q field: %s", f, data)
		}
	}
	var w int
	if err := json.Unmarshal(fields["min_writer_version"], &w); err != nil || w != record.FormatVersion {
		t.Errorf("min_writer_version %s; want %d", fields["min_writer_version"], record.FormatVersion)
	}
}
