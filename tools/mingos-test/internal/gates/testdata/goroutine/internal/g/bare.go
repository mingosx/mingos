package g

func Work() {}

// Breaks: a bare go statement.
func Bare() { go Work() } // want
