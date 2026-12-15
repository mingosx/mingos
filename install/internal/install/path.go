package install

import (
	"os"
	"path/filepath"
)

// lookPath says whether a PATH entry is the root's directory — the same
// directory however spelled: a trailing slash, a link, other case where the
// disk folds it — and which mingos, if any, PATH finds before it. Entries
// that are not absolute paths (an empty one, ".") name the working
// directory, which never counts (开发标准 2.5).
func lookPath(pathList, root string) (onPath bool, shadowedBy string) {
	dir, name := filepath.Dir(root), filepath.Base(root)
	for _, entry := range filepath.SplitList(pathList) {
		if !filepath.IsAbs(entry) {
			continue
		}
		if sameDir(entry, dir) {
			return true, shadowedBy
		}
		if p := filepath.Join(entry, name); shadowedBy == "" && isProgram(p) && !sameFile(p, root) {
			shadowedBy = p
		}
	}
	return false, shadowedBy
}

// sameDir compares two directories by identity when both are there, by
// their cleaned spelling when one is not (a dry run before the directory is
// made).
func sameDir(a, b string) bool {
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(ia, ib)
	}
	return filepath.Clean(a) == filepath.Clean(b)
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
