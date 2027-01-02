package main

import (
	"image"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/draw"
	"snip/internal/lang"
)

// canvas là ảnh trong RAM mà cả GDI (qua dc) lẫn package draw (qua Pix) cùng vẽ được.
type canvas struct {
	draw.Image
	dc, bmp, old uintptr
}

var errMemory = lang.Err("không đủ bộ nhớ để chụp", "not enough memory for the capture")
var errGrab = lang.Err("Windows không cho chụp màn hình lúc này", "Windows doesn't allow screen capture right now")

func newCanvas(w, h int) (*canvas, error) {
	head := struct {
		size                   uint32
		w, h                   int32
		planes, bits           uint16
		comp, bytes            uint32
		xppm, yppm, used, need int32
	}{size: 40, w: int32(w), h: -int32(h), planes: 1, bits: 32} // cao âm: hàng đầu nằm trên cùng
	c := &canvas{dc: gdi("CreateCompatibleDC", 0)}
	var px unsafe.Pointer
	c.bmp = gdi("CreateDIBSection", 0, uintptr(unsafe.Pointer(&head)), 0, uintptr(unsafe.Pointer(&px)), 0, 0)
	if c.dc == 0 || c.bmp == 0 {
		c.close()
		return nil, errMemory
	}
	c.old = gdi("SelectObject", c.dc, c.bmp)
	c.Image = draw.Image{Pix: unsafe.Slice((*uint32)(px), w*h), W: w, H: h}
	return c, nil
}

func (c *canvas) close() {
	if c == nil {
		return
	}
	if c.old != 0 {
		gdi("SelectObject", c.dc, c.old)
	}
	if c.bmp != 0 {
		gdi("DeleteObject", c.bmp)
	}
	if c.dc != 0 {
		gdi("DeleteDC", c.dc)
	}
	*c = canvas{}
}

// blit chép phần r ra cùng chỗ đó trên dc.
func (c *canvas) blit(dc uintptr, r image.Rectangle) {
	gdi("GdiFlush")
	gdi("BitBlt", dc, uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()), c.dc, uintptr(r.Min.X), uintptr(r.Min.Y), 0xCC0020 /*SRCCOPY*/)
}

// write viết s vào ô r bằng chữ cao px, tự xuống dòng, không vừa thì cắt bớt. measure thì không vẽ, chỉ trả cỡ cần có khi bề rộng
// không quá r.
func (c *canvas) write(r image.Rectangle, s string, px int, tint uint32, measure bool) image.Point {
	// WORDBREAK | NOPREFIX | EDITCONTROL | END_ELLIPSIS | NOFULLWIDTHCHARBREAK: thiếu cờ cuối thì máy dùng bảng mã UTF-8 coi chữ có dấu như
	// chữ Hán, và bẻ dòng ngay giữa một chữ tiếng Việt.
	flags := uintptr(0x10 | 0x800 | 0x2000 | 0x8000 | 0x80000)
	if measure {
		flags |= measureLine
	}
	return c.text(r, s, px, tint, flags)
}

// Cờ của DrawText dùng cho canvas.line.
const (
	lineCenter  = 1      // canh giữa theo chiều ngang
	measureLine = 0x400  // không vẽ, chỉ trả cỡ
	linePath    = 0x4000 // đường dẫn dài quá thì bỏ khúc giữa, giữ tên thư mục cuối
)

// line viết s trên một dòng, giữa chiều cao của ô r; không vừa thì cắt bớt.
func (c *canvas) line(r image.Rectangle, s string, px int, tint uint32, how uintptr) image.Point {
	if how&measureLine == 0 {
		how |= 4 // VCENTER; lúc đo thì cờ này làm sai chiều cao
	}
	return c.text(r, s, px, tint, how|0x20|0x800|0x8000 /*SINGLELINE | NOPREFIX | END_ELLIPSIS*/)
}

func (c *canvas) text(r image.Rectangle, s string, px int, tint uint32, flags uintptr) image.Point {
	font := gdi("CreateFontW", uintptr(-px), 0, 0, 0, 400, 0, 0, 0, 1 /*DEFAULT_CHARSET*/, 0, 0, 5 /*CLEARTYPE*/, 0, uintptr(unsafe.Pointer(utf16("Segoe UI"))))
	defer gdi("DeleteObject", font)
	defer gdi("SelectObject", c.dc, gdi("SelectObject", c.dc, font))
	gdi("SetBkMode", c.dc, 1 /*TRANSPARENT*/)
	gdi("SetTextColor", c.dc, uintptr(colorRef(tint)))
	box := toRect(r)
	user("DrawTextW", c.dc, uintptr(unsafe.Pointer(utf16(s))), ^uintptr(0), uintptr(unsafe.Pointer(box)), flags)
	gdi("GdiFlush")
	return box.image().Size()
}

