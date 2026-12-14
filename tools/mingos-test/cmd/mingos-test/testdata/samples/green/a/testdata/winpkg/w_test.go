//go:build windows

// Package winpkg lives under testdata/ and only on Windows: still invisible.
package winpkg

import "testing"

func TestInsideTestdataWindows(t *testing.T) {}
