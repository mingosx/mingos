package basedir

import "syscall"

// home is the user's home directory and the variable that names it.
func home(env Env) (name, dir string) { return varUserProfile, env.UserProfile }

// Programs returns the per-user programs base directory.
func Programs(env Env) (string, error) { return below(varLocalAppData, env.LocalAppData, "Programs") }

func Hide(dir string) error {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	return syscall.SetFileAttributes(p, syscall.FILE_ATTRIBUTE_HIDDEN)
}
