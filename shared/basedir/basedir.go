// Package basedir hands out the two base directories a program builds its
// own paths on: one for data, one for cache. Each platform has its own file
// behind a //go:build constraint; the signature carries no platform argument.
package basedir

// Base is one base directory and where its value came from.
type Base struct {
	Path   string
	Source string
}

// Bases is the pair Resolve hands out.
type Bases struct {
	Data  Base
	Cache Base
}
