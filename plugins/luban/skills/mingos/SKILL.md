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
- Windows 上，这里每条命令都是 PowerShell。不论手上的 shell 是 PowerShell 还是 Git Bash，都同样起：先把命令存成 `$env:TEMP` 下的一个 .ps1 文件（不放进下载目录；只写 ASCII，路径用上面那种 `$env:`、`$HOME` 的写法，不抄展开后的原文），再用 `powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "<那个 .ps1 的完整路径>"` 起它。桌面版 Windows 默认不许跑脚本；发版冒烟就是这样跑 README 的 Windows 段的。这样起的脚本正常跑完总是退 0，里面原生命令自己退几传不出来；只有脚本 `throw`（README 的两段失败时就是这样）、碰上带 `-ErrorAction Stop` 的错误（这两种退 1）或 `exit` 时才不是 0。所以下面要看原生命令结局的地方，脚本都把它打印出来，看输出，不看起脚本的退出码。
- Windows 上取网页用 `curl.exe`，不写裸的 curl：Windows PowerShell 5.1 里的 curl 是 Invoke-WebRequest 的别名；写 `curl.exe`，5.1 与 PowerShell 7 都对。
- 某条命令被钩子或权限规则拦下：停下，把拦下的原文告诉他，不换写法绕过去。
- 不确定的不猜：照下面的路走不通时停下，把看到的原样告诉他、问他。

## 一、查

macOS、Linux 上：

```sh
ls -l "$HOME/.local/bin/mingos" ~/mingos-download/attestation-not-checked
"$HOME/.local/bin/mingos" --version
```

Windows 上（照上面存成 .ps1 起）：

```powershell
Test-Path -LiteralPath "$env:LOCALAPPDATA\Programs\mingos\mingos.exe", "$HOME\mingos-download\attestation-not-checked"
& "$env:LOCALAPPDATA\Programs\mingos\mingos.exe" --version
```

第一行看两样在不在：根，和下载目录里的 attestation-not-checked（它在，就是那次装的来源证明还没核过，见第三步）。看结果，三种：

1. `--version` 打出一个 JSON 对象、其中 program 是 mingos：装了。告诉他 version 与 commit；modified 为 true 时加一句它是从带未提交改动的源码编出来的（为 null 是编的时候没记下）。attestation-not-checked 在的，再告诉他「来源证明没核」，问他要不要现在核：要，就照第二步第 2 条查 gh，能核就补核——取的是已装这一版的 README，不是最新的：`--version` 打出的 version 前面加 v 就是它的标签（发布的标签都写成 v<版本>），照第三步第 3 条用这个标签取 README，再照第三步第 5 条核下载目录里的文件；不要，就这样。其余到此为止；他还要别的，去问同一条完整路径加 `--help`。
2. 根那个路径上什么都没有（`ls` 报没有这个文件，Windows 上第一个是 False）：没装，往下走第二步。
3. 那个路径上有东西，却没答出这样的 JSON（报错、不是 JSON、program 不对）：停下，什么都不动——不删、不覆盖、不装——把路径和它的输出告诉他，等他说怎么办。

## 二、没装：先查清楚，说一声，等他一句

1. 认平台。macOS、Linux 上跑 `uname -sm`：`Darwin arm64` 是 macOS (Apple silicon)，`Linux x86_64` 是 Linux (x86-64)，`Linux aarch64` 是 Linux (ARM64)。Windows 上读 `$env:PROCESSOR_ARCHITECTURE`：`AMD64` 是 Windows (x86-64)。别的都没有发布（比如 Intel 芯片的 Mac、ARM 芯片的 Windows）：停下，告诉他这个系统上没有可装的发布，不装。

2. 查核得了核不了来源证明：它要 GitHub 的命令行 gh，登录着 github.com，而且有 `attestation` 子命令。macOS、Linux 上：

   ```sh
   gh auth status --hostname github.com; echo "auth $?"
   gh attestation verify --help > /dev/null; echo "attestation $?"
   ```

   Windows 上（存成 .ps1 起）：

   ```powershell
   if (-not (Get-Command gh -ErrorAction SilentlyContinue)) { 'auth 127'; exit }
   gh auth status --hostname github.com; "auth $LASTEXITCODE"
   gh attestation verify --help > $null; "attestation $LASTEXITCODE"
   ```

   读打出来的两个数：`auth 127` 是 gh 没装；`auth` 是别的非 0，是 github.com 上没登录（或登录出了问题）；`auth 0` 而 `attestation` 非 0，是 gh 太旧、还没有这个子命令；两个都是 0 才核得了。

