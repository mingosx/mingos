# 给 AI 的说明

- 项目外的文件归主会话动：这个仓以外的任何路径（别的项目、大仓库里的文件、家目录里的配置），在这里干活的子代理与开发会话不改，要动的报给主会话，由主会话去改。
- 跑测试走入口：在仓里敲 `go tool mingos-test`。直接 `go test` 只用于点名了包或用例的排障，结果不算数。这一条「跑」也记账：在干净的检出上（没有没提交的改动，没被忽略的未跟踪文件也算改动）不点名测试、不带 `--seed` 与 `--timeout` 跑绿，就在缓存基准下 `mingos/test/` 落一张「跑」的记录；同键的记录在、没过 7 天，再敲同一条就一条测试都不起、退 0，汇总的 `run_record` 写明认的是哪一趟（`run_id`）、几点写的。工作区脏着、点名了测试、带了 `--seed` 或 `--timeout` 的照跑，不认也不记，`run_record.not_recorded` 说原因。「跑」的记录与判决的通过记录是两种，互不顶；`--full` 与缺省也互不顶。记录只是缓存，删掉即重跑。细节只写在 `tools/mingos-test/internal/record/FORMAT.md`「跑」的记录那一节：键里有什么见「What goes into the key」，漏什么见「What the key leaves out」，还有哪些情形不认不记见「When a run looks its record up, and when it writes one」。
- 判决（托管机器上每个 PR 与合并队列跑的就是它，见「合回走 PR」；本机跑它只为排障）：在候选提交的干净检出里（检出头就是这个提交、`git status` 什么都不显示；被忽略的文件不让检出算脏，但会编进入口的除外：入口的主模块就是被判的模块时，入口依赖里属于这个模块的每个包 go 会编的每个文件、连同 `go.mod`、`go.sum`，按内容逐个核对候选提交的树，被忽略、未跟踪、被 index 标志（skip-worktree、assume-unchanged）藏起来的都算）敲 `MINGOS_FORBIDDEN_WORDS_FILE=<私有词表的路径> go tool mingos-test verdict <commit>`（提交号、短号、分支、标签都认）。检出头不是它退 5 `not_at_candidate`，工作区不干净或入口的源文件对不上候选退 5 `dirty_worktree`，都不起测试、不落记录：判结局的规矩住在 `go tool` 从这份检出现编的入口里，只有检出就是候选，规矩才是候选自己的。判决从版本库只读取出这个提交的内容、放进临时目录里一份带自己 git 仓的副本、在那里跑全部三档，档时限不可放宽（判决不收 `--timeout`）；全过才在缓存基准下 `mingos/test/` 落一张通过记录（`$XDG_CACHE_HOME` 是绝对路径时在它下面，否则 `$HOME/.cache`）。同一个模块的同一份内容、同一个入口程序（按内容取指纹）、同样的 go 设置、白名单变量与词表再判时认记录、一条测试都不起，记录过 7 天不认。没给词表的判决不算通过。记录只是缓存，删掉即重跑；格式见 `tools/mingos-test/internal/record/FORMAT.md`。入口不自己并主干：先把主干并进来、再点名并入后的那个提交。
- 入口拉起的 go 命令带着调用方自己的环境（含家目录），和平常敲 `go` 一样：`go env -w` 写下的设置照常生效，编译缓存与遥测落在 Go 平常放的地方。被测的测试进程不同：经 `-exec` 那层起，只见白名单里的环境变量，`HOME`（Windows 上连同 `USERPROFILE`、`LOCALAPPDATA`）指向一个建不出来的路径，临时目录变量（Windows 上是 `TEMP`、`TMP`）指向每个测试进程自己的临时目录，Windows 上 `SystemRoot` 原样放行；按系统给的这份数据只定义在 `shared/testseal`。
- 每个测试包都要有经封死模块的 `TestMain`：`func TestMain(m *testing.M) { testseal.Main(m) }`（`github.com/mingosx/mingos/shared/testseal`），没有的话入口一条都不跑。测试的档位写在它的文档注释里：`//mingos:tier N`（N 为 1、2、3，不写算一档）。要调用方特意打开才跑的测试，在文档注释里写 `//mingos:switch NAME`：变量 NAME 没给或为空时它不选中、列进汇总的 `switched_off`，点名时记没处理完（原因 `switched_off`）。
- 这是公开仓：代码、注释、文档、提交说明里不写能指到个人的字样（用户名、个人邮箱这类）。
- 没点名的整树直跑（`go test ./...`）在封死模块里被拒绝、指向 `go tool mingos-test`；点名一个包照常跑，结果不进 Go 的测试缓存。这是协作信号，不是安全边界（`go test -c` 编出来手动跑照样能过；只在 macOS 与 Linux 上认得出）。
- 代码规矩的门是 `tools/mingos-test/internal/gates` 里的测试，经入口每趟都跑：布局与引用方向、环境只在 `func main` 所在文件里读（`shared/testseal` 除外）、协程只经 `shared/cli` 的 `Go` 起、系统路径片段只在 `shared/basedir`、标了 `//mingos:enum` 的类型每个 switch 列全值、go.mod 不带 toolchain 行。环境门与协程门认的是一份点名的调用名单：名单外经标准库间接读环境（`os.MkdirTemp("")`、`exec.LookPath` 一类）或另起协程（`exec.Cmd` 的 Cancel、非文件的 Stdout 一类）的写法不在射程内，归审代码。Go 的实测事实记在 `docs/go-stack.md`，每条带实测版本。

