package ui

import (
	"strings"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/shared/aitool"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/gittool"
)

// words are what the screen says in one language.
type words struct {
	spaces, invalid, more                  string
	tool, open, off, on, remake, del, quit string // the keys at the bottom
	none, noTool, noProgram, badSettings   string
	refused                                map[string]string // by the code mingos-space refuses with
	failure                                FailureWords
}

// FailureWords are what the command line says when the tool does not start, once
// the screen is gone. What is left empty stays as package cli and the error code
// have it, in English.
type FailureWords struct {
	Headings            cli.Headings
	Check, CheckHint    string // Check takes the tool's name and why
	Exited, Interrupted string // why: the code the check exited with, or Ctrl-C
	Start, StartHint    string // Start takes the program and why
}

var toolNames = func() []string {
	var names []string
	for _, t := range aitool.Tools {
		names = append(names, t.Name)
	}
	return names
}()

var chinese = words{
	spaces: "仓库", invalid: "无效仓库", more: "还有 %d 个",
	tool: "←/→ 换工具", open: "enter 打开", off: "space 停用", on: "space 启用",
	remake: "enter 创建仓库", del: "del 移除", quit: "esc 退出",
	none:        "还没有仓库。跟 AI 说一声建一个，或者运行 %s",
	noTool:      "没找到 AI 工具（" + strings.Join(toolNames, "、") + "）",
	noProgram:   "启动前要先跑的程序 %s 找不到，见 settings.json",
	badSettings: "%s 读不懂，改好了才能启动：%s",
	refused: map[string]string{
		spacecontract.UnsafePath.Code: "这里不能放仓库：不能在另一个仓库里面，也不能是家目录本身，或在桌面、下载、文稿、OneDrive 里",
		spacecontract.NotEmpty.Code:   "原来的位置里现在有别的东西，没有动它",
		spacecontract.SameID.Code:     "这个仓库有两份，编号一样，名单只认一份",
		gittool.Unavailable.Code:      "没有可用的 Git，装好以后再试",
	},
	failure: FailureWords{
		Headings: cli.Headings{Fatal: "终止：", Hint: "提示：", Failed: "✗ 没有启动"},
		Check:    "启动前那条命令没过（%[2]s），没有启动 %[1]s", CheckHint: "看它上面说了什么，改好以后再敲 mingos",
		Exited: "退出码 %d", Interrupted: "按了 ctrl+c",
		Start: "启动不了 %s：%v", StartHint: "在终端里敲它的名字试一下，能跑了再敲 mingos",
	},
}

var english = words{
	spaces: "Spaces", invalid: "Invalid spaces", more: "%d more",
	tool: "←/→ tool", open: "enter open", off: "space disable", on: "space enable",
	remake: "enter create space", del: "del remove", quit: "esc quit",
	none:        "No spaces yet. Ask your AI to make one, or run %s",
	noTool:      "No AI tool found (" + strings.Join(toolNames, ", ") + ")",
	noProgram:   "The program to run before the start, %s, is not found. See settings.json",
	badSettings: "%s cannot be read, so nothing is started: %s",
	refused: map[string]string{
		spacecontract.UnsafePath.Code: "A space cannot be here: not inside another space, nor the home itself, Desktop, Downloads, Documents or OneDrive",
		spacecontract.NotEmpty.Code:   "There are other files at its place now. They are left alone",
		spacecontract.SameID.Code:     "There are two copies of this space with one ID, and only one can be on file",
		gittool.Unavailable.Code:      "No working Git. Install it, then try again",
	},
	failure: FailureWords{
		Check:  "the check before %[1]s did not pass (%[2]s), so %[1]s was not started",
		Exited: "exit status %d", Interrupted: "interrupted",
		Start: "cannot start %s: %v",
	},
}
