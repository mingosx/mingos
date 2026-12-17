---
nodded: 2026-12-17T13:21+08:00
branch: intent/2026-12-17-Windows暂时拿出必过名单-Mac与Linux照常把关
worktree: /Users/min/.luban/worktrees/2026-12-17-Windows暂时拿出必过名单-Mac与Linux照常把关
nodded_by: 主会话摆「A 先把 Windows 拿出必过名单、另开一张单专修 / B 先修好 Windows 再说」，他回「A」——这一张就是 A 的拿出那一半，专修另开
---

# Windows 暂时拿出必过名单，Mac 与 Linux 照常把关

## 他要什么

「门」收货后，收货记录那个改动申请（PR #3）在 Windows 那台上连红两趟，红在同一步：判决从仓库里取候选提交的副本时约 5 分钟后报 `copy_failed`「git archive: exit status 1」、错误原文为空；几小时前同一套代码在 Windows 上 42 条全过，这次只多了几行文档。规则要 `gate` 全绿，Windows 一直红，任何改动都合不进主干。主会话摆了两条路，他回「A」：先把 Windows 拿出必过名单，另开一张单专修——这是他 2026-12-17 认过的出口「Windows 修不绿就把 Windows 拿出必过名单（从矩阵里删掉，不留跑着不算数的作业）、记『没做到』、另开一张专修，Mac 与 Linux 照常必过、门照样上锁」。

做完那天看得到的（主会话代验）：工作流矩阵里没有 Windows，五台（macOS 15、26、27，Linux x64、arm64）全绿 `gate` 就绿；这张自己的改动申请经新门合进主干（连同「门」那张被卡住的收货记录一起）；代码仓 `AGENTS.md` 写明 Windows 暂时不在必过名单、为什么、什么时候放回来。

不做的：查 Windows 为什么取副本失败（专修那张）；改判决或测试入口；动规则集（必过检查仍是 `gate` 一个）。

不许弄坏的：Mac 与 Linux 五台照常必过；门照样上锁；公开仓纪律照旧（推前扫词）。

回不回得了头：回得了——专修那张修好后把 Windows 放回矩阵即可。

做完也兑现不了的缺口：修好之前，Windows 上那一小部分测试没有托管机器守着。

他拿不准的：没有。

## 怎么做、测什么

`.github/workflows/ci.yml` 的矩阵删掉 `windows-2025` 那一项（作业与 `gate` 的写法不动，`gate` 照旧逐个核 `needs` 全是 success）；`ci_test.go` 里钉矩阵标签的那条期望跟着去掉 `windows-2025`，并补一条：矩阵里没有 Windows 标签；与 Windows 有关、只在矩阵里有 Windows 时才成立的断言（判决步骤用 `shell: bash`、`.gitattributes` 关换行转换这类）不删——`.gitattributes` 与按系统的封死环境照旧留着，专修那张要用；`AGENTS.md` 已知缺口里 Windows 那条改写：暂时不在必过名单，起因是判决取副本在 Windows 上 `copy_failed`、错误原文为空，专修那张修好后放回。弃了的：Windows 跑着但不算必过（他认过的出口写明不留跑着不算数的作业）。替身：无。

测什么：
- 「工作流矩阵里没有 Windows」：门测试核矩阵恰好是五个标签（`macos-15`、`macos-26`、`xcode-27`、`ubuntu-24.04`、`ubuntu-24.04-arm`），没有任何 Windows 标签
- 「作业与 `gate` 的写法不动」：既有的门测试照旧全过（`gate` 的 `needs`、`if: always()`、逐个核 success、判决步骤白名单）
- 真仓上验（主会话贴读数）：这张的改动申请五台全绿、`gate` 绿、经合并队列合进主干

## 发生了什么
