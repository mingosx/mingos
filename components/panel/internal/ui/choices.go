package ui

import (
	"path/filepath"

	panelcontract "github.com/mingosx/mingos/components/panel/contract"
	"github.com/mingosx/mingos/shared/jsonl"
)

// choice is a line of the panel's own file: a tool chosen for a space. The last
// line of a space has its tool, the last line of all is where the user was.
type choice struct {
	jsonl.Version
	ID   string `json:"id"`
	Tool string `json:"tool"` // its program name
}

// ChoicesFile is that file, in mingos's own directory own.
func ChoicesFile(own string) string { return filepath.Join(own, panelcontract.Name, "tools.jsonl") }

func readChoices(file string) ([]choice, error) {
	var list []choice
	err := jsonl.Read(file, func(line []byte) error {
		var c choice
		err := jsonl.Decode(line, &c)
		list = append(list, c)
		return err
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// remember notes the choice down, unless the file ends with it already. One
// that cannot be written is given up: it must not keep anyone from a tool. A
// file that cannot be read is left as it is, neither removed nor added to, so
// that nothing in it is lost.
func (m *Model) remember(id, program string) {
	m.picked[id] = program
	file := ChoicesFile(m.own)
	c := choice{Version: jsonl.Version{Reader: 1, Writer: 1}, ID: id, Tool: program}
	list, err := readChoices(file)
	if err != nil || len(list) > 0 && list[len(list)-1] == c {
		return
	}
	_ = jsonl.Append(file, c)
}
