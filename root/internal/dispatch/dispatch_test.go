package dispatch_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/root/internal/dispatch"
	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

// values returns every value env holds for key, in order — read with plain
// string handling, not with the code under test.
func values(env []string, key string) []string {
	var out []string
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			out = append(out, v)
		}
	}
	return out
}

// Intent 测什么「转圈的，到第 8 层拦下」, R1 and [裁] 2026-12-15 01:30 ④: before
// forwarding the root adds one to the depth and refuses when that reaches
// 8 — carrying 6 forwards with 7, carrying 7 is refused. Plan 「五」第 1 样
// 「转交」: the contract version goes in too, any stale copy of either
// variable taken out first. Oracle: the environment handed back holds each
// variable exactly once with the expected value (a second copy would let
// a reader that takes the first one see the stale value), and keeps every
// other variable.
func TestEnvAddsOneDepthAndTheContractVersionAndRefusesAtTheLimit(t *testing.T) {
	rows := []struct {
		name      string
		env       []string
		wantDepth string
	}{
		{"not started by the root: depth 1", []string{"A=1"}, "1"},
		{"depth 6 forwards with 7", []string{"A=1", contract.EnvDepth + "=6"}, "7"},
		{"stale version and depth from the caller are replaced, not duplicated",
			[]string{contract.EnvVersion + "=0", "A=1", contract.EnvDepth + "=2", contract.EnvVersion + "=old"}, "3"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got, err := dispatch.Env(r.env)
			if err != nil {
				t.Fatalf("Env(%q): %v", r.env, err)
			}
			if d := values(got, contract.EnvDepth); len(d) != 1 || d[0] != r.wantDepth {
				t.Errorf("%s in %q = %q; want exactly [%s]", contract.EnvDepth, got, d, r.wantDepth)
			}
			if v := values(got, contract.EnvVersion); len(v) != 1 || v[0] != contract.Version {
				t.Errorf("%s in %q = %q; want exactly [%s]", contract.EnvVersion, got, v, contract.Version)
			}
			if a := values(got, "A"); len(a) != 1 || a[0] != "1" {
				t.Errorf("A in %q = %q; the other variables must pass through", got, a)
			}
		})
	}

	for _, d := range []string{"7", "8", "9"} {
		if _, err := dispatch.Env([]string{contract.EnvDepth + "=" + d}); !errors.Is(err, dispatch.ErrTooDeep) {
			t.Errorf("Env with depth %s: error %v; want dispatch.ErrTooDeep (the next depth would reach 8)", d, err)
		}
	}
}
