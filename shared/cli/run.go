package cli

import (
	"errors"
	"fmt"
)

// Run carries out one call of a component and returns its exit code. help is
// what the component says of itself, its words among it; does is what each word
// does, by its name. A word that finds what it was given wrong returns
// WrongLine, which exits as any wrong command line does; every other *Error
// exits as not done. A word that answered on the screen itself returns no
// result, and nothing more is written.
func (o Output) Run(args []string, help Help, does map[string]func(Line) (Result, error)) int {
	line, err := parse(o.Identity.Program, help.Words, args)
	o.Word = line.Word
	switch {
	case err != nil:
		return o.Fail(ExitUsage, err)
	case line.Help:
		return o.Done(o.Help(help))
	case line.Version:
		return o.Version()
	case does[line.Word] == nil:
		return o.Fail(ExitInternal, fmt.Errorf("the program has the word %q but nothing for it to do", line.Word))
	}
	result, err := does[line.Word](line)
	if e, is := errors.AsType[*Error](err); is && e.Code == codeUsage.Code {
		return o.Fail(ExitUsage, err)
	}
	if err != nil {
		return o.Fail(ExitFailed, err)
	}
	if result == nil {
		return ExitOK
	}
	return o.Done(result)
}
