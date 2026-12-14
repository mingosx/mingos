//go:build windows

// Package winonly only exists on Windows: every file carries the tag.
package winonly

import "testing"

func TestWinOnlyPkg(t *testing.T) {}
