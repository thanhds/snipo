package main

// Gọi thẳng Win32, không cgo. Hàm được gọi bằng tên: user("ShowWindow", hwnd, 5).

import (
	"image"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	uxtheme  = windows.NewLazySystemDLL("uxtheme.dll")
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")
	shlwapi  = windows.NewLazySystemDLL("shlwapi.dll")
	shcore   = windows.NewLazySystemDLL("shcore.dll")
	imm32    = windows.NewLazySystemDLL("imm32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")

	procs sync.Map // tên hàm -> *windows.LazyProc
)

func invoke(dll *windows.LazyDLL, name string, a []uintptr) uintptr {
	p, ok := procs.Load(name)
	if !ok {
		p, _ = procs.LoadOrStore(name, dll.NewProc(name))
	}
	r, _, _ := p.(*windows.LazyProc).Call(a...)
	return r
}

// uintptrescapes giữ cho thứ mà con trỏ đổi sang uintptr đang trỏ tới còn sống tới hết lời gọi.

//go:uintptrescapes
func user(name string, a ...uintptr) uintptr { return invoke(user32, name, a) }

//go:uintptrescapes
func gdi(name string, a ...uintptr) uintptr { return invoke(gdi32, name, a) }

//go:uintptrescapes
func dwm(name string, a ...uintptr) uintptr { return invoke(dwmapi, name, a) }

//go:uintptrescapes
func shell(name string, a ...uintptr) uintptr { return invoke(shell32, name, a) }

//go:uintptrescapes
func kernel(name string, a ...uintptr) uintptr { return invoke(kernel32, name, a) }

// call dành cho các DLL chỉ dùng một hai hàm.
//
//go:uintptrescapes
func call(dll *windows.LazyDLL, name string, a ...uintptr) uintptr { return invoke(dll, name, a) }

// ptr đổi uintptr do Win32 trả về sang con trỏ mà go vet không kêu.
func ptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func utf16(s string) *uint16 {
	p, err := windows.UTF16PtrFromString(s)
	if err != nil { // chuỗi có ký tự NUL
		p = new(uint16)
	}
	return p
}

// rect là RECT của Win32.
type rect struct{ l, t, r, b int32 }

func toRect(r image.Rectangle) *rect {
	return &rect{int32(r.Min.X), int32(r.Min.Y), int32(r.Max.X), int32(r.Max.Y)}
}

func (r rect) image() image.Rectangle { return image.Rect(int(r.l), int(r.t), int(r.r), int(r.b)) }

// pointOf đọc toạ độ chuột trong lParam; toạ độ có thể âm.
func pointOf(lp uintptr) image.Point { return image.Pt(int(int16(lp)), int(int16(lp>>16))) }

func cursor() image.Point {
	var p struct{ x, y int32 }
	user("GetCursorPos", uintptr(unsafe.Pointer(&p)))
	return image.Pt(int(p.x), int(p.y))
}

// ---- cửa sổ ----

// handler xử lý thông điệp của một cửa sổ; done=false thì để Windows tự xử lý.
type handler func(hwnd uintptr, msg uint32, wp, lp uintptr) (result uintptr, done bool)

const (
	wmDestroy, wmSize, wmPaint, wmClose, wmErase, wmSetCursor     = 0x02, 0x05, 0x0F, 0x10, 0x14, 0x20
	wmKeyDown, wmKeyUp, wmSysKeyDown, wmSysKeyUp                  = 0x100, 0x101, 0x104, 0x105
	wmCommand, wmTimer, wmMouseMove, wmLDown, wmLUp, wmRDown      = 0x111, 0x113, 0x200, 0x201, 0x202, 0x204
	wmRUp, wmWheel, wmCaptureLost, wmDPIChanged                   = 0x205, 0x20A, 0x215, 0x2E0
	wmMouseLeave, wmHotkey, wmSetting                             = 0x2A3, 0x312, 0x1A
	wmApp                                                         = 0x8000
	exTopmost, exTransparent, exTool, exLayered, exNoActivate     = 0x8, 0x20, 0x80, 0x80000, 0x8000000
	wsPopup, wsOverlapped                                         = 0x80000000, 0xCF0000
	swpNoSize, swpNoMove, swpNoZ, swpNoActivate, swpShow, swpHide = 0x1, 0x2, 0x4, 0x10, 0x40, 0x80
	arrowCursor, textCursor, crossCursor, handCursor              = 32512, 32513, 32515, 32649
	vkReturn, vkShift, vkControl, vkAlt, vkEscape, vkLWin, vkRWin = 0x0D, 0x10, 0x11, 0x12, 0x1B, 0x5B, 0x5C
	vkBack, vkTab, vkSpace, vkLeft, vkUp, vkRight, vkDown         = 0x08, 0x09, 0x20, 0x25, 0x26, 0x27, 0x28
	hwndTopmost                                                   = ^uintptr(0)
)

