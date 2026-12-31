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
			if msg == wmDress {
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
	want := []string{"theme:", "save", "folder", "folder:default", "name", "mark:năm", "mark:tháng", "mark:ngày", "mark:giờ", "mark:phút", "mark:giây", "thumb:", "startup", "standard"}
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
	d.ui(func() { d.s.trouble, d.s.cure = strings.Repeat("Lỗi dài dòng. ", 12), "x" })
	for _, scale := range []float64{1, 1.25, 1.5, 2, 3} {
		r := toRect(image.Rect(0, 0, 100, 100))
		user("SendMessageW", d.s.hwnd, wmDPIChanged, uintptr(96*scale)|uintptr(96*scale)<<16, uintptr(unsafe.Pointer(r)))
		d.ui(func() {
			s := d.s
			s.compose()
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
