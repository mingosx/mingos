# 给 AI 的说明

- 项目外的文件归主会话动：这个仓以外的任何路径（别的项目、大仓库里的文件、家目录里的配置），在这里干活的子代理与开发会话不改，要动的报给主会话，由主会话去改。
- 这是公开仓：代码、注释、文档、提交说明里不写能指到个人的字样（用户名、个人邮箱这类），也不写带用户名的家目录路径。
- 跑测试：`go test ./...` 跑全部，`go test ./<目录>` 跑一个包。直接敲 `go test` 时，没变的包可能答的是 Go 缓存里的旧结果，要真跑加 `-count=1`。`go test` 遇到跳过、一条都没筛到照样退 0，所以要拿结果放行的地方（合并队列、发版前、推之前）一律用 `.github/test.sh`（它每次都真跑），参数照 `go test` 的写：有一条红、有一条被跳过、一条都没通过，都不退 0。没给私有词表时扫词那条是跳过，经它跑就是红。
- 每个测试包都要有经封死模块的 `TestMain`：`func TestMain(m *testing.M) { testseal.Main(m) }`（`github.com/mingosx/mingos/shared/testseal`）。它把家目录指向一个建不出来的路径，测试进程只见白名单里的环境变量。漏了的包由仓库根的一条测试判红，判红时那个包已经跑过、碰得到真家目录，所以新加测试包先写它。
- 代码、测试与工作流靠着的 Go 与工具事实记在 `docs/go-stack.md`，每条带实测版本。

## 怕什么、不怕什么

写代码、写测试、审查都拿这张单子量：指不到「怕」里哪一条的，不为它加机制、加测试。

怕：

- 任何一个系统上坏了，还进得了主干、建得出草稿；最坏的一种是门永远是绿的
- 私有字样、带用户名的家目录路径推上公开仓或进了发布文件（推上去收不回）
- 公开出去的不是他看过的那几个文件；用过的版本号再发一次
- 装、更新、卸载弄坏用户家目录里别的东西，或把用户留在再贴一次那一行也救不回的状态
- 测试碰真家目录

不怕（已裁定，不再报、不再防）：

- 再贴一次那一行、重跑一次就好的。取不到脚本不算：那一行自己没跑起来，管道照样退 0，再贴不一定好
- 有这个仓库写权限的账号存心作恶（见「已知依赖与缺口」来源证明那条）；发布文件不另做签名
- 看帮助、看版本时，下游提前不读，程序照样报成功
- 合并队列只有 macOS 15：只在 26 或 27 上坏的，发版前才看见
- 下面五条代码规矩、插件版本漏抬，都没有机器守

## 代码规矩（没有机器守，写的人与审代码的看）

- 布局与引用方向：组件（`root/`、`install/`）的包只放在自己的 `cmd/`、`internal/`、`contract/` 下，仓库根只放测试；别的组件只经它的 `contract/` 引用，`contract/` 不引用任何组件的 `internal/`、`cmd/`，`shared/` 不引用组件
- 环境（环境变量、家目录、当前目录、临时目录）只在 `func main` 所在的文件里读一次再往下传，`shared/testseal` 除外；经标准库间接读的（`os.MkdirTemp("")`、`exec.LookPath` 一类）也算
- 系统路径片段（`.local/bin`、`Programs` 一类）与自己的文件夹名 `.mingos` 只写在 `shared/basedir`
- 对一组取值（错误码、清单的毛病一类）分支的 switch 把每个值都列出来
- `go.mod` 不带 toolchain 行

## 装卸脚本与插件

