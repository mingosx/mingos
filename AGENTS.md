# 给 AI 的说明

## 这是什么、代码怎么摆

- `mingos` 是用户敲的命令，叫根。它只做一件事：把 `mingos <词>` 转交给认领这个词的组件。
- 组件是各自独立的程序，装在 `~/.mingos/bin`，不在 PATH 上，每个旁边有一张登记写明它认领哪些词。`install` 组件管装、更新、卸载，也是新组件照着抄的样板。
- 根放在 `root/`，每个组件各占 `components/` 下的一个目录：
	- `cmd/<程序名>/`：只有 `main.go`，把环境读一次，往下传。
	- `internal/command/`：它的 `--help`、每个词做什么。代码先放 `run.go`，大到一个文件看不完再另开包。
	- `contract/`：别的组件能引用的全部，至少有组件名与一份词的清单。
- `shared/` 放程序共用的包，包括 `cli`（命令行解析、帮助、输出、退出码、错误码）、`basedir`（家目录下的位置）、`jsonl`（逐行读写数据）、`settings`（读 `settings.json`，改里面的语言）、`language`（电脑设的是中文还是英文）、`aitool`（认得哪几家 AI 工具，在 PATH 上找程序）、`handover`（换成另一个程序）、`gittool`（查找和安装 Git）、`testseal`（测试碰不到真家目录）。仓库根的 Go 文件只有测试。
- 引用方向：别的组件只经它的 `contract/` 引用；`contract/` 不引用任何组件的 `internal/`、`cmd/`；`shared/` 不引用组件。
- 根的 `contract` 引用时用原名，组件的一律起别名 `<组件名>contract`（如 `installcontract`）。
- 错误码：哪个程序都用得上的在 `shared/cli`；别的组件也会遇到的放所属组件的 `contract`。只给自己用的放 `command`，跟根一样。更里层的包也要报时才单开 `internal/codes`，今天只有 `install` 是这样。
- 环境（环境变量、家目录、当前目录、临时目录）只在 `main.go` 里读，`shared/testseal` 除外。经标准库间接读的也算，如 `os.MkdirTemp("")`、`exec.LookPath`。
- 系统路径片段（`.local/bin`、`Programs` 一类）与 `.mingos` 这个名字只写在 `shared/basedir`。
- 登记的格式、根交给组件什么、组件该做什么：`root/contract/FORMAT.md`。代码靠着的 Go 与系统的事实：`docs/go-stack.md`，每条带实测版本。

## 加一个组件

以组件 `note`、程序 `mingos-note`、词 `note` 为例。组件名与词只用小写字母加数字，字母开头。组件名不能用 `all`，它表示全选。注释、帮助、报错和给人看的结果用英文，`Description` 末尾不加句号。

1. `components/note/contract/contract.go`：先给两样，组件名 `Name`（`"note"`）与词的清单 `Words`（每个是 `cli.Word`：名字、一句说明、它的选项）。照 `components/install/contract`。词要收一个参数，就在这里写 `Argument: "TEXT"`，名字就是帮助里显示的那个，值从 `line.Argument` 取。词写在这里，因为安装程序要拿它写登记，而它引用不了 `components/note/internal/`。
	- 一个词带一层动作时，动作填在它的 `Actions []cli.Word` 里，登记只认这个词。执行表用全名，如 `space add`。
	- `cli.Option` 默认必填，能省略才写 `Optional: true`。空值和重复由 `cli` 拦。
2. `components/note/internal/command/command.go`：`--help` 说的话，词填 `Words: notecontract.Words`（漏了这一项，每个词都不认）。第 2、3 步照 `components/install/internal/command`，带动作、存数据的组件照 `components/space/internal/command`。有数据文件就用 `h.Places = map[string]string{"notes": path}` 让机读帮助报出路径。
3. `components/note/internal/command/run.go`：`Run` 把帮助和执行表交给 `o.Run`，表里按词名或动作全名写它做什么。漏了的词，敲到时报 `internal`。读命令行、帮助、版本、报错、退出码都归 `o.Run`。
	- 结果结构内嵌 `cli.Identity`。只要空数组照常输出、无关的可省字段不出现，几个动作可以共用一个结构。机读 JSON 回显做成了什么。结果不止一种才用 `outcome`。「新建」和「覆盖」是两种结果，「这次做了」和「本来就是」也算两种。
	- 人读用 `Human()`。做成了一件事，最后一行是 `✓ …`。只列、只查都没有这一行。
	- 列表为空时，机读给空数组（Go 的 nil 切片会印成 `null`），对人说一句还没有。
	- 参数有误就报 `cli.WrongLine`。存文字前，组件自己用 `utf8.ValidString` 检查，不通过就报 `cli.WrongLine("mingos note", "text must be UTF-8")`。家目录找不到留到需要它的动作里才报 `cli.BaseDirUnknown`，`--help` 照常，只省去算不出的路径。读写失败用 `cli.IOFailed`。会报的码列进帮助的 `ErrorCodes`，`usage` 与 `internal` 不用列。只用公用的就写 `ErrorCodes: cli.Codes{cli.CodeBaseDirUnknown, cli.CodeIOFailed}`。
