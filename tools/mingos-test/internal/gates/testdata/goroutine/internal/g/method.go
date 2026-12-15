package g

type server struct{}

func (server) run() {}

// Breaks: a method started with go.
func Method() {
	var s server
	go s.run() // want
}
