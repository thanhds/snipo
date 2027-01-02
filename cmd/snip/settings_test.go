package main

import (
	"image"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/com"
)

// desk là trang cài đặt chạy thật trên desktop ẩn, chỉ thay hộp chọn thư mục và registry.
type desk struct {
	*testing.T
	s    *settings
	done chan struct{}
}

func openDesk(t *testing.T) *desk {
	ownHive(t)
	saveDir = func() (string, error) { return `C:\Ảnh\Screenshots`, nil }
	windowsDark = func() bool { return false }
	d := &desk{T: t, done: make(chan struct{})}
	ready := make(chan *settings)
	go func() {
		s := newSettings()
		ready <- s
		s.loop()
		close(d.done)
	}()
	d.s = <-ready
	return d
}

// ui chạy f trên luồng của cửa sổ rồi chờ xong.
func (d *desk) ui(f func()) {
	d.Helper()
	done := make(chan struct{})
	d.s.run(func() { f(); close(done) })
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		b := make([]byte, 1<<16)
		d.Fatalf("trang cài đặt không trả lời\n%s", b[:runtime.Stack(b, true)])
	}
}

func (d *desk) ids() (list []string) {
	d.ui(func() {
		for _, c := range d.s.controls {
			list = append(list, c.id)
		}
	})
	return
}

func (d *desk) click(id string) {
	d.Helper()
	var at uintptr
	d.ui(func() {
		for _, c := range d.s.controls {
			if c.id == id {
				p := c.box.Min.Add(c.box.Max).Div(2)
				at = uintptr(uint16(p.X)) | uintptr(uint16(p.Y))<<16
			}
		}
	})
	if at == 0 {
		d.Fatalf("không có %q trong %v", id, d.ids())
	}
	user("PostMessageW", d.s.hwnd, wmLDown, 1, at)
	user("PostMessageW", d.s.hwnd, wmLUp, 0, at)
	d.ui(func() {})
}

// key gửi phím tới cửa sổ đang có focus, đi qua vòng lặp thông điệp thật.
func (d *desk) key(vk uintptr) {
	var to uintptr
	d.ui(func() { to = user("GetFocus") })
	user("PostMessageW", to, wmKeyDown, vk, 1)
	d.ui(func() {})
	d.ui(func() {}) // WM_CHAR do TranslateMessage đẻ ra xếp sau
}

// char gửi chữ tới ô gõ như bộ gõ vẫn làm.
func (d *desk) char(text string) {
	for _, r := range text {
		user("PostMessageW", d.s.edit, 0x102 /*WM_CHAR*/, uintptr(r), 1)
	}
	d.ui(func() {})
}

func (d *desk) on(id string) (on bool) {
	d.ui(func() { i := d.s.find(id); on = i >= 0 && d.s.controls[i].on() })
	return
}

func TestSettingsTheme(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	d := openDesk(t)
	told := make(chan string, 9)
	d.ui(func() { // app chính đang chạy phải được báo để đổi cửa sổ vẽ, menu
		newWindow(classMain, "", exTool, wsPopup, image.Rectangle{}, func(_ uintptr, msg uint32, _, _ uintptr) (uintptr, bool) {
			if msg == wmChanged {
				told <- "báo đổi giao diện"
			}
			return 0, false
		})
	})
	paper := func() (c uint32) {
		d.ui(func() { d.s.compose(); c = d.s.back.Pix[d.s.back.W*3+3] })
		return c & 0xFFFFFF
	}
	if !d.on("theme:") || paper() != lightTheme.bar {
		t.Errorf("lúc đầu phải theo Windows (đang sáng), nền %06x", paper())
	}
	d.click("theme:dark")
	next(t, told)
	if value("Snip", "Theme") != "dark" || !d.on("theme:dark") || d.on("theme:") || paper() != darkTheme.bar {
		t.Errorf("chọn Tối: %q, nền %06x", value("Snip", "Theme"), paper())
	}
	d.click("theme:")
	if value("Snip", "Theme") != "" || paper() != lightTheme.bar {
		t.Error("quay lại theo Windows không được")
	}
	windowsDark = func() bool { return true }
	user("SendMessageW", d.s.hwnd, wmSetting, 0, uintptr(unsafe.Pointer(utf16("ImmersiveColorSet"))))
	if paper() != darkTheme.bar {
		t.Error("Windows đổi sang tối mà trang cài đặt không theo")
	}
}

