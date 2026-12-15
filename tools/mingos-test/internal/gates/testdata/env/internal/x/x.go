package x

import "os"

type env struct{}

// Getenv is a method of this package, not the environment.
func (env) Getenv(string) string { return "" }

// Run takes what the entry read; nothing here reads the environment.
func Run(home string, all []string) {
	_ = env{}.Getenv("A")
	_ = os.Getpid()
	_, _, _ = home, all, get
}
