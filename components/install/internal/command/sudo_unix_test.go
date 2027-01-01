//go:build unix

package command_test

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/mingosx/mingos/components/install/internal/command"
	"github.com/mingosx/mingos/shared/cli"
)

// sudo that kept the user's home would leave files there that are root's, which
// no install or uninstall without sudo could change again. Root in a container,
// and in a home of its own, may install.
func TestBothWordsRefuseSudoThatKeptTheHome(t *testing.T) {
	for _, r := range []struct {
		name, sudoUser, home string // home "" for this test's own
		euid                 int
		word, want           string
	}{
		{"all three, install", "someone", "", 0, "install --from gone", "with_sudo"},
		{"all three, uninstall", "someone", "", 0, "uninstall", "with_sudo"},
		{"not root", "someone", "", 501, "install --from gone", "release_unusable"},
		{"root without sudo, as in a container", "", "", 0, "install --from gone", "release_unusable"},
		{"root's own home", "someone", "/", 0, "install --from gone", "release_unusable"},
	} {
		t.Run(r.name, func(t *testing.T) {
			h := newHome(t)
			own := h.env.Home
			h.env.Home = cmp.Or(r.home, own)
			var out bytes.Buffer
			code := command.Run(cli.Output{Stdout: &out}, command.Input{Args: strings.Fields(r.word), Base: h.env, Cwd: h.env.Home, Euid: r.euid, SudoUser: r.sudoUser})
			var f failure
			if err := json.Unmarshal(out.Bytes(), &f); err != nil || code != 3 || f.Code != r.want || r.want == "with_sudo" && !strings.Contains(f.Hint, "sudo") {
				t.Errorf("exit %d, %s; want 3 and %s", code, out.Bytes(), r.want)
			}
			if entries, err := os.ReadDir(own); err != nil || len(entries) > 0 {
				t.Errorf("the home holds %v (%v); want nothing written", entries, err)
			}
		})
	}
}