func TestSettingsSwitches(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	d := openDesk(t)
	if !d.on("save") || d.on("startup") || !d.on("thumb:") {
		t.Error("mặc định: tự lưu bật, ảnh thu nhỏ 4 giây; chạy cùng Windows theo registry")
	}
	d.click("save")
	d.click("thumb:off")
	d.click("startup")
	exe, _ := os.Executable()
	if autosave() || linger() != 0 || value(runKey, "Snip") != `"`+exe+`"` {
		t.Errorf("bấm mà không ăn: %v %v %q", autosave(), linger(), value(runKey, "Snip"))
	}
	d.click("save")
	d.click("thumb:10")
	d.click("startup")
	if !autosave() || linger() != 10*time.Second || autostart() {
		t.Error("bấm lần nữa phải đổi lại")
	}
}

// tell đếm số lần app chính được báo là có thay đổi.
func (d *desk) tell() func() int {
	n := 0
	d.ui(func() {
		newWindow(classMain, "", exTool, wsPopup, image.Rectangle{}, func(_ uintptr, msg uint32, _, _ uintptr) (uintptr, bool) {
			if msg == wmChanged {
				n++
			}
			return 0, false
		})
	})
	return func() (count int) { d.ui(func() { count = n }); return }
}

// box là chữ đang hiện trong ô phím tắt.
func (d *desk) box(name string) (text string) {
	d.ui(func() {
		i := d.s.find(name)
		for _, l := range d.s.labels {
			if i >= 0 && l.box.In(d.s.controls[i].box) {
				text = l.text
			}
		}
	})
	return
}

// tap bấm rồi nhả một phím trong lúc giữ các phím bổ trợ, như hook bàn phím báo tới.
func (d *desk) tap(held string, vk uint32) (swallow bool) {
	hold(held)
	d.ui(func() { swallow = d.s.hear(wmKeyDown, vk, 1000) })
	d.ui(func() {
		if up := d.s.hear(wmKeyUp, vk, 1050); up != swallow {
			d.Errorf("nhấn nuốt %v mà nhả nuốt %v", swallow, up)
		}
	})
	d.ui(func() {})
	return
}

