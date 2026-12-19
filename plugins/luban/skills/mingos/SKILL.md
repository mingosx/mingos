---
name: mingos
description: 查或装 mingos——luban@mingosx（github.com/mingosx/mingos）带的命令；装 mingos / mingos 装了没 / mingos 什么版本 / install mingos / is mingos installed / mingos version
---

# 查 mingos 在不在；不在，照 README 装上

mingos 是一个命令行程序。这份说明只管两件事：查它装了没、是什么版本；没装就照 GitHub 上 mingosx/mingos 最新那个发布的 README 装上。怎么下载、核对、安装只写在 README 里，这里只说去 README 的哪一段、怎么跑、跑完看什么。它别的用法，装好以后问它自己的 `--help`。

## 规矩

- 一律用完整路径调它，不用裸名，也不先在 PATH 上找（PATH 上没有那个目录，或先找到别的同名程序时，都会答错）：
  - macOS、Linux 上是 `$HOME/.local/bin/mingos`；
  - Windows 上是 `%LOCALAPPDATA%\Programs\mingos\mingos.exe`，PowerShell 里写 `$env:LOCALAPPDATA\Programs\mingos\mingos.exe`。
- Windows 上，这里每条命令都是 PowerShell。不论手上的 shell 是 PowerShell 还是 Git Bash，都同样起：先把命令存成 `$env:TEMP` 下的一个 .ps1 文件（不放进下载目录），再用 `powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "<那个 .ps1 的完整路径>"` 起它。桌面版 Windows 默认不许跑脚本；发版冒烟就是这样跑 README 的 Windows 段的。
- Windows 上取网页用 `curl.exe`，不写裸的 curl：PowerShell 里的 curl 是 Invoke-WebRequest 的别名。
- 某条命令被钩子或权限规则拦下：停下，把拦下的原文告诉他，不换写法绕过去。
- 不确定的不猜：照下面的路走不通时停下，把看到的原样告诉他、问他。

## 一、查

跑一次 `--version`。macOS、Linux 上：

```sh
"$HOME/.local/bin/mingos" --version
```

Windows 上（照上面存成 .ps1 起）：

```powershell
& "$env:LOCALAPPDATA\Programs\mingos\mingos.exe" --version
```

看结果，三种：

1. 打出一个 JSON 对象、其中 program 是 mingos：装了。告诉他 version 与 commit；modified 为 true 时加一句它是从带未提交改动的源码编出来的（为 null 是编的时候没记下）。到此为止；他还要别的，去问同一条完整路径加 `--help`。
2. 那个路径上什么都没有（macOS、Linux 上 `ls -l "$HOME/.local/bin/mingos"` 报没有这个文件；Windows 上 `Test-Path -LiteralPath "$env:LOCALAPPDATA\Programs\mingos\mingos.exe"` 回 False）：没装，往下走第二步。
3. 那个路径上有东西，却没答出这样的 JSON（报错、不是 JSON、program 不对）：停下，什么都不动——不删、不覆盖、不装——把路径和它的输出告诉他，等他说怎么办。

## 二、没装：先说一声，等他一句

先认平台。macOS、Linux 上跑 `uname -sm`：`Darwin arm64` 是 macOS (Apple silicon)，`Linux x86_64` 是 Linux (x86-64)，`Linux aarch64` 是 Linux (ARM64)。Windows 上读 `$env:PROCESSOR_ARCHITECTURE`：`AMD64` 是 Windows (x86-64)。别的都没有发布（比如 Intel 芯片的 Mac、ARM 芯片的 Windows）：停下，告诉他这个系统上没有可装的发布，不装。

平台在这四个里，就跟他说清楚，再等他回一句：

- 要装 mingos；
- 从哪取：GitHub 上 mingosx/mingos 最新的发布（https://github.com/mingosx/mingos/releases/latest），文件先下到 `~/mingos-download`（Windows 上是 `$HOME\mingos-download`），核对指纹后由里面的安装程序来装；
- 装到哪：根装到 `$HOME/.local/bin/mingos`（Windows 上 `%LOCALAPPDATA%\Programs\mingos\mingos.exe`），安装程序另在自己的数据目录里留一份它自己和安装记录；
- 装完马上核来源证明，核不过就当场卸掉。

他说装才往下走；没回、或说不装，就停。

## 三、装：照 README 原样跑

1. 拿最新发布的标签：

   ```sh
   curl -fsSI https://github.com/mingosx/mingos/releases/latest
   ```

   回的 `location:` 头是 `https://github.com/mingosx/mingos/releases/tag/<标签>`，最后一段就是标签。Windows 上同一条写成 curl.exe。

2. 用 curl 原样取那个标签上的 README，不用网页抓取或摘要工具（它们会转述命令）：

   ```sh
   curl -fsSL "https://raw.githubusercontent.com/mingosx/mingos/<标签>/README.md"
   ```

   `<标签>` 换成上一步读到的标签。只认这个标签上的 README：它就是发版时冒烟证过能装上那一版的那一份。

