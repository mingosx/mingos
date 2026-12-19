---
nodded: 2026-12-19T12:31+08:00
nodded_by: 他回「点头」；同屏第 10 条（第 ③ 步两个会话开在哪个 Claude Code 目录）没答，留在「他拿不准的」照推荐（默认目录），第 ③ 步动手前再问一次
branch: intent/2026-12-19-插件前门-ClaudeCode里装luban@mingosx-说一句装mingos由AI装好
worktree: ~/.luban/worktrees/2026-12-19-插件前门-ClaudeCode里装luban@mingosx-说一句装mingos由AI装好
---

# 插件前门：Claude Code 里装 luban@mingosx，说一句「装 mingos」，AI 替他把 mingos 装好

## 他要什么

首装的前门 12-16 就定了：「装一个 plugin……让客户的 ai 自动装……我也一样」，插件是薄壳，干活的是安装组件。v0.1.0 已在 2026-12-19 发到 GitHub 发布页，现在有东西可装了，这张把 Claude Code 的插件做出来。他要的是只动嘴：「即使我能公开, 我也希望是在会话内完成. 我只动嘴. 能不动手就不动手.」起这张时他说「也是一样, 能把待办纳入的, 就纳入」。

名字（2026-12-19 他定、写进总方案拍板表）：「mingosx 这个组织名不变. 品牌名依旧叫luban, 我希望是 luban@mingosx . 不过本地的命令根 , 先仍然叫 mingos. 因为和本地的 luban 命令冲突. 等把 luban 系列项目全部转为 mingos 组件或 另一家工作室的项目后 . 旧 luban命令退役. mingos 更名为 luban.」查到 `luban` 当命令名在 npm 等处已有同类占着之后，他问「我的命令根就叫 luban 不行吗?」，主会话改判同意（调用方主要是 AI、可用完整路径），他回「好」。所以插件名 `luban`、市场名 `mingosx`，装出来的命令这一版仍叫 `mingos`。

他逐条认的：
- 走法：他说一句 → 插件还没装，AI 用 Claude Code 的命令行替他装好插件（不弹确认、他不动手）→ AI 用完整路径查 mingos 在不在、什么版本 → 在就报版本、往后的事去问 `mingos --help`；不在就先跟他说一声从哪取、装到哪，他回一句，AI 照 README 的装法下载、核指纹、核来源证明、装，装完跑一遍 `mingos --version` 给他看 → 下一个会话起插件的 skill 自动生效
- 装法只有一份，就是 README；skill 里不抄步骤，只写照 README 那一段做
- AI 一律用完整路径调 mingos；命令搜索路径里没有那个目录时，AI 问他要不要加进 shell 的启动配置，他说要才加、说不要就不动
- 插件放在 mingosx/mingos 同一个仓库的子目录 `plugins/luban/`，仓库根放插件市场清单，市场名 `mingosx`、插件名 `luban`；发插件就是合进主干，这张不发 mingos 新版本；第一版只有一个 skill、不带钩子；插件写明自己的版本号，从 0.1.0 起照 0.x 规矩抬；README 加两段——在 Claude Code 里怎么装 `luban@mingosx`、「装好的命令暂名 mingos，以后改名 luban」；插件主页先指 GitHub 仓库
- 在他这台机器上「luban」这个词已经有主人（旧 luban 的那套 skill，含专管 Luban 环境全新安装与版本更新的那一个）：过渡期他说「装 mingos」「mingos 装了没」，新插件的 skill 描述里写 mingos 与 `luban@mingosx`，不单写「luban」两个字
- 开口那一句带上插件地址：他与客户在还没装插件的会话里说「装 mingos，插件在 mingosx/mingos」，README 最上面写同一句和对应的命令；老客户机上同样装着旧 luban 那套 skill，这句话对他们同样要紧；插件装好之后的会话里只说「mingos 装了没」
- 核来源证明照 README 现在的顺序：先原样跑装法那段，装完马上跑核法那段，核不过当场卸掉并告诉他；真正的先核再跑归「安装程序自己联网取、自己核证明」那一张
- 核来源证明要先登录 GitHub 的命令行 gh：没装或没登录时，AI 停下说清楚——指纹已核过（文件没下坏），来源证明核不了、为什么——再问他只凭指纹装还是先登录再装；他说装，报结果时写明「来源证明没核」，不许说成核过
- 第 ③ 步装插件会顺着他 `~/.claude/settings.json` 这个快捷方式，改写私有大仓库「保险箱」里那份受版本管理的设置文件（只多「启用了哪些插件」「加了哪些插件市场」两样各一条记录），随大仓库自动提交收进去；动之前在意图页记下那份文件当时的提交号与它当时有没有未提交的改动，回退时按全名卸插件、摘市场，再只删掉留下的空键（实测会剩 `extraKnownMarketplaces: {}` 这类），版本历史只拿来对照「我们碰过的键回到了原值」——不整份恢复到旧提交，也不整份拷贝再盖回，两种都会冲掉并行会话这期间的改动
- 验法三步：①树里用临时配置目录加临时家目录，拿真的 `claude` 命令装本地插件、核插件格式、核 skill 写的步骤对得上 README，不碰他的 Claude Code 与家目录；②合进主干后同样的临时目录，从 GitHub 上真的插件市场装 `luban@mingosx`，AI 照 skill 走一遍、装完删掉临时目录；③他亲身走一遍：一个会话里他说「装 mingos」，AI 往他真的 Claude Code 装插件、往他真的家目录装 mingos，再开一个新会话问「mingos 装了没」，看插件的 skill 自己接住

