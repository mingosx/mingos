package main

import "sample.invalid/goroutine/internal/g"

// Breaks: an entry is no exception.
func main() { go g.Work() } // want
