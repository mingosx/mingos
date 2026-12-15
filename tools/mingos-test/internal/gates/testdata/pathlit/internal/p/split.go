package p

import "path/filepath"

// Breaks: the fragment split over two literals.
func split(home string) string { return filepath.Join(home, ".local", "share") } // want