做完那天他能亲眼验证的：他说「装 mingos」，AI 装好插件和 mingos、报出 0.1.0 与那个提交；新会话里问「mingos 装了没」，AI 凭插件的 skill 答出版本；README 上写着 Claude Code 里怎么装 `luban@mingosx`。

不做的：别的 AI 工具（Codex、Antigravity 等）的插件，留给逐家探路那张；插件带钩子与事件转发；安装程序自己联网取最新版（「GitHub 发布」第二张）；mingos 发新版本；命令改名 luban（旧 luban 退役之后）；官网 luban.md（写进公开页前先核注册信息不露他的真名与邮箱）；进 Anthropic 官方插件目录。

不许弄坏的：旧 luban 照常跑——它在他 Claude Code 里装的 skill、钩子、配置一个不动；第 ①② 步不碰他的 Claude Code 配置与家目录；第 ③ 步他开口那一句就是装插件的放行，装 mingos 本体之前再等他一句，shell 启动配置只在他说要时才动；任何卸插件、摘市场的命令一律写全名（`luban@mingosx`、`mingosx`），不写裸 luban——同名插件并存时按短名卸会卸到别人的；插件市场名 `mingosx` 已被别的来源登记时停下告诉他，绝不顺手摘掉那个市场（会连带卸掉那个市场下全部插件）；旧 luban 的命令拦截钩子拦下装法里的某条命令时，停下告诉他，不换写法绕过；安装程序吐出的结果原样不进意图页（里面是带他家目录的绝对路径，意图页在公开仓），只记装到了哪几类位置、家目录写成 `$HOME`；公开仓纪律照旧（不写能指到他本人或另一家工作室的字样），推送用工作室机器号，主干规则集、合并队列、`ci.yml` 不动、不用 `--admin`。

回不回得了头：回得了。插件经主干公开，之后改主干就是改插件；第三方市场默认不自动更新，已装的用户要自己开更新或重装。第 ③ 步装下的插件与 mingos 都卸得干净（卸插件后 Claude Code 在缓存里留一个空目录、约十四天后自己清）；加进 shell 启动配置的那一行由 AI 记下、能原样删掉。

一起收的待办（他说能纳入就纳入，主会话判的）：「兼容段探路的准备」里属于 Claude Code 的那一块（有没有插件市场、能不能放 skill 与 hook、AI 能不能跑命令、官方装法——这张做完就有实测答案，其余 10 家留给探路）；架构方案待确认里「客户机上 PATH 里没有用户级程序目录时只提示、要人手动改配置」那一问（由上面「AI 问他要不要加」答）；本机主干上 8 个只改意图页的提交随这张的 PR 进主干。不纳入的：「错误对象带机读的下一步命令」（要改所有组件共用的错误格式，比这张大）。

