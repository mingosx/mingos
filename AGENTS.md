# 给 AI 的说明

- 项目外的文件归主会话动：这个仓以外的任何路径（别的项目、大仓库里的文件、家目录里的配置），在这里干活的子代理与开发会话不改，要动的报给主会话，由主会话去改。
- 跑测试走入口：在仓里敲 `go tool mingos-test`。直接 `go test` 只用于点名了包或用例的排障，结果不算数。
- 每个测试包都要有经封死模块的 `TestMain`：`func TestMain(m *testing.M) { testseal.Main(m) }`（`github.com/mingosx/mingos/shared/testseal`），没有的话入口一条都不跑。测试的档位写在它的文档注释里：`//mingos:tier N`（N 为 1、2、3，不写算一档）。
- 这是公开仓：代码、注释、文档、提交说明里不写能指到个人的字样（用户名、个人邮箱这类）。