- 装（也是更新）与卸载各一行命令，两份 README（`README.md`、`README.zh-CN.md`）与 skill 里逐字相同；命令起的是仓库根的四份脚本（`install.sh`、`install.ps1`、`uninstall.sh`、`uninstall.ps1`），脚本合进主干就等于发布。已装出去的 skill 永远起主干上这几个文件名：四份脚本不改名、不挪。
- 程序的提示（`shared/cli` 的 `InstallLine`、`UninstallLine`）指发布附件里的同名四份。附件由 `.github/build.sh` 编发布时放进去：装的两份原样，卸的两份只把取装的那份的地址从主干换成发布附件；0.3.0 公开之后仓库根的也换过去，那几行就删。每一版都得有这四个名字。装的脚本里说给人的话，装与卸都要说得通。
- 装时往用户的 PATH 加一项、卸时撤掉：macOS 与 Linux 是启动文件末尾的一行（`install/internal/install/startup_unix.go` 的 `exportLine`），Windows 是用户级 Path 的一项。那一行的字面以后每一版都要认得，不改。加不上、撤不掉都不算失败，写进 `path_hint`。卸载撤空了的启动文件留着不删；macOS 上留下的空 `.bash_profile` 会挡住以后新建的 `.profile`，少见，不处理。
- 别在自己的 Windows 上跑安装那组测试（`install/cmd/mingos-install`）：假家目录隔不住注册表，它会改真的用户级 Path。
- 改这四份脚本的，合并前在他的开发机（macOS 27）上跑一遍安装那组测试：`go test ./install/cmd/mingos-install`。
- 这个仓同时是 Claude Code 的插件市场 `mingosx`：市场清单在 `.claude-plugin/marketplace.json`，唯一的插件 `luban` 在 `plugins/luban/`，里面只有清单与一个 skill。第三方市场默认不自动更新。
- 改了插件（`plugins/luban/` 里任何一个字节）就照 0.x 抬 `plugins/luban/.claude-plugin/plugin.json` 的 `version`：漏抬了，装过的人晚收到更新。
- 改了 `plugins/luban/` 或 `.claude-plugin/` 的 PR，合回前在本机跑一遍真 `claude` 的读数（托管机器上没有 `claude`）：在临时 `CLAUDE_CONFIG_DIR` 加临时 `HOME`、清掉 `XDG_DATA_HOME` 与 `XDG_CACHE_HOME` 的环境里，`claude plugin validate .` 与 `claude plugin validate plugins/luban` 都退 0；`claude plugin install luban --marketplace <这份检出的根目录>` 装上后，`claude plugin details luban@mingosx` 列出 1 个 skill、0 个钩子；`claude plugin uninstall luban@mingosx`、`claude plugin marketplace remove mingosx` 之后，`claude plugin list --json` 与 `claude plugin marketplace list` 不再列出它们，临时 `HOME` 里仍是空的；用完删掉临时目录。不碰自己真的 Claude Code 配置与家目录。

## 合回走 PR

代码与意图页都经 PR 进主干：

1. 推之前把本机主干并进要推的分支：主干上随写随提交的意图页跟着同一个 PR 合进去。
2. 推之前用私有词表扫一遍要公开的东西，全绿才推——推上去就收不回：开过 PR 的提交留在 `refs/pull/<PR>/head`，GitHub 把它标成只读。扫法只有一种，就是点名仓库自己那条测试，它读 git 管着的每个文件的内容与路径，报在哪、不报词；不另写 grep。
	- 内容：要推的每个提交（中间的提交推上去同样公开）各在一份干净检出里扫，判的都用要推的头上那份 `test.sh`。在要推的头的检出根下敲这一段，退 0 才算都扫过：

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
	- 文字：在要推的头的检出里，把分支名、`git log --format='%an <%ae>%n%cn <%ce>%n%B' origin/main..HEAD`（每个提交的作者、提交者与提交说明）、PR 标题与正文写进检出根下的一个文件，`git add` 它（不提交），再在检出根下跑一次 `MINGOS_FORBIDDEN_WORDS_FILE=<词表的绝对路径> bash .github/test.sh -run '^TestNoTrackedFileContainsForbiddenWords$' .`。文件在根下、不在 `docs/` 下，带 ` !docs` 的词照样查。用完 `git restore --staged <文件>` 再删掉它。