他拿不准的：第 ③ 步的两个会话在哪个 Claude Code 目录里开——用 `ban <端口>` 起的隔离环境各有各的设置、彼此不同步插件，在一处装、在另一处开新会话会被误读成 skill 没接住；推荐两个会话都在默认目录里开。

## 怎么做、测什么

一张做完，Go 产品代码一行不改；熔断：第 ②′ 步从 GitHub 分支装不上、或同一处第二次被报，就停下拆单。仓库根放 `.claude-plugin/marketplace.json`：市场名 `mingosx`，只有一条 `luban`，`source` 是 `./plugins/luban`，条目里不写 `version`；`plugins/luban/.claude-plugin/plugin.json`：名 `luban`、版本 `0.1.0`、主页指仓库；`plugins/luban/skills/mingos/SKILL.md` 一个 skill（装上后命令名 `luban:mingos`）。skill 描述写 mingos 与 `luban@mingosx`（例：查或装 mingos——luban@mingosx（github.com/mingosx/mingos）带的命令；装 mingos / mingos 装了没 / mingos 什么版本），去掉 `luban@mingosx` 之后再不出现 luban，不写「环境、全新安装、更新」这类和旧 luban 抢的词，不开 `disable-model-invocation`，不带 `allowed-tools`。skill 正文：先用完整路径（Unix `$HOME/.local/bin/mingos`，Windows `%LOCALAPPDATA%\Programs\mingos\mingos.exe`）跑 `--version`——回 JSON 就报 version、commit、modified；路径上有文件却答不出 JSON 就停、不碰；没有文件就说要装了、从哪取装到哪、等他一句。装法：先跟 `releases/latest` 的跳转拿到最新发布的标签，用 `curl` 取那个标签上的 raw README（不用网页摘要工具，它会转述命令），在「不经插件安装」那一节找本系统那个标签后的代码块原样跑，Windows 把代码块存成 `.ps1`，逐字照发版冒烟的起法 `powershell.exe -NoProfile -NonInteractive -ExecutionPolicy Bypass -File` 起（桌面版 Windows 默认禁止跑脚本）；装完读安装程序输出的 `places.root`、`on_path`，跑核法那一节；`on_path` 为 false 时问他要不要加进 shell 启动配置，加的那一行带标记注释、写前先查有就跳过、回退按标记删（Windows 不提议改 PATH）；平台不在发布的四个里就停下说明；最后跑一遍 `--version` 给他看，以后的事去问 `mingos --help`。会话 1 里 AI 用 `claude plugin install luban --marketplace mingosx/mingos` 装好插件后，从 `claude plugin list --json` 的 `installPath` 找到装好的 SKILL.md、读它照做（不猜缓存路径），会话 1 与以后的会话走同一份说明。README 最上面加那一句与这条命令，另加一段「装好的命令暂名 mingos，以后改名 luban」；市场来源在 README 与 `plugins/` 里只用 `mingosx/mingos` 一种写法（两种写法会被当成两个来源；射程不含意图页）。测试（纯 Go、一档，测试文件放仓库根；路径一致那条放 `install/cmd/mingos-install` 下，因为要用安装组件的内部包；测试里不写死 `.local`，从代码算）：市场与插件清单的结构；插件目录恰一个 skill、没有钩子、没有 MCP；skill 描述的用词；skill 里没有下载、核对、安装的代码块；skill 点名的 README 标题与系统标签在一张只增不删的冻结表里、冻结表每项都在 README 里、包含发版冒烟认的那几个标签（插件默认不自动更新，已装出去的 skill 文字永远引旧标签；系统标签按行首前缀认，Windows 那一行在 README 里跨两行）；skill 与 README 写的完整路径等于代码算出的落点（Windows 那半按系统拆测试文件、由托管的 Windows 那台见证，不能照 `//go:build unix` 那样让它静默消失）；一张「插件版本号 → 插件目录内容指纹」表：当前内容对不上当前版本那一行、表里有重复的版本号都红（判决的副本里没有主干历史，「只增不删」测不出来，写进 `AGENTS.md` 当约定：合进主干之前的那一版可以改它那一行，合进之后只许新加）；README 里那句话与那条命令逐字在、与 skill 用的来源写法逐字一致。真的 `claude` 不进门测试（托管机器上没有它；判决里有开关关着的测试就判不算通过，`tools/mingos-test/internal/app/verdict.go:94-95`），在第 ①② 步当验收读数跑、贴进 `[链完成]`；`AGENTS.md` 加一句：改了 `plugins/` 的 PR，合回前在本机跑一遍这几条读数。真动作先后：①树里：临时 `CLAUDE_CONFIG_DIR` 加建不出来的 HOME（或临时 HOME）里跑 `claude plugin validate`（市场根与插件目录各一次）、从本地目录装、`details` 看到 1 个 skill 0 个钩子、按全名卸并摘市场、读回干净；另搭一个指向临时文件的设置快捷方式核写入穿过快捷方式、快捷方式还在；另搭一个本地同名 `luban` 市场核两个并存、按全名卸只卸自己的；另搭一个先从别的来源登记的 `mingosx` 核一步装退非 0、不摘→②′推 PR 分支（先不挂自动合并），临时目录里从 `mingosx/mingos#<分支>` 装（`#ref` 不认就退回合并后再做 ②），缓存里只有插件目录、没有 Go 源码；临时 HOME 里 PATH 故意不含那个目录、gh 用空的配置目录模拟没登录，主会话照装好的 SKILL.md 原文走一遍：报没装、问、照 README 装、`on_path=false` 问启动配置、核来源证明核不了时停下说清、`--version` 报 0.1.0 与 `fa7a71e`，删掉临时目录→挂自动合并、合进主干→②从主干重跑一次装插件那条命令→③他亲身走：动之前落 `[动了]`（设置文件当时的提交号），会话 1 他说「装 mingos，插件在 mingosx/mingos」，AI 装插件、等他一句、装 mingos、核来源证明、报版本，安装程序输出的 JSON 存进意图页当回退清单；会话 2 他问「mingos 装了没」，读会话 2 的转录：里面有一次 `Skill` 调用、`skill` 是 `luban:mingos`（不是旧 luban 的），报的 version、commit 逐字等于完整路径上 `--version` 的输出——AI 嘴上答对不算，他的记忆本来就答得出。回不了头的点：合进主干即公开；有人装下 0.1.0 之后插件改一个字就要抬版本。弃了的：引 GitHub 自动生成的段落锚（标题一改就失效）；引主干上的 README（可能领先于还没发的版本，冒烟证过能装上那一版的是发版那个提交上的那份）；用网页摘要工具读 README；先跑 `command -v` 找 mingos（恰在不在 PATH 上时失灵）；skill 里抄装法步骤；把真 `claude` 写成门测试或加开关测试；改 `ci.yml` 让托管机器装 `claude`；不写插件版本号跟着提交号走；动之前拷设置文件、回退时整份盖回；动安装程序那句「不在 PATH 上时只提示」（AI 读的是 JSON 里的 `on_path`）。替身：他的 Claude Code 配置用临时 `CLAUDE_CONFIG_DIR`；GitHub 市场在 ① 用本地目录（就地加载、不走克隆与版本判断，和真的不一样），在 ②′② 用真的、只读；他的家目录与启动配置用临时 HOME 与假 `.zshrc`；没登录的客户机用空的 gh 配置目录；同名第三方插件用本地第二个市场；模型会不会挑中 skill 没有替身，只有 ③ 的真会话能证；真 Windows 上的 Claude Code 没有替身，记 `[没做到]`。不花钱；①②′ 的 AI 不起真会话，由主会话照 SKILL.md 原文走。比稿发回后补的：①②′② 的临时环境里清掉 `XDG_DATA_HOME`、`XDG_CACHE_HOME`（mingos 会直接用它们），模拟没登录要同时清掉 `GH_TOKEN`、`GITHUB_TOKEN`、`GH_ENTERPRISE_TOKEN` 并先跑一次 `gh auth status` 确认它回没登录；①②′ 前后各读一次真 `~/.claude/plugins` 的修改时间当旁证，claude 若不看 HOME、按系统账户找家目录这条通道没有隔离、登记成已知盲区；②′ 与 ② 各用一个全新的临时配置目录（带 `#<分支>` 与不带的算两个来源），`#ref` 先换一个 ASCII 分支名试，②′ 之后读一次「分支头与合并后主干的 `plugins/`、`.claude-plugin/` 没有差别」；「`mingosx` 已被别的来源登记」时一步装退不退非 0 由 ① 的实测定，退 0 的话 skill 要先读 `claude plugin marketplace list` 核来源再装；查缓存里没有 Go 源码看的是 `plugins/cache/…`，不是整个仓库被克隆进去的 `plugins/marketplaces/mingosx`；核不过要卸时先跑已装的 `mingos-install uninstall`、再删 `~/mingos-download`；③ 之前先读一次他的权限模式与沙箱开没开（`claude plugin install` 不在只读白名单里，可能弹一次批准）。

