param([string]$MingosWord) & {
    # Installs mingos from the latest release, or updates it:
    #
    #   irm https://raw.githubusercontent.com/mingosx/mingos/main/install.ps1 | iex
    #
    # It downloads this system's files of the release into a temporary
    # directory and starts the installer among them, which checks them and puts
    # them in place. With the argument uninstall (uninstall.ps1) the installer
    # takes mingos away instead. Everything is in this one block, closed on the
    # last line: a script cut short runs nothing. What it sets ends with the
    # block, and it fails with throw: exit would close the caller's window.
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # Windows PowerShell 5.1 downloads many times slower while it draws the bar
    $page = 'https://github.com/mingosx/mingos/releases/latest/download/'
    $dir = Join-Path ([IO.Path]::GetTempPath()) ('mingos.' + [IO.Path]::GetRandomFileName())
    New-Item -ItemType Directory -Path $dir | Out-Null
    try {
        Invoke-WebRequest -UseBasicParsing -Uri ($page + 'SHA256SUMS') -OutFile "$dir\SHA256SUMS"
        $names = @('FORMAT')
        foreach ($line in Get-Content -LiteralPath "$dir\SHA256SUMS") {
            if ($line -match '^[0-9a-f]+ [ *](.*_windows_amd64\.exe)$') { $names += $Matches[1] }
        }
        foreach ($name in $names) {
            Invoke-WebRequest -UseBasicParsing -Uri ($page + $name) -OutFile "$dir\$name"
        }
        $words = @('install', '--from', $dir)
        if ($MingosWord) { $words = @($MingosWord) }
        & "$dir\mingos-install_windows_amd64.exe" $words
        if ($LASTEXITCODE -ne 0) { throw "the mingos installer exited $LASTEXITCODE" }
    } finally {
        Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction Continue
    }
}
