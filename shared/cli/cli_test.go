package cli_test

import (
	"bytes"
	"encoding/json"
	"runtime/debug"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// Whoever asks which build he has must not be told that its tree was clean when
// nobody knows.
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
		got, _ := json.Marshal(cli.NewIdentity("a-program", &debug.BuildInfo{Settings: r.settings}))
		want, _ := json.Marshal(cli.Identity{Program: "a-program", Version: cli.Version, Commit: r.commit, Modified: r.modified})
		if !bytes.Equal(got, want) {
			t.Errorf("%v: %s; want %s", r.settings, got, want)
		}
	}
}
