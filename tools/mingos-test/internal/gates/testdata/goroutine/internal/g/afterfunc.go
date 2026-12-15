package g

import (
	"context"
	"time"
)

// Breaks: the standard library starts these callbacks on a goroutine of
// their own — a panic there bypasses the shared wrapper just as a go
// statement does (code review r1 中1).
var _ = time.AfterFunc(time.Second, Work) // want

func After(ctx context.Context) {
	stop := context.AfterFunc(ctx, Work) // want
	_ = stop
}
