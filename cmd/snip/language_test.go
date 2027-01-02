package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestLanguage(t *testing.T) {
	ownHive(t)
	defer func(old func() bool) { windowsVietnamese = old }(windowsVietnamese)
	for _, c := range []struct {
		windows      bool
		chosen, want string
	}{{true, "", "vi"}, {false, "", "en"}, {true, "en", "en"}, {false, "vi", "vi"}, {false, "fr", "en"}} {
		windowsVietnamese = func() bool { return c.windows }
		setValue("Snip", "Language", c.chosen)
		if got := language(); got != c.want {
			t.Errorf("Windows tiếng Việt %v, chọn %q: ra %q", c.windows, c.chosen, got)
		}
	}
	setValue("Snip", "Language", "en")
	at := time.Date(2026, 12, 31, 9, 4, 5, 0, time.Local)
	for _, p := range []string{"", defaultPattern, defaultPatternEN} { // mẫu viết bằng tiếng nào cũng phải ra cùng một tên
		for _, l := range []string{"vi", "en"} {
			setValue("Snip", "Language", l)
			if got := fileName(p, at); got != "Screenshot 2026-12-31 090405" {
				t.Errorf("%s, mẫu %q ra %q", l, p, got)
			}
		}
	}
	if got := tips(); got != "Win+Shift+S: capture, Win+Shift+X: read text, Win+Shift+R: record" {
		t.Errorf("lời nhắc phím: %q", got)
	}
	if got := megabytes(3 << 19); got != "1.5 MB" {
		t.Errorf("số lẻ trong tiếng Anh: %q", got)
	}
	if err := errSlow.Error(); err != "The folder isn't responding." {
		t.Errorf("lỗi: %q", err)
	}
}

// Chọn ngôn ngữ thì trang đang mở đổi ngay; mẫu tên người dùng tự đặt thì không đụng tới.
func TestSettingsLanguage(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	d := openDesk(t)
	title := func() string {
		var b [99]uint16
		user("GetWindowTextW", d.s.hwnd, uintptr(unsafe.Pointer(&b)), uintptr(len(b)))
		return windows.UTF16ToString(b[:])
	}
	typed := func() (s string) { d.ui(func() { s = d.s.typed() }); return }
	label := func(want string) (ok bool) {
		d.ui(func() {
			for _, l := range d.s.labels {
				ok = ok || l.text == want
			}
		})
		return
	}
	if !d.on("language:vi") || !label("Giao diện") {
		t.Error("lúc đầu phải là tiếng Việt")
	}
	d.click("language:en")
	if !d.on("language:en") || d.on("language:vi") || title() != "Snip settings" || !label("Capture shortcut") || typed() != defaultPatternEN || value("Snip", "Name") != "" {
		t.Errorf("sang tiếng Anh: tên cửa sổ %q, mẫu %q, nhớ %q", title(), typed(), value("Snip", "Name"))
	}
	if dir := os.Getenv("SNIP_SHOTS"); dir != "" {
		for _, look := range []string{"light", "dark"} {
			d.click("theme:" + look)
			d.ui(func() {
				d.s.compose()
				m := image.NewRGBA(d.s.back.Bounds())
				for i, p := range d.s.back.Pix {
					m.Pix[4*i], m.Pix[4*i+1], m.Pix[4*i+2], m.Pix[4*i+3] = byte(p>>16), byte(p>>8), byte(p), 255
				}
				f, _ := os.Create(filepath.Join(dir, "settings-en-"+look+".png"))
				png.Encode(f, m)
				f.Close()
			})
		}
	}
	d.ui(func() { user("SetWindowTextW", d.s.edit, uintptr(unsafe.Pointer(utf16("Ảnh {year}")))) })
	d.click("language:vi")
	if title() != "Cài đặt Snip" || typed() != "Ảnh {year}" || value("Snip", "Name") != "Ảnh {year}" {
		t.Errorf("về tiếng Việt: tên cửa sổ %q, mẫu tự đặt thành %q", title(), typed())
	}
}