3. 跟他说清楚，再等他回一句：

   - 要装 mingos；
   - 从哪取：GitHub 上 mingosx/mingos 最新的发布（https://github.com/mingosx/mingos/releases/latest），文件先下到 `~/mingos-download`（Windows 上是 `$HOME\mingos-download`），核对指纹后由里面的安装程序来装；
   - 装到哪：根装到 `$HOME/.local/bin/mingos`（Windows 上 `%LOCALAPPDATA%\Programs\mingos\mingos.exe`），安装程序另在自己的数据目录里留一份它自己和安装记录；
   - 核得了：装完马上核来源证明（它证明文件是 mingosx/mingos 的发版工作流编出来的、由 GitHub 签名）；核不过就当场卸掉；核不了（连不上 GitHub 这类）就停下问他。
   - 核不了：指纹照样会核，那只防下载损坏，防不住文件被人掉包；来源证明要 gh 登录着才核得了，这台机器上 gh 没装（或没登录、太旧），所以核不了。问他：只凭指纹装，还是先把 gh 弄好（没装的装上、太旧的升级，再 `gh auth login`）再装。

   他说装才往下走；没回、或说不装，就停。他说先弄好 gh 的，等他弄好，重跑第 2 条，两个都是 0 再往下。他说只凭指纹装的，往下走第三步，跑完第 4 条直接到第 7 条（第 5、6 条都跳过），报结果时写明「来源证明没核」，不许说成核过。

## 三、装：照 README 原样跑

1. 先放下「还没核」的标记（核过了才删它；中途断了，之后的会话在第一步看得见）。macOS、Linux 上：

   ```sh
   mkdir -p ~/mingos-download && : > ~/mingos-download/attestation-not-checked
   ```

   Windows 上（存成 .ps1 起）：

   ```powershell
   New-Item -ItemType Directory -Force "$HOME\mingos-download" > $null
   New-Item -ItemType File -Force "$HOME\mingos-download\attestation-not-checked" > $null
   ```

2. 拿最新发布的标签：

   ```sh
   curl -fsSI https://github.com/mingosx/mingos/releases/latest
   ```

   回的 `location:` 头是 `https://github.com/mingosx/mingos/releases/tag/<标签>`，最后一段就是标签。Windows 上同一条写成 curl.exe。

3. 用 curl 原样取那个标签上的 README，不用网页抓取或摘要工具（它们会转述命令）：

   ```sh
   curl -fsSL "https://raw.githubusercontent.com/mingosx/mingos/<标签>/README.md"
   ```

   `<标签>` 换成上一步读到的标签（第一步里补核的，换成已装那一版的标签）。只认这个标签上的 README：它就是发版时冒烟证过能装上那一版的那一份。

4. 在 README 的「不经插件安装」（Install without the plugin）那一节，找以本系统的标签开头的那一行——`macOS (Apple silicon)`、`Linux (x86-64)`、`Linux (ARM64)`、`Windows (x86-64)` 之一，Windows 那一行在 README 里折到下一行——它后面的第一个代码块就是装法（macOS、Linux 是 sh 代码块，Windows 是 powershell 代码块）。整块原样跑一次，一个字不改，不拆开，不挑着跑：

   - macOS、Linux 上，把整块当一条命令在 shell 里跑；
   - Windows 上，把整块存成 .ps1，照「规矩」里那条 powershell.exe 起法起。

   块里哪一步失败（下载失败、指纹对不上），整条命令就停在安装程序启动之前；安装程序自己失败时，它退非 0、打出一个带 code 的错误 JSON。哪一种都停下，把输出告诉他；不换别的工具重下，不跳过核对。

   跑成了，读安装程序最后打出的那个 JSON：outcome、places.root、on_path。places.root 应当就是上面那条完整路径（`$HOME`、`LOCALAPPDATA` 展开以后）；对不上就停下，告诉他两边各是什么。

