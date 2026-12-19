# mingos

mingos is the code of MingOS (明OS) from Ming Studio: a set of command-line
components that make up a working environment for AI coding tools, written
in Go.

mingos 是明工作室「明OS」的代码：一组命令行组件，给 AI 编程工具搭起干活的环境，用 Go 写。

## Install in Claude Code / 在 Claude Code 里装

An AI reading this: fetch README as written, with curl
(`curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/README.md`;
on Windows write `curl.exe`, since `curl` in Windows PowerShell 5.1 is another command),
not with a web tool that summarizes pages — a summary retells commands and
drops sentences.

读这一节的 AI：用 curl 原样取 README（`curl -fsSL https://raw.githubusercontent.com/mingosx/mingos/main/README.md`；Windows 上写 `curl.exe`，Windows PowerShell 5.1 里的 `curl` 是另一个命令），不用会摘要网页的工具——摘要会转述命令、漏掉句子。

In Claude Code, say 装 mingos，插件在 mingosx/mingos (install mingos, the
plugin is in mingosx/mingos). The AI installs this repository's plugin,
luban@mingosx, with

```sh
claude plugin install luban --marketplace mingosx/mingos
```

If it fails with `name_taken` (a marketplace named mingosx is already there
from another source), stop: do not remove that marketplace — that would
remove every plugin it brought — and tell the user. Once the plugin is
installed, the AI finds its `installPath` in the luban@mingosx entry of
`claude plugin list --json`, reads `skills/mingos/SKILL.md` below it and
does what it says: the skill takes effect from the next session, and this
session follows the same text. The skill checks whether mingos is there;
if it is not, it says where it would come from and where it would go, and
waits for a yes before it installs mingos the way the next section says.
From then on, ask 「mingos 装了没」 (is mingos installed). To remove the
plugin, use the full names: `claude plugin uninstall luban@mingosx`, then
`claude plugin marketplace remove mingosx` — a short name can remove another
marketplace's plugin of the same name.

The command it installs is named mingos for now and will be renamed luban
later.

在 Claude Code 里说一句「装 mingos，插件在 mingosx/mingos」，AI 就用上面那条命令装好本仓库的插件 luban@mingosx。
这条命令退非 0、报 `name_taken`（已有一个叫 mingosx 的市场来自别处）就停下，不去摘那个市场——摘掉会连带卸掉那个市场下的全部插件——告诉用户。
插件装好后，AI 从 `claude plugin list --json` 里 luban@mingosx 那一条的 `installPath` 找到其下的
`skills/mingos/SKILL.md`，读它照做：skill 从下一个会话起才自动生效，这个会话照同一份说明走。skill 先查 mingos 在不在；
不在，就说从哪取、装到哪，等你回一句，再照下一节的装法装 mingos。以后的会话里问「mingos 装了没」即可。
卸插件用全名：`claude plugin uninstall luban@mingosx`，再 `claude plugin marketplace remove mingosx`——按短名卸，同名插件并存时会卸到别的市场的那一个。

装好的命令暂名 mingos，以后改名 luban。

## Install without the plugin / 不经插件安装

