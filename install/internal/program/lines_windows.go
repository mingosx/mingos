//go:build windows

package program

// README's lines for this system: what installs or updates mingos, and what
// uninstalls it, whatever state the installed one is in.
const (
	InstallLine   = "irm https://raw.githubusercontent.com/mingosx/mingos/main/install.ps1 | iex"
	UninstallLine = "irm https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.ps1 | iex"
)
