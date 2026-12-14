//go:build windows

package basedir

// Resolve computes the data and cache bases from the environment lookup
// getenv (the caller reads the environment once at its entry point).
//
// Stub written by the tester: the developer replaces this body.
func Resolve(getenv func(string) string) (Bases, error) { return Bases{}, nil }
