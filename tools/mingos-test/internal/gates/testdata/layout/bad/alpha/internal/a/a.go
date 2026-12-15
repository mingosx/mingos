package a

// Breaks: nothing outside a tool imports it.
import "sample.invalid/layout/tools/t/pub" // want

func Run() { pub.Do() }
