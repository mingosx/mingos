// Package dispatch decides the environment the root starts a component
// with, and refuses when forwarding has gone around too often.
package dispatch

import (
	"errors"
	"strconv"

	"github.com/mingosx/mingos/root/contract"
)

// Limit is the depth the root refuses to forward to.
const Limit = 8

// ErrTooDeep is returned when the next depth would reach Limit.
var ErrTooDeep = errors.New("dispatch: forwarding depth limit reached")

// Env returns the environment to start a component with: env without any
// earlier copy of contract.EnvDepth or contract.EnvVersion, plus
// contract.EnvVersion set to contract.Version and contract.EnvDepth one
// higher than env carried (absent counts as 0). The variables are read the
// way a component reads them (contract.Take), so both sides agree on what
// a stale or doubled value means.
func Env(env []string) ([]string, error) {
	d, rest := contract.Take(env)
	next := d.Depth + 1
	if next >= Limit {
		return nil, ErrTooDeep
	}
	return append(rest, contract.EnvVersion+"="+contract.Version, contract.EnvDepth+"="+strconv.Itoa(next)), nil
}
