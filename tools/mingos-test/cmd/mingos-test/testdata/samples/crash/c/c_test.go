package c

import "testing"

// boom panics in whichever test runs first, whatever the order, so the
// other three tests of this package never start.
func boom(t *testing.T) { panic("crash in " + t.Name()) }

func TestC1(t *testing.T) { boom(t) }

func TestC2(t *testing.T) { boom(t) }

func TestC3(t *testing.T) { boom(t) }

func TestC4(t *testing.T) { boom(t) }
