package main

import (
	"errors"
	"image"
	"io/fs"
	"log"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"snip/internal/draw"
)

const (
	classMain = "SnipMain"

	wmRun     = wmApp + 1 // chạy các hàm đang đợi trong app.calls
	wmTrigger = wmApp + 2 // tiến trình khác nhờ chụp; wParam là số mili giây đã trôi qua kể từ lúc bấm
	wmTray    = wmApp + 3 // chuột trên biểu tượng ở khay hệ thống
	wmLeave   = wmApp + 4 // bản build khác xin thay chỗ; trả leaving hoặc busy
	wmChanged = wmApp + 5 // trang cài đặt vừa đổi giao diện hay phím tắt. Không mượn WM_SETTINGCHANGE được: Windows cấm PostMessage thông điệp đó
)

// Câu trả lời cho wmLeave. Bản nào không hiểu thông điệp này thì Windows trả 0.
const leaving, busy = 1, 2

// app giữ mọi cửa sổ. Tất cả sống trên một luồng giao diện; việc nặng chạy ở goroutine rồi gọi run để quay về luồng đó.
type app struct {
	hwnd    uintptr                    // cửa sổ ẩn nhận phím tắt, chuột ở khay hệ thống và lời nhờ từ tiến trình khác
	taskbar uint32                     // thông điệp explorer gửi khi vừa khởi động lại: phải đặt biểu tượng vào khay lần nữa
	keys    atomic.Pointer[[]shortcut] // luồng bắt phím đọc ở mỗi lần bấm, nên không hỏi registry
	calls   chan func()
	overlay *overlay
	preview *preview
	editors map[uintptr]*editor                                // các cửa sổ vẽ đang mở
	styles  [draw.Text + 1]style                               // kiểu mũi tên và khung dùng lần gần nhất
	plate   plate                                              // kiểu nền chữ dùng lần gần nhất
	notify  func(title, text, link string)                     // bấm vào thông báo thì mở link
	link    string                                             // thứ sẽ mở khi bấm vào thông báo gần nhất
	out     chan picture                                       // ảnh chờ đưa vào clipboard và lưu file
	turn    int                                                // tăng mỗi lần chụp hay đọc, để kết quả đọc tới trễ không đè lên cái mới hơn
	warm    func()                                             // nạp sẵn bộ đọc chữ
	text    func(g *image.Gray, scale float64) (string, error) // đọc chữ trong ảnh
	idle    chan struct{}                                      // đóng khi out đã đóng và mọi ảnh đã xong
	rec     *recorder                                          // đang quay thì là lượt quay đó
	spare   *crew                                              // tiến trình phụ mở sẵn trong lúc chọn vùng để quay
	film    reel                                               // bản quay gần nhất
}

// mode là việc sẽ làm với vùng vừa chọn.
type mode int

const (
	shoot mode = iota // chép và lưu ảnh
	read              // chép chữ hoặc nội dung mã QR
	film              // quay video
)

// picture là thứ chờ được đưa vào clipboard hay ra file: một ảnh, một đoạn chữ, hoặc một file có sẵn.
type picture struct {
	img  *draw.Image
	name string // tên file, chưa có đuôi
	text string // có thì đây là chữ, không phải ảnh
	file string // có thì đây là đường dẫn một file đã nằm trên đĩa

	copy, save bool                     // vào clipboard, ra file
	sole       bool                     // chưa có bản nào khác: chép hỏng thì phải lưu thành file
	done       func(copied, saved bool) // gọi trên luồng giao diện khi xong; có thể nil
}

// newApp tạo app trên luồng hiện tại; sau đó gọi loop cũng trên luồng này.
func newApp() *app {
	runtime.LockOSThread()
	user("SetProcessDpiAwarenessContext", ^uintptr(3)) // PER_MONITOR_AWARE_V2: toạ độ luôn là điểm ảnh thật
	// App không có chỗ gõ chữ. Để bộ gõ bật thì mỗi lần đổi focus Windows dựng lại ngữ cảnh gõ, có lúc đứng tới 2 giây.
	call(imm32, "ImmDisableIME", uintptr(^uint32(0)))
	a := &app{calls: make(chan func(), 64), notify: func(title, text, _ string) { log.Print(title, ": ", text) },
		editors: map[uintptr]*editor{}, out: make(chan picture, 32), idle: make(chan struct{})}
	a.taskbar = uint32(user("RegisterWindowMessageW", uintptr(unsafe.Pointer(utf16("TaskbarCreated")))))
	a.hwnd = newWindow(classMain, "Snip "+stamp(), exTool, wsPopup, image.Rectangle{}, a.handle)
	a.overlay, a.preview = newOverlay(a), newPreview(a)
	a.dress()
	a.bind()
	r := newReader()
	a.warm, a.text = r.Warm, r.Read
	go a.deliver()
	return a
}

