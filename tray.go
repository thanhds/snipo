package main

import (
	"log"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// notifyIcon là NOTIFYICONDATAW.
type notifyIcon struct {
	size           uint32
	hwnd           uintptr
	id, flags, msg uint32
	icon           uintptr
	tip            [128]uint16
	state, mask    uint32
	info           [256]uint16
	version        uint32
	title          [64]uint16
	infoFlags      uint32
	guid           windows.GUID
	balloon        uintptr
}

func (a *app) tray(do uintptr, n notifyIcon) {
	n.hwnd, n.id = a.hwnd, 1
	n.size = uint32(unsafe.Sizeof(n))
	shell("Shell_NotifyIconW", do, uintptr(unsafe.Pointer(&n)))
}

func (a *app) showTray() {
	n := notifyIcon{flags: 1 | 2 | 4 /*MESSAGE | ICON | TIP*/, msg: wmTray, icon: appIcon(int(user("GetSystemMetrics", 49)))}
	copy(n.tip[:], windows.StringToUTF16("Snip"))
	a.tray(0, n)
}

// say hiện một thông báo của Windows, chỉ dùng cho lần chạy đầu và khi có lỗi.
func (a *app) say(title, text, link string) {
	log.Print(title, ": ", text)
	a.link = link
	n := notifyIcon{flags: 0x10 /*INFO*/}
	copy(n.title[:len(n.title)-1], windows.StringToUTF16(title))
	copy(n.info[:len(n.info)-1], windows.StringToUTF16(text))
	a.tray(1, n)
}

// Các mục trong menu ở khay hệ thống.
const (
	snap = iota + 1
	words
	folder
	configure
	quit
)

func newMenu() uintptr {
	m := user("CreatePopupMenu")
	for _, item := range [...]struct {
		id   uintptr
		text string
	}{{snap, "Chụp\tWin+Shift+S"}, {words, "Đọc chữ, mã QR\tWin+Shift+X"}, {folder, "Mở thư mục ảnh"}, {}, {configure, "Cài đặt…"}, {}, {quit, "Thoát"}} {
		flags := uintptr(0)
		if item.id == 0 {
			flags = 0x800 // SEPARATOR
		}
		user("AppendMenuW", m, flags, item.id, uintptr(unsafe.Pointer(utf16(item.text))))
	}
	return m
}

func (a *app) menu() {
	m := newMenu()
	defer user("DestroyMenu", m)
	at := cursor()
	user("SetForegroundWindow", a.hwnd) // không có dòng này thì bấm ra ngoài menu không đóng
	switch user("TrackPopupMenu", m, 0x102 /*RETURNCMD | RIGHTBUTTON*/, uintptr(at.X), uintptr(at.Y), 0, a.hwnd, 0) {
	case snap:
		a.triggerSoon(shoot)
	case words:
		a.triggerSoon(read)
	case folder:
		if dir, err := shelf(); err == nil {
			go open(dir) // có lúc mất vài giây
		}
	case configure:
		if err := openSettings(); err != nil {
			a.notify("Chưa mở được trang cài đặt", err.Error(), "")
		}
	case quit:
		a.quit()
	}
}

// triggerSoon chờ menu và khay hệ thống mờ đi hẳn rồi mới chụp, kẻo chúng lọt vào ảnh.
func (a *app) triggerSoon(m mode) {
	time.AfterFunc(250*time.Millisecond, func() { a.trigger("khay", m) })
}
