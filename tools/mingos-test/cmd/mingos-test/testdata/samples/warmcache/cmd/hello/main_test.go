package main

import (
	"testing"

	"github.com/mingosx/mingos/shared/testseal"
)

func TestMain(m *testing.M) { testseal.Main(m) }

func TestGreeting(t *testing.T) {
	if greeting() != "hello" {
		t.Fatal("greeting changed")
	}
}
