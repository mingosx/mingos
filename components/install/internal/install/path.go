package install

import (
	"os"
	"path/filepath"

	"github.com/mingosx/mingos/root/contract"
)

// openWindow ends what is told of a PATH that is right in new windows only.
const openWindow = "\nhint: open a new terminal window, then run\n      " + contract.Name + " --version"

// lookPath says whether a PATH entry is the root's directory — the same
// directory however spelled: a trailing slash, a link, other case where the
// disk folds it — and which mingos, if any, PATH finds before it. Entries
// that are not absolute paths (an empty one, ".") name the working
// directory, which never counts. A link to the root, which a user may have made
// himself where every window finds it, is the root: a warning would be false.
func lookPath(pathList, root string) (onPath bool, shadowedBy string) {
	dir, name := filepath.Dir(root), filepath.Base(root)
	for _, entry := range filepath.SplitList(pathList) {
		if !filepath.IsAbs(entry) {
			continue
		}
		if sameFile(entry, dir) {
			return true, shadowedBy
		}
		if p := filepath.Join(entry, name); shadowedBy == "" && isProgram(p) && !sameFile(p, root) {
			shadowedBy = p
		}
	}
	return false, shadowedBy
}

func sameFile(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// isProgram reports whether p is a file the system would run by name.
func isProgram(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular() && runnable(info)
}
