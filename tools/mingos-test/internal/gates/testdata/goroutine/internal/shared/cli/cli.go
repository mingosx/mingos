// Breaks: the excuse is for shared/cli at the module root, not for a path
// that merely ends the same way.
package cli

func Go(f func()) { go f() } // want