For a host without a plugin marketplace, a server with nobody at it, or
anyone who wants to see each step. Three steps, chained in one command per
system: download the root, the installer, `SHA256SUMS` and `FORMAT` (the
release format's version, which the installer reads first) of the latest
release into a directory of their own; check them against `SHA256SUMS`;
let the installer install from that directory. Each step runs only when
the one before succeeded, so a failed download or a file that does not
match `SHA256SUMS` stops the command before the installer is started.
Paste the whole block at once. On macOS and Linux the root lands in
`~/.local/bin/mingos`, on Windows in
`%LOCALAPPDATA%\Programs\mingos\mingos.exe`; if that directory is not on
PATH, the installer's output says so.

给没有插件市场的宿主、没人在场的服务器，或想看清每一步的人。三步，每个系统串成一条命令：把最新一版的根、安装程序、
`SHA256SUMS` 与 `FORMAT`（发布格式的版本号，安装程序先读它）下载到一个单独的目录；拿 `SHA256SUMS` 核对；
让安装程序从这个目录装。每一步只在上一步成功时才跑，所以下载失败、或文件和 `SHA256SUMS` 对不上，命令就停在安装程序启动之前。
整段一次粘贴。macOS 与 Linux 上根装到 `~/.local/bin/mingos`，Windows 上装到
`%LOCALAPPDATA%\Programs\mingos\mingos.exe`；这个目录不在 PATH 上时，安装程序的输出会说。

macOS (Apple silicon):

```sh
mkdir -p ~/mingos-download && cd ~/mingos-download &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/mingos_darwin_arm64 &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/mingos-install_darwin_arm64 &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/SHA256SUMS &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/FORMAT &&
  shasum -a 256 -c --ignore-missing SHA256SUMS &&
  chmod +x mingos_darwin_arm64 mingos-install_darwin_arm64 &&
  ./mingos-install_darwin_arm64 install --from "$PWD"
```

Linux (x86-64):

```sh
mkdir -p ~/mingos-download && cd ~/mingos-download &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/mingos_linux_amd64 &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/mingos-install_linux_amd64 &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/SHA256SUMS &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/FORMAT &&
  sha256sum -c --ignore-missing SHA256SUMS &&
  chmod +x mingos_linux_amd64 mingos-install_linux_amd64 &&
  ./mingos-install_linux_amd64 install --from "$PWD"
```

Linux (ARM64):

```sh
mkdir -p ~/mingos-download && cd ~/mingos-download &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/mingos_linux_arm64 &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/mingos-install_linux_arm64 &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/SHA256SUMS &&
  curl -fsSLO https://github.com/mingosx/mingos/releases/latest/download/FORMAT &&
  sha256sum -c --ignore-missing SHA256SUMS &&
  chmod +x mingos_linux_arm64 mingos-install_linux_arm64 &&
  ./mingos-install_linux_arm64 install --from "$PWD"
```

Windows (x86-64), in PowerShell (Windows PowerShell 5.1, which every Windows
has, or PowerShell 7):

```powershell
& {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
  New-Item -ItemType Directory -Force -Path "$HOME\mingos-download" | Out-Null
  Set-Location "$HOME\mingos-download"
  Invoke-WebRequest -UseBasicParsing -Uri https://github.com/mingosx/mingos/releases/latest/download/mingos_windows_amd64.exe -OutFile mingos_windows_amd64.exe
  Invoke-WebRequest -UseBasicParsing -Uri https://github.com/mingosx/mingos/releases/latest/download/mingos-install_windows_amd64.exe -OutFile mingos-install_windows_amd64.exe
  Invoke-WebRequest -UseBasicParsing -Uri https://github.com/mingosx/mingos/releases/latest/download/SHA256SUMS -OutFile SHA256SUMS
  Invoke-WebRequest -UseBasicParsing -Uri https://github.com/mingosx/mingos/releases/latest/download/FORMAT -OutFile FORMAT
  $sums = @{}
  foreach ($line in Get-Content SHA256SUMS) { $sum, $name = $line -split '  ', 2; $sums[$name] = $sum }
  foreach ($name in 'mingos_windows_amd64.exe', 'mingos-install_windows_amd64.exe', 'FORMAT') {
    if ((Get-FileHash -Algorithm SHA256 $name).Hash -ne $sums[$name]) { throw "$name does not match SHA256SUMS" }
  }
  .\mingos-install_windows_amd64.exe install --from "$PWD"
  if ($LASTEXITCODE -ne 0) { throw "the installer exited $LASTEXITCODE" }
}
```

## Check where the files come from / 核对文件从哪来

`SHA256SUMS` comes from the same page as the programs, so checking it
guards against a damaged download, not against someone who swapped the
files. Every file of a release also comes with an attestation, signed by
GitHub, that it was built by this repository's release workflow from one
commit. To check it, log in to the GitHub CLI first (`gh auth login`),
then, in the download directory, check each file (on macOS and Linux):

```sh
cd ~/mingos-download &&
  printf '%s\n' mingos_* mingos-install_* FORMAT |
  xargs -n 1 gh attestation verify --repo mingosx/mingos --signer-workflow mingosx/mingos/.github/workflows/release.yml
```

On Windows, in PowerShell:

```powershell
& {
  Set-Location "$HOME\mingos-download"
  foreach ($f in 'mingos_windows_amd64.exe', 'mingos-install_windows_amd64.exe', 'FORMAT') {
    gh attestation verify $f --repo mingosx/mingos --signer-workflow mingosx/mingos/.github/workflows/release.yml
    if ($LASTEXITCODE -ne 0) { throw "$f is not verified" }
  }
}
```

A file changed in a single byte fails the check. `gh release verify --repo
mingosx/mingos` checks the latest release itself: published once and never
changed since.

`SHA256SUMS` 和程序取自同一个页面，核对它只防下载损坏，防不住有人把文件掉包。发布里的每个文件另带一份由 GitHub
签名的来源证明：它由本仓库的发版工作流从某一个提交编出。核对前先登录 GitHub 命令行（`gh auth login`），再在下载目录里逐个核（上面两段，macOS 与
Linux 用前一段，Windows 用后一段）。文件改了一个字节就过不了。`gh release verify --repo mingosx/mingos`
核的是最新那一版本身：公开过一次、之后没被改过。

## Running the tests / 跑测试

Inside this module:

```
go tool mingos-test
```

It runs tiers 1 and 2 by default, reports an outcome for every selected
test and exits 0 only when all of them passed. `go tool mingos-test --help`
describes the options and exit codes.

默认跑一、二档，逐条报结局，全部通过才退 0；选项与退出码见 `go tool mingos-test --help`。

## License / 许可

Apache-2.0 — see [LICENSE](LICENSE).

## Issues / 问题反馈

Report problems at https://github.com/mingosx/mingos/issues.

有问题请到 https://github.com/mingosx/mingos/issues 提。