4. `components/note/cmd/mingos-note/main.go`：读环境，调 `Run`；带仓的照 `components/space/cmd/mingos-space/main.go` 抄。程序名从 `contract.ProgramOf(notecontract.Name)` 取，目录名跟它一样，发布里的文件名照目录名起。
5. 每个测试包先写这一句，再写测试（在 `shared/testseal`，为什么见下一节）：`func TestMain(m *testing.M) { testseal.Main(m) }`。默认在 `internal/command` 里直接调 `Run`，必须走真进程才编出来。每个词都要测成功结果、失败提示和人看见的字。测人读时给 `cli.Output` 设 `Terminal: true`，成功看 stdout，报错看 stderr。命令行写错不重测，`shared/cli` 测过了。
6. 在 `components/install/internal/layout/layout.go` 加一行导入 `notecontract`，在 `components` 末尾加一行 `component(bin, notecontract.Name, notecontract.Words),`，程序名、路径、登记文件名和帮助里的可选项都由这张表算。`components/install/` 别处一行不用动。漏了这一行，或跟别的组件抢同一个词，`components/install/internal/layout` 的测试红。可选组件还要在 `components/panel/internal/ui/components.go` 的 `components` 表里加一行（组件名与中英显示名），也加在末尾。面板的组件页只列表里的，漏了 `components/panel/internal/ui` 的测试红。
7. `.github/build.sh` 不用改：仓里每个 `package main` 它都编。所以仓里不放不打算发出去的 `package main`，两个的目录名也不能相同。引用了 `shared/cli` 的 Windows 程序都自动带着一份清单，说自己不要管理员；没有它，家用版 Windows 上装不上（`docs/go-stack.md`）。

组件的数据放哪、卸载时怎么办：`root/contract/FORMAT.md`「What a component does」。数据文件夹的名字就用 `notecontract.Name`，逐行读写用 `shared/jsonl`。

找仓调用 `spacecontract.Locate(base, ctx, id, role)`。在 `main.go` 读 `basedir.Env` 和 `spacecontract.Context`（`Cwd`、`CwdErr` 接 `os.Getwd()`，`PathList`、`Env` 接 PATH 和环境）。`id` 留空按当前位置和名单选仓，`role` 留空查仓根，填 `reminders` 这类用途名查目录。没装 `space` 也能读。看返回的 `Source` 再说选了哪个仓。只有 `current` 表示人就在仓里，可以说「当前仓」。`only` 表示人在仓外、只登记了一个仓，`explicit` 表示按指定编号选仓。帮助列 `spacecontract.Codes`，其中已有 `base_dir_unknown` 和 `io_failed`，不用再加。出错原样返回，保留提示。

测试里只用真命令造仓。照 `components/space/cmd/mingos-space/space_test.go` 的 `TestSpace`，在测试包里跑 `go build -buildvcs=false -o <临时目录>/mingos-space.exe github.com/mingosx/mingos/components/space/cmd/mingos-space`。子进程的 HOME、USERPROFILE 和 LOCALAPPDATA 与 `Run` 的 `basedir.Env` 都指向同一个临时家。运行编出的程序，参数给 `space new --path <目录>`（省了 `--path` 就建在临时家的 `mingos`，第二个仓要给另一处），从回执的 `path`、`id` 两个字段取路径和编号。

组件先不改名、不退役。新版不带的组件，更新与卸载都不删它的程序与登记，更新后旧词照样敲得到。改了组件名而词不变的更糟：两张登记都认这个词，老文件名排在前面时，敲它一直起旧程序，再贴一次也救不回。今天的表放不下「只删不装」的名字；第一次有组件要改名或退役的那张单，先把它加上，再改名。

