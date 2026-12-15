package x

import o "os"

// Breaks: os under another name.
var aliased = o.Getenv("A") // want