func (a *app) loop() {
	var m struct {
		hwnd   uintptr
		msg    uint32
		wp, lp uintptr
		_      [5]uint32
	}
	for int32(user("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
		e := a.editors[user("GetParent", m.hwnd)]
		if e == nil || e.word == nil || e.word.edit != m.hwnd {
			user("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
			continue
		}
		// Ô gõ chữ của cửa sổ vẽ: phím và con lăn đi thẳng tới nó, nên thứ gì của cửa sổ vẽ thì phải bắt ở đây.
		if m.msg == wmWheel {
			e.handle(e.hwnd, m.msg, m.wp, m.lp)
			continue
		}
		if m.msg == wmKeyDown && e.typeKey(m.wp, int16(user("GetKeyState", vkControl)) < 0) {
			continue
		}
		user("TranslateMessage", uintptr(unsafe.Pointer(&m)))
		user("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
		if e.word != nil {
			e.echo()
		}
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
		if i := int(wp) - hotBase; i < 0 {
			a.overlay.key(wp)
		} else if keys := *a.keys.Load(); i < len(keys) {
			a.overlay.begin("phím nóng", keys[i].mode, time.Now())
		}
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
			if e.loose() {
				a.notify(tr("Có bản Snip mới", "New version of Snip"), tr("Lưu hoặc đóng cửa sổ vẽ rồi mở lại snip.exe", "Save or close the editor, then open snip.exe again"), "")
				return busy, true
			}
		}
		if a.rec != nil {
			a.notify(tr("Có bản Snip mới", "New version of Snip"), tr("Dừng quay rồi mở lại snip.exe", "Stop recording, then open snip.exe again"), "")
			return busy, true
		}
		a.quit()
		return leaving, true
	case wmSetting:
		a.dress()
	case wmChanged:
		a.dress()
		a.bind()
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
	save := autosave()
	p := picture{img: img, name: fileName(pattern(), time.Now()), copy: true, save: save, sole: !save}
	a.out <- p
	a.preview.show(p, monitorAt(r.Min.Add(r.Max).Div(2)))
}

// deliver đưa từng ảnh vào clipboard, đúng thứ tự đã chụp, rồi lưu thành file. Mỗi ảnh lưu trong một goroutine riêng: thư mục mạng
// treo không được làm ảnh sau chậm vào clipboard. Hỏng bên nào thì báo bên đó, bên kia vẫn làm.
func (a *app) deliver() {
	defer close(a.idle)
	var saving sync.WaitGroup
	defer saving.Wait()
	for p := range a.out {
		var png []byte
		if p.img != nil {
			png = encodePNG(p.img)
		}
		copied := false
		if p.copy {
			var err error
			switch {
			case p.text != "":
				err = setText(p.text)
			case p.file != "":
				err = setFile(p.file)
			default:
				err = setClipboard(png, dib(p.img))
			}
			if copied = err == nil; !copied {
				text := err.Error()
				if p.sole {
					p.save = true
					text += tr(". Ảnh được lưu thành file thay thế.", ". The image was saved as a file instead.")
				}
				a.run(func() { a.notify(tr("Chưa chép được", "Couldn't copy"), text, "") })
			}
		}
		saving.Go(func() {
			saved := p.save && a.store(p.name, png, copied)
			if p.done != nil {
				a.run(func() { p.done(copied, saved) })
			}
			if len(a.out) == 0 {
				p.img, png = nil, nil
				debug.FreeOSMemory() // ảnh lớn chiếm vài chục MB, trả lại ngay
			}
		})
	}
}

// store lưu ảnh vào thư mục đã chọn. Thư mục đó không nhận được (rút ổ, mạng treo, Defender chặn) thì lưu tạm vào Screenshots và
// báo rõ, để không bao giờ mất ảnh.
func (a *app) store(name string, png []byte, copied bool) (saved bool) {
	dir, err := shelf()
	if err == nil {
		err = put(dir, name, png)
	}
	if err == nil {
		return true
	}
	title, text, link := saveTrouble(tr("ảnh", "the image"), err)
	if home, e := saveDir(); e == nil && !strings.EqualFold(home, dir) && put(home, name, png) == nil {
		saved = true
		if link == "" { // thông báo của Windows chỉ chứa 255 ký tự: nêu lý do, bỏ đường dẫn nằm trong lỗi
			if e := (*fs.PathError)(nil); errors.As(err, &e) {
				err = e.Err
			}
			title, text = tr("Ảnh nằm tạm trong Screenshots", "Image saved to Screenshots instead"), tr("Không lưu được vào ", "Couldn't save to ")+dir+": "+err.Error()
		}
		text += tr(" Ảnh đang ở ", " The image is in ") + home + "."
	} else if copied {
		text += tr(" Ảnh vẫn nằm trong clipboard.", " The image is still on the clipboard.")
	}
	a.run(func() { a.notify(title, text, link) })
	return saved
}

// quit thoát app; loop trả về rồi finish lưu nốt những ảnh đang dở.
func (a *app) quit() {
	a.cut()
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
