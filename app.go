package main

import (
	"image"
	"log"
	"runtime"
	"runtime/debug"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/draw"
)

const (
	classMain = "SnipMain"

	wmRun     = wmApp + 1 // chạy các hàm đang đợi trong app.calls
	wmTrigger = wmApp + 2 // tiến trình khác nhờ chụp; wParam là số mili giây đã trôi qua kể từ lúc bấm
	wmTray    = wmApp + 3 // chuột trên biểu tượng ở khay hệ thống
	wmLeave   = wmApp + 4 // bản build khác xin thay chỗ; trả leaving hoặc busy
)

// Câu trả lời cho wmLeave. Bản nào không hiểu thông điệp này thì Windows trả 0.
const leaving, busy = 1, 2

// app giữ mọi cửa sổ. Tất cả sống trên một luồng giao diện; việc nặng chạy ở goroutine rồi gọi run để quay về luồng đó.
type app struct {
	hwnd    uintptr // cửa sổ ẩn nhận phím tắt, chuột ở khay hệ thống và lời nhờ từ tiến trình khác
	taskbar uint32  // thông điệp explorer gửi khi vừa khởi động lại: phải đặt biểu tượng vào khay lần nữa
	calls   chan func()
	overlay *overlay
	preview *preview
	editors map[uintptr]*editor                                // các cửa sổ vẽ đang mở
	notify  func(title, text, link string)                     // bấm vào thông báo thì mở link
	link    string                                             // thứ sẽ mở khi bấm vào thông báo gần nhất
	out     chan picture                                       // ảnh chờ đưa vào clipboard và lưu file
	turn    int                                                // tăng mỗi lần chụp hay đọc, để kết quả đọc tới trễ không đè lên cái mới hơn
	warm    func()                                             // nạp sẵn bộ đọc chữ
	text    func(g *image.Gray, scale float64) (string, error) // đọc chữ trong ảnh
	idle    chan struct{}                                      // đóng khi out đã đóng và mọi ảnh đã xong
}

// mode là việc sẽ làm với vùng vừa chọn.
type mode int

const (
	shoot mode = iota // chép và lưu ảnh
	read              // chép chữ hoặc nội dung mã QR
)

// picture là thứ chờ được đưa vào clipboard hay ra file: một ảnh, hoặc một đoạn chữ.
type picture struct {
	img  *draw.Image
	name string // tên file, chưa có đuôi
	text string // có thì đây là chữ, không phải ảnh

	copy, save bool                     // vào clipboard, ra file
	done       func(copied, saved bool) // gọi trên luồng giao diện khi xong; có thể nil
}

// newApp tạo app trên luồng hiện tại; sau đó gọi loop cũng trên luồng này.
func newApp() *app {
	runtime.LockOSThread()
	user("SetProcessDpiAwarenessContext", ^uintptr(3)) // PER_MONITOR_AWARE_V2: toạ độ luôn là điểm ảnh thật
	// App không có chỗ gõ chữ. Để bộ gõ bật thì mỗi lần đổi focus Windows dựng lại ngữ cảnh gõ, có lúc đứng tới 2 giây.
	call(imm32, "ImmDisableIME", uintptr(^uint32(0)))
	// Cho menu theo giao diện tối của Windows. Hàm này không có tên, chỉ có số thứ tự; bản Windows nào thiếu thì menu sáng.
	if f, err := windows.GetProcAddressByOrdinal(windows.Handle(uxtheme.Handle()), 135); err == nil {
		syscall.SyscallN(f, 1 /*ALLOW_DARK*/)
	}
	a := &app{calls: make(chan func(), 64), notify: func(title, text, _ string) { log.Print(title, ": ", text) },
		editors: map[uintptr]*editor{}, out: make(chan picture, 32), idle: make(chan struct{})}
	a.taskbar = uint32(user("RegisterWindowMessageW", uintptr(unsafe.Pointer(utf16("TaskbarCreated")))))
	a.hwnd = newWindow(classMain, "Snip "+stamp(), exTool, wsPopup, image.Rectangle{}, a.handle)
	a.overlay, a.preview = newOverlay(a), newPreview(a)
	r := newReader()
	a.warm, a.text = r.Warm, r.Read
	go a.deliver()
	return a
}