3. 在 README 的「不经插件安装」（Install without the plugin）那一节，找以本系统的标签开头的那一行——`macOS (Apple silicon)`、`Linux (x86-64)`、`Linux (ARM64)`、`Windows (x86-64)` 之一，Windows 那一行在 README 里折到下一行——它后面的第一个代码块就是装法（macOS、Linux 是 sh 代码块，Windows 是 powershell 代码块）。整块原样跑一次，一个字不改，不拆开，不挑着跑：

   - macOS、Linux 上，把整块当一条命令在 shell 里跑；
   - Windows 上，把整块存成 .ps1，照「规矩」里那条 powershell.exe 起法起。

   块里哪一步失败（下载失败、指纹对不上），整条命令就停在安装程序启动之前；安装程序自己失败时，它退非 0、打出一个带 code 的错误 JSON。哪一种都停下，把输出告诉他；不换别的工具重下，不跳过核对。

4. 读安装程序最后打出的那个 JSON：outcome、places.root（根装到的完整路径，下面都用它）、on_path。

5. 马上核来源证明，照 README 的「核对文件从哪来」（Check where the files come from）那一节。

   先跑 `gh auth status`（Windows 上同样存成 .ps1 起）。gh 没装（找不到这个命令），或没登录（它退非 0）：停下，跟他说清楚——指纹已经核过，文件下载时没坏；来源证明是 GitHub 签名的、证明文件由 mingosx/mingos 的发版工作流编出来的那一份，要先登录 GitHub 的命令行 gh 才核得了，这台机器上 gh 没装（或没登录），所以核不了；mingos 已经照 README 装上了。然后问他：只凭指纹就这样装着，还是先登录 gh（`gh auth login`；没装 gh 的先装上）再核。

   - 他说就这样装着：跳过核对，往下走第 7 步；报结果时写明「来源证明没核」，不许说成核过。
   - 他说先登录：等他登好（`gh auth status` 退 0），再核。
   - 他说不要了：照第 6 步卸掉。

   gh 登录着：跑那一节里本系统的代码块（macOS、Linux 用 sh 那段，Windows 用 powershell 那段，存成 .ps1 起），原样、整段。退 0 就是核过了，往下走第 7 步。

6. 核不过（退非 0，或输出里有哪个文件没过）：当场卸掉，然后告诉他是哪一个没过、原文是什么。macOS、Linux 上用根的完整路径卸（根把卸载转交给已装的安装程序），再删下载目录：

   ```sh
   "$HOME/.local/bin/mingos" uninstall && cd ~ && rm -rf ~/mingos-download
   ```

   Windows 上不经根卸（根删不掉正在跑的自己），用下载目录里那份安装程序卸，再删下载目录；存成 .ps1 起：

   ```powershell
   & "$HOME\mingos-download\mingos-install_windows_amd64.exe" uninstall
   if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
   Remove-Item -Recurse -Force "$HOME\mingos-download"
   ```

   卸载报错就停下，把输出告诉他，不再删别的。到此为止。

7. on_path 为 false（根所在的目录不在 PATH 上）时：

   macOS、Linux 上，问他要不要把 `$HOME/.local/bin` 加进 shell 的启动配置——加了他在终端里能直接敲命令名；AI 照旧用完整路径。他说要才加，说不要就不动。哪个文件看 `$SHELL`：zsh 用 `~/.zshrc`；bash 在 Linux 上用 `~/.bashrc`，在 macOS 上用 `~/.bash_profile`（终端在 macOS 上开的是登录 shell）；别的 shell 不猜，把要加的那一行给他看、问他加在哪。写之前记下这个文件原本在不在。加的那一行带标记注释，写前先查，有了就跳过；文件末尾不是换行的，先补一个换行：

   ```sh
   f=~/.zshrc
   grep -qF '# added by luban@mingosx' "$f" 2>/dev/null || {
     [ -s "$f" ] && [ -n "$(tail -c 1 "$f")" ] && printf '\n' >> "$f"
     printf '%s\n' 'export PATH="$HOME/.local/bin:$PATH" # added by luban@mingosx' >> "$f"
   }
   ```

   （`f` 换成选定的那个文件。）它要从下一个新开的终端起才生效。他以后要删掉这一行，或要卸掉 mingos 时，按标记删，写回同一个文件（文件是快捷方式的，照样写进它指向的那一份）：

   ```sh
   f=~/.zshrc
   grep -qF '# added by luban@mingosx' "$f" && {
     grep -vF '# added by luban@mingosx' "$f" > "$f.luban-tmp"
     cat "$f.luban-tmp" > "$f" && rm -f "$f.luban-tmp"
   }
   ```

   这个文件原本不在、删完是空的，连文件一起删；加的时候补过换行的，那个换行留着，告诉他。

   Windows 上不提议改 PATH：只告诉他根在哪、AI 一直用完整路径调它（安装程序输出里的 path_hint 说的就是这件事）。

8. 最后用 places.root 那条完整路径再跑一次 `--version`，把输出给他看。报结果时说清：version 与 commit；根装到了哪，下载目录 `~/mingos-download` 留着（Windows 上卸载要用它里面那份安装程序）；来源证明核过了，还是「来源证明没核」；启动配置加了没有、加在哪个文件。往后的事去问同一条完整路径加 `--help`。
