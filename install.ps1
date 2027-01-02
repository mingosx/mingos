param([string]$MingosWord)
& {
    # Installs mingos from the latest release, or updates it:
    #
    #   irm https://github.com/mingosx/mingos/releases/latest/download/install.ps1 | iex
    #
    # It downloads this system's files of the release into a temporary
    # directory and starts the installer among them, which checks them and puts
    # them in place. Given uninstall and what follows it, as uninstall.ps1 gives
    # them, the installer takes mingos away instead, or only the components
    # named, so what this says must fit both.
    # Everything is in this one block, closed on the last line: a script cut
    # short runs nothing. What it sets ends with the block, and it fails with
    # throw: exit would close the caller's window. It needs no method of a .NET
    # type: PowerShell's constrained language, set by policy, refuses most.
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # Windows PowerShell 5.1 downloads many times slower while it draws the bar
    $page = 'https://github.com/mingosx/mingos/releases/latest/download/'
    $dir = Join-Path $env:TEMP "mingos-$(New-Guid)"
    # On stderr, since stdout is the installer's; where that cannot be, unsaid.
    function say($text) { try { [Console]::Error.WriteLine($text) } catch { } }
    New-Item -ItemType Directory -Path $dir | Out-Null
    try {
        say 'Downloading mingos'
        try {
            Invoke-WebRequest -UseBasicParsing -Uri ($page + 'SHA256SUMS') -OutFile "$dir\SHA256SUMS"
            foreach ($line in Get-Content -LiteralPath "$dir\SHA256SUMS") {
                if ($line -match '^[0-9a-f]+  (.*_windows_amd64\.exe)$') {
                    $name = $Matches[1]
                    Invoke-WebRequest -UseBasicParsing -Uri ($page + $name) -OutFile "$dir\$name"
                }
            }
        } catch {
            say 'The download broke off. Paste the same line again.'
            throw
        }
        $words = @('install', '--from', $dir)
        if ($MingosWord -ceq 'install' -and $args.Count) {
            # PowerShell parses an unquoted comma list as an array. Windows PowerShell
            # can drop literal quotes and empty arguments when starting a program.
            $components = $args[0] -join ','
            if ($args.Count -ne 1 -or $components -match '["\x00]') {
                throw 'Use install followed by one comma-separated list of component names.'
            }
            $words += "--components=$components"
        } elseif ($MingosWord -or $args.Count) {
            # Any other words are the installer's to judge, their comma lists put back.
            $words = @($MingosWord; $args | ForEach-Object { $_ -join ',' })
        }
        try { & "$dir\mingos-install_windows_amd64.exe" $words } catch {
            # It never started: the system refused, or a virus scanner had deleted it. Anything
            # else goes on as it is: PowerShell 5.1 comes here too when an installer that did
            # start, and may have changed something, writes to a stderr that is redirected.
            if ($_.FullyQualifiedErrorId -notin 'NativeCommandFailed', 'CommandNotFoundException') { throw }
            throw "mingos was downloaded but does not run on this computer: $(($_ -split "`n")[0])`nNothing was changed. If the system blocked it, a security setting has to allow it first."
        }
        if ($LASTEXITCODE -ne 0) { throw "the mingos installer exited $LASTEXITCODE" }
    } finally {
        # A Windows on ARM, which translates this program, lets go of it a tenth of a second or two after it ended.
        Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue
        if (Test-Path -LiteralPath $dir) { Start-Sleep 1; Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue }
    }
} @args
