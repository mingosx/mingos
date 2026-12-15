// Breaks: the excuse is for shared/testseal at the module root, not for a
// path that merely ends the same way.
package testseal

import "os"

var Home = os.Getenv("HOME") // want