## 合回走 PR

代码与意图页都经 PR 进主干，本机不再跑合回前的判决（只留边写边跑的内循环）：

1. 推之前把本机主干并进要推的分支：主干上随写随提交的意图页跟着同一个 PR 合进去。
2. 推之前用私有词表扫一遍要公开的东西，零命中才推——推上去就收不回：开过 PR 的提交留在 `refs/pull/<PR>/head`，GitHub 把它标成只读。扫法只有一种：扫内容的那条测试，`MINGOS_FORBIDDEN_WORDS_FILE=<词表的绝对路径> go tool mingos-test TestNoTrackedFileContainsForbiddenWords`，退 0、汇总的 outcomes 里它是 pass（不在 switched_off 里）才算扫过。它扫 `git ls-files` 列出的每个文件的工作区内容与路径，词表照它自己的读法读（大小写、注释、` !docs`）；不另写 grep。
	- 内容：`git rev-list origin/main..<要推的头>` 里的每个提交（中间的提交推上去同样公开），各在一份干净检出里（`git worktree add --detach <临时目录> <提交>`）跑它。
	- 文字：在要推的头提交那份检出里，把分支名、`git log --format='%an <%ae>%n%cn <%ce>%n%B' origin/main..<要推的头>`（每个提交的作者、提交者的名字与邮箱、提交说明）、PR 标题与正文写进检出根下的一个文件，`git add` 它（不提交），再跑它一次。文件在根下、不在 `docs/` 下，带 ` !docs` 的词照样查。
	- 用完先撤掉那个文件（`git restore --staged <文件>`，再删掉它），再 `git worktree remove <临时目录>`：检出里留着暂存或多出来的文件时它拒绝删。
