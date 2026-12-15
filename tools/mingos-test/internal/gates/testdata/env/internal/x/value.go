package x

import "os"

// Breaks: taking the function as a value is reading the environment by another route.
var get = os.Getenv // want
