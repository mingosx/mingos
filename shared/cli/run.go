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
// what the component says of itself; the words are added here. An error of the
// code usage exits as a wrong command line does, any other as not done.
func (o Output) Run(args []string, help Help, actions []Action) int {
	for _, a := range actions {
		help.Words = append(help.Words, a.Word)
	}
	line, err := Parse(o.Identity.Program, help.Words, args)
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
	if e, is := errors.AsType[*Error](err); is && e.Code == CodeUsage.Code {
		return o.Fail(ExitUsage, err)
	}
	if err != nil {
		return o.Fail(ExitFailed, err)
	}
	return o.Done(result)
}