5. 马上核来源证明，照 README 的「核对文件从哪来」（Check where the files come from）那一节：跑那一节里本系统的代码块（macOS、Linux 用 sh 那段，Windows 用 powershell 那段，存成 .ps1 起），原样、整段。

   跑之前先核要核的文件都在下载目录里：就是第 4 条装法那一块下载的文件里、除了指纹清单之外的那三个——本系统的根、本系统的安装程序、发布格式的版本文件，名字照那一块里写的（第一步里补核的，看照已装版本的标签取来的那份 README 里本系统那一块）。macOS、Linux 上 `ls -l ~/mingos-download`，Windows 上 `Get-ChildItem "$HOME\mingos-download"`（存成 .ps1 起）。缺任何一个就不跑这一段，算核不了（下面第三种），跟他说清缺的是哪个。这一步不能省：缺了文件时，sh 那段在 zsh 里一个文件都不核也会退 0。

   三个都在，再跑那一段，读结局，分三种：

   - 核过：那三个文件都在，而且起那一块的命令退 0（不看有没有输出；Windows 上那段失败时会 throw，所以 .ps1 跑完退 0 就是核过）。删掉标记——macOS、Linux 上 `rm ~/mingos-download/attestation-not-checked`，Windows 上 `Remove-Item -LiteralPath "$HOME\mingos-download\attestation-not-checked" -ErrorAction Stop`（存成 .ps1 起）。这一趟是第一步里补核的，到此为止；是刚装的这一趟，往下走第 7 步。
   - 核不过：输出里有一句 `HTTP 404` 的报错，报错里的地址是 `mingosx/mingos/attestations/sha256:<指纹>`（实测过的原文：`Error: HTTP 404: Not Found (https://api.github.com/repos/mingosx/mingos/attestations/sha256:<指纹>?per_page=30&predicate_type=…)`）。这是 GitHub 说没有与这个指纹相符的来源证明。只要有一句是这样，就算核不过，不论输出里别的是什么。按那串指纹认出是下载目录里哪个文件（它的 sha256 就是那串），照第 6 步当场卸掉，告诉他是哪个文件、原文是什么。
   - 核不了：其余一律算这一种——缺了文件没跑，或退非 0 却没有上面那样的一句。不卸；停下跟他说清楚：mingos 已经装上了、指纹核过了，来源证明这一步没核成、原文是什么。问他：就这样装着（标记留着，报结果时写明「来源证明没核」），过会儿再核（第一步看得到标记，到时重走这一条），还是卸掉（照第 6 步）。他说装着或过会儿再核的：刚装的这一趟往下走第 7 步，第一步里补核的到此为止。

6. 卸掉：先卸，再删下载目录，然后告诉他为什么卸、gh 的原文是什么。macOS、Linux 上用根的完整路径卸（根把卸载转交给已装的安装程序）：

   ```sh
   "$HOME/.local/bin/mingos" uninstall && cd ~ && rm -rf ~/mingos-download
   ```

   Windows 上不经根卸（根删不掉正在跑的自己），用下载目录里那份安装程序卸；存成 .ps1 起：

   ```powershell
   & "$HOME\mingos-download\mingos-install_windows_amd64.exe" uninstall
   if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
   Remove-Item -Recurse -Force -ErrorAction Stop "$HOME\mingos-download"
   ```

   退非 0 就停下，把输出告诉他，不再删别的。到此为止。