编出来，装进一个假家目录试（`darwin/arm64` 换成这台机器的系统）：

```sh
out=$(mktemp -d)/release home=$(mktemp -d)
bash .github/build.sh "$out" darwin/arm64
try() { env -i HOME="$home" SHELL=/bin/zsh PATH="$home/.local/bin:/usr/bin:/bin" "$@"; }
try "$out/mingos-install_darwin_arm64" install --from "$out" --components space,note
try mingos --help
try mingos space new
(cd "$home/mingos" && try mingos note hello)  # 进临时仓敲：在别处敲，认的是当前目录所在的仓
try "$out/mingos-install_darwin_arm64" uninstall
```

README、skill、版本号都不用动。

## 改代码与测试的规矩

- 这个仓以外的任何文件（别的项目、家目录里的配置）都不改。要动的，报给派活给你的会话，由它去改。
- 这是公开仓：代码、注释、文档、提交说明里没有能指到个人的字样（用户名、个人邮箱），没有带用户名的家目录路径。
- `go.mod` 不带 toolchain 行。
- 依赖只为面板的界面开了头：Bubble Tea 与它带进来的模块。版本锁在 `go.mod`，内容指纹锁在 `go.sum`，源码不进仓；各模块的许可证由 `.github/build.sh` 合成发布附件 `LICENSES.txt`。别处不因此就加依赖：`startup_windows.go`、`lock_windows.go`、`shared/cli/sys_unix.go` 里直接调系统的那几处照旧自己写。
- 注释只写代码里看不出来的为什么。测试的注释写一句：这条防谁受什么害。都不写出处，不引仓里查不到的标准。
- 跑测试：`go test ./...` 跑全部，`go test ./<目录>` 跑一个包。没变的包可能答的是缓存里的旧结果，要真跑加 `-count=1`。
- 测试进程里 `GOPROXY=off`，只读本机已下好的模块。新机器上先跑一次 `go mod download`，否则单跑 `install` 那几个包会缺模块。
- 要拿结果放行的地方（合并队列、发版前、推之前）一律用 `bash .github/test.sh`，参数照 `go test` 的写。`go test` 遇到跳过、一条都没跑到照样退 0，它不会。没给私有词表时扫词那条是跳过，经它跑就是红。
- 每个测试包都要有那一句 `testseal.Main(m)`：它让测试碰不到真家目录，只看得见白名单里的环境变量。漏了的包，仓库根有一条测试会判红，可那时它已经带着真家目录跑过了，所以先写它。
- 产品代码里不埋测试开关。
- 别在自己的 Windows 上跑 `components/install/cmd/mingos-install` 的测试：假家目录隔不住注册表，它会改真的用户级 Path。
- 改了四份装卸脚本，合并前在 macOS 27 的开发机上跑一遍 `go test -count=1 ./components/install/cmd/mingos-install`：合并队列只有 macOS 15。
- 改 `components/install/internal/install` 时守住：装与卸要写的是一串步骤，每步至多动一个文件，装的由 `look(…).steps(…)` 给、卸的由 `removal` 给，除此之外不写盘。测试靠它停在每一步之后。
- 改 `components/install/internal/lock`，或改拿锁的先后，要重跑压测：两边同时装、装与卸混着，在三个系统的托管机器上。常驻测试只守「另一个在装就报 `busy`」，守不到「两边都停下以后不掺着两版」。

## 怕什么、不怕什么

写代码、写测试、审查都拿这张单子量：指不到「怕」里哪一条的，不为它加机制、加测试。

怕：

- 任何一个系统上坏了，还进得了主干、建得出草稿。最坏的一种是门永远是绿的。
- 私有字样、带用户名的家目录路径推上公开仓或进了发布文件：推上去收不回。
- 公开出去的不是仓库主人看过的那几个文件；用过的版本号再发一次。
- 装、更新、卸载弄坏用户家目录里别的东西，或把用户留在再贴一次那一行也救不回的状态。
- 测试碰真家目录。

不怕（已裁定，不再报、不再防）：

- 再贴一次那一行、重跑一次就好的。取不到脚本不算：那一行自己没跑起来，管道照样退 0，再贴不一定好。
- 有这个仓库写权限的账号存心作恶；发布文件不另做签名。
- 只在 macOS 26 或 27 上坏的：合并队列只有 15，发版前才看见。
- 上面引用方向、环境、路径片段、toolchain 行这四条规矩，以及插件版本漏抬，都没有机器守。