func TestSettingsKeys(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	taken := chord{modCtrl | modAlt, 'X'}
	hotkey = func(_, _ uintptr, c chord) bool { return c != taken }
	d := openDesk(t)
	told := d.tell()
	front = func() uintptr { return d.s.hwnd }
	const waiting = "Bấm phím mới…"
	trouble := func() (s string) { d.ui(func() { s = d.s.trouble }); return }
	expect := func(what, name, saved, shown string) {
		t.Helper()
		d.ui(func() {}) // việc hook gửi lại còn đang xếp hàng
		if v, b := value("Snip", name), d.box(name); v != saved || b != shown {
			t.Errorf("%s: lưu %q, hiện %q; muốn %q, %q", what, v, b, saved, shown)
		}
		if listens := listening(); listens != (shown == waiting) {
			t.Errorf("%s: app chính thấy trang này chờ phím = %v", what, listens)
		}
	}
	expect("lúc đầu", "KeyShoot", "", "Win+Shift+S")
	if slices.Contains(d.ids(), "KeyShoot:default") {
		t.Error("đang ở mặc định thì không cần nút về mặc định")
	}

	d.click("KeyShoot")
	expect("bấm vào ô", "KeyShoot", "", waiting)
	hold("CA")
	d.ui(func() { d.s.hear(wmKeyDown, 'Z', 1000) }) // còn giữ phím mà đã nhận thì app chính thấy phím lặp lại và chụp luôn
	expect("chưa nhả phím", "KeyShoot", "", waiting)
	hold("")
	d.ui(func() { d.s.hear(wmKeyUp, 'Z', 1050) })
	expect("bấm phím mới", "KeyShoot", "Ctrl+Alt+Z", "Ctrl+Alt+Z")
	if told() != 1 || trouble() != "" {
		t.Errorf("app chính được báo %d lần, lời báo %q", told(), trouble())
	}

	d.click("KeyRead") // phím không nhận được: nói vì sao rồi chờ phím khác luôn
	d.tap("C", 'C')
	if !strings.Contains(trouble(), "Win") {
		t.Errorf("Ctrl+C: %q", trouble())
	}
	expect("Ctrl+C", "KeyRead", "", waiting)
	d.tap("CA", 'Z')
	if !strings.Contains(trouble(), "phím chụp") {
		t.Errorf("trùng phím: %q", trouble())
	}
	expect("trùng phím", "KeyRead", "", waiting)
	for _, vk := range []uint32{vkEscape, vkReturn, vkTab, 0x10, 0xA2, vkLWin, 0xE8, 0xAD} { // phím bổ trợ, phím giả của Snip, phím tắt tiếng
		if d.tap("", vk) {
			t.Errorf("phím %x phải đi tiếp như thường", vk)
		}
	}
	d.tap("", 0x2C)
	expect("phím nhận được", "KeyRead", "PrtSc", "PrtSc")
	if trouble() != "" {
		t.Errorf("nhận được rồi mà còn báo %q", trouble())
	}

	d.click("KeyRead") // app khác đang giữ phím này: vẫn nhận, chỉ nhắc
	d.tap("CA", 'X')
	expect("phím app khác đang giữ", "KeyRead", "Ctrl+Alt+X", "Ctrl+Alt+X")
	d.ui(func() {
		if d.s.trouble == "" || !d.s.calm {
			t.Errorf("phải nhắc nhẹ, đang là %q", d.s.trouble)
		}
	})

	n := told()
	d.click("KeyFilm")
	d.key(vkEscape)
	expect("Esc", "KeyFilm", "", "Win+Shift+R")
	d.click("KeyFilm")
	user("SendMessageW", d.s.hwnd, 0x06 /*ACTIVATE*/, 0, 0)
	expect("sang cửa sổ khác", "KeyFilm", "", "Win+Shift+R")
	d.click("KeyFilm")
	d.click("save")
	expect("bấm chỗ khác", "KeyFilm", "", "Win+Shift+R")
	if autosave() {
		t.Error("bấm chỗ khác thì chỗ đó vẫn phải ăn")
	}
	d.click("KeyFilm")
	user("PostMessageW", d.s.hwnd, wmLDown, 1, 5<<16|5)
	user("PostMessageW", d.s.hwnd, wmLUp, 0, 5<<16|5)
	expect("bấm vào chỗ trống", "KeyFilm", "", "Win+Shift+R")
	d.click("KeyFilm")
	d.ui(func() { user("SetFocus", d.s.edit) }) // bấm thẳng vào ô gõ thì cửa sổ cha không thấy chuột
	expect("sang ô tên file", "KeyFilm", "", "Win+Shift+R")
	if told() != n {
		t.Error("không đổi phím thì đừng báo app chính")
	}
	d.click("KeyFilm")
	d.click("KeyFilm:off")
	expect("nút Tắt", "KeyFilm", "off", "Tắt")
	d.click("KeyFilm:default")
	expect("về mặc định", "KeyFilm", "", "Win+Shift+R")
	if d.s.focus != "KeyFilm" {
		t.Errorf("nút vừa bấm biến mất thì phải đứng lại ở ô phím, đang ở %q", d.s.focus)
	}
	d.click("KeyFilm")
	d.key(vkBack)
	expect("phím lùi cũng là tắt", "KeyFilm", "off", "Tắt")
	d.click("KeyFilm")
	d.tap("WS", 'R')
	expect("bấm đúng phím mặc định thì không ghim", "KeyFilm", "", "Win+Shift+R")
	if slices.Contains(d.ids(), "KeyFilm:default") {
		t.Error("đã về mặc định mà còn nút Mặc định")
	}

	d.click("KeyFilm") // lấy phím mặc định của việc khác khi việc đó đã đổi đi, rồi việc kia đòi về mặc định
	d.tap("WS", 'S')
	expect("lấy phím bỏ trống", "KeyFilm", "Win+Shift+S", "Win+Shift+S")
	d.click("KeyShoot:default")
	expect("mặc định đang có việc khác dùng", "KeyShoot", "Ctrl+Alt+Z", "Ctrl+Alt+Z")
	if !strings.Contains(trouble(), "phím quay") {
		t.Errorf("phải nói vướng phím nào: %q", trouble())
	}
}

