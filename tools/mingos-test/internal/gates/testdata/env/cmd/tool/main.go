// Allowed: a main package is an entry; it reads the environment once.
package main

import (
	"os"

	"sample.invalid/env/internal/x"
)

func main() { x.Run(os.Getenv("HOME"), os.Environ()); _ = home }
