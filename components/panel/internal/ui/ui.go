// Package ui is the panel's screen.
package ui

import (
	tea "charm.land/bubbletea/v2"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/shared/basedir"
)

// Input is what the screen is built from.
type Input struct {
	spacecontract.Context
	Base basedir.Env
}

// Model is the screen and where its cursor is.
type Model struct{}

// New reads what the screen shows first.
func New(in Input) (Model, error) { return Model{}, nil }

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }

func (m Model) View() tea.View { return tea.View{} }