## 装卸脚本与插件

- 装（也是更新）与卸载各一行命令，四处是同一行：程序自己说的（`shared/cli` 的 `InstallLine`、`UninstallLine`）、两份 README（`README.md`、`README.zh-CN.md`）、skill。仓库根有测试守着，每个系统守自己的两行。
- 那几行取的是最新发布附件里的四份脚本：`install.sh`、`install.ps1`、`uninstall.sh`、`uninstall.ps1`，所以每一版的附件里都得有这四个名字；`build.sh` 把仓库根的原样拷进去。
- 主干上那四份，只有旧 README 与旧 skill 还在取：不改名、不挪；合进主干，就等于对他们发布，装的是已公开的那一版，而同一份又是下一版的附件。所以要改发布里有什么、清单怎么列时，先把装的脚本写成新旧两版都装得上，合进去，新版公开之后再删旧的那一支；反过来，照旧 README 贴的人当场装不上。
- 装的脚本也被卸的脚本拿去用，所以它说给人的话，装与卸都要说得通。
- 往用户 PATH 加的那一行（`components/install/internal/install/startup_unix.go` 的 `exportLine`）字面不许改：卸载按整行认它，以后每一版都要认得老机器上的。
- 这个仓同时是 Claude Code 的插件市场 `mingosx`：清单在 `.claude-plugin/marketplace.json`，唯一的插件 `luban` 在 `plugins/luban/`。
- 改了 `plugins/luban/` 里任何一个字节，就照 0.x 抬 `plugins/luban/.claude-plugin/plugin.json` 的 `version`：漏抬了，装过的人晚收到更新。第三方市场默认不自动更新。
- 改了 `plugins/luban/` 或 `.claude-plugin/`，合回前在本机用真 `claude` 验一遍（托管机器上没有它）。不碰自己真的 Claude Code 配置与家目录：用临时的 `CLAUDE_CONFIG_DIR` 与 `HOME`，清掉 `XDG_DATA_HOME` 与 `XDG_CACHE_HOME`，用完删掉。
	1. `claude plugin validate .` 与 `claude plugin validate plugins/luban` 都退 0。
	2. `claude plugin install luban --marketplace <这份检出的根目录>`，再 `claude plugin details luban@mingosx`：列出 1 个 skill、0 个钩子。
	3. `claude plugin uninstall luban@mingosx`、`claude plugin marketplace remove mingosx`，再 `claude plugin list --json` 与 `claude plugin marketplace list`：不再列出它们，临时 `HOME` 里仍是空的。

## 合回走 PR

代码与意图页（`docs/intents/`）都经 PR 进主干。直推、强推、删主干被规则拒，可规则挡不住拿着管理员令牌的 AI：不绕规则、不用 `--admin`，靠你自己守。

1. 把本机主干并进要推的分支：主干上随写随提交的意图页，跟着同一个 PR 合进去。
2. 用私有词表扫一遍要公开的东西，全绿才推。推上去就收不回：开过 PR 的提交留在 `refs/pull/<PR>/head`，GitHub 把它标成只读。扫法只有仓库自己那条测试，它报在哪、不报词；不另写 grep。
	- 扫内容。中间的提交推上去同样公开，所以每个提交各在一份干净检出里扫，都用要推的头上那份 `test.sh` 判。在要推的头的检出根下敲这一段，退 0 才算都扫过：

		```sh
		(set -e
		judge=$PWD/.github/test.sh tmp=$(mktemp -d)
		git rev-list origin/main..HEAD >"$tmp/commits"
		for c in $(cat "$tmp/commits"); do
			git worktree add -q --detach "$tmp/scan" "$c"
			(cd "$tmp/scan" && MINGOS_FORBIDDEN_WORDS_FILE=<词表的绝对路径> bash "$judge" -run '^TestNoTrackedFileContainsForbiddenWords$' .)
			git worktree remove "$tmp/scan"
		done)
		```
	- 扫文字。把分支名、`git log --format='%an <%ae>%n%cn <%ce>%n%B' origin/main..HEAD`（每个提交的作者、提交者与说明）、PR 标题与正文写进检出根下的一个文件，`git add` 它（不提交），再在检出根下跑 `MINGOS_FORBIDDEN_WORDS_FILE=<词表的绝对路径> bash .github/test.sh -run '^TestNoTrackedFileContainsForbiddenWords$' .`。用完 `git restore --staged <文件>`，再删掉它。
