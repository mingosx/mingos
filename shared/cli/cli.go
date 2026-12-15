// Package cli holds what every mingos program needs at its command
// boundary: the exit-code tiers shared by all commands, the error object,
// JSON Lines output that knows what a broken pipe means for the command, a
// top level that turns a crash into the program's registered code, the
// goroutine wrapper that routes a crash there too, terminal detection and
// ending the process the way the platform marks an abort.
//
// Each program keeps its own code table and version; this package only
// fixes the parts that are the same for every command.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
)

// Exit codes every command shares. A program's own failure codes live in
// its code table and must fall in FirstFailure..LastFailure.
const (
	ExitOK        = 0 // every unit processed, every conclusion good
	ExitAttention = 1 // some unit's conclusion needs the caller, or only part was processed
	ExitUsage     = 2 // the call itself is wrong; judged from the command definition alone

	FirstFailure = 3
	LastFailure  = 125
)

// Code is one row of a program's exit-code table.
type Code struct {
	Code    int    `json:"code"`
	Name    string `json:"name"`
	Meaning string `json:"meaning"`
}

// Table is a program's exit-code table, as its self-description shows it.
type Table []Code

// Check panics unless the table has 0, 1 and 2 and every other code is a
// failure code in 3–125, each listed once. Programs call it at start-up so a
// bad table is a bug that shows at once.
func (t Table) Check() {
	seen := map[int]bool{}
	for _, c := range t {
		if seen[c.Code] {
			panic(fmt.Sprintf("cli: exit code %d listed twice", c.Code))
		}
		seen[c.Code] = true
		if c.Code > ExitUsage && (c.Code < FirstFailure || c.Code > LastFailure) {
			panic(fmt.Sprintf("cli: exit code %d is outside %d–%d", c.Code, FirstFailure, LastFailure))
		}
	}
	for _, c := range []int{ExitOK, ExitAttention, ExitUsage} {
		if !seen[c] {
			panic(fmt.Sprintf("cli: exit code table lacks %d", c))
		}
	}
}

// Error is the error object: a stable ASCII code, one line of explanation,
// and the command that fixes it when there is one. Details carries the
// per-object list when several objects failed.
type Error struct {
	Type    string `json:"type"` // always "error"
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	Details any    `json:"details,omitempty"`
}

// NewError builds an error object.
func NewError(code, message, hint string, details any) *Error {
	return &Error{Type: "error", Code: code, Message: message, Hint: hint, Details: details}
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// ErrBrokenPipe is returned by Lines once the reader has gone away.
var ErrBrokenPipe = errors.New("cli: the reader closed the output")

// Lines writes one JSON object per line.
//
// What a broken pipe means depends on the command: a read-only command has
// nothing left to do once nobody reads, so it exits 0 on the spot; a
// writing command must stop at a safe point and exit by its real result, so
// Lines only stops writing and returns ErrBrokenPipe for the caller to act
// on. Any other write error is the output failing; once a write failed,
// every later Emit returns the same error, so the terminal line reports
// whether everything before it got out.
type Lines struct {
	mu       sync.Mutex
	w        io.Writer
	readOnly bool
	err      error // the first write failure; ErrBrokenPipe once the reader went away
}

// NewLines returns a JSON Lines writer for a command of the given nature.
func NewLines(w io.Writer, readOnly bool) *Lines { return &Lines{w: w, readOnly: readOnly} }

// Emit writes v as one line.
func (l *Lines) Emit(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("cli: unencodable output %T: %v", v, err))
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != nil {
		return l.err
	}
	if _, err := l.w.Write(append(data, '\n')); err != nil {
		if !isBrokenPipe(err) {
			l.err = err
			return err
		}
		l.err = ErrBrokenPipe
		if l.readOnly {
			os.Exit(ExitOK)
		}
		return ErrBrokenPipe
	}
	return nil
}

// Broken reports whether the reader has gone away.
func (l *Lines) Broken() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return errors.Is(l.err, ErrBrokenPipe)
}

var crash struct {
	once    sync.Once
	handler func(v any) int
	code    int
}

// Main runs the program body. A panic anywhere in it — or in a goroutine
// started with Go — reaches onCrash, which reports it without a stack and
// returns the exit code registered for a crash; Main then exits with it.
// It also keeps the runtime from killing the process on a broken pipe, so
// writes report it and the command decides.
func Main(onCrash func(v any) int, body func() int) {
	crash.handler = onCrash
	catchBrokenPipeSignal()
	os.Exit(guarded(body))
}

func guarded(body func() int) (code int) {
	defer func() {
		if v := recover(); v != nil {
			code = crashed(v)
		}
	}()
	return body()
}

// crashed reports a panic once; a second concurrent panic waits for the
// first report and exits with the same code.
func crashed(v any) int {
	crash.once.Do(func() { crash.code = crash.handler(v) })
	return crash.code
}

// Go starts f in a goroutine that does not process a unit of its own: a
// panic in it is a crash of the whole program, reported like one in Main.
func Go(f func()) {
	go func() {
		defer func() {
			if v := recover(); v != nil {
				os.Exit(crashed(v))
			}
		}()
		f()
	}()
}