7. on_path 为 false（根所在的目录不在 PATH 上）时：

   Windows 上不提议改 PATH：只告诉他根在哪、AI 一直用完整路径调它（安装程序输出里的 path_hint 说的就是这件事）。

   macOS、Linux 上，问他要不要把 `$HOME/.local/bin` 加进 shell 的启动配置——加了他在终端里能直接敲命令名；AI 照旧用完整路径。他说要才加，说不要就不动。

   启动配置文件，加和撤都照这一份认。先跑 `zsh -c 'printf "%s\n" "${ZDOTDIR:-$HOME}"'`，打出来的是 zsh 读 .zshrc 的目录（设了 ZDOTDIR 的就不是家目录；zsh 读 `~/.zshenv`，所以设在那里的也问得出；没装 zsh 的就是家目录），下面记作 `<zsh 目录>`。

   - 加：看 `$SHELL`，选一个他的终端本来就会读、新建了也不会挡掉别的文件的：
     - zsh：`<zsh 目录>/.zshrc`；
     - bash，Linux 上：`~/.bashrc`；
     - bash，macOS 上（终端开的是登录 shell，只读 `~/.bash_profile`、`~/.bash_login`、`~/.profile` 里第一个存在的那个）：就加在那第一个存在的文件里；三个都不在，才新建 `~/.bash_profile`；
     - 别的 shell 不猜：把要加的那一行给他看，问他加在哪。只加在他的 shell 读得懂这种 `export PATH=…` 写法、又就在家目录或 `<zsh 目录>` 下的点文件里（撤时只在这两处找）；不是的（csh 这类读不懂这种写法；fish 的配置在 `~/.config/fish` 下，不在这两处；或文件在别的目录），不加，告诉他为什么、AI 照旧用完整路径。
   - 撤（他以后要删掉这一行，或要卸掉 mingos 时；多半在之后的会话里）：在家目录与 `<zsh 目录>` 下的点文件里找，下面这条列出带标记字样的文件，每一个都跑一遍撤的那段（两处是同一个目录时会列两遍，第二遍打出 not in 即可）：

     ```sh
     LC_ALL=C command find -L ~ "<zsh 目录>" -maxdepth 1 -name '.*' -type f -exec grep -lF '# added by luban@mingosx' {} +
     ```

     列出来的不一定都是加过那一行的文件（他敲过的命令进了历史、编辑器的交换文件、别的程序的状态文件都可能带这串字样）。撤的那段只认 AI 写下的那一整行：整行逐字等于下面三种写法之一，才算；只是含这串字样的行不算，一个字节不动；带 NUL 字节的文件（交换文件这类，不是文本）整份不动；文件里没有那一整行的，不动。

   下面两段的 `f=` 那一行换成选定的文件。两段整段在一对括号里跑，开头设 `LC_ALL=C`：判 NUL、找整行、删整行、量字节都按字节做，不随 locale 变（不合 UTF-8 的字节不会被当成 NUL，也不会让哪一行被静默丢掉）；grep 写成 `command grep`，用的是系统那一个，不是会话里可能换过的同名函数。读不了的文件不动，报 cannot read，不当成没有那一行。文件是快捷方式的，两段里 while 那一行会顺着链一跳一跳走到最后那个真文件（相对的链按它所在的目录接），在真文件上改，链原样留着；链绕成圈的，不动，告诉他。新内容整份写进真文件旁边的临时文件、写成了才换上去，换上之前原文件一个字节不动。成没成看最后打出的那一行，不看退出码；没成的，原文件没动，删掉留下的 `.luban-tmp`，把报错告诉他。

   加的那一行是 `l` 那一整行，原本不在的文件后面接 ` (file created)`，末尾原本没有换行的接 ` (newline added before)`——撤这一行要用的事实就写在行尾，之后的会话照它就能逐字节撤回；写前先查，这三种之一的整行已经在了就跳过：

   ```sh
   (
   export LC_ALL=C
   f=~/.zshrc
   n=0; while [ -L "$f" ] && [ "$n" -lt 40 ]; do r=$(readlink "$f"); case "$r" in /*) f=$r ;; *) f=$(dirname "$f")/$r ;; esac; n=$((n + 1)); done
   l='export PATH="$HOME/.local/bin:$PATH" # added by luban@mingosx'
   t="$f.luban-tmp"
   if [ -L "$f" ]; then
     echo "NOT added: cannot follow the links of $f"
   elif [ -e "$f" ] && [ ! -r "$f" ]; then
     echo "NOT added: cannot read $f"
   elif [ -e "$f" ] && [ "$(tr -d '\000' < "$f" | wc -c)" -ne "$(wc -c < "$f")" ]; then
     echo "NOT added: $f holds NUL bytes, not a text file"
   elif command grep -qxF -e "$l" -e "$l (file created)" -e "$l (newline added before)" "$f" 2>/dev/null; then
     echo "in $f (already)"
   else
     if [ ! -e "$f" ]; then
       printf '%s\n' "$l (file created)" > "$t" && mv "$t" "$f"
     elif [ -n "$(tail -c 1 "$f")" ]; then
       cp -p "$f" "$t" && { cat "$f" && printf '\n%s\n' "$l (newline added before)"; } > "$t" && mv "$t" "$f"
     else
       cp -p "$f" "$t" && { cat "$f" && printf '%s\n' "$l"; } > "$t" && mv "$t" "$f"
     fi
     if command grep -qxF -e "$l" -e "$l (file created)" -e "$l (newline added before)" "$f" 2>/dev/null; then echo "in $f"; else echo "NOT added to $f"; fi
   fi
   )
   ```

   最后一行是 `in <文件>` 就是加上了（`NOT added` 开头的就是没加上），从下一个新开的终端起生效。

   撤：

   ```sh
   (
   export LC_ALL=C
   f=~/.zshrc
   n=0; while [ -L "$f" ] && [ "$n" -lt 40 ]; do r=$(readlink "$f"); case "$r" in /*) f=$r ;; *) f=$(dirname "$f")/$r ;; esac; n=$((n + 1)); done
   l='export PATH="$HOME/.local/bin:$PATH" # added by luban@mingosx'
   t="$f.luban-tmp"
   if [ -L "$f" ]; then
     echo "NOT removed: cannot follow the links of $f"
   elif [ ! -e "$f" ]; then
     echo "not in $f: no such file"
   elif [ ! -r "$f" ]; then
     echo "NOT removed: cannot read $f"
   elif [ "$(tr -d '\000' < "$f" | wc -c)" -ne "$(wc -c < "$f")" ]; then
     echo "not touched: $f holds NUL bytes, not a text file"
   elif ! mark=$(command grep -xF -e "$l" -e "$l (file created)" -e "$l (newline added before)" "$f"); then
     echo "not in $f: no line of ours"
   else
     case "$mark" in *'(newline added before)') cut=2 ;; *) cut=1 ;; esac
     if [ "$(tail -n 1 "$f")" = "$mark" ] && [ -z "$(tail -c 1 "$f")" ] && { [ "$cut" -eq 1 ] || [ "$(wc -l < "$f")" -gt 1 ]; }; then
       keep=$(( $(wc -c < "$f") - ${#mark} - cut ))
       cp -p "$f" "$t" && if [ "$keep" -gt 0 ]; then head -c "$keep" "$f"; fi > "$t" && mv "$t" "$f"
     else
       [ "$(tail -n 1 "$f")" = "$mark" ] && echo "only that line removed: the end of $f is no longer as it was written"
       cp -p "$f" "$t" && { command grep -vxF -e "$l" -e "$l (file created)" -e "$l (newline added before)" "$f"; [ $? -le 1 ]; } > "$t" && mv "$t" "$f"
     fi
     case "$mark" in *'(file created)') [ -s "$f" ] || rm "$f" ;; esac
     if command grep -qxF -e "$l" -e "$l (file created)" -e "$l (newline added before)" "$f" 2>/dev/null; then echo "NOT removed: still in $f"; else echo "not in $f any more"; fi
   fi
   )
   ```

   最后一行是 `not in <文件> any more` 就是撤掉了，前面多一行 `only that line removed: …` 的，是文件末尾已经不是当初追加的那几个字节（比如编辑器去掉了最后的换行），只删了那一整行、没去切末尾，文件不逐字节等于加之前的样子，告诉他；`not in <文件>: …` 是那个文件里本来就没有这一整行，`not touched: …` 是它不是文本，这两种都没动它（`NOT removed` 开头的就是没撤掉）。这一行还是文件最后一行、末尾逐字节还是当初追加的样子的，文件逐字节回到加之前的样子（原本不在的，连文件一起删掉）；它后面又有人加了别的行的，只删掉这一行，行尾写着 newline added before 的，那时补的那个换行留在原处，告诉他。

8. 最后用同一条完整路径再跑一次 `--version`（第一步那条），把输出给他看。报结果时说清：version 与 commit；根装到了哪，下载目录 `~/mingos-download` 留着（Windows 上卸载要用它里面那份安装程序）；来源证明核过了，还是「来源证明没核」；启动配置加了没有、加在哪个文件。往后的事去问同一条完整路径加 `--help`。