func TestSettingsFolder(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	d := openDesk(t)
	good, block := t.TempDir(), filepath.Join(t.TempDir(), "là file")
	os.WriteFile(block, nil, 0o600)
	var give, offered string
	pickFolder = func(_ uintptr, from string) string { offered = from; return give }
	trouble := func() (s string) { d.ui(func() { s = d.s.trouble }); return }

	if slices.Contains(d.ids(), "folder:default") {
		t.Error("đang ở mặc định thì không cần nút về mặc định")
	}
	d.click("folder") // bấm Huỷ trong hộp chọn
	if offered != `C:\Ảnh\Screenshots` || value("Snip", "Folder") != "" {
		t.Errorf("mở từ %q, lưu %q", offered, value("Snip", "Folder"))
	}
	give = good
	d.click("folder")
	waitFor(t, "thư mục mới", func() bool { return value("Snip", "Folder") == good })
	if l, _ := readDir(good); len(l) != 0 || trouble() != "" {
		t.Errorf("thử ghi xong còn để lại %v, báo %q", l, trouble())
	}
	give = filepath.Join(block, "x") // không ghi được: giữ chỗ cũ và nói vì sao
	d.click("folder")
	waitFor(t, "lời báo", func() bool { return strings.Contains(trouble(), give) })
	if value("Snip", "Folder") != good {
		t.Error("thư mục không ghi được mà vẫn nhận")
	}
	give = good
	d.click("folder")
	waitFor(t, "lời báo biến mất", func() bool { return trouble() == "" })
	d.click("folder:default")
	if value("Snip", "Folder") != "" || slices.Contains(d.ids(), "folder:default") {
		t.Error("về mặc định không được")
	}
	saveDir = func() (string, error) { return good, nil }
	d.click("folder") // chọn đúng thư mục mặc định: coi như không chọn, để còn đi theo khi Windows dời thư mục đó
	time.Sleep(50 * time.Millisecond)
	if value("Snip", "Folder") != "" {
		t.Error("chọn đúng thư mục mặc định thì đừng ghim đường dẫn")
	}
}

func TestSettingsName(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	d := openDesk(t)
	text := func() (s string) { d.ui(func() { s = d.s.typed() }); return }
	if text() != defaultPattern {
		t.Errorf("ô mẫu tên lúc đầu là %q", text())
	}
	d.ui(func() { user("SetFocus", d.s.edit); user("SendMessageW", d.s.edit, 0xB1 /*SETSEL*/, 0, ^uintptr(0)) })
	d.key('Q')
	d.char("uầy ")      // chữ có dấu do bộ gõ gửi tới
	d.click("mark:năm") // chèn vào chỗ con trỏ đang đứng, rồi gõ tiếp được luôn
	d.char("-")
	d.click("mark:giờ")
	if got := strings.ToLower(text()); got != "quầy {năm}-{giờ}" {
		t.Errorf("gõ ra %q", got)
	}
	if value("Snip", "Name") != text() {
		t.Errorf("gõ tới đâu phải nhớ tới đó: %q", value("Snip", "Name"))
	}
	d.ui(func() {
		if got, want := d.s.sample(), fileName(d.s.typed(), time.Now())+".png"; got != want {
			t.Errorf("xem trước %q, muốn %q", got, want)
		}
	})
	d.ui(func() { user("SetWindowTextW", d.s.edit, uintptr(unsafe.Pointer(utf16("")))) })
	if value("Snip", "Name") != "" || pattern() != defaultPattern {
		t.Error("xoá trắng ô là về mẫu mặc định")
	}
	d.ui(func() { user("SetWindowTextW", d.s.edit, uintptr(unsafe.Pointer(utf16(defaultPattern)))) })
	if value("Snip", "Name") != "" {
		t.Error("gõ đúng mẫu mặc định thì không cần nhớ")
	}
}

