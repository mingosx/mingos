//go:build unix

package contract_test

import (
	"os"
	"strings"
	"testing"

	"github.com/mingosx/mingos/root/contract"
)

// Intent 怎么做:「它只经根的契约包读根的东西：…读根 `--version` 的身份字段——这几个字段现在定义在
// 根的内部包里，补进根的契约包（格式说明加解码函数），根的行为不改」. The decoder's
// agreement with what the real root prints is tested where the root is
// built (root/cmd/mingos); here, the shapes the root's identity fields
// document. Oracle: the root's own field description — commit is empty when
// the build recorded none, modified is true, false or null (null: not
// known) — written out byte for byte; a reply that is not a JSON object is
// an error, matched as any error (the decoder has no codes of its own).
func TestDecodeIdentityReadsTheRootsVersionFields(t *testing.T) {
	tr, fa := true, false
	rows := []struct {
		name string
		data string
		want contract.Identity
	}{
		{"clean build", `{"program":"mingos","version":"0.1.0","commit":"0123456789abcdef0123456789abcdef01234567","modified":false}`,
			contract.Identity{Program: "mingos", Version: "0.1.0", Commit: "0123456789abcdef0123456789abcdef01234567", Modified: &fa}},
		{"modified tree", `{"program":"mingos","version":"0.1.0","commit":"abc","modified":true}`,
			contract.Identity{Program: "mingos", Version: "0.1.0", Commit: "abc", Modified: &tr}},
		{"nothing recorded", `{"program":"mingos","version":"0.1.0","commit":"","modified":null}`,
			contract.Identity{Program: "mingos", Version: "0.1.0"}},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			got, err := contract.DecodeIdentity([]byte(r.data + "\n"))
			if err != nil {
				t.Fatalf("DecodeIdentity(%s): %v", r.data, err)
			}
			if got.Program != r.want.Program || got.Version != r.want.Version || got.Commit != r.want.Commit ||
				(got.Modified == nil) != (r.want.Modified == nil) || (got.Modified != nil && *got.Modified != *r.want.Modified) {
				t.Errorf("DecodeIdentity(%s) = %+v (modified %v); want %+v (modified %v)", r.data, got, ptr(got.Modified), r.want, ptr(r.want.Modified))
			}
		})
	}
	for name, data := range map[string]string{
		"empty":         "",
		"cut short":     `{"program":"mingos","version":"0.1`,
		"not an object": `["mingos","0.1.0"]`,
	} {
		if _, err := contract.DecodeIdentity([]byte(data)); err == nil {
			t.Errorf("%s: DecodeIdentity(%q) gave no error", name, data)
		}
	}
}

func ptr(b *bool) any {
	if b == nil {
		return nil
	}
	return *b
}

// Intent 怎么做:「补进根的契约包（格式说明加解码函数）」. Oracle: the format
// description a component's author reads, root/contract/FORMAT.md, names
// the --version output, its field that may be null, and the decoder.
func TestFormatDescriptionDescribesTheRootsIdentity(t *testing.T) {
	data, err := os.ReadFile("FORMAT.md")
	if err != nil {
		t.Fatalf("root/contract/FORMAT.md: %v", err)
	}
	for _, must := range []string{"--version", `"modified"`, "DecodeIdentity"} {
		if !strings.Contains(string(data), must) {
			t.Errorf("FORMAT.md does not mention %s", must)
		}
	}
}
