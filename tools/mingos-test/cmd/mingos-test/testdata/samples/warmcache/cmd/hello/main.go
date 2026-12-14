// Command hello is a main package with tests, the shape of his own repo
// (tools/mingos-test/cmd/mingos-test): listing it in a git repository is
// what made go stamp version information into the home's module cache.
package main

import "fmt"

func greeting() string { return "hello" }

func main() { fmt.Println(greeting()) }