func TestSettingsKeyboard(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	d := openDesk(t)
	setValue("Snip", "Folder", t.TempDir())
	d.ui(d.s.refresh)
	focus := func() (id string) { d.ui(func() { id = d.s.focus }); return }
	var seen []string
	for range 40 {
		d.key(vkTab)
		if id := focus(); len(seen) > 0 && id == seen[0] {
			break
		} else {
			seen = append(seen, id)
		}
	}
	want := []string{"theme:", "language:vi", "KeyShoot", "KeyRead", "KeyFilm", "save", "folder", "folder:default", "name", "mark:năm", "mark:tháng", "mark:ngày", "mark:giờ", "mark:phút", "mark:giây", "thumb:", "startup", "standard"}
	if !slices.Equal(seen, want) {
		t.Errorf("Tab đi qua %v\nmuốn %v", seen, want)
	}
	d.key(vkRight) // đang ở mục Giao diện
	if focus() != "theme:light" || value("Snip", "Theme") != "light" {
		t.Errorf("mũi tên phải: %q %q", focus(), value("Snip", "Theme"))
	}
	d.key(vkLeft)
	d.key(vkLeft)
	if focus() != "theme:" || value("Snip", "Theme") != "" {
		t.Error("mũi tên trái phải dừng ở lựa chọn đầu")
	}
	d.key(vkTab)
	d.key(vkTab)
	d.key(vkReturn)
	if d.box("KeyShoot") != "Bấm phím mới…" {
		t.Error("Enter phải bắt đầu chờ phím mới")
	}
	d.key(vkSpace)
	d.key(vkTab)
	if focus() != "KeyRead" || d.box("KeyShoot") != "Win+Shift+S" {
		t.Errorf("Tab trong lúc chờ phải thôi chờ rồi đi tiếp, đang ở %q", focus())
	}
	d.key(vkTab)
	d.key(vkTab)
	d.key(vkSpace)
	if autosave() {
		t.Error("phím cách phải tắt tự lưu")
	}
	d.key(vkReturn)
	if !autosave() {
		t.Error("Enter phải bật lại tự lưu")
	}
	var text string
	d.ui(func() { d.s.focus = "name"; user("SetFocus", d.s.edit) }) // trong ô gõ thì mũi tên, phím cách là của ô gõ
	d.key(vkSpace)
	d.ui(func() { text = d.s.typed() })
	if !strings.Contains(text, " ") || focus() != "name" {
		t.Errorf("phím cách trong ô gõ: %q, focus %q", text, focus())
	}
	d.key(vkTab)
	if focus() != "mark:năm" {
		t.Error("Tab phải ra khỏi ô gõ")
	}
	d.ui(func() { user("SetFocus", d.s.edit) })
	user("PostMessageW", d.s.edit, wmKeyDown, vkEscape, 1)
	select {
	case <-d.done:
	case <-time.After(5 * time.Second):
		t.Error("Esc trong ô gõ phải đóng trang cài đặt")
	}
}

