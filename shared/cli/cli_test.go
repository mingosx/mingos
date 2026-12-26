package cli_test

import (
	"reflect"
	"runtime/debug"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// Intent 2026-12-26 干净的开局 怎么做「共用外壳放 `shared/cli`：身份与版本号」. Oracle: what go build records,
// and what it leaves out without version control: then the program does not
// know whether its tree was changed, and does not say it was clean.
func TestTheIdentitySaysWhatTheBuildRecorded(t *testing.T) {
	yes, no := true, false
	for _, r := range []struct {
		settings []debug.BuildSetting
		commit   string
		modified *bool
	}{
		{[]debug.BuildSetting{{Key: "vcs.revision", Value: "c0ffee"}, {Key: "vcs.modified", Value: "false"}}, "c0ffee", &no},
		{[]debug.BuildSetting{{Key: "vcs.revision", Value: "c0ffee"}, {Key: "vcs.modified", Value: "true"}}, "c0ffee", &yes},
		{nil, "", nil},
	} {
		got := cli.NewIdentity("a-program", &debug.BuildInfo{Settings: r.settings})
		want := cli.Identity{Program: "a-program", Version: cli.Version, Commit: r.commit, Modified: r.modified}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%v: %+v; want %+v", r.settings, got, want)
		}
	}
}
