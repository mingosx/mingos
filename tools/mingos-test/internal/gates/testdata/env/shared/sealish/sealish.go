// Breaks: only shared/testseal itself is excused, not a package beside it.
package sealish

import "os"

var Home = os.Getenv("HOME") // want
