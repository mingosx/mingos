// Allowed: the test seal is where every test process starts (TestMain); it
// rebuilds the environment before any code under test runs.
package testseal

import "os"

var Home = os.Getenv("HOME")
