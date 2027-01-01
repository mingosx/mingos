---
name: mingos
description: 查、装、更新或卸载 mingos，选装仓库组件——luban@mingosx（github.com/mingosx/mingos）带的命令；装 mingos / 更新 mingos / 卸载 mingos / mingos 装了没 / mingos 什么版本 / 怎样用上 mingos / mingos 建仓 / install, update or uninstall mingos / is mingos installed / mingos version / get started with mingos
---

# 查、装、更新、卸载 mingos 与选装仓库组件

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

第一次只装本体。再贴同一行会更新本体和已装的组件。先跟他说一声，从 GitHub 上 mingosx/mingos 的最新发布取，装到上面那个路径和他家目录下的 `.mingos`。命令所在的目录不在 PATH 里的，往他的终端配置里加一行（Windows 上是用户级 Path 加一项）。普通安装和更新不查 Git，即使已装仓库组件也一样。等他回一句，再跑。

macOS、Linux：

```sh
curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/install.sh | sh
```

Windows：

```powershell
irm https://github.com/mingosx/mingos/releases/latest/download/install.ps1 | iex
```

成没成不看退出码（下载失败时管道照样能退 0）。照「查」再跑一次 `--version`：它的 commit 与安装程序打出的 installed_commit 相同，才是成了。没成，把输出原样告诉他。成了，把 `path_hint` 与 `shadowed_by` 里的话转告他：那一行加上没有、要他做什么、有没有别的 mingos 抢在前面。

## 怎样用上 mingos

推荐仓库组件 `space`，能建仓、登记已有目录，搬家或改名后还能找到里面的文件夹。先照「查」看本体在不在，没装就按上面装。再用 `mingos --help` 看装了什么，已有 `space` 就读 `mingos space --help`。

选装前读 `mingos install --help`，只选这版 `--components` 列出的组件。旧版没列出就建议更新本体，更新后重新查帮助。仍未列出就停下说明。

只有这次选装 `space`（含多选和 `all`）时，才提前说清仓需要 Git，能用就沿用。缺时 Mac 会用 Homebrew 安装，没有 Homebrew 就请系统弹安装窗口。Windows 会用 winget 安装，Linux 只给下载地址。**等他答应选装再跑。**

- macOS、Linux 把上面安装行末尾的 `| sh` 换成 `| sh -s -- install space`。
- Windows 在上面安装行的 `irm` 前加 `$text = `，末尾的 `| iex` 换成 `-ErrorAction Stop`，在同一次 PowerShell 调用里拿到非空脚本后再跑 `iex "& { $text } install space"`。

多选把末尾的 `space` 换成用逗号隔开的名字，中间不加空格。只有他说全装才换成 `all`。

Mac 弹出系统安装窗口时，告诉他「这次还没装成。点安装，装完再说一声」，等他回复再重跑。Linux 缺 Git 时转告 [Git 下载地址](https://git-scm.com/downloads)。

按上面核对本体。选了仓还要跑 `mingos space --version`，确认是 `mingos-space` 且 `commit` 与这次安装回执的 `installed_commit` 一致，才报装成。没拿到回执也算没成。

## 用仓

以 `mingos space --help` 为准。新建前先问仓放哪，没想法就用 `~/mingos/`。已有仓用 `add` 登记，不补目录。非空目录里要新建，先列出内容，等他同意才先 `add` 再 `new`。只有明确要求补齐才在旧仓跑 `new`。

`new` 按会话语言传 `--language zh` 或 `--language en`，其他语言先建英文目录再改名。新仓建好后告诉他「还没有提交，提交之前没有历史」，问要不要提交。保险箱能进历史，含凭证的仓别公开。放独立项目之前，在工作区自己的 `.gitignore` 里单独加一行忽略该项目。

遇到多个候选仓，列出来让他选。问当前仓就进选定的仓再跑 `current`，只有查文件夹的 `folder` 能带 `--space ID`。

## 卸载

卸载保留仓、名单和 Git。想只留本体，卸完再按普通安装行重装。

macOS、Linux：

```sh
curl -fsSL https://github.com/mingosx/mingos/releases/latest/download/uninstall.sh | sh
```

Windows：

```powershell
irm https://github.com/mingosx/mingos/releases/latest/download/uninstall.ps1 | iex
```

成没成同样不看退出码，看它打出的 JSON：`outcome` 是 `uninstalled` 或 `already_uninstalled`，才是卸掉了。是错误，或没有 JSON，把输出原样告诉他。卸掉了，把 `path_hint` 里的话与 `kept_dirs` 转告他：后者是留着他数据的文件夹，不去删。
