package main

import (
	"errors"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
)

// Win+Shift+T: kéo chọn xong thì chữ vào clipboard; không có ảnh nào được chép hay lưu.
func TestReadMode(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	type ask struct {
		size  image.Point
		scale float64
	}
	asked, warmed, answer := make(chan ask, 9), make(chan string, 9), make(chan string, 9)
	b.ui(func() {
		b.a.warm = func() { warmed <- "nạp" }
		b.a.text = func(g *image.Gray, scale float64) (string, error) {
			asked <- ask{g.Rect.Size(), scale}
			if s := <-answer; s != "hỏng" {
				return s, nil
			}
			return "", errors.New("máy chưa có WebView2 Runtime")
		}
	})
	said := func() (s string) { b.ui(func() { s = b.a.preview.said }); return }

	h := b.press(read)
	next(t, warmed) // nạp ngay từ lúc bấm phím, không đợi chọn xong
	b.drag(h, image.Pt(100, 100), image.Pt(299, 149))
	waitFor(t, "khung chờ", func() bool { return shown(classPreview) && said() != "" })
	if got := <-asked; got.size != image.Pt(200, 50) || got.scale != monitorAt(image.Pt(100, 100)).scale {
		t.Errorf("đưa cho bộ đọc %+v", got)
	}
	answer <- "Khách hàng phản ánh\nứng dụng bị treo"
	waitFor(t, "chữ trong clipboard", func() bool { return len(b.texts()) == 1 })
	if got := b.texts()[0]; got != "Khách hàng phản ánh\nứng dụng bị treo" {
		t.Errorf("clipboard %q", got)
	}
	waitFor(t, "khung kết quả", func() bool { return strings.Contains(said(), "ứng dụng bị treo") })
	if b.clips() != 0 || len(b.files()) != 0 {
		t.Errorf("đọc chữ mà lại sinh ra ảnh: %d clipboard, %d file", b.clips(), len(b.files()))
	}

	// Không thấy chữ, hay bộ đọc hỏng: giữ nguyên clipboard và nói ra.
	for reply, want := range map[string]string{"": "Không thấy chữ", "hỏng": "WebView2"} {
		b.drag(b.press(read), image.Pt(100, 100), image.Pt(299, 149))
		<-asked
		answer <- reply
		waitFor(t, "lời báo "+want, func() bool { return strings.Contains(said(), want) })
	}
	if len(b.texts()) != 1 {
		t.Errorf("clipboard bị ghi đè: %q", b.texts())
	}

	// Đang đọc thì người dùng chụp cái khác: kết quả trễ không được giành clipboard.
	b.drag(b.press(read), image.Pt(100, 100), image.Pt(299, 149))
	<-asked
	b.drag(b.press(shoot), image.Pt(10, 10), image.Pt(99, 99))
	waitFor(t, "ảnh mới", func() bool { return b.clips() == 1 && shown(classPreview) })
	answer <- "chữ tới trễ"
	time.Sleep(150 * time.Millisecond)
	if len(b.texts()) != 1 || said() != "" {
		t.Errorf("kết quả trễ chen vào: clipboard %q, khung %q", b.texts(), said())
	}

	// Ảnh vừa chụp: nửa phải của ảnh thu nhỏ là đọc chữ, nửa trái là vẽ.
	r := windowRect(find(classPreview)).image()
	b.mouse(find(classPreview), wmLUp, 0, r.Max.X-10, r.Min.Y+20)
	if got := <-asked; got.size != image.Pt(90, 90) {
		t.Errorf("đọc ảnh cỡ %v", got.size)
	}
	answer <- "từ ảnh thu nhỏ"
	waitFor(t, "chữ từ ảnh thu nhỏ", func() bool { return len(b.texts()) == 2 })
	if find(classEditor) != 0 {
		t.Error("bấm nút đọc chữ mà mở cửa sổ vẽ")
	}
}

// Vùng có mã QR thì lấy nội dung mã, không cần tới bộ đọc chữ. Nội dung là link thì chỉ mở khi người dùng bấm vào.
func TestReadQRCode(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	content := "https://example.com/thuc-don?ban=12"
	grab = func(r image.Rectangle) (*canvas, error) {
		c, err := newCanvas(r.Dx(), r.Dy())
		if err != nil {
			return nil, err
		}
		c.Fill(c.Bounds(), 0, 0xF4F4F4, 1, c.Bounds())
		m, err := qrcode.NewQRCodeWriter().Encode(content, gozxing.BarcodeFormat_QR_CODE, 180, 180, nil)
		if err != nil {
			return nil, err
		}
		for y := range 180 {
			for x := range 180 {
				if m.Get(x, y) {
					c.Pix[(100+y)*c.W+100+x] = 0xFF101010
				}
			}
		}
		return c, nil
	}
	opened := make(chan string, 9)
	b.ui(func() {
		open = func(s string) { opened <- s }
		b.a.warm = func() {}
		b.a.text = func(*image.Gray, float64) (string, error) {
			t.Error("đã có mã QR mà vẫn đọc chữ")
			return "", nil
		}
	})
	scan := func(n, from, to int) { // hình mã nằm khoảng 127 tới 252
		t.Helper()
		all := desktop().Min
		b.drag(b.press(read), all.Add(image.Pt(from, from)), all.Add(image.Pt(to, to)))
		waitFor(t, "nội dung mã trong clipboard", func() bool { return len(b.texts()) == n && b.texts()[n-1] == content })
		waitFor(t, "khung kết quả", func() (ok bool) { b.ui(func() { ok = b.a.preview.said == content }); return })
	}
	scan(1, 90, 290)
	select {
	case s := <-opened:
		t.Fatalf("tự mở %q khi chưa ai bấm", s)
	case <-time.After(150 * time.Millisecond):
	}
	r := windowRect(find(classPreview)).image()
	b.mouse(find(classPreview), wmLUp, 0, r.Min.X+20, r.Min.Y+20)
	if got := next(t, opened); got != content {
		t.Errorf("mở %q", got)
	}

	content = "WIFI:T:WPA;S:Quan Ca Phe;P:mat-khau-gia;;" // không phải link web thì bấm chỉ là đóng khung
	scan(2, 135, 245)                                     // kéo lẹm vào mã
	b.mouse(find(classPreview), wmLUp, 0, r.Max.X-20, r.Min.Y+20)
	waitFor(t, "khung đóng", func() bool { return !shown(classPreview) })
	if len(opened) != 0 {
		t.Errorf("mở thứ không phải link web: %q", <-opened)
	}
}
