//go:build unix

package program

// README's lines for this system: what installs or updates mingos, and what
// uninstalls it, whatever state the installed one is in.
const (
	InstallLine   = "curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/install.sh | sh"
	UninstallLine = "curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.sh | sh"
)
