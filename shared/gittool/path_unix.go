//go:build unix

package gittool

const ext = ""

func Find(pathList string, env []string) (string, error) {
	return run(pathList, env, false, "git", "--version")
}
