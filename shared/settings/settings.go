// Package settings reads the user's settings on this computer, settings.json in
// mingos's own directory, and writes the one a screen changes. Only this
// computer's file counts: one that came with a space could run a program here.
package settings

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/language"
)

// Settings are all the file may say. Anything else in it is refused: passed
// over, a misspelt item would leave its check not run, and nobody the wiser.
type Settings struct {
	Language string `json:"language"` // "zh" or "en"; "" follows the computer
	// BeforeStart is, by the program name of an AI tool, the program and its
	// arguments to run first; the tool starts only if that succeeds.
	BeforeStart map[string][]string `json:"before_start,omitempty"`
}

// File is where the settings are, in mingos's own directory own.
func File(own string) string { return filepath.Join(own, "settings.json") }

// Read is what the file in own says, nothing when there is no file. One it
// refuses is an error and never read as empty: a check before a start would be
// skipped without a word. An item it does not know is named in the error's
// details, for a screen to say it in its own language.
func Read(own string) (Settings, error) {
	var s Settings
	file := File(own)
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &s, json.RejectUnknownMembers(true))
	}
	if err == nil {
		err = s.check()
	}
	if bad, ok := errors.AsType[*json.SemanticError](err); ok && bad.Err == json.ErrUnknownName {
		item := bad.JSONPointer.LastToken()
		refused := cli.IOFailed("reading", file, fmt.Errorf("unknown item %q", item))
		refused.Details.(map[string]string)["item"] = item
		return Settings{}, refused
	}
	if err != nil {
		return Settings{}, cli.IOFailed("reading", file, err)
	}
	return s, nil
}

// SetLanguage writes lang into the file in own: what else it says is kept,
// though laid out anew. A file that Read refuses is not touched.
func SetLanguage(own, lang string) error {
	s, err := Read(own)
	if err != nil {
		return err
	}
	s.Language = lang
	file := File(own)
	data, err := json.Marshal(s, jsontext.WithIndent("  "), json.Deterministic(true))
	if err == nil {
		err = os.WriteFile(file, append(data, '\n'), 0o600)
	}
	if err != nil {
		return cli.IOFailed("writing", file, err)
	}
	return nil
}

func (s Settings) check() error {
	if s.Language != "" && s.Language != "zh" && s.Language != "en" {
		return fmt.Errorf("language is %q; want zh or en", s.Language)
	}
	for tool, command := range s.BeforeStart {
		if len(command) == 0 || command[0] == "" {
			return fmt.Errorf("before_start of %q names no program", tool)
		}
	}
	return nil
}

// Lang is the language chosen, else the one the computer is set to.
func (s Settings) Lang(env []string) string {
	if s.Language != "" {
		return s.Language
	}
	return language.System(env)
}
