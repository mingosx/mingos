// Breaks: a package called testseal that is not shared/testseal.
package testseal

import "os"

var Home = os.Getenv("HOME") // want
