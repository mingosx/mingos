package language

import "syscall"

var uiLanguage = syscall.NewLazyDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage")

// System answers "zh" or "en": the language Windows shows the user.
func System([]string) string {
	id, _, _ := uiLanguage.Call()
	return fromWindows(uint16(id))
}

// fromWindows reads what GetUserDefaultUILanguage answers: the low ten bits of
// the number name the language, 0x04 Chinese.
func fromWindows(id uint16) string {
	if id&0x3ff == 0x04 {
		return "zh"
	}
	return "en"
}
