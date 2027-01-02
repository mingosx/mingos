// Package settings reads the user's settings on this computer, settings.json in
// mingos's own directory, and writes the one a screen changes. Only this
// computer's file counts: one that came with a space could run a program here.
package settings

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/language"
)

// Settings are what the file may say. What it says beyond them is left alone.
type Settings struct {
	Language string `json:"language"` // "zh" or "en"; "" follows the computer
	// BeforeStart is, by the program name of an AI tool, the program and its
	// arguments to run first; the tool starts only if that succeeds.
	BeforeStart map[string][]string `json:"before_start"`
}

// Read is what the file in own says, nothing when there is no file. A damaged
// one is an error and never read as empty: a check before a start would be
// skipped without a word.
func Read(own string) (Settings, error) {
	_, s, err := read(fileIn(own))
	return s, err
}

// SetLanguage writes lang into the file in own and changes nothing else in it.
// A file that Read refuses is not touched.
func SetLanguage(own, lang string) error {
	file := fileIn(own)
	data, _, err := read(file)
	if err != nil {
		return err
	}
	data, err = with(data, "language", lang)
	if err == nil {
		err = os.WriteFile(file, data, 0o600)
	}
	if err != nil {
		return cli.IOFailed("writing", file, err)
	}
	return nil
}

func fileIn(own string) string { return filepath.Join(own, "settings.json") }

// read is what file holds and says; an empty object when there is none.
func read(file string) ([]byte, Settings, error) {
	var s Settings
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return []byte("{\n}\n"), s, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	if err == nil {
		err = s.check()
	}
	if err != nil {
		return nil, Settings{}, cli.IOFailed("reading", file, err)
	}
	return data, s, nil
}

// with is the JSON object data with the text value under name: in place of the
// value there, else as a new last item. Every other byte stays, which reading
// into a struct and writing it back would not do.
func with(data []byte, name, value string) ([]byte, error) {
	in := jsontext.NewDecoder(bytes.NewReader(data))
	if open, err := in.ReadToken(); err != nil || open.Kind() != jsontext.KindBeginObject {
		return nil, cmp.Or(err, errors.New("not a JSON object"))
	}
	quoted, err := jsontext.AppendQuote(nil, value)
	if err != nil {
		return nil, err
	}
	for in.PeekKind() == jsontext.KindString {
		key, err := in.ReadToken()
		if err != nil {
			return nil, err
		}
		found := key.String() == name
		old, err := in.ReadValue()
		if err != nil {
			return nil, err
		}
		if found {
			end := int(in.InputOffset())
			return slices.Concat(data[:end-len(old)], quoted, data[end:]), nil
		}
	}
	end := len(bytes.TrimRight(data[:bytes.LastIndexByte(data, '}')], " \t\r\n"))
	item := fmt.Sprintf("\n  %q: %s", name, quoted)
	if data[end-1] != '{' {
		item = "," + item
	}
	return slices.Concat(data[:end], []byte(item), data[end:]), nil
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