3. 用工作室机器号推分支、开 PR。`git push` 经代码仓本地配置的凭证助手拿机器号的令牌，取不到就推不上去。`gh` 不给令牌时用本机 gh 的默认登录号，不是机器号；`GH_TOKEN` 为空时它同样落回默认号、照样成功。所以每一条 `gh` 写命令都这样起，取令牌失败或取到空即停：`t="$(gh auth token -h github.com -u <机器号>)" && [ -n "$t" ] && GH_TOKEN="$t" gh <命令>`（机器号的登录名是 `tools/mingos-release/internal/github` 里的 `MachineLogin`）；第一条之前先用同样的起法跑 `gh api user --jq .login`，读出的是机器号才往下走。开 PR 用 `gh pr create`。
4. 记下推上去那一刻的分支头，挂自动合并：`gh pr merge <PR> --auto --match-head-commit <那个分支头>`。合并方式由合并队列定（普通合并，测试定稿与代码两个提交号留在主干历史上），禁用 `--admin`（它绕过合并队列）。挂上之后不再往这个 PR 推：要改，就关掉它（`gh pr close <PR>`，照第 3 步的起法），从新分支另开 PR，重新走第 1–4 步。
5. 读到真合进主干、远端此刻的主干含那个代码提交才算合回：先 `git fetch origin main`，再 `git merge-base --is-ancestor <代码提交> origin/main` 退 0；「挂上了自动合并」不算。
6. 本机主干跟上远端：`git pull --rebase`（普通合并保留原提交，已合进去的不会被改写；本机还没推的意图页提交接到远端主干之后）。
7. 检查红了（入队之前，或被踢出合并队列）先读原因（检查的运行日志）：机器忙一类的假红，重跑那趟检查（`gh run rerun <运行号> --failed`）或重新入队（第 4 步那条），并记这是第几趟、为什么；真红回去修，修完照第 4 步关掉这个 PR、另开。

收货那批提交单开一个只改文档的 PR 合进去，同样跑全量（文档也要扫词）。

## 已知依赖与缺口

