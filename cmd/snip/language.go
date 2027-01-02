package main

import (
	"golang.org/x/sys/windows"

	"snip/internal/lang"
)

var tr = lang.Tr

func init() { lang.English = func() bool { return language() == "en" } }

// language là ngôn ngữ đang dùng, vi hoặc en. Người dùng chưa chọn thì theo Windows.
func language() string {
	if l := value("Snip", "Language"); l == "vi" || l == "en" {
		return l
	}
	if windowsVietnamese() {
		return "vi"
	}
	return "en"
}

// windowsVietnamese xét cả định dạng vùng: nhiều máy ở Việt Nam để Windows hiện tiếng Anh mà ngày giờ vẫn kiểu Việt.
var windowsVietnamese = func() bool {
	for _, ask := range [...]string{"GetUserDefaultUILanguage", "GetUserDefaultLangID"} {
		if id, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc(ask).Call(); id&0x3FF == 0x2A /*LANG_VIETNAMESE*/ {
			return true
		}
	}
	return false
}
