package g

// Go is a function that happens to be called Go; calling it is not a go statement.
func Go(f func()) { f() }

// Allowed.
func Wrapped() { Go(Work) }