3. 用工作室机器号 `mupenzibosco-glitch` 推分支、开 PR。`git push` 经代码仓本地配置的凭证助手拿机器号的令牌，取不到就推不上去。`gh` 不给令牌时用本机 gh 的默认登录号，不是机器号；`GH_TOKEN` 为空时它同样落回默认号、照样成功。所以每一条 `gh` 写命令都这样起，取令牌失败或取到空即停：`t="$(gh auth token -h github.com -u mupenzibosco-glitch)" && [ -n "$t" ] && GH_TOKEN="$t" gh <命令>`；第一条之前先用同样的起法跑 `gh api user --jq .login`，读出的是机器号才往下走。开 PR 用 `gh pr create`。
4. 测试只在合并队列里跑：macOS 15、Linux x64、Linux arm64、Windows 四台各跑全部（`.github/workflows/ci.yml`），汇总作业 `gate` 要每台都是 `success` 才绿，绿了才合进去。PR 自己的 `gate` 绿灯只是报到，日志里写明没测；来自 fork 的 PR 一律红。记下推上去那一刻的分支头，挂自动合并：`gh pr merge <PR> --auto --match-head-commit <那个分支头>`。合并方式由合并队列定（普通合并，测试定稿与代码两个提交号留在主干历史上），禁用 `--admin`（它绕过合并队列）。挂上之后不再往这个 PR 推：要改，就关掉它（`gh pr close <PR>`，照第 3 步的起法），从新分支另开 PR，重新走第 1–4 步。
5. 读到真合进主干、远端此刻的主干含那个代码提交才算合回：先 `git fetch origin main`，再 `git merge-base --is-ancestor <代码提交> origin/main` 退 0；「挂上了自动合并」不算。
6. 本机主干跟上远端：`git pull --rebase`。主目录里有改了没提交的（暂存了的也算；没跟踪的新文件不算），它整条拒绝、什么都不拉，所以在主目录里先核：`git status --porcelain --untracked-files=no` 什么都不印才往下走；印了，就先弄清是谁改的、该提交的提交，别替人还原（普通合并保留原提交，已合进去的不会被改写；本机还没推的意图页提交接到远端主干之后）。
7. 检查红了（入队之前，或被踢出合并队列）先读原因（检查的运行日志）：派不出机器一类的假红，重跑那趟检查（`gh run rerun <运行号> --failed`）或重新入队（第 4 步那条），并记这是第几趟、为什么；真红回去修，修完照第 4 步关掉这个 PR、另开。

收货那批提交单开一个只改文档的 PR 合进去，在合并队列里同样跑全部（文档也要扫词）。

## 发版

在托管机器上走 `.github/workflows/release.yml`，只能手动触发、只认主干；开发机上不编、不发。每次发版先把 `shared/cli/cli.go` 的 `Version`（各程序共用这一处）抬一个次版本号，经 PR 合进主干。会话里 AI 用机器号按两次（起法照「合回走 PR」第 3 步）：

1. `gh workflow run release.yml -f stage=draft`：发的是主干此刻的头。编与扫词 → macOS 26、27 跑全部测试，七台（合并队列那四台、这两台，加桌面版的 `windows-11-arm`）照 README 的行先装线上那一版、再装这一版、新开窗口按名字敲、再卸 → 来源证明 → 建草稿。草稿在，就等于前面全绿。`gh run view <运行号> --log` 的末尾有草稿号（`draft_id`）、清单与清单的指纹（`fingerprint`），把清单摆给他看。日志里没交出草稿号的草稿一律作废，下一趟会先删掉它。
2. 他说「发」，才按 `gh workflow run release.yml -f stage=publish -f draft_id=<草稿号> -f fingerprint=<指纹>`：再读一遍清单，指纹不同就拒；相同就公开、读回，再在五台上照 README 原句装、卸。公开那一步的日志里读到 `draft=false immutable=true` 才算对；读到 `immutable=false`（那一步照样是绿的）就是仓库的「发布后不可改」没开着，报给主会话。清单第一行是标签、目标提交、是不是预发布，下面是每个文件的指纹与名字：看过之后这里面哪一样变了，指纹都会变。

