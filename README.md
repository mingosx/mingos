# mingos

mingos is the code of MingOS (明OS) from Ming Studio: a set of command-line
components that make up a working environment for AI coding tools, written
in Go.

mingos 是明工作室「明OS」的代码：一组命令行组件，给 AI 编程工具搭起干活的环境，用 Go 写。

## Running the tests / 跑测试

Inside this module:

```
go tool mingos-test
```

It runs tiers 1 and 2 by default, reports an outcome for every selected
test and exits 0 only when all of them passed. `go tool mingos-test --help`
describes the options and exit codes.

默认跑一、二档，逐条报结局，全部通过才退 0；选项与退出码见 `go tool mingos-test --help`。

## License / 许可

Apache-2.0 — see [LICENSE](LICENSE).

## Issues / 问题反馈

Report problems at https://github.com/mingosx/mingos/issues.

有问题请到 https://github.com/mingosx/mingos/issues 提。