3. 推分支、开 PR，都用工作室机器号 `mupenzibosco-glitch`。
	- `git push`：本地配置的凭证助手会拿机器号的令牌，取不到就推不上去。
	- `gh`：不给令牌、或 `GH_TOKEN` 为空时，它落回本机默认登录号、照样成功，用的就不是机器号了。所以每一条 `gh` 写命令都这样起：`t="$(gh auth token -h github.com -u mupenzibosco-glitch)" && [ -n "$t" ] && GH_TOKEN="$t" gh <命令>`。
	- 第一条写命令之前，用同样的起法跑 `gh api user --jq .login`，读出的是机器号才往下走。
	- 开 PR 用 `gh pr create`。
4. 记下推上去那一刻的分支头，挂自动合并：`gh pr merge <PR> --auto --match-head-commit <那个分支头>`。
	- 测试只在合并队列里跑，每个系统各跑全部（`.github/workflows/ci.yml`），作业 `gate` 绿了才合进去。PR 自己的 `gate` 绿灯只是报到，没有测；来自 fork 的 PR 一律红。
	- 合并方式由合并队列定，是普通合并：测试定稿与代码的提交号都留在主干历史上。
	- 挂上之后不再往这个 PR 推。要改，就关掉它（`gh pr close <PR>`，照第 3 步的起法），从新分支另开 PR，重走第 1–4 步。
5. 确认真合进去了，「挂上了自动合并」不算：`git fetch origin main`，再 `git merge-base --is-ancestor <代码提交> origin/main` 退 0。
6. 本机主干跟上远端。先在主目录里核 `git status --porcelain --untracked-files=no` 什么都不印，再 `git pull --rebase`。印了东西，`pull` 会整条拒绝：先弄清是谁改的、该提交的提交，别替人还原。没推的意图页提交会接到远端主干之后，已合进去的不会被改写。

检查红了，先读运行日志里的原因：

- 假红（派不出机器一类）：`gh run rerun <运行号> --failed`，或照第 4 步重新入队，记下这是第几趟、为什么。
- 真红：回去修，修完照第 4 步关掉这个 PR、另开。

收货那批提交单开一个只改文档的 PR，在合并队列里同样跑全部：文档也要扫词。

## 发版

在托管机器上走 `.github/workflows/release.yml`，只能手动触发、只认主干；开发机上不编、不发。`gh` 的起法照「合回走 PR」第 3 步。

1. 抬 `shared/cli/cli.go` 的 `Version` 一个次版本号，各程序共用这一处，经 PR 合进主干。用过的版本号永不重用，毛病在下一版修。
	- **起草稿前**，在 Windows 11 家用版上用候选版走完整趟。让脚本和程序都从候选版取，从贴 README 那一行开始，选装 `space`，经根建仓，按原行更新，最后卸载，核仓和名单都还在。托管机的企业版验不出家用版的提权弹窗。
2. `gh workflow run release.yml -f stage=draft`：发的是主干此刻的头。它编、扫词、在 macOS 26 与 27 上跑全部测试、在每台机器上照 README 真装真卸，最后建草稿；草稿在，就等于前面全绿。
3. `gh run view <运行号> --log`：末尾有草稿号（`draft_id`）、清单与清单的指纹（`fingerprint`）。把清单摆给仓库主人看：第一行是标签、目标提交、是不是预发布，下面是每个文件的指纹与名字。之后哪一样变了，指纹都会变。日志里没交出草稿号的草稿一律作废，下一趟会先删掉它。
4. 仓库主人说「发」，才按 `gh workflow run release.yml -f stage=publish -f draft_id=<草稿号> -f fingerprint=<指纹>`：指纹不同就拒，相同就公开，再在几台机器上照 README 原句装、卸。
5. 公开那一步的日志里读到 `draft=false immutable=true` 才算对。读到 `immutable=false`（那一步照样是绿的），是仓库的「发布后不可改」没开着，报给派活给你的会话。它要一直开着：开着，公开之后标签与文件才谁都改不了。

红了：

- 下载断了、派不出机器一类：`gh run rerun <运行号> --failed`，重跑红的那几台。
- 这个版本公开过之后，旧的起草稿那趟不再重跑：`--failed` 不会再查标签用没用过。
- 公开那一步红了：原样重跑。已经公开的只读回，什么都不写。
- 草稿的提交与主干头之间改过 `.github/workflows/`：GitHub 不许这趟运行公开它，重起一次草稿。

