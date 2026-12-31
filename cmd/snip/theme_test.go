package main

import (
	"image"
	"math"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/draw"
)

// contrast là độ tương phản theo WCAG, từ 1 tới 21. Chữ thường cần từ 4,5; biểu tượng và viền cần từ 3.
func contrast(a, b uint32) float64 {
	bright := func(c uint32) (sum float64) {
		for i, k := range [...]float64{0.0722, 0.7152, 0.2126} {
			v := float64(c>>(8*i)&255) / 255
			if v <= 0.04045 {
				v /= 12.92
			} else {
				v = math.Pow((v+0.055)/1.055, 2.4)
			}
			sum += k * v
		}
		return
	}
	x, y := bright(a), bright(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

// mix là màu c phủ lên nền với độ đục k.
func mix(paper, c uint32, k float64) (out uint32) {
	for s := 0; s < 24; s += 8 {
		p, q := float64(paper>>s&255), float64(c>>s&255)
		out |= uint32(p+(q-p)*k+0.5) << s
	}
	return
}

func TestThemesAreReadable(t *testing.T) {
	for name, s := range map[string]*theme{"sáng": &lightTheme, "tối": &darkTheme} {
		for _, c := range []struct {
			what    string
			ink, on uint32
			atLeast float64
		}{
			{"chữ đọc được", s.text, s.ground, 7}, {"lời của app", s.dim, s.ground, 4.5}, {"link", s.accent, s.ground, 4.5},
			{"nút", s.icon, s.bar, 4.5}, {"nút đang chọn", s.accent, s.bar, 4.5}, {"dấu trên nút xong", s.bar, s.accent, 4.5},
			{"vòng quanh màu đang chọn", s.ring, s.bar, 3},
			{"tên mục cài đặt", s.text, s.bar, 7}, {"lời phụ trong cài đặt", s.dim, s.bar, 4.5}, {"nút trong cài đặt", s.icon, s.ground, 4.5},
			{"lựa chọn đang bật", s.accent, mix(s.bar, s.accent, 0.12), 4.5}, {"lời báo lỗi", s.warn, s.bar, 4.5},
		} {
			if got := contrast(c.ink, c.on); got < c.atLeast {
				t.Errorf("giao diện %s, %s: tương phản %.1f, cần từ %.1f", name, c.what, got, c.atLeast)
			}
		}
		if paper := contrast(s.ground, 0xFFFFFF) < 1.6; paper == s.dark {
			t.Errorf("giao diện %s có nền %06x", name, s.ground)
		}
	}
	if contrast(lightTheme.edge, 0xFFFFFF) < 1.3 || contrast(darkTheme.edge, 0x1F1F1F) < 1.3 { // nằm trên trang cùng màu vẫn phải thấy mép
		t.Error("viền khung nhỏ quá nhạt")
	}
}

// Mặc định theo Windows; chọn trong menu thì lựa chọn đó thắng; đổi giữa chừng thì cửa sổ đang mở đổi theo.
func TestThemeFollowsChoice(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	isolate(t)
	night := false
	windowsDark = func() bool { return night }
	is := func(what string, want *theme) {
		t.Helper()
		if look() != want {
			t.Errorf("%s: sai giao diện", what)
		}
	}
	is("Windows sáng", &lightTheme)
	night = true
	is("Windows tối", &darkTheme)
	setValue("Snip", "Theme", "light")
	is("chọn sáng dù Windows tối", &lightTheme)
	setValue("Snip", "Theme", "linh tinh")
	is("giá trị lạ thì coi như chưa chọn", &darkTheme)
	setValue("Snip", "Theme", "")
	night = false

	b := newBench(t)
	opaque := func(c uint32) uint32 { return 0xFF000000 | c }
	b.ui(func() {
		b.a.preview.tell(notice{icon: draw.IconText, said: "Chữ vừa đọc"}, monitorAt(image.Pt(5, 5)), 0)
		m := b.a.preview.back
		if got := m.Pix[m.W*4+m.W/2]; got != opaque(lightTheme.ground) {
			t.Errorf("nền khung chữ là %08x", got)
		}
		dark := 0
		for _, p := range m.Pix {
			if contrast(p, lightTheme.ground) > 4.5 {
				dark++
			}
		}
		if dark < 30 {
			t.Errorf("chữ không hiện rõ trên nền sáng: %d điểm", dark)
		}
	})
	e := b.edit(image.Rect(10, 10, 700, 400))
	paint := func() (bar, ground uint32) {
		b.ui(func() {
			e.compose(e.back.Bounds())
			bar, ground = e.back.Pix[e.back.W*2+e.back.W/2], e.back.Pix[e.back.W*(e.px(barHeight)+4)+4]
		})
		return
	}
	if bar, ground := paint(); bar != opaque(lightTheme.bar) || ground != opaque(lightTheme.ground) {
		t.Errorf("cửa sổ vẽ sáng: thanh %08x, nền %08x", bar, ground)
	}
	night = true // Windows đổi sang tối trong lúc cửa sổ vẽ đang mở
	user("SendMessageW", b.a.hwnd, wmSetting, 0, uintptr(unsafe.Pointer(utf16("ImmersiveColorSet"))))
	if bar, ground := paint(); bar != opaque(darkTheme.bar) || ground != opaque(darkTheme.ground) {
		t.Errorf("Windows đổi sang tối mà cửa sổ vẽ còn thanh %08x, nền %08x", bar, ground)
	}
	setValue("Snip", "Theme", "light") // rồi chọn Sáng trong trang cài đặt: tiến trình đó ghi registry rồi nhắn sang
	user("PostMessageW", b.a.hwnd, wmChanged, 0, 0)
	if bar, _ := paint(); bar != opaque(lightTheme.bar) {
		t.Errorf("chọn Sáng mà cửa sổ vẽ còn thanh %08x", bar)
	}
}

// Máy dùng bảng mã UTF-8 từng bị bẻ dòng giữa chữ: "dán" thành "dá" rồi "n".
func TestWriteKeepsWords(t *testing.T) {
	c, err := newCanvas(8, 8)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	wide := func(s string) int { return c.write(image.Rect(0, 0, 9999, 0), s, 13, 0, true).X }
	for _, s := range []string{"chép, dán.", "xem Quầy", "gõ chữ"} {
		first, _, _ := strings.Cut(s, " ")
		if got := c.write(image.Rect(0, 0, wide(s)-2, 0), s, 13, 0, true); got.X > wide(first)+8 { // chừa chỗ cho dấu cách cuối dòng
			t.Errorf("%q: dòng đầu rộng %d, chỉ được chứa %q rộng %d", s, got.X, first, wide(first))
		}
	}
}

func TestTrayMenu(t *testing.T) {
	ownHive(t)
	setValue("Snip", "KeyShoot", "PrtSc")
	setValue("Snip", "KeyFilm", "off")
	m := new(app).newMenu()
	defer user("DestroyMenu", m)
	for id, want := range map[uintptr]string{snap: "Chụp\tPrtSc", words: "Đọc chữ, mã QR\tWin+Shift+X", filming: "Quay màn hình", folder: "Mở thư mục ảnh", configure: "Cài đặt…", quit: "Thoát"} {
		var b [64]uint16
		user("GetMenuStringW", m, id, uintptr(unsafe.Pointer(&b)), uintptr(len(b)), 0)
		if got := windows.UTF16ToString(b[:]); strings.TrimSpace(got) != want {
			t.Errorf("mục %d là %q, muốn %q", id, got, want)
		}
	}
	if n := user("GetMenuItemCount", m); n != 8 {
		t.Errorf("menu có %d dòng, muốn 8", n)
	}
}