红了：取脚本偶尔回 503（raw.githubusercontent.com），`gh run rerun <运行号> --failed` 重跑红的那几台；这个版本公开过之后，旧的起草稿那趟不再重跑（`--failed` 不会再查标签用没用过）。公开那一步红了原样重跑：已经公开的只读回、什么都不写。草稿的提交与主干头之间改过 `.github/workflows/` 的，GitHub 不许这趟运行的令牌公开它，重起一次草稿。仓库要一直开着「发布后不可改」：开着，公开之后标签与文件才谁都改不了。用过的版本号永不重用，毛病在下一版修。

## 安装与发布怎么转

- 发布格式定义在 `install/internal/release`，由 `.github/build.sh` 写、安装程序读：`<程序>_<goos>_<goarch>` 的裸程序、四份装卸脚本、`SHA256SUMS`。编的是仓里每个 `package main`，都用 `-buildvcs=true` 从提交干净的检出编，编得对不对由发版流程管；安装程序只核程序表里每个程序这台机器的那一份在 `SHA256SUMS` 里有没有那一行，对不上、读不出都是 `release_unusable`，再从程序里读出提交号。安装只有一个入口：`<发布目录>/mingos-install_<goos>_<goarch> install --from <发布目录>`，安装程序自己不联网、不记来源；用户跑的那一行由四份脚本把最新发布下到临时目录、起这个入口、再删掉临时目录。要在本机编一份：`bash .github/build.sh <检出之外还不在的目录>`，后面写上系统（如 `darwin/arm64`）就只编那几个。
- 更新由新发布自己的安装程序执行（那一行下载它、起它）；直接敲 `mingos install --from <发布目录>` 时执行的是已装的旧代码。不保留前一版，也不自动退回：新版出了毛病，往前再发一版，各台机器再贴那一行就好；不把「最新」指回更早的发布。0.2.0 靠安装记录认自己的，东西放在 `~/.local/share/mingos` 与 `~/.cache/mingos`；之后的版本没有记录，也不看那两处（2026-12-27 用公开的 0.2.0 在 macOS 的假家目录里实测）：0.2.0 的安装程序遇到干净装的新版，装报 `target_not_ours`、卸报 `record_missing`，都不动。装着 0.2.0 的先用它自己卸掉再装新的；直接盖上去，它的安装程序、登记、记录与锁没人收，新版卸完还在。那时再叫 0.2.0 的安装程序去卸，它答 `uninstalled`，收走的只是它自己那几样，新版的三个文件都在。
- 装了什么看盘，不另记账。除了命令，自己的东西都在 `~/.mingos/bin`（Windows 上是 `%USERPROFILE%\.mingos\bin`，不看 `HOME`）：安装程序与登记。那里面按名字认，坏了直接换、直接删；命令在各家共用的文件夹里，读它的构建信息，主包路径是根的才算自己的，不跑它；链接、文件夹、别的程序、半截的命令都不是：装拒绝，卸把其余的卸净之后报错，都是 `target_not_ours`。所以根的主包路径是对外约定（`root/contract` 的 `Package`）：README 那一行起的是新版的安装程序，去认盘上旧的命令，只认新路径的新版会把老机器的装和卸全拒掉；所以改路径的那一版与它之后的每一版都要新旧两条都认，直到没有老机器。不用先发过渡版：老机器不一定装过它。卸载只删自己的文件夹（`Places.Dirs`），空了才删；里面有东西的、是链接的、系统没让删的都留下，不算失败，`kept_dirs` 里列出它们的路径；各家共用的空着也留，不列。
- 安装程序在 Windows 上：正在跑的程序盖不掉，所以换一个文件是三步，先把旧文件改名挪开（`.<名>.replaced.<号>`，号从 1 数起，取还没人用的，份数不设上限：旧程序可以一直开着，更新多少次都要成）、再把新的改名进去、最后删掉挪开的那份；前两步之间目标缺席，停在那里、第二次改名失败都一样，再贴一次就好；旧程序还在跑、删不掉的，不算失败，留给下一次更新或卸载清（只认整个名字都对得上的，同一版再贴不清）。正在跑的程序删不掉自己，所以已装的安装程序被叫去卸载（经根或直接起）时什么都不动、报 `self_uninstall`，提示给出卸载那一行——那一行起的是临时目录里的另一份。
- 卸载遇到系统不让删的文件，三个系统一种做法：不看系统为什么不让，接着往下删，别的卸净（含登记）之后报 `not_removed`，`details.files` 逐个列出还在的，带系统的原话；命令的位置上又是别人的东西时，这一次不提，等这些文件删掉了、再卸一次才报 `target_not_ours`。Windows 对正在跑的程序与真没权限说的是同一句「Access is denied.」，分不开，所以提示不断言是哪一种：如果正被占用，先关掉用着它的程序，再跑卸载那一行。只有读不出命令、认不出它是谁的，才停在那里报 `io_failed`。
- 安装程序的测试对实现的前提（测试写死的，改实现时守住）：装与卸要写的是一串步骤，每步至多动一个文件（撤启动文件那一行时，写旁边的临时文件再改名换上算一步，停在中间的由下一次装或卸开头清掉），装的由 `look(…).steps(…)` 给、卸的由 `removal` 给（测试停在每一步之后），`Install` 与 `Uninstall` 只照它们写盘。
- 同一个家目录里同时只有一个在装或卸：读盘之前拿锁（`install/internal/lock`），拿不到当场报 `busy`，不等。锁不在盘上留东西；系统给不出锁的照装。两边同时装不混搭由压测当场验，没有常驻测试：改这把锁、或改拿锁的先后，重跑压测。

