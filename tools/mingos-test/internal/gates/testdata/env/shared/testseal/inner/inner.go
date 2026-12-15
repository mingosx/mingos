// Breaks: the excuse is for the seal package, not for packages below it.
package inner

import "os"

var Home = os.Getenv("HOME") // want
