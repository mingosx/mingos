package jsonl

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mingosx/mingos/shared/cli"
)

type Version struct {
	Reader int `json:"min_reader_version"`
	Writer int `json:"min_writer_version"`
}

func Decode(data []byte, v any) error {
	var version Version
	if err := json.Unmarshal(data, &version); err != nil {
		return err
	}
	if version.Reader != 1 || version.Writer < 1 {
		return fmt.Errorf("expected min_reader_version 1 and min_writer_version >= 1, got %d and %d", version.Reader, version.Writer)
	}
	return json.Unmarshal(data, v, json.RejectUnknownMembers(version.Writer == 1))
}

func Read(file string, visit func([]byte) error) error {
	data, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return cli.IOFailed("reading", file, err)
	}
	n := 0
	for line := range bytes.Lines(data) {
		n++
		if line[len(line)-1] != '\n' {
			return cli.IOFailed("reading", file, fmt.Errorf("line %d: missing final newline", n))
		}
		if err := visit(line); err != nil {
			return cli.IOFailed("reading", file, fmt.Errorf("line %d: %w", n, err))
		}
	}
	return nil
}

func Append(file string, record any) error {
	if err := appendRecord(file, record); err != nil {
		return cli.IOFailed("appending", file, err)
	}
	return nil
}

func appendRecord(file string, record any) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	return errors.Join(err, f.Close())
}
