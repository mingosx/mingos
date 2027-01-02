package ui

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/settings"
)

// change has mingos-space run action, then shows the spaces as they now are,
// changed or not, with the cursor on id.
func (m *Model) change(id, action string, args ...string) {
	_, err := m.space(action, args...)
	m.reload(id, err)
}

// remake makes a new, empty space where an invalid one was, and forgets the old
// one only once the new one stands: cut off in between, enter does the rest.
func (m *Model) remake(r row) {
	id, err := m.space("new", "--path", r.Path)
	if err != nil {
		id = r.ID
	} else {
		_, err = m.space("remove", r.ID)
	}
	m.reload(id, err)
}

// reload shows the spaces anew, and err if there is one. The cursor goes to the
// space id, or stays as far down as the list still goes.
func (m *Model) reload(id string, err error) {
	if _, unread := m.load(); err == nil {
		err = unread
	}
	if err != nil {
		m.notice = m.explain(err)
	}
	if i := m.index(id); i >= 0 {
		m.cursor = i
	} else {
		m.cursor = min(m.cursor, len(m.rows)-1)
	}
}

// space runs one action of mingos-space, found by its manifest, and answers the
// ID the reply names.
func (m Model) space(action string, args ...string) (string, error) {
	dir, err := contract.ComponentsDir(m.in.Base)
	if err != nil {
		return "", cli.BaseDirUnknown(err)
	}
	file := filepath.Join(dir, spacecontract.Name+".json")
	data, err := os.ReadFile(file)
	if err != nil {
		return "", cli.IOFailed("reading", file, err)
	}
	manifest, bad := contract.Decode(data)
	if bad != nil {
		return "", cli.IOFailed("reading", file, errors.New(bad.Detail))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, manifest.Program, append([]string{spacecontract.Name, action}, args...)...)
	cmd.Env, cmd.WaitDelay = m.in.Env, 5*time.Second
	out, runErr := cmd.Output()
	var reply struct {
		ID      string `json:"id"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	err = json.Unmarshal(out, &reply)
	switch {
	case reply.Code != "":
		return "", &cli.Error{Code: reply.Code, Message: reply.Message}
	case cmp.Or(runErr, err) != nil:
		return "", fmt.Errorf("%s: %w", manifest.Program, cmp.Or(runErr, err))
	}
	return reply.ID, nil
}

// unreadable says of the settings why they cannot be used, the file's name
// first: the error's own sentence has the whole path in the middle of it.
func (m Model) unreadable(err error) error {
	e, _ := errors.AsType[*cli.Error](err)
	d, _ := e.Details.(map[string]string) // as settings.Read and cli.IOFailed fill it
	if d["item"] != "" {
		return m.unknownWord(d["item"])
	}
	return fmt.Errorf(m.say.badSettings, m.short(d["path"]), d["error"])
}

// unknownWord says the settings have a word, an item or a tool's name, that
// means nothing here.
func (m Model) unknownWord(word string) error {
	return fmt.Errorf(m.say.unknownWord, m.short(settings.File(m.own)), word)
}

// explain says err in the screen's language where the panel knows its code,
// else in the words it came in.
func (m Model) explain(err error) string {
	if e, is := errors.AsType[*cli.Error](err); is {
		return cmp.Or(m.say.refused[e.Code], e.Message)
	}
	return err.Error()
}