测什么：
- 「插件放在 mingosx/mingos」：市场清单名 `mingosx`、恰一条 `luban`、`source` 是 `./plugins/luban`、条目不写 `version`；插件清单名与条目名相同、`version` 是 0.x.y、主页指仓库
- 「第一版只有一个 skill、不带钩子」：`skills/` 下恰一个 SKILL.md；没有 `hooks/`、清单与条目里没有 `hooks`、`mcpServers` 键；frontmatter 里没有 `allowed-tools`
- 「新插件的 skill 描述里写 mingos 与 `luban@mingosx`」：frontmatter 从第 1 行起；描述含 `mingos` 与 `luban@mingosx`；去掉 `luban@mingosx` 后不再有 `luban`；没有 `disable-model-invocation`
- 「装法只有一份，就是 README」：SKILL.md 里没有 `curl`、`Invoke-WebRequest`、`shasum` 这类步骤代码块；它点名的标题与系统标签全在冻结表里、冻结表每项都在 README 里（系统标签按行首前缀认）、冻结表包含发版冒烟认的那几个标签；删掉 README 里冻结表的任一项 → 红
- 「AI 一律用完整路径调 mingos」：SKILL.md 与 README 写的 Unix、Windows 两条完整路径，逐字等于安装组件按给定 HOME、`LOCALAPPDATA` 算出的落点
- 「插件写明自己的版本号」：插件目录内容改一字节、当前版本那一行的指纹没跟着对上 → 红；表里有重复的版本号 → 红；当前内容对得上当前版本那一行 → 绿
- 「README 加两段」「开口那一句带上插件地址」：README 里有「装 mingos，插件在 mingosx/mingos」那句、`claude plugin install luban --marketplace mingosx/mingos` 原文、「暂名 mingos，以后改名 luban」那句；README 与 `plugins/` 里的市场来源只有 `mingosx/mingos` 一种写法；README 与 skill 里所有卸插件、摘市场的命令都带全名
- 「验法三步 ①」（验收读数）：`validate` 两处退 0；本地装上后 `details` 1 个 skill 0 个钩子；按全名卸并摘市场后读回不再列出；临时 HOME 仍为空；设置文件是快捷方式时写入穿过它、快捷方式还在；同名本地市场并存、按全名卸只卸自己的；`mingosx` 已被别的来源登记时一步装的结局如实记下（退不退非 0 由这一步定）、没有摘市场
- 「验法三步 ②」（验收读数）：从分支（或主干）装，缓存里只有插件目录、没有 `go.mod`；照 SKILL.md 原文在 PATH 不含那个目录、gh 没登录的临时 HOME 里走：先报没装并停下问；装完 `on_path=false` 问启动配置，加那一行跑两遍只有一行、按标记删掉后启动文件逐字节恢复；来源证明核不了时停下说清、指纹那一步已过；`--version` 报 0.1.0 与 `fa7a71e`
- 「核来源证明照 README 现在的顺序」：核法那一段失败 → AI 卸掉刚装的并告诉他（在 ② 里用改坏的文件或空的 gh 配置演练一次）
- 「做完那天他能亲眼验证的」（③，验收读数）：会话 2 的转录里有一次 `Skill` 调用、`skill` 是 `luban:mingos`；报的 version、commit 逐字等于完整路径上 `--version` 的输出、commit 是 `fa7a71e…`
- 「第 ③ 步装插件会顺着…设置文件」：动之前意图页有那份文件当时的提交号与是否有未提交改动；③ 后按解析后的值比，`enabledPlugins` 里多 `luban@mingosx`、`extraKnownMarketplaces` 里多 `mingosx`（不比文本差异——写回会重排版、换键序；不断言别的键，并行会话会改它们）
- 「回退」：按全名卸插件、摘市场后，那两个键解析后的值回到动之前的值（只删留下的空键）；`mingos-install uninstall` 之后再删 `~/mingos-download`
- 「安装程序吐出的结果原样不进意图页」：意图页与提交里没有 `/Users/`、`/home/` 开头的路径

