package cli_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mingosx/mingos/shared/cli"
)

type did struct{ Did string }

func (did) Human() string { return "" }

// What a person typed must be done as he wrote it, or told as wrong and nothing
// done: passed over in silence, it leaves him believing that it counted. Who asks
// for help or the version must get it, and never the word. Every component's
// command line goes through here, so none tests this again.
func TestACommandLineIsDoneAsWrittenOrNotAtAll(t *testing.T) {
	do := func(line cli.Line) (cli.Result, error) {
		return did{strings.TrimSpace(line.Word + " " + line.Argument + " " + line.Values["--in"])}, nil
	}
	note := cli.Word{Name: "note", Argument: "TEXT", Options: []cli.Option{{Name: "--in", Value: "DIR"}}}
	list := cli.Word{Name: "list"}
	help := cli.Help{Words: []cli.Word{note, list, {Name: "book", Actions: []cli.Word{note, list}}}}
	does := map[string]func(cli.Line) (cli.Result, error){"note": do, "list": do, "book note": do, "book list": do, "unlisted": do}
	// Legacy Windows pipes must preserve every character of a path.
	const path = "D:\\中文\\🗂&<>\x7f"
	for args, want := range map[string]string{
		"note --in d " + path: "note " + path + " d",
		"list":                "list", "note hello": "usage", "note hello --in d": "note hello d", "note --in d hello": "note hello d",
		"note --in=d hello": "note hello d", "note --in --help hello": "note hello --help", "note --in d -- --in": "note --in d", "list --": "list",

		"book note hello --in d": "book note hello d", "book list": "book list",
		"book": "usage", "book frob": "usage", "book note": "usage", "book list --in d": "usage",
		"book --help": "book help", "book note --help": "book help", "book --version": "version", "book note --version": "version",

		"": "usage", "frob": "usage", "unlisted": "usage", "--frob": "usage", "note --in d": "usage", "note --in d hello there": "usage", "note hello --in d --on d": "usage",
		"note hello --in=": "usage", "note --in d hello --in e": "usage", "book note hello": "usage",
		"note hello --in": "usage", "note -- hello --in d": "usage", "list hello": "usage", "list --in d": "usage", "list -- --help": "usage",

		"--help": "help", "-h": "help", "note --help": "help", "note --in d --help": "help", "--help list": "help", "list -h": "help",
		"--version": "version", "list --version": "version", "--version note": "version",
		"--help -h": "usage", "--help book note -h": "usage", "--version book note --version": "usage",
	} {
		var out bytes.Buffer
		code := cli.Output{Stdout: &out}.Run(strings.Fields(args), help, does)
		var said struct {
			Did, Code, Hint, Usage string
			Version                *string
		}
		if err := json.Unmarshal(out.Bytes(), &said); err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		if args == "note --in d "+path && (bytes.IndexFunc(out.Bytes(), func(r rune) bool { return r > 0x7e }) >= 0 || bytes.Count(out.Bytes(), []byte("\n")) != 1 || !bytes.HasSuffix(out.Bytes(), []byte("\n")) || !bytes.Contains(out.Bytes(), []byte("&<>"))) {
			t.Errorf("wanted one ASCII JSON line without HTML escapes: %q", out.Bytes())
		}
		got := said.Did
		switch {
		case code == 2 && said.Code == "usage" && strings.Contains(said.Hint, "--help"):
			got = "usage"
		case code != 0:
			got = "a failure"
		case strings.HasPrefix(args, "book ") && strings.Contains(said.Usage, "mingos book note TEXT"):
			got = "book help"
		case strings.Contains(said.Usage, "mingos note TEXT"):
			got = "help"
		case got == "" && said.Version != nil:
			got = "version"
		}
		if got != want {
			t.Errorf("%q: %s; want %s (exit %d, %s)", args, got, want, code, out.Bytes())
		}
	}
}
