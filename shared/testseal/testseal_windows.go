//go:build windows

package testseal

// sealedHome lies below the null device, which is no directory.
const sealedHome = `NUL\mingos-sealed-home`

var (
	homes = []string{"USERPROFILE", "LOCALAPPDATA", "HOME"} // HOME: git reads it
	temps = []string{"TMP", "TEMP"}
	// System libraries need the Windows directory to load; without its drive
	// Windows PowerShell makes a directory named %SystemDrive% where it starts.
	systemKept = []string{"SystemRoot", "SystemDrive"}
)
