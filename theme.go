package main

// Giao diện sáng và tối của khung nhỏ ở góc màn hình và của cửa sổ vẽ. Lớp phủ không có giao diện: nó chỉ làm tối thứ đang có sẵn
// trên màn hình.

import (
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type theme struct {
	ground, edge uint32 // nền quanh ảnh và sau chữ; viền khung nhỏ
	bar          uint32 // thanh công cụ và thanh tiêu đề
	text, dim    uint32 // chữ đọc được; lời của app và biểu tượng phụ
	icon, accent uint32 // nút; nút đang chọn, nút xong và link
	veil         uint32 // phủ nhẹ lên nút đang trỏ
	ring, hotInk uint32 // vòng quanh màu đang chọn, màu đang trỏ
	dark         bool
}

var (
	darkTheme = theme{
		ground: 0x16181C, edge: 0x3A4047, bar: 0x1F2227, text: 0xE6E9ED, dim: 0x9AA3AD, icon: 0xC9CED6, accent: accent,
		veil: 0xFFFFFF, ring: 0xFFFFFF, hotInk: 0x4A4F57, dark: true,
	}
	lightTheme = theme{
		ground: 0xEDEFF1, edge: 0xC6CBD0, bar: 0xFAFBFB, text: 0x1F2328, dim: 0x59626B, icon: 0x3D444C, accent: 0x0E7353,
		veil: 0x000000, ring: 0x59626B, hotInk: 0xCDD2D7,
	}
)

// choice là lựa chọn trong menu: light, dark, hoặc rỗng là theo Windows.
func choice() string {
	if c := value("Snip", "Theme"); c == "light" || c == "dark" {
		return c
	}
	return ""
}

// look là giao diện đang dùng.
func look() *theme {
	if c := choice(); c == "dark" || c == "" && windowsDark() {
		return &darkTheme
	}
	return &lightTheme
}

var windowsDark = func() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	light, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && light == 0
}

// choose nhớ lựa chọn trong menu rồi đổi ngay những gì đang mở.
func (a *app) choose(c string) {
	if err := setValue("Snip", "Theme", c); err != nil {
		a.notify("Chưa đổi được", err.Error(), "")
	}
	a.dress()
}

// dress mặc lại giao diện cho mọi thứ đang mở. Gọi khi đổi lựa chọn và khi Windows đổi sáng tối.
func (a *app) dress() {
	mode := uintptr(1) // menu theo Windows
	switch choice() {
	case "dark":
		mode = 2
	case "light":
		mode = 3
	}
	// Hai hàm này không có tên, chỉ có số thứ tự: đặt chế độ cho menu rồi nạp lại. Bản Windows nào thiếu thì menu luôn sáng.
	for _, ordinal := range [...]uintptr{135, 136} {
		if f, err := windows.GetProcAddressByOrdinal(windows.Handle(uxtheme.Handle()), ordinal); err == nil {
			syscall.SyscallN(f, mode)
		}
	}
	for _, e := range a.editors {
		e.dress()
	}
	if a.preview != nil && a.preview.back != nil { // thông báo đổi cài đặt có thể tới khi app còn đang khởi động
		a.preview.theme = look()
		a.preview.paint()
	}
}
