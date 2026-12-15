// The shared wrapper: its Go is the one place a go statement is allowed.
package cli

func Go(f func()) {
	go func() {
		defer func() { _ = recover() }()
		f()
	}()
}

// Breaks: the excuse is for the wrapper function, not for its package.
func Other(f func()) { go f() } // want
