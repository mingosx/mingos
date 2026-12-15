package x

import "syscall"

// Breaks: syscall.Getenv is an environment read too.
var _, _ = syscall.Getenv("A") // want
