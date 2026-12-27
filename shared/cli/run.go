package cli

import (
	"errors"
	"slices"
)

// Action is one word of a component and what it does.
type Action struct {
	Word Word
	Do   func(Line) (Result, error)
}

// Run carries out one call of a component and returns its exit code. help is
// what the component says of itself; the words are added here. A word that
// finds what it was given wrong returns WrongLine, which exits as any wrong
// command line does; every other *Error exits as not done.
func (o Output) Run(args []string, help Help, actions []Action) int {
	for _, a := range actions {
		help.Words = append(help.Words, a.Word)
	}
	line, err := parse(o.Identity.Program, help.Words, args)
	o.Word = line.Word
	switch {
	case err != nil:
		return o.Fail(ExitUsage, err)
	case line.Help:
		return o.Done(o.Help(help))
	case line.Version:
		return o.Version()
	}
	i := slices.IndexFunc(actions, func(a Action) bool { return a.Word.Name == line.Word })
	result, err := actions[i].Do(line)
	if e, is := errors.AsType[*Error](err); is && e.Code == codeUsage.Code {
		return o.Fail(ExitUsage, err)
	}
	if err != nil {
		return o.Fail(ExitFailed, err)
	}
	return o.Done(result)
}