func (a *app) loop() {
	var m [48]byte
	for int32(user("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
		user("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
}

// run chạy f trên luồng giao diện, gọi được từ mọi luồng.
func (a *app) run(f func()) {
	a.calls <- f
	user("PostMessageW", a.hwnd, wmRun, 0, 0)
}

// trigger mở lớp phủ, gọi được từ mọi luồng.
func (a *app) trigger(src string, m mode) {
	now := time.Now()
	a.run(func() { a.overlay.begin(src, m, now) })
}

func (a *app) handle(hwnd uintptr, msg uint32, wp, lp uintptr) (uintptr, bool) {
	switch msg {
	case wmRun:
		select {
		case f := <-a.calls:
			f()
		default:
		}
	case wmTrigger:
		a.overlay.begin("link", mode(lp), time.Now().Add(-time.Duration(wp)*time.Millisecond))
	case wmHotkey:
		a.overlay.key(wp)
	case wmTray:
		switch lp {
		case wmLUp:
			a.triggerSoon(shoot)
		case wmRUp:
			a.menu()
		case 0x405: // NIN_BALLOONUSERCLICK: bấm vào thông báo
			if a.link != "" {
				go open(a.link)
			}
		}
	case wmLeave:
		for _, e := range a.editors {
			if e.doc.Top() != e.kept {
				a.notify("Có bản Snip mới", "Lưu hoặc đóng cửa sổ vẽ rồi mở lại snip.exe", "")
				return busy, true
			}
		}
		a.quit()
		return leaving, true
	case a.taskbar:
		a.showTray()
	default:
		return 0, false
	}
	return 0, true
}

// captured nhận ảnh vừa chọn; r là chỗ của nó trên màn hình.
func (a *app) captured(img *draw.Image, r image.Rectangle) {
	a.turn++
	p := picture{img, "Screenshot " + time.Now().Format("2006-01-02 150405"), "", true, true, nil} // cùng kiểu tên với Snipping Tool
	a.out <- p
	a.preview.show(p, monitorAt(r.Min.Add(r.Max).Div(2)))
}

// deliver đưa từng ảnh vào clipboard rồi lưu thành file, đúng thứ tự đã chụp. Hỏng bên nào thì báo bên đó, bên kia vẫn làm.
func (a *app) deliver() {
	defer close(a.idle)
	for p := range a.out {
		var png []byte
		if p.img != nil {
			png = encodePNG(p.img)
		}
		copied, saved := false, false
		if p.copy {
			var err error
			if p.text != "" {
				err = setText(p.text)
			} else {
				err = setClipboard(png, dib(p.img))
			}
			if copied = err == nil; !copied {
				a.run(func() { a.notify("Chưa chép được", err.Error(), "") })
			}
		}
		if p.save {
			dir, err := saveDir()
			if err == nil {
				_, err = savePNG(dir, p.name, png)
			}
			if saved = err == nil; !saved {
				title, text, link := saveTrouble(err)
				if copied {
					text += " Ảnh vẫn nằm trong clipboard."
				}
				a.run(func() { a.notify(title, text, link) })
			}
		}
		if done := p.done; done != nil {
			a.run(func() { done(copied, saved) })
		}
		if len(a.out) == 0 {
			p.img, png = nil, nil
			debug.FreeOSMemory() // ảnh lớn chiếm vài chục MB, trả lại ngay
		}
	}
}

// quit thoát app; loop trả về rồi finish lưu nốt những ảnh đang dở.
func (a *app) quit() {
	a.tray(2, notifyIcon{})
	user("PostQuitMessage", 0)
}

// finish chờ những ảnh đang dở được lưu xong trước khi thoát. Cửa sổ nhận việc phải đi trước: để nó nằm lại thì tiến trình khác vẫn
// tìm thấy và gửi yêu cầu vào chỗ không còn ai đọc.
func (a *app) finish() {
	user("DestroyWindow", a.hwnd)
	close(a.out)
	select {
	case <-a.idle:
	case <-time.After(10 * time.Second):
	}
}