- 组件目录跟着进程环境里的 `XDG_DATA_HOME` 走：只在 shell 配置里设了它的人，从图形界面或系统服务起的宿主看不到这个值，根会找到另一个目录（`$HOME/.local/share/mingos/components`）。`mingos --help` 回显用的是哪个目录、取自哪个变量。
- Go 在 Apple 芯片上给编出的程序做临时签名：同一份源码重编签名身份不变，源码一改（每次升级）身份就变。系统授权按路径认还是按签名认没验过；根不碰受系统保护的目录，轮到会碰的组件之前验。
- Windows 只编不跑：根在那里起子进程、原样带回退出码、自己忽略 Ctrl-C 让子进程处理，这一段没在真 Windows 上跑过；根被杀时不带走子进程。
- 根与安装程序都要用 `-buildvcs=true` 从提交干净的检出编（机读输出里的提交号由它写进去；PATH 上没有 git 时它响亮失败，默认的写法会静默不写）：安装程序 `mingos-install` 只认这样编出的发布目录（`<程序>_<goos>_<goarch>` 两个裸程序加 `SHA256SUMS`）。首装是直接起发布目录里的安装程序：`<发布目录>/mingos-install_<goos>_<goarch> install --from <发布目录>`，这也是任何状态下的恢复路径；开发机上的固定发布目录是缓存基准下 `mingos/release/`，由发版工具编：`MINGOS_FORBIDDEN_WORDS_FILE=<私有词表的路径> go tool mingos-release build <提交>`（在临时克隆里编、核构建信息、扫词表，全过才整份换掉那个目录）。发布格式（平台表、文件名、`SHA256SUMS` 的读写、标签写法、固定发布目录、安装程序的身份）只定义在 `install/contract`，发版工具与安装程序共用。
- 发版走 `go tool mingos-release publish <提交> --dry-run`，看过它列的再 `--yes`（命令、输出、错误码见 `go tool mingos-release --help`）：只发「本地主干等于远端主干（`git ls-remote origin` 现读）、提交是主干头、判决过」的提交；令牌只认 `GH_TOKEN`，写之前先核它属于工作室机器号（登录名是代码里 `internal/github` 的一个常量），`GITHUB_TOKEN` 与 gh 存着的登录都不算。草稿 → 上传 → 读回逐个核服务端指纹、标签、目标提交 → 公开并标成最新；改草稿与公开的每次调用都带 `tag_name`（不带时 GitHub 把草稿拆离标签，cli/cli#5422）。公开那次调用之后只读：结局由读回定（公开且如构建 → published；公开却与构建对不上 → published_mismatch，details.read 为 after_the_publishing_call；仍是草稿 → publish_incomplete；发布读不回、或读到公开且如构建却读不到远端标签 → publish_indeterminate，details.unread 分 release / tag），不看调用的回话。publish 除用法错之外的每个错误对象带 run，只列这一趟在 GitHub 上发过的写调用（没写过为空）；gh 报失败的写调用照样可能已生效，run 不说发布现在什么样。码的说明只讲这一趟做了什么、读到什么；要知道发布现在什么样，看发布页或原样重跑（重跑先读再写）。中途断了留草稿，重跑接着做。真 GitHub 上三件事只由替身（`tools/mingos-release/cmd/mingos-release/testdata/fakegh`）设定过、测试全绿不证明：草稿公开时 GitHub 才在草稿的目标提交上建标签、草稿资产传完即带 `digest`、公开即成为最新。
- 发版工具的已知窗口与限制：换固定发布目录是两次改名（旧的挪开、新的改名进来），两次之间被杀，旧的留在旁边的 `.release-old-*`、目录缺席，重跑 build 即好；编到一半被杀留下 `.release-new-*`，不自动清。读发布的版本要起本机那一对程序的 `--version`，所以只在发布含有的系统上能用（代码按 `install/contract` 的平台表放行 darwin/arm64、linux/amd64、linux/arm64、windows/amd64；实际只在 darwin/arm64 上跑过，两个 Linux 与 Windows 上没跑过）。同一个标签有几份草稿时拒绝（`several_drafts`）：`gh release upload` 按标签找草稿，几份里挑哪一份没定义。
- 安装程序的升级由已装的旧代码执行，不保留前一版、新版起不来也不自动退回（今天只有一台开发机，恢复路径就是首装那条命令）。交到客户机之前要改成：旧的只取和验、交给新的去放；保留前一版、新版不确认就退回。
- 安装程序的两个已知窗口（裁定认下）：首装建出安装记录所在目录之后、在途记录落下之前被杀，留下几个记录里没有的目录——空的，或在写完记录的临时文件（`.receipt.json.installing`）、还没改名时被杀，里面多一个它；这时跑卸载找不到记录、报本已达成、两样都留着，跑安装会清掉临时文件并装成。卸载删掉安装记录之后、删目录之前被杀，空目录留下，再卸报本已达成。
- 安装程序在 Windows 上只编不跑：换正在跑的程序是先把旧文件改名挪开（`.<名>.replaced`）、再把新的改名进去，两次改名之间目标缺席；`--version` 超时只杀那一个进程、不杀它起的子进程；它的子进程要是还拿着输出，安装程序会不会连同锁一起挂住没核过（读 Go 1.27.4 源码，Windows 上关管道的读端会对它调 `CancelIoEx`、再等进行中的读返回；这能不能解开那个读，Windows 上没跑过，所以代码里那 5 秒的宽限在 Windows 上不算上界）；卸载删不掉正在跑的程序文件（经根转交时根与安装程序都在跑），这一段没做。
- 禁用字样的真词表不在公开仓里，入口经环境变量 `MINGOS_FORBIDDEN_WORDS_FILE` 拿到它的路径（这个变量在封死模块的白名单里）。没给这个变量时，扫描受版本控制文件的那条测试关着、列在汇总的 `switched_off` 里，所以「跑」退 0 不等于扫过；托管机器上的判决从加密变量 `MINGOS_FORBIDDEN_WORDS` 取词表，只在判决那一步的环境里，写进 `$RUNNER_TEMP` 再交给入口；fork 来的 PR 拿不到它，判决不算通过。这条测试在运行时读仓外的一个文件，是测试标准 3.5「不读另一个项目的现场」的有意例外：词表不能进公开仓。
- 主干上锁：直推、强推、删主干都被规则拒，代码只经 PR 进主干——六台托管机器（macOS 15、26、27，Linux x64 与 arm64，Windows）各对候选跑一遍判决（`.github/workflows/ci.yml`），汇总作业 `gate` 全绿才由合并队列合进去。规则挡得住手滑、挡不住拿着管理员令牌的 AI：不绕规则、不用 `--admin` 是 AI 必须守的规矩。工作目录里的本地提交不经门。
- Windows 托管机器是服务器版，不是客户的桌面版；那里编得进去的测试只是 Mac 上的一小部分，绿了只代表那一部分过了（条数看各台汇总的选中数与平台排除数）。
- 判决的副本是 `git archive` 取出来的，用调用方自己的 git 配置：提交里带 `export-ignore`、`export-subst` 属性或子模块，或者提交的属性点名了调用方配置里的过滤器（`filter.<名>.smudge`；装了 git-lfs 的机器全局都有这一种，LFS 仓就落在这里）时，副本的树对不上提交的树，判决响亮失败、退 5 `copy_failed`，不会带着缺了或改了的文件判绿（过滤器这一支 2026-12-15 拿一个自编的 smudge 过滤器实测过，git 2.56.1；git-lfs 本身没装、没测）。
- 「跑」认账的口子：「跑」原地在工作树里跑，键没盖住、认账前提也没拒掉的状态可能让本机认错账；已知的口子，以及反方向只多跑、不认错账的代价，见 `tools/mingos-test/internal/record/FORMAT.md`「What the key leaves out」。「拿不准的情形一律照跑」在这一类上没有字面兑现，只是范围收窄了；认错账只留在本机，托管机器上的判决每次在自带 git 仓的副本里从头判，兜住它。
- 判决认不出的一种：入口的主模块不是被判的模块，或入口不是从这份检出编出来的（`go tool` 在别的目录、别的模块里编的那一份，或手工编好的二进制）。入口的源文件按内容核对只在入口的主模块就是被判模块时做；手工从别的检出编出、主模块同名的二进制，核对的是这份检出里的文件，不是它真编进去的那些。这时判结局的规矩是那个入口的，检出干净也不保证规矩是候选的；记录照入口的内容分键，不会把别的入口判的绿认成这个入口的，但这一趟本身判得对不对靠调用方——在候选的检出里用 `go tool mingos-test` 起它。
- 安装程序的测试对实现的前提（测试写死的，改实现时守住）：`SHA256SUMS` 打开后一直读到文件尾、不先看大小或文件类型；等锁时锁文件一直开着；等锁上界（`install.LockWait`，1 分钟）与 `--version` 时限（`install.VersionLimit`，15 秒）都小于测试给的四分钟；「等锁后装成」那条要求等锁上界大于至多五秒的观测加放闸之后第一次安装剩下的那段。
- 「撤登记之后删除失败」的测试用 macOS 的用户不可变标志（`chflags uchg`）造失败、只在 darwin 上编：产品里不埋测试开关、用计数或路径分流注入不了，这是唯一的造法；对测试标准 1.4「写失败的注入用计数或路径分流，不用改权限」字面是一处偏离，已认下（这个标志在超级用户下删不删得掉没核过；测试只在普通用户下跑过）。
- 卸载失败、清单已撤之后的提示有两条死路（审代码 r3 实测，裁定收在现状，验收那条路——固定发布目录在、卸载不出错——碰不到）：一是发布目录没了、根删不掉时，提示让直接起已装的安装程序；照做之后它删掉根和自己、卡在记录上，提示却仍写「再跑同一条命令」，可那个文件已被删掉，出路只剩重编发布目录、再跑它的 `uninstall`。二是发布目录还在、里面却没有本平台的安装程序（重编到一半、重编失败）时，提示指向那个不存在的文件，而已装的安装程序明明还在。好设计留给下一张：错误对象带机读的下一步命令，按命令指的那个文件在不在来判。
