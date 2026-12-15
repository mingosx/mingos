package g

// Breaks: a function that wraps go outside shared/cli is no wrapper.
func Go2(f func()) { go f() } // want

type wrapper struct{}

// Breaks: a method called Go is no wrapper either.
func (wrapper) Go(f func()) { go f() } // want
