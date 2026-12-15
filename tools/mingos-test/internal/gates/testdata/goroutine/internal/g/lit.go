package g

// Breaks: a function literal started with go.
func Lit() {
	go func() { Work() }() // want
}
