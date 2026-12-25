& {
    # Uninstalls mingos:
    #
    #   irm https://raw.githubusercontent.com/mingosx/mingos/main/uninstall.ps1 | iex
    #
    # It runs install.ps1 with the argument uninstall: the latest release's
    # installer takes mingos away.
    $ErrorActionPreference = 'Stop'
    $text = Invoke-RestMethod -Uri 'https://raw.githubusercontent.com/mingosx/mingos/main/install.ps1'
    if (-not $text) { throw 'install.ps1 came back empty; nothing was uninstalled' }
    & ([scriptblock]::Create($text)) uninstall
}
