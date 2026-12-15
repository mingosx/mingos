package g

import (
	"runtime"
	tm "time"
)

type res struct{ n int }

// Breaks: the same calls under another import name, taken as a value, and
// the runtime hooks that run the caller's function on a goroutine of their
// own (review r6 低2).
var _ = tm.AfterFunc(tm.Second, Work) // want

var later = tm.AfterFunc // want

func Hooks() {
	r := &res{}
	runtime.SetFinalizer(r, func(*res) {}) // want
	runtime.AddCleanup(r, func(int) {}, 0) // want
	_ = later
}
