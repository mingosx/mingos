// Breaks: a package called cli that is not shared/cli, with a top-level Go.
package cli

func Go(f func()) { go f() } // want
