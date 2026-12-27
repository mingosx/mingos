package cli_test

import (
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
)

// What a person typed after a word must reach it, or be told of as wrong:
// passed over in silence, it leaves him believing that it counted.
func TestAWordTakesTheOneArgumentItNames(t *testing.T) {
	words := []cli.Word{
		{Name: "note", Argument: "TEXT", Options: []cli.Option{{Name: "--in", Value: "DIR"}}},
		{Name: "list"},
	}
	for args, want := range map[string]string{ // the argument and --in; "" for a usage error
		"note hello":           "hello ",
		"note hello --in d":    "hello d",
		"note --in d hello":    "hello d",
		"note -- --in":         "--in ",
		"note -- hello --in d": "",
		"note":                 "",
		"note hello there":     "",
		"note hello --on d":    "",
		"list hello":           "",
	} {
		line, err := cli.Parse("a-program", words, strings.Fields(args))
		if got := line.Argument + " " + line.Values["--in"]; (err != nil) != (want == "") || err == nil && got != want {
			t.Errorf("%s: %q, %v; want %q", args, got, err, want)
		}
	}
	if help := (cli.Output{}).Help(cli.Help{Words: words}).Human(); !strings.Contains(help, "mingos note TEXT") {
		t.Errorf("the help does not say that note takes one:\n%s", help)
	}
}
