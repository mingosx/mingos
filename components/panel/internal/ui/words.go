package ui

import (
	"path/filepath"
	"strings"

	spacecontract "github.com/mingosx/mingos/components/space/contract"
	"github.com/mingosx/mingos/root/contract"
	"github.com/mingosx/mingos/shared/aitool"
	"github.com/mingosx/mingos/shared/cli"
	"github.com/mingosx/mingos/shared/gittool"
)

// words are what the screen says in one language.
type words struct {
	code          string                  // of the language, as settings.json has it
	tabs          [settingsTab + 1]string // the names of the tabs
	invalid, more string                  // over a list
	create        string                  // the line and the page that make a space

	// the keys at the bottom
	tab, tool, open, off, on, add, del, change, confirm, back, quit, install, uninstall string

	location, language, name                    string         // name is this language's own
	verdicts                                    [broken]string // what the create page says
	noTool, noProgram, badSettings, unknownWord string
	inUse, installing, kept, again              string            // on and from the components page
	refused                                     map[string]string // by the code mingos-space refuses with
	failure, notInstalled                       FailureWords
}

// FailureWords are what the command line says when what was chosen does not
// start, once the screen is gone. What is left empty stays as package cli and the
// error code have it, in English.
type FailureWords struct {
	Headings            cli.Headings
	Check, CheckHint    string // Check takes the name of what was chosen, and why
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

// example is a place that suits a space.
var example = "~" + string(filepath.Separator) + contract.Name

var chinese = words{
	code: "zh", tabs: [...]string{spacesTab: "仓库", componentsTab: "组件", settingsTab: "设置"}, invalid: "无效仓库", more: "还有 %d 个",
	create: "创建仓库",
	tab:    "tab 切换", tool: "←/→ 换工具", open: "enter 打开", off: "space 停用", on: "space 启用",
	add: "enter 创建仓库", del: "del 移除",
	change: "←/→ 更改", confirm: "enter 确定", back: "esc 返回", quit: "esc 退出",
	install: "space 安装组件", uninstall: "space 卸载组件",
	inUse: "正在用", installing: "正在安装%s组件", kept: "数据留在 %s，", again: "再按空格装回来",
	location: "位置", language: "语言", name: "中文",
	verdicts: [broken]string{
		unwritten: "输入一个位置，也可以把文件夹拖进来",
		nested:    "这个位置在另一个仓库里面，请换个地方",
		known:     "这里本来就是一个仓库，回车后直接加进来",
		unfit:     "不适合放仓库，请换个地方，比如 " + example,
		filled:    "这个文件夹里已经有东西，回车后它会变成仓库，原来的东西不动",
		fresh:     "回车后会新建，并搭好里面的目录",
	},
	noTool:      "没找到 AI 工具（" + strings.Join(toolNames, "、") + "）",
	noProgram:   "启动前要先跑的程序 %s 找不到，见 settings.json",
	badSettings: "%s 有问题，改好了再试：%s",
	unknownWord: "%s 里有不认识的词 %s，改好了再试",
	refused: map[string]string{
		spacecontract.UnsafePath.Code: "这里不适合放仓库",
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
	notInstalled: FailureWords{
		Headings: cli.Headings{Fatal: "终止：", Hint: "提示：", Failed: "✗ 没装上"},
		Check:    "%[1]s组件没装上", CheckHint: "再敲一次下面这一行就接上\n      %s",
		Exited: "退出码 %d", Interrupted: "按了 ctrl+c",
		Start: "装好了，但打不开面板 %s：%v", StartHint: "敲 mingos 打开面板",
	},
}

var english = words{
	code: "en", tabs: [...]string{spacesTab: "Spaces", componentsTab: "Components", settingsTab: "Settings"}, invalid: "Invalid spaces", more: "%d more",
	create: "Create space",
	tab:    "tab switch", tool: "←/→ tool", open: "enter open", off: "space disable", on: "space enable",
	add: "enter create space", del: "del remove",
	change: "←/→ change", confirm: "enter confirm", back: "esc back", quit: "esc quit",
	install: "space install component", uninstall: "space uninstall component",
	inUse: "in use", installing: "Installing the %s component", kept: "Its data stays in %s. ", again: "Press space to install it again",
	location: "Location", language: "Language", name: "English",
	verdicts: [broken]string{
		unwritten: "Type a location, or drag a folder in",
		nested:    "This is inside another space. Please pick another place",
		known:     "This is already a space. Enter adds it",
		unfit:     "Not a good place for a space. Try " + example,
		filled:    "This folder already has files. Enter turns it into a space and leaves them alone",
		fresh:     "Enter creates it, with the folders inside",
	},
	noTool:      "No AI tool found (" + strings.Join(toolNames, ", ") + ")",
	noProgram:   "The program to run before the start, %s, is not found. See settings.json",
	badSettings: "%s has a problem. Fix it, then try again: %s",
	unknownWord: "%s has a word mingos does not know: %s. Fix it, then try again",
	refused: map[string]string{
		spacecontract.UnsafePath.Code: "Not a good place for a space",
		spacecontract.NotEmpty.Code:   "There are other files at its place now. They are left alone",
		spacecontract.SameID.Code:     "There are two copies of this space with one ID, and only one can be on file",
		gittool.Unavailable.Code:      "No working Git. Install it, then try again",
	},
	failure: FailureWords{
		Check:  "the check before %[1]s did not pass (%[2]s), so %[1]s was not started",
		Exited: "exit status %d", Interrupted: "interrupted",
		Start: "cannot start %s: %v",
	},
	notInstalled: FailureWords{
		Headings: cli.Headings{Fatal: "fatal: ", Hint: "hint: ", Failed: "✗ not installed"},
		Check:    "the %[1]s component was not installed", CheckHint: "run this line again to finish\n      %s",
		Exited: "exit status %d", Interrupted: "interrupted",
		Start: "installed, but cannot open the panel %s: %v", StartHint: "run mingos to open the panel",
	},
}
