package o

import (
	"os"
	"testing"
)

// record appends the running test's name to the order log.
func record(t *testing.T) {
	f, err := os.OpenFile(orderLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open order log: %v", err)
	}
	defer f.Close()
	if _, err := f.WriteString(t.Name() + "\n"); err != nil {
		t.Fatalf("write order log: %v", err)
	}
}

func TestO1(t *testing.T) { record(t) }

func TestO2(t *testing.T) { record(t) }

func TestO3(t *testing.T) { record(t) }

func TestO4(t *testing.T) { record(t) }

func TestO5(t *testing.T) { record(t) }

func TestO6(t *testing.T) { record(t) }

func TestO7(t *testing.T) { record(t) }

func TestO8(t *testing.T) { record(t) }