// grab chụp vùng r của màn hình. Test thay bằng ảnh dựng sẵn.
var grab = func(r image.Rectangle) (*canvas, error) {
	runtime.LockOSThread() // DC của màn hình phải trả trên đúng luồng đã mượn
	defer runtime.UnlockOSThread()
	c, err := newCanvas(r.Dx(), r.Dy())
	if err != nil {
		return nil, err
	}
	dc := user("GetDC", 0)
	defer user("ReleaseDC", 0, dc)
	if dc == 0 || gdi("BitBlt", c.dc, 0, 0, uintptr(r.Dx()), uintptr(r.Dy()), dc, uintptr(r.Min.X), uintptr(r.Min.Y), 0xCC0020) == 0 {
		c.close()
		return nil, errGrab
	}
	gdi("GdiFlush")
	for i := range c.Pix {
		c.Pix[i] |= 0xFF000000 // BitBlt để độ đục bằng 0
	}
	return c, nil
}

// desktop là khung bao mọi màn hình; góc trái trên có thể âm.
func desktop() image.Rectangle {
	m := func(i uintptr) int { return int(int32(user("GetSystemMetrics", i))) }
	return image.Rect(m(76), m(77), m(76)+m(78), m(77)+m(79))
}

type monitor struct {
	full, work image.Rectangle // work là phần không bị taskbar che
	scale      float64         // 1 là 96 dpi
}

func monitorAt(p image.Point) monitor {
	info := struct {
		size       uint32
		full, work rect
		flags      uint32
	}{size: 40}
	h := user("MonitorFromPoint", uintptr(uint32(int32(p.X)))|uintptr(uint32(int32(p.Y)))<<32, 2 /*NEAREST*/)
	if user("GetMonitorInfoW", h, uintptr(unsafe.Pointer(&info))) == 0 {
		return monitor{desktop(), desktop(), 1}
	}
	m := monitor{info.full.image(), info.work.image(), 1}
	var x, y uint32
	if call(shcore, "GetDpiForMonitor", h, 0, uintptr(unsafe.Pointer(&x)), uintptr(unsafe.Pointer(&y))) == 0 && x > 0 {
		m.scale = float64(x) / 96
	}
	return m
}

// windowRects liệt kê khung của các cửa sổ đang thấy được, trên trước dưới sau, trừ skip.
func windowRects(skip ...uintptr) (out []image.Rectangle) {
	all := desktop()
next:
	for h, n := user("GetTopWindow", 0), 0; h != 0 && n < 4000; h, n = user("GetWindow", h, 2 /*HWNDNEXT*/), n+1 {
		for _, s := range skip {
			if h == s {
				continue next
			}
		}
		if !visible(h) || user("IsIconic", h) != 0 || user("GetWindowLongPtrW", h, ^uintptr(19) /*EXSTYLE*/)&exTransparent != 0 {
			continue
		}
		var cloaked uint32 // cửa sổ ở desktop ảo khác, app nền: có mà không hiện
		dwm("DwmGetWindowAttribute", h, 14, uintptr(unsafe.Pointer(&cloaked)), 4)
		var name [16]uint16
		user("GetClassNameW", h, uintptr(unsafe.Pointer(&name)), uintptr(len(name)))
		if c := windows.UTF16ToString(name[:]); cloaked != 0 || c == "Progman" || c == "WorkerW" { // hình nền: coi như chỗ trống
			continue
		}
		var r rect // khung nhìn thấy, không gồm viền kéo trong suốt quanh cửa sổ
		if dwm("DwmGetWindowAttribute", h, 9, uintptr(unsafe.Pointer(&r)), 16) != 0 {
			user("GetWindowRect", h, uintptr(unsafe.Pointer(&r)))
		}
		if v := r.image().Intersect(all); r.r > r.l && r.b > r.t && !v.Empty() {
			out = append(out, v)
		}
	}
	return
}
