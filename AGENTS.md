# 给 AI 的说明

- 项目外的文件归主会话动：这个仓以外的任何路径（别的项目、大仓库里的文件、家目录里的配置），在这里干活的子代理与开发会话不改，要动的报给主会话，由主会话去改。
- 跑测试走入口：在仓里敲 `go tool mingos-test`。直接 `go test` 只用于点名了包或用例的排障，结果不算数。
- 合回前对候选提交下判决：`MINGOS_FORBIDDEN_WORDS_FILE=<私有词表的路径> go tool mingos-test verdict <commit>`（提交号、短号、分支、标签都认）。判决从版本库只读取出这个提交的内容、放进临时目录里一份带自己 git 仓的副本、在那里跑全部三档，不看工作区；全过才在缓存基准下 `mingos/test/` 落一张通过记录（`$XDG_CACHE_HOME` 是绝对路径时在它下面，否则 `$HOME/.cache`），同一份内容、同样的 go 设置、白名单变量与词表再判时认记录、一条测试都不起，记录过 7 天不认。没给词表的判决不算通过。记录只是缓存，删掉即重跑；格式见 `tools/mingos-test/internal/record/FORMAT.md`。入口不自己并主干：先把主干并进来、再点名并入后的那个提交。
- 入口拉起的 go 命令带着调用方自己的环境（含家目录），和平常敲 `go` 一样：`go env -w` 写下的设置照常生效，编译缓存与遥测落在 Go 平常放的地方。被测的测试进程不同：经 `-exec` 那层起，只见白名单里的环境变量，`HOME` 指向一个建不出来的路径。
- 每个测试包都要有经封死模块的 `TestMain`：`func TestMain(m *testing.M) { testseal.Main(m) }`（`github.com/mingosx/mingos/shared/testseal`），没有的话入口一条都不跑。测试的档位写在它的文档注释里：`//mingos:tier N`（N 为 1、2、3，不写算一档）。要调用方特意打开才跑的测试，在文档注释里写 `//mingos:switch NAME`：变量 NAME 没给或为空时它不选中、列进汇总的 `switched_off`，点名时记没处理完（原因 `switched_off`）。
- 这是公开仓：代码、注释、文档、提交说明里不写能指到个人的字样（用户名、个人邮箱这类）。
- 没点名的整树直跑（`go test ./...`）在封死模块里被拒绝、指向 `go tool mingos-test`；点名一个包照常跑，结果不进 Go 的测试缓存。这是协作信号，不是安全边界（`go test -c` 编出来手动跑照样能过；只在 macOS 与 Linux 上认得出）。
- 代码规矩的门是 `tools/mingos-test/internal/gates` 里的测试，经入口每趟都跑：布局与引用方向、环境只在 `func main` 所在文件里读（`shared/testseal` 除外）、协程只经 `shared/cli` 的 `Go` 起、系统路径片段只在 `shared/basedir`、标了 `//mingos:enum` 的类型每个 switch 列全值、go.mod 不带 toolchain 行。环境门与协程门认的是一份点名的调用名单：名单外经标准库间接读环境（`os.MkdirTemp("")`、`exec.LookPath` 一类）或另起协程（`exec.Cmd` 的 Cancel、非文件的 Stdout 一类）的写法不在射程内，归审代码。Go 的实测事实记在 `docs/go-stack.md`，每条带实测版本。

## 已知依赖与缺口

- 组件目录跟着进程环境里的 `XDG_DATA_HOME` 走：只在 shell 配置里设了它的人，从图形界面或系统服务起的宿主看不到这个值，根会找到另一个目录（`$HOME/.local/share/mingos/components`）。`mingos --help` 回显用的是哪个目录、取自哪个变量。
- Go 在 Apple 芯片上给编出的程序做临时签名：同一份源码重编签名身份不变，源码一改（每次升级）身份就变。系统授权按路径认还是按签名认没验过；根不碰受系统保护的目录，轮到会碰的组件之前验。
- Windows 只编不跑：根在那里起子进程、原样带回退出码、自己忽略 Ctrl-C 让子进程处理，这一段没在真 Windows 上跑过；根被杀时不带走子进程。
- 根的安装编译要用 `-buildvcs=true`（机读输出里的提交号由它写进去；PATH 上没有 git 时它响亮失败，默认的写法会静默不写）。把根放到 PATH 上归「引导安装」那一张，这里还没有。
- 禁用字样的真词表不在公开仓里，入口经环境变量 `MINGOS_FORBIDDEN_WORDS_FILE` 拿到它的路径（这个变量在封死模块的白名单里）。没给这个变量时，扫描受版本控制文件的那条测试关着、列在汇总的 `switched_off` 里，所以「跑」退 0 不等于扫过；合回与推送之前要带着它对候选提交下判决（`verdict`，见上），这一趟归主会话。这条测试在运行时读仓外的一个文件，是测试标准 3.5「不读另一个项目的现场」的有意例外：词表不能进公开仓。
- 门拦不住这个仓的提交：提交与合回都不经测试入口，合回前那一趟要有人对候选提交跑 `go tool mingos-test verdict <commit>`。
- 判决的副本是 `git archive` 取出来的：提交里带 `export-ignore`、`export-subst` 属性或子模块时，副本的树对不上提交的树，判决响亮失败（`copy_failed`），不会带着缺了的文件判绿；只存指针的大文件（LFS 一类）副本里也只有指针。