## 发生了什么

- `[动了]` 2026-12-19 12:33 持单人开工作目录 `~/.luban/worktrees/<本页文件名去掉 .md>`、分支 `intent/<同名>`，起点 `fce16f1`；派测试员（白纸，一任）。派之前重核真账：远端主干 `fa7a71e`；`v0.1.0` 公开、不可改、目标 `fa7a71e5d855ffaa74ed3607ca61dead55fd7a48`、文件十个，`releases/latest` 跳到 `v0.1.0`；本机主干领先远端 9 个提交、只动两张意图页（8 个是「发 v0.1.0」那张的，加本页落盘那笔），对得上「本机主干上 8 个只改意图页的提交」；本机 `claude` 2.1.351，`claude plugin install` 带 `--marketplace <source>`（owner/repo、git 或 https 地址、路径；没加过的市场先加进用户设置）。真 `~/.claude/plugins` 与其下三项的修改时间读了一次当旁证（之后再读对照）
- `[裁]` 2026-12-19 12:36 「`mingosx` 已被别的来源登记时一步装退不退非 0 由 ① 的实测定」：持单人在临时 `CLAUDE_CONFIG_DIR` 加临时 HOME 里用两个本地替身市场（都叫 `mingosx`）实测——先登记甲、再 `claude plugin install luban --marketplace <乙>`，退 1，`--json` 回 `"outcome":"failed"`、`"failureCode":"name_taken"`，原文说已从另一来源加过、要换先 `/plugin marketplace remove mingosx`；甲原样留着、没被摘，乙下的插件没装上。所以 skill 与 README 不加「先读 `claude plugin marketplace list` 核来源再装」那一步；装插件那条命令退非 0、`failureCode` 是 `name_taken` 时停下告诉他，不照它的提示去摘（本地目录来源的读数；GitHub 来源在 ②′ 再读一次）
- `[新发现]` 2026-12-19 12:36 同一套临时环境里的另三条读数：①按短名 `claude plugin uninstall luban` 在 `luban@otherluban` 与 `luban@mingosx` 并存时卸掉的是 `luban@otherluban`（退 0）——「不写裸 luban」是真坑；按全名卸只卸自己的、按全名摘 `mingosx` 只摘自己的。②卸插件后缓存里留的不是空目录：`plugins/cache/mingosx/luban/0.1.0/` 整份原样留着、多一个 `.orphaned_at` 标记文件（上面「回不回得了头」那句写的是空目录）。③从本地目录装同样会拷进 `plugins/cache/…`，`claude plugin list --json` 的 `installPath` 指那份拷贝、另有 `readFromFolder` 指源目录；设置文件是快捷方式时写入穿过它、快捷方式还在；卸插件、摘市场后留下 `"enabledPlugins": {}`、`"extraKnownMarketplaces": {}` 两个空键
- `[裁]` 2026-12-19 13:02 测试员上报（审测试 r1 指出）：「插件市场名 `mingosx` 已被别的来源登记时停下告诉他，绝不顺手摘掉那个市场」在会话 1 里没有文字载体——那时 skill 还没装上，AI 手上只有那句话与 README，`claude` 自己的报错原文却建议去 `/plugin marketplace remove mingosx`。裁：加。README 最上面那条安装命令旁加一句——这条命令退非 0、报 `name_taken`（已有一个叫 `mingosx` 的市场来自别处）时停下告诉用户，不照报错的提示去摘；测试照「来源证明没核」那类测它逐字在。为守「不许弄坏的」那句做的技术选择，不改上两段的承诺
- `[裁]` 2026-12-19 14:45 测试员上报：「核不过要卸时先跑已装的 `mingos-install uninstall`、再删 `~/mingos-download`」——已装的安装程序不在 PATH 上、落点随 `XDG_DATA_HOME` 变，skill 写不出一条可靠的完整路径。裁：效果同原句，写法改成 macOS、Linux 上用根的完整路径 `"$HOME/.local/bin/mingos" uninstall`（根把卸载转交已装的安装程序；发版冒烟 `.github/smoke.sh` 在这两个系统上也这么卸），Windows 上用 README 下载目录里那份 `mingos-install_windows_amd64.exe uninstall`（根在 Windows 删不掉正在跑的自己，`AGENTS.md` 已知缺口），然后再删 `~/mingos-download`。改的是上面「怎么做」里那句的写法，不改承诺
- `[裁]` 2026-12-19 15:07 测试员报（测试已定稿、基线 `8e0ba8b`）：「会话 1 里 AI 用 `claude plugin install …` 装好插件后，从 `claude plugin list --json` 的 `installPath` 找到装好的 SKILL.md、读它照做」没定写在哪，「测什么」里也没有。裁：写在 README 最上面那句与那条命令之后（会话 1 的 AI 手上只有它），不为它加门测试、不重开定稿；由持单人在 ②′ 照 README 原文走一遍时核这一步走得通，③ 会话 1 的转录里再看一次。另：没装 Git for Windows 时 Claude Code 只有 PowerShell 工具，那里 `curl` 是 `Invoke-WebRequest` 的别名，skill 让 Windows 取 README 时写 `curl.exe`——实现照写，门测试不拦，真 Windows 上的 Claude Code 没有替身，收货时记 `[没做到]`
- `[裁]` 2026-12-19 15:54 测试员报两件（审代码 r1 之后）：①第 ③ 步会话 1 的「装 mingos」可能被旧 luban 里管本机软件安装的那个 skill 接走，没有替身。裁：③ 读转录时连会话 1 一起读——会话 1 里起了哪个 skill（有没有、是不是旧 luban 的）记成读数；被接走时停下报主会话，不改旧 luban（「不许弄坏的」）。②会话 1 的 AI 若用会转述的网页工具读 README，`name_taken` 那句可能丢。裁：加——README 那条安装命令所在的段前加一句，让 AI 用 `curl` 取 raw README 原样读；不加门测试，②′ 照 README 原文走时核
- `[补]` 2026-12-19 16:24 主会话转来（开发标准 5.4「信任根」2026-12-19 改版 5.11.0，他在另一个会话里定的那一处）：「同一个仓库既发布又签名、维护者账号是管理员、能改签名的那条流水线」标准判据不降，由明OS 记成残余风险，交客户机之前补，写进项目记录。落法：这张的改动里在代码仓 `AGENTS.md`「已知依赖与缺口」那一带加一句事实（不写人名、账号）——发版与来源证明出自同一个仓库的同一条流水线，能管这个仓库的账号改得了签名那一步，所以来源证明挡不住拿到管理员权限的人；交客户机之前补。改的是上面「README 加两段」所在那条的范围（多一句 `AGENTS.md`），算这张，照常扫词、审。别的 5.4 不过处（先装后验、取最新不比序号、清单无过期时间、核法没钉颁发方与源码分支）不进这张、已挂到「安装程序自己联网取」那张；这张 README 与 skill 照「核来源证明照 README 现在的顺序」那句走，不改