// Ở mọi tỉ lệ màn hình: chữ nằm gọn trong nút, các nút không đè nhau và không tràn khỏi cửa sổ, ô gõ nằm đúng trong khung của nó.
func TestSettingsLayout(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	d := openDesk(t)
	setValue("Snip", "Folder", `D:\Một đường dẫn rất dài\và còn dài nữa\với nhiều thư mục con\để xem có tràn không`)
	setValue("Snip", "KeyRead", "Win+Ctrl+Alt+Shift+PageDown")
	setValue("Snip", "KeyFilm", "off")
	d.click("KeyShoot")
	d.ui(func() { d.s.trouble, d.s.cure, d.s.spot = strings.Repeat("Lỗi dài dòng. ", 12), "x", "Folder" })
	for i := range 10 {
		scale := [...]float64{1, 1.25, 1.5, 2, 3}[i/2]
		setValue("Snip", "Language", [...]string{"vi", "en"}[i%2])
		d.ui(func() {
			s := d.s
			s.scale = scale
			s.refresh()
			s.compose()
			for _, l := range s.labels {
				if need := s.back.line(image.Rect(0, 0, 9999, 99), l.text, l.px, 0, measureLine).X; !l.wrap && l.how != linePath && need > l.box.Dx() {
					t.Errorf("%v: chữ %q rộng %d, chỗ rộng %d", scale, l.text, need, l.box.Dx())
				}
			}
			for i, c := range s.controls {
				if !c.box.In(s.back.Bounds().Inset(s.px(8))) {
					t.Errorf("%v: %s %v tràn khỏi cửa sổ %v", scale, c.id, c.box, s.back.Bounds())
				}
				if need := s.back.line(image.Rect(0, 0, 9999, 99), c.text, s.px(14), 0, measureLine).X; c.kind != field && need > c.box.Dx() {
					t.Errorf("%v: chữ %q rộng %d, nút rộng %d", scale, c.text, need, c.box.Dx())
				}
				for _, o := range s.controls[:i] {
					if c.box.Overlaps(o.box) {
						t.Errorf("%v: %s đè lên %s", scale, c.id, o.id)
					}
				}
			}
			var at rect
			user("GetWindowRect", s.edit, uintptr(unsafe.Pointer(&at)))
			user("MapWindowPoints", 0, s.hwnd, uintptr(unsafe.Pointer(&at)), 2)
			if box := s.controls[s.find("name")].box; !at.image().In(box) || at.image().Dy() < s.px(16) {
				t.Errorf("%v: ô gõ %v lệch khỏi khung %v", scale, at.image(), box)
			}
			if user("GetWindowLongPtrW", s.hwnd, ^uintptr(15) /*STYLE*/)&0x2000000 == 0 {
				t.Error("thiếu CLIPCHILDREN thì mỗi lần vẽ lại sẽ đè lên ô gõ")
			}
		})
	}
}

// Trang không cuộn được, nên màn hình thấp mà phóng to thì cả trang phải thu nhỏ lại, kẻo mấy dòng cuối rơi ra ngoài.
func TestSettingsFits(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	d := openDesk(t)
	for _, dpi := range []uintptr{96, 168, 288} {
		user("SendMessageW", d.s.hwnd, wmDPIChanged, dpi|dpi<<16, uintptr(unsafe.Pointer(toRect(image.Rect(0, 0, 100, 100)))))
		d.ui(func() {
			d.s.say("KeyRead", "Một lời báo hiện ra sau khi trang đã thu nhỏ cho vừa.", "", false)
			room := monitorAt(image.Pt(0, 0)).work.Dy()
			if tall := windowRect(d.s.hwnd).image().Dy(); tall > room {
				t.Errorf("%d dpi: cửa sổ cao %d, màn hình chỉ có %d", dpi, tall, room)
			}
			if d.s.scale > float64(dpi)/96 || dpi == 96 && room > 700 && d.s.scale != 1 {
				t.Errorf("%d dpi mà tỉ lệ là %v", dpi, d.s.scale)
			}
			d.s.say("", "", "", false)
		})
	}
}