// Mọi cửa sổ của app sống trên một luồng duy nhất nên các biến dưới không cần khoá.
var (
	handlers = map[uintptr]handler{}
	creating handler // cửa sổ đang tạo: thông điệp tới trước khi biết hwnd
	wndProc  = windows.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		h := handlers[hwnd]
		if h == nil && creating != nil {
			h, creating = creating, nil
			handlers[hwnd] = h
		}
		if h != nil {
			if r, done := h(hwnd, uint32(msg), wp, lp); done {
				return r
			}
		}
		if msg == wmDestroy {
			delete(handlers, hwnd)
		}
		return user("DefWindowProcW", hwnd, msg, wp, lp)
	})
	classes = map[string]bool{}
)

func instance() uintptr { return kernel("GetModuleHandleW", 0) }

// newWindow tạo cửa sổ ẩn. Nền lớp cửa sổ là màu đen; con trỏ chuột do handler tự đặt.
func newWindow(class, title string, ex, style uintptr, r image.Rectangle, h handler) uintptr {
	if !classes[class] {
		classes[class] = true
		wc := struct {
			size, style         uint32
			proc                uintptr
			clsExtra, wndExtra  int32
			inst, icon, cur, bg uintptr
			menu, name          *uint16
			small               uintptr
		}{proc: wndProc, inst: instance(), icon: appIcon(32), small: appIcon(16), bg: gdi("GetStockObject", 4), name: utf16(class)}
		wc.size = uint32(unsafe.Sizeof(wc))
		user("RegisterClassExW", uintptr(unsafe.Pointer(&wc)))
	}
	creating = h
	defer func() { creating = nil }()
	return user("CreateWindowExW", ex, uintptr(unsafe.Pointer(utf16(class))), uintptr(unsafe.Pointer(utf16(title))), style,
		uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()), 0, 0, instance(), 0)
}

// appIcon lấy icon trong exe, bản cạnh size điểm ảnh. Số 3 là do wails3 generate syso đặt.
func appIcon(size int) uintptr {
	return user("LoadImageW", instance(), 3, 1 /*ICON*/, uintptr(size), uintptr(size), 0)
}

func setCursor(id uintptr) { user("SetCursor", user("LoadCursorW", 0, id)) }

func place(hwnd uintptr, r image.Rectangle, flags uintptr) {
	user("SetWindowPos", hwnd, hwndTopmost, uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()), flags)
}

func windowRect(hwnd uintptr) (r rect) {
	user("GetWindowRect", hwnd, uintptr(unsafe.Pointer(&r)))
	return
}

func hide(hwnd uintptr) { user("ShowWindow", hwnd, 0) }

func visible(hwnd uintptr) bool { return user("IsWindowVisible", hwnd) != 0 }

func invalidate(hwnd uintptr, r image.Rectangle) {
	user("InvalidateRect", hwnd, uintptr(unsafe.Pointer(toRect(r))), 0)
}

// trackLeave xin Windows báo WM_MOUSELEAVE một lần khi chuột rời cửa sổ.
func trackLeave(hwnd uintptr) {
	t := struct {
		size, flags uint32
		hwnd        uintptr
		hover       uint32
	}{24, 2 /*LEAVE*/, hwnd, 0}
	user("TrackMouseEvent", uintptr(unsafe.Pointer(&t)))
}

// painting chạy f với DC và phần cần vẽ lại, để xử lý WM_PAINT.
func painting(hwnd uintptr, f func(dc uintptr, r image.Rectangle)) {
	var ps struct {
		dc    uintptr
		erase int32
		r     rect
		_     [10]uint32
	}
	dc := user("BeginPaint", hwnd, uintptr(unsafe.Pointer(&ps)))
	f(dc, ps.r.image())
	user("EndPaint", hwnd, uintptr(unsafe.Pointer(&ps)))
}

// dwmSet đặt một thuộc tính kiểu số nguyên 32 bit của cửa sổ.
func dwmSet(hwnd uintptr, attr uintptr, v uint32) {
	dwm("DwmSetWindowAttribute", hwnd, attr, uintptr(unsafe.Pointer(&v)), 4)
}

const (
	dwmCloak, dwmDark, dwmCorner, dwmCaption = 13, 20, 33, 35
	dwmRound                                 = 2
)

// activate đưa hwnd lên trước. Windows chỉ cho tiến trình gửi đầu vào gần nhất làm việc này, nên gửi một sự kiện chuột rỗng
// trước. Không được thì thôi: lớp phủ nhận phím bằng RegisterHotKey nên không cần focus.
func activate(hwnd uintptr) {
	var nothing [40]byte // INPUT kiểu chuột, không dời, không bấm
	user("SendInput", 1, uintptr(unsafe.Pointer(&nothing)), 40)
	user("SetForegroundWindow", hwnd)
}

// colorRef đổi 0xRRGGBB sang COLORREF của GDI, vốn xếp ngược lại.
func colorRef(c uint32) uint32 { return c&0xFF<<16 | c&0xFF00 | c>>16 }

var down = func(vk int) bool { return int16(user("GetAsyncKeyState", uintptr(vk))) < 0 }
