package b

import "testing"

func TestOne(t *testing.T) {
	_ = symbolThatDoesNotExist
}

func TestTwo(t *testing.T) {
	_ = Value
}
