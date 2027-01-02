package ui

import (
	"strings"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/shared/aitool"
	"github.com/mingosx/mingos/shared/gittool"
)

// words are what the screen says in one language.
type words struct {
	spaces, invalid, more                  string
	tool, open, off, on, remake, del, quit string // the keys at the bottom
	none, noTool, noProgram, badSettings   string
	refused                                map[string]string // by the code mingos-space refuses with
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
	badSettings: "设置文件读不懂，改好了才能启动：%s",
	refused: map[string]string{
		spacecontract.UnsafePath.Code: "这里不能放仓库：不能在另一个仓库里面，也不能是家目录本身，或在桌面、下载、文稿、OneDrive 里",
		spacecontract.NotEmpty.Code:   "原来的位置里现在有别的东西，没有动它",
		spacecontract.SameID.Code:     "这个仓库有两份，编号一样，名单只认一份",
		gittool.Unavailable.Code:      "没有可用的 Git，装好以后再试",
	},
}

var english = words{
	spaces: "Spaces", invalid: "Invalid spaces", more: "%d more",
	tool: "←/→ tool", open: "enter open", off: "space disable", on: "space enable",
	remake: "enter create space", del: "del remove", quit: "esc quit",
	none:        "No spaces yet. Ask your AI to make one, or run %s",
	noTool:      "No AI tool found (" + strings.Join(toolNames, ", ") + ")",
	noProgram:   "The program to run before the start, %s, is not found. See settings.json",
	badSettings: "The settings cannot be read, so nothing is started: %s",
	refused: map[string]string{
		spacecontract.UnsafePath.Code: "A space cannot be here: not inside another space, nor the home itself, Desktop, Downloads, Documents or OneDrive",
		spacecontract.NotEmpty.Code:   "There are other files at its place now. They are left alone",
		spacecontract.SameID.Code:     "There are two copies of this space with one ID, and only one can be on file",
		gittool.Unavailable.Code:      "No working Git. Install it, then try again",
	},
}