// Trang cài đặt là tiến trình riêng: bấm mở lần nữa thì chỉ đưa trang đang mở lên, và ở đó bộ gõ của Windows vẫn bật để gõ được tiếng
// Việt, dù app chính tắt nó đi cho khỏi khựng.
func TestSettingsProcess(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	isolate(t)
	ime := func(h uintptr) bool { return call(imm32, "ImmGetDefaultIMEWnd", h) != 0 } // chỉ hỏi được trong cùng tiến trình
	if os.Getenv("SNIP_TEST_ROLE") == "settings" {
		os.Args = []string{os.Args[0], settingsFlag}
		go func() {
			waitFor(t, "ô gõ", func() bool { return shown(classSettings) })
			edit := user("FindWindowExW", find(classSettings), 0, uintptr(unsafe.Pointer(utf16("EDIT"))), 0)
			setValue("Snip", "TestIME", map[bool]string{true: "bật", false: "tắt"}[ime(edit)])
		}()
		main()
		return
	}
	first := role(t, "settings")
	if err := first.Start(); err != nil {
		t.Fatal(err)
	}
	defer first.Process.Kill()
	waitFor(t, "trang cài đặt", func() bool { return shown(classSettings) && value("Snip", "TestIME") != "" })
	if got := value("Snip", "TestIME"); got != "bật" {
		t.Errorf("bộ gõ trong trang cài đặt đang %s", got)
	}
	if out, err := role(t, "settings").CombinedOutput(); err != nil {
		t.Fatalf("mở lần hai: %v\n%s", err, out)
	}
	h := find(classSettings)
	front = func() uintptr { return h } // desktop ẩn không có cửa sổ nào ở trước
	for _, vk := range []uintptr{vkTab, vkTab, vkTab, vkReturn} {
		user("PostMessageW", h, wmKeyDown, vk, 1)
	}
	waitFor(t, "app chính biết trang ở tiến trình khác đang chờ phím mới", listening)
	user("PostMessageW", h, wmKeyDown, vkEscape, 1)
	waitFor(t, "Esc thì thôi chờ chứ chưa đóng trang", func() bool { return !listening() && shown(classSettings) })
	if other := user("FindWindowExW", 0, h, uintptr(unsafe.Pointer(utf16(classSettings))), 0); h == 0 || other != 0 {
		t.Errorf("mở hai lần ra cửa sổ %x và %x", h, other)
	}
	if a := newApp(); ime(a.hwnd) {
		t.Error("app chính phải tắt bộ gõ")
	}
	user("PostMessageW", h, wmClose, 0, 0)
	if err := first.Wait(); err != nil {
		t.Error("đóng trang cài đặt:", err)
	}
}

// stockDialog bắt tiến trình này dùng hộp chọn file gốc của Windows. Trên máy đang dùng có thể có app thay hộp đó bằng của nó: test mà gọi
// trúng thì vừa treo, vừa bật app của người ta lên.
func stockDialog(t *testing.T) {
	windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	id := com.ID("{DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7}")
	var factory uintptr
	var cookie uint32
	call(windows.NewLazySystemDLL("comdlg32.dll"), "DllGetClassObject", uintptr(unsafe.Pointer(id)),
		uintptr(unsafe.Pointer(com.ID("{00000001-0000-0000-C000-000000000046}"))), uintptr(unsafe.Pointer(&factory)))
	if factory == 0 || call(ole32, "CoRegisterClassObject", uintptr(unsafe.Pointer(id)), factory, 1, 1, uintptr(unsafe.Pointer(&cookie))) != 0 {
		t.Fatal("không lấy được hộp chọn gốc của Windows")
	}
}

// Hộp chọn thư mục thật của Windows, trên desktop ẩn: bấm Chọn thì ra đúng thư mục, bấm Huỷ thì không ra gì.
func TestPickFolder(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	runtime.LockOSThread() // hộp chọn được tìm theo số hiệu của luồng này
	stockDialog(t)
	dir, _ := filepath.EvalSymlinks(t.TempDir()) // tên đầy đủ: thư mục tạm có khi được ghi kiểu ngắn, RUNNER~1
	me := windows.GetCurrentThreadId()
	for button, want := range map[uintptr]string{1 /*OK*/ : dir, 2 /*CANCEL*/ : ""} {
		var box uintptr
		seek := syscall.NewCallback(func(h, _ uintptr) uintptr {
			var name [16]uint16
			user("GetClassNameW", h, uintptr(unsafe.Pointer(&name)), uintptr(len(name)))
			if windows.UTF16ToString(name[:]) == "#32770" && user("IsWindowVisible", h) != 0 {
				box = h
			}
			return 1
		})
		closed := make(chan struct{})
		go func() { // hộp nhận lệnh trước khi sẵn sàng thì bỏ qua, nên bấm lại tới khi nó đóng
			for {
				select {
				case <-closed:
					return
				case <-time.After(100 * time.Millisecond):
				}
				if user("EnumThreadWindows", uintptr(me), seek, 0); box != 0 {
					user("PostMessageW", box, wmCommand, button, 0)
				}
			}
		}()
		got := pickFolder(0, dir)
		close(closed)
		if !strings.EqualFold(got, want) {
			t.Errorf("nút %d: ra %q, muốn %q", button, got, want)
		}
	}
}
