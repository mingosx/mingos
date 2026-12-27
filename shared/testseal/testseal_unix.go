//go:build unix

package testseal

// sealedHome lies below the null device, which is no directory.
const sealedHome = "/dev/null/mingos-sealed-home"

var (
	homes      = []string{"HOME"}
	temps      = []string{"TMPDIR"}
	systemKept []string
)
