//go:build unix

package command_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mingosx/mingos/install/internal/command"
	"github.com/mingosx/mingos/shared/cli"
)

// Intent 2026-12-27 贴一行就真装上 怎么做「加了 `sudo` 又保留家目录的」: 「是 root、有 `SUDO_USER`、家目录不归 root，三样都成
// 立，装与卸在动手前就拒绝，叫他去掉 `sudo`」「容器里的 root 照装」. What root wrote into the home
// would shut its owner out of both words from then on. Oracle: the three
// conditions by hand, each missing once; the home is this test's own, or /,
// which is root's. Refused is exit 3, with_sudo and a hint that says sudo, with
// nothing written; let through, an install of a directory that is not there
// comes as far as no_source.
func TestBothWordsRefuseSudoThatKeptTheHome(t *testing.T) {
	for _, r := range []struct {
		name, sudoUser, home string // home "" for this test's own
		euid                 int
		word                 string
		want                 string
	}{
		{"all three, install", "someone", "", 0, "install --from gone", "with_sudo"},
		{"all three, uninstall", "someone", "", 0, "uninstall", "with_sudo"},
		{"not root", "someone", "", 501, "install --from gone", "no_source"},
		{"root without sudo, as in a container", "", "", 0, "install --from gone", "no_source"},
		{"root's own home", "someone", "/", 0, "install --from gone", "no_source"},
	} {
		t.Run(r.name, func(t *testing.T) {
			h := newHome(t)
			before := h.entries(t)
			if r.home != "" {
				h.env.Home = r.home
			}
			var out bytes.Buffer
			code := command.Run(cli.Output{Stdout: &out}, command.Input{Args: strings.Fields(r.word), Base: h.env, Cwd: h.env.Home, Euid: r.euid, SudoUser: r.sudoUser})
			var f failure
			if err := json.Unmarshal(out.Bytes(), &f); err != nil || code != 3 || f.Code != r.want || r.want == "with_sudo" && !strings.Contains(f.Hint, "sudo") {
				t.Errorf("exit %d, %s; want 3 and %s", code, out.Bytes(), r.want)
			}
			if after := h.entries(t); after != before {
				t.Errorf("the home holds %q; want %q", after, before)
			}
		})
	}
}