## 已知依赖与缺口

- Go 在 Apple 芯片上给编出的程序做临时签名：同一份源码重编签名身份不变，源码一改（每次升级）身份就变（Go 1.27.4，2026-12-08 实测）。系统授权按路径认还是按签名认没验过；根不碰受系统保护的目录，轮到会碰的组件之前验。
- Windows 上，根起子进程、原样带回退出码，由托管的 Windows 那台经已装的根跑过（`install/cmd/mingos-install/script_windows_test.go`）；按 Ctrl-C 时根登记接收、不处理，等子进程自己收尾，改这一行时在托管 Windows 上当场验过（旧写法红、新写法绿），没有常驻测试；根被杀时不带走子进程。合并队列里的 Windows 是服务器版；发版检查另有一台桌面版（`windows-11-arm`，跑的是 x64 的程序）。
- 来源证明挡不住有这个仓库写权限的账号：`gh attestation verify --repo mingosx/mingos --signer-workflow mingosx/mingos/.github/workflows/release.yml --source-ref refs/heads/main <文件>` 证明文件由这个仓库主干上的发版工作流编出，不证明那条工作流没被改过。少了 `--source-ref`，推一个改过这条工作流的分支、从那里起它，编出的也过得了；带着它，有写权限的账号仍能经 PR 把改过的工作流合进主干，不必是管理员。已装的程序自己取更新之前，补上不归这个仓库权限管的信任根。
- 主干上锁：直推、强推、删主干都被规则拒，代码只经 PR 进主干。规则挡得住手滑、挡不住拿着管理员令牌的 AI：不绕规则、不用 `--admin` 是 AI 必须守的规矩。工作目录里的本地提交不经门。
- 禁用字样的真词表不在公开仓里，测试经环境变量 `MINGOS_FORBIDDEN_WORDS_FILE` 拿到它的绝对路径；托管机器上从加密变量 `MINGOS_FORBIDDEN_WORDS` 取，只在要它的那一步的环境里，写进 `$RUNNER_TEMP`。测试在运行时读仓外的一个文件，是测试标准「跨项目」的有意例外：词表不能进公开仓。
- 装与卸真的在半路失败的测试（`install/internal/install/halfway_test.go`）把装下的文件逐个钉住：macOS 用用户不可变标志（`chflags uchg`），Windows 用不共享删除的打开；Linux 的普通用户钉不住文件，不编这条。产品里不埋测试开关、用计数或路径分流注入不了，这是唯一的造法；macOS 那一半对测试标准「写失败的注入用计数或路径分流，不用改权限」字面是一处偏离，已认下（这个标志在超级用户下删不删得掉没核过；测试只在普通用户下跑过）。