## 装上以后怎么转

- 发布的样子与安装程序认什么，写在 `components/install/internal/release` 的包注释里。编得对不对由发版流程管，安装程序核文件完整，试跑根和要装的组件。
- 安装程序不下载 mingos、不记来源。四份脚本把最新发布里这个系统的文件下到临时目录，起其中的安装程序（装是 `install --from <那个目录>`，卸是 `uninstall`，后面跟着卸载那一行接的词），再删掉那个目录。
- 照那一行更新，干活的是新发布自己的安装程序。直接敲 `mingos install --from <目录>`，干活的是已装的旧代码。
- 不保留前一版，也不自动退回。新版出了毛病，往前再发一版，各台机器再贴那一行；不把「最新」指回更早的发布。
- 按普通安装行首次只装根和安装程序。拿到锁后从 `~/.mingos/bin` 认已装组件，正式登记还在就更新，内容坏了也修，只剩程序不算。加上这次 `--components` 点名的选装件，一起装，根最后换。卸载按全表清；带 `--components` 只清点名的选装件，命令、PATH 那一行、各目录都不动。
- 普通安装和更新都不查 Git。只有这次用 `--components` 选中 `space`（含多选和 `all`）时，安装程序才查 Git。缺 Git 时，Windows 用 winget，macOS 用 Homebrew。Mac 没有 Homebrew 就请系统弹窗，本次报未完成，用户装好再重跑。Linux 只给指引。
- 命令在各家共用的文件夹里，要读它的构建信息，主包路径是根的才算自己的。不是的，装就拒绝，卸就把其余的卸净再报错。
- 所以 `root/contract` 的 `Package` 是对外约定。改了它，那一版与之后每一版都要新旧两条都认，直到没有老机器；理由在它的注释里。
- 加不上、撤不掉 PATH 那一行，都不算装或卸失败，写进 `path_hint`。
- 卸载撤空了的启动文件留着不删。代价是 macOS 上留下的空 `.bash_profile` 会挡住以后新建的 `.profile`，少见，不处理。
- 卸载只删 mingos 自己的文件夹，而且空了才删。留下的列在 `kept_dirs` 里，不算失败，里面多半是用户的数据：不要去整个删掉 `~/.mingos`。
- 系统不让删的文件，卸载不猜为什么：删完别的，报 `not_removed`，带系统的原话。Windows 对「正在跑」与「没权限」说的是同一句，分不开。
- Windows 上登记直接替换，挪开登记会让更新中断后的下一次安装漏掉组件。只有换程序时才先把旧的挪开，删不掉的留给下一次更新或卸载清，份数不设上限：旧程序可以一直开着，更新多少次都要成。
- 同一个道理，Windows 上已装的安装程序卸不掉自己，报 `self_uninstall`，提示给出卸载那一行：那一行起的是临时目录里的另一份。

## 已知缺口

- 来源证明挡不住有这个仓库写权限的账号。`gh attestation verify --repo mingosx/mingos --signer-workflow mingosx/mingos/.github/workflows/release.yml --source-ref refs/heads/main <文件>` 只证明文件由主干上的发版工作流编出，不证明那条工作流没被改过。
	- 不能少了 `--source-ref`：少了它，从一个改过工作流的分支编出的也过得了。
	- 已装的程序自己取更新之前，先补上不归这个仓库权限管的信任根。
- Go 在 Apple 芯片上给程序做的是临时签名，源码一改身份就变（Go 1.27.4，2026-12-08 实测）。系统授权按路径认还是按签名认没验过。根不碰受系统保护的目录；第一个会碰的组件来时先验。
- Windows 上按 Ctrl-C，根等组件、面板等 AI 工具自己收尾（`shared/handover/handover_windows.go`）。这一行没有常驻测试，改它要在托管 Windows 上当场验。根被杀时不带走组件。
- 合并队列里的 Windows 是服务器版。发版工作流里的桌面版是 `windows-11-arm`，转译着跑 x64 的程序。
- 装与卸在半路真的失败的测试（`components/install/internal/install/halfway_test.go`）只在 macOS 与 Windows 上编：Linux 的普通用户钉不住文件。
- 私有词表不在公开仓里。测试经 `MINGOS_FORBIDDEN_WORDS_FILE` 拿到它的绝对路径；托管机器上从加密变量 `MINGOS_FORBIDDEN_WORDS` 写进 `$RUNNER_TEMP`，只在要它的那一步。
