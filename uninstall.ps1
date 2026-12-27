& {
    # Uninstalls mingos:
    #
    #   irm https://github.com/mingosx/mingos/releases/latest/download/uninstall.ps1 | iex
    #
    # It runs install.ps1 with the argument uninstall: the latest release's
    # installer takes mingos away.
    $ErrorActionPreference = 'Stop'
    try {
        $text = Invoke-RestMethod -Uri 'https://github.com/mingosx/mingos/releases/latest/download/install.ps1'
        if (-not $text) { throw 'nothing came' }
    } catch {
        throw "The download broke off ($_). Paste the same line again."
    }
    iex "& { $text } uninstall" # [scriptblock]::Create is refused in PowerShell's constrained language
}
