---
name: mingos
description: 查、装、更新或卸载 mingos——luban@mingosx（github.com/mingosx/mingos）带的命令；装 mingos / 更新 mingos / 卸载 mingos / mingos 装了没 / mingos 什么版本 / install, update or uninstall mingos / is mingos installed / mingos version
---

# 查、装、更新、卸载 mingos

mingos 是一个命令行程序。它别的用法，装好以后问它自己的 `--help`。

一律用完整路径调它，不靠 PATH：macOS、Linux 上是 `$HOME/.local/bin/mingos`，Windows 上是 `$env:LOCALAPPDATA\Programs\mingos\mingos.exe`。

Windows 上的命令都是 PowerShell 的；手上的 shell 是 Git Bash 时，写成 `powershell.exe -NoProfile -Command '<命令>'`。

## 查

macOS、Linux：

```sh
"$HOME/.local/bin/mingos" --version
```

Windows：

```powershell
& "$env:LOCALAPPDATA\Programs\mingos\mingos.exe" --version
```

打出的 JSON 里有 version 与 commit，告诉他。没有这个文件就是没装。

## 装、更新

同一行。先跟他说一声：从 GitHub 上 mingosx/mingos 的最新发布取，装到上面那个路径和他家目录下的 `.mingos`；命令所在的目录不在 PATH 里的，往他的终端配置里加一行（Windows 上是用户级 Path 加一项）。等他回一句，再跑。

macOS、Linux：

```sh
curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/install.sh | sh
```

Windows：

```powershell
irm https://github.com/mingosx/mingos/releases/latest/download/install.ps1 | iex
```

成没成不看退出码（下载失败时管道照样能退 0）。照「查」再跑一次 `--version`：它的 commit 与安装程序打出的 installed_commit 相同，才是成了。没成，把输出原样告诉他。成了，把 `path_hint` 与 `shadowed_by` 里的话转告他：那一行加上没有、要他做什么、有没有别的 mingos 抢在前面。

## 卸载

macOS、Linux：

```sh
curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/uninstall.sh | sh
```

Windows：

```powershell
irm https://github.com/mingosx/mingos/releases/latest/download/uninstall.ps1 | iex
```

成没成同样不看退出码，看它打出的 JSON：`outcome` 是 `uninstalled` 或 `already_uninstalled`，才是卸掉了。是错误，或没有 JSON，把输出原样告诉他。卸掉了，把 `path_hint` 里的话与 `kept_dirs` 转告他：后者是留着他数据的文件夹，不去删。
