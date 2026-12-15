//go:build unix

package main

import (
	"os/exec"
	"testing"

	"github.com/mingosx/mingos/root/contract"
)

// Intent 怎么做:「读根 `--version` 的身份字段——这几个字段现在定义在根的内部包里，补进根的契约包
// （格式说明加解码函数），根的行为不改」. The installer reads the root's identity
// through contract.DecodeIdentity; the writer is this root. Oracle: the
// commit of the copy the root was built from, its version constant, and the
// modified field for a clean build (false) and for a build that recorded
// nothing (null, decoded as nil) — the real outputs of the real root,
// decoded by the contract.
//
//mingos:tier 2
func TestTheRootsVersionOutputDecodesThroughTheContract(t *testing.T) {
	w := newWorld(t)
	r := w.run(w.env(), "--version")
	if r.code != 0 {
		t.Fatalf("mingos --version exited %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	id, err := contract.DecodeIdentity(r.stdout)
	if err != nil {
		t.Fatalf("DecodeIdentity(%s): %v", r.stdout, err)
	}
	if id.Program != "mingos" || id.Version != version || id.Commit != built.commit || id.Modified == nil || *id.Modified {
		t.Errorf("decoded %+v (modified %v); want program mingos, version %s, commit %s, modified false", id, id.Modified, version, built.commit)
	}

	cmd := exec.Command(built.novcs, "--version")
	cmd.Env = w.env()
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("mingos (built without vcs) --version: %v", err)
	}
	id, err = contract.DecodeIdentity(out)
	if err != nil {
		t.Fatalf("DecodeIdentity(%s): %v", out, err)
	}
	if id.Program != "mingos" || id.Commit != "" || id.Modified != nil {
		t.Errorf("decoded %+v (modified %v) for a build that recorded nothing; want program mingos, empty commit, modified nil", id, id.Modified)
	}
}
