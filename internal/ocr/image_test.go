package ocr

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"

	mine "snip/internal/draw"
)

// qr vẽ một mã QR vuông cạnh size.
func qr(t *testing.T, text string, size int, inverted bool) *image.Gray {
	t.Helper()
	m, err := qrcode.NewQRCodeWriter().Encode(text, gozxing.BarcodeFormat_QR_CODE, size, size,
		map[gozxing.EncodeHintType]any{gozxing.EncodeHintType_CHARACTER_SET: "UTF-8"})
	if err != nil {
		t.Fatal(err)
	}
	g := image.NewGray(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			if m.Get(x, y) == inverted {
				g.Pix[y*g.Stride+x] = 255
			}
		}
	}
	return g
}

func paper(w, h int, on ...*image.Gray) *image.Gray {
	g := image.NewGray(image.Rect(0, 0, w, h))
	for i := range g.Pix {
		g.Pix[i] = 255
	}
	x := 20
	for _, m := range on {
		draw.Draw(g, image.Rect(x, 20, x+m.Rect.Dx(), 20+m.Rect.Dy()), m, image.Point{}, draw.Src)
		x += m.Rect.Dx() + 30
	}
	return g
}

func TestReadQR(t *testing.T) {
	link, wifi := "https://example.com/thuc-don?ban=12", "WIFI:T:WPA;S:Quán Cà Phê;P:mat-khau-gia;;"
	for _, c := range []struct {
		name string
		g    *image.Gray
		want string
	}{
		{"một mã", paper(240, 240, qr(t, link, 180, false)), link},
		{"có dấu tiếng Việt", paper(240, 240, qr(t, wifi, 180, false)), wifi},
		{"nền tối, ô sáng", paper(240, 240, qr(t, link, 180, true)), link},
		{"nhỏ, mỗi ô 2 điểm ảnh", paper(120, 120, qr(t, link, 66, false)), link},
		{"hai mã, trái trước phải sau", paper(480, 240, qr(t, link, 180, false), qr(t, wifi, 180, false)), link + "\n" + wifi},
		{"một mã sáng, một mã tối", paper(480, 240, qr(t, link, 180, true), qr(t, wifi, 180, false)), link + "\n" + wifi},
		{"không có mã", paper(300, 100), ""},
		{"vùng rất nhỏ", paper(7, 7), ""},
	} {
		if got := QR(c.g, c.g.Rect); got != c.want {
			t.Errorf("%s: %q, muốn %q", c.name, got, c.want)
		}
	}
}

func TestTidy(t *testing.T) {
	for in, want := range map[string]string{
		"\n\n Xin chào  \nbạn\n\n\n\nHẹn gặp lại\n|\n\n": "Xin chào\nbạn\n\nHẹn gặp lại",
		"if (x) {\n    chay();\n}\n":                     "if (x) {\n    chay();\n}",
		"    tab\n      sau":                             "tab\n  sau", // lề chung là do vùng chọn, bỏ; lề riêng của từng dòng thì giữ
		"|  \n_\n":                                       "",
		"":                                               "",
	} {
		if got := tidy(in); got != want {
			t.Errorf("tidy(%q) = %q, muốn %q", in, got, want)
		}
	}
}

// Ảnh đưa cho bộ đọc luôn là chữ sẫm trên nền sáng và đã phóng to.
func TestPrepare(t *testing.T) {
	dark := image.NewGray(image.Rect(0, 0, 60, 20)) // nền 30, chữ 200
	for i := range dark.Pix {
		dark.Pix[i] = 30
	}
	for x := 20; x < 40; x++ {
		dark.Pix[10*dark.Stride+x] = 200
	}
	for _, c := range []struct {
		scale float64
		w     int
	}{{1, 180}, {1.5, 120}, {3, 60}} {
		g := prepare(dark, c.scale)
		if g.Rect.Dx() != c.w {
			t.Errorf("màn hình %v: rộng %d, muốn %d", c.scale, g.Rect.Dx(), c.w)
		}
		if bg, ink := g.GrayAt(2, 2).Y, g.GrayAt(g.Rect.Dx()/2, g.Rect.Dy()*21/40).Y; bg < 230 || ink > 60 {
			t.Errorf("màn hình %v: nền %d, chữ %d; phải là chữ sẫm nền sáng", c.scale, bg, ink)
		}
	}
	big := prepare(image.NewGray(image.Rect(0, 0, 1900, 1000)), 1)
	if n := big.Rect.Dx() * big.Rect.Dy(); n > 8_000_000 {
		t.Errorf("cả màn hình mà vẫn phóng tới %d điểm ảnh: đọc rất lâu mà không rõ hơn", n)
	}
}

// Độ xám phải tính từ đúng kênh màu, và phần ngoài vùng không lọt vào.
func TestGray(t *testing.T) {
	m := mine.New(4, 1)
	copy(m.Pix, []uint32{0xFFFF0000, 0xFF00FF00, 0xFF0000FF, 0xFFFFFFFF})
	g := Gray(m)
	for x, want := range []uint8{76, 150, 29, 255} {
		if got := g.At(x, 0).(color.Gray).Y; got != want {
			t.Errorf("điểm %d: %d, muốn %d", x, got, want)
		}
	}
}

func TestZoomKeepsFlatAreasFlat(t *testing.T) {
	g := image.NewGray(image.Rect(0, 0, 9, 7))
	for i := range g.Pix {
		g.Pix[i] = 200
	}
	z := Zoom(g, 2.5)
	if z.Rect.Dx() != 22 || z.Rect.Dy() != 17 {
		t.Fatalf("cỡ %v", z.Rect)
	}
	for i, v := range z.Pix {
		if v != 200 {
			t.Fatalf("điểm %d = %d", i, v)
		}
	}
}

// printed dựng một mã QR như trên web: vẽ to rồi thu còn px điểm ảnh mỗi ô, cỡ lẻ cũng được. Trả ảnh nằm sát mép mã, không chừa lề.
func printed(t *testing.T, text string, px float64, inverted bool) *mine.Image {
	t.Helper()
	m, err := qrcode.NewQRCodeWriter().Encode(text, gozxing.BarcodeFormat_QR_CODE, 0, 0, map[gozxing.EncodeHintType]any{gozxing.EncodeHintType_MARGIN: 0})
	if err != nil {
		t.Fatal(err)
	}
	const big = 12
	n := m.GetWidth()
	ink, paper := uint32(0x1B2A41), uint32(0xF7F7F2) // mã trên web ít khi đen trắng tuyệt đối
	if inverted {
		ink, paper = 0xE8E8E8, 0x1E1F22
	}
	l := mine.New(n*big, n*big)
	l.Fill(l.Bounds(), 0, paper, 1, l.Bounds())
	for y := range n {
		for x := range n {
			if m.Get(x, y) {
				l.Fill(image.Rect(x*big, y*big, (x+1)*big, (y+1)*big), 0, ink, 1, l.Bounds())
			}
		}
	}
	side := int(float64(n) * px)
	s := mine.New(side, side)
	s.Scale(s.Bounds(), l, l.Bounds(), s.Bounds())
	return s
}

// Ngoài đời người ta kéo sát quanh mã, và mã trên web hay bị thu nhỏ theo tỉ lệ lẻ.
func TestQRTightAndSmall(t *testing.T) {
	for _, text := range []string{"https://example.com/thuc-don?ban=12", "00020101021238570010A000000727012700069704220113VQRQABCDE12340208QRIBFTTA53037045802VN62150811Thanh toan6304ABCD"} {
		for _, inverted := range []bool{false, true} {
			for _, px := range []float64{1.6, 1.9, 2.4, 3, 4.7, 8, 15} {
				g := Gray(printed(t, text, px, inverted))
				if got := QR(g, g.Rect); got != text {
					t.Errorf("%d ký tự, mỗi ô %.1f điểm, nền tối %v: đọc ra %q", len(text), px, inverted, got)
				}
			}
		}
	}
}

// Vùng chọn lẹm vào mã vẫn đọc được, vì được nhìn ra ngoài vùng một chút; nhưng mã nằm cạnh vùng chọn thì không phải thứ người
// dùng muốn.
func TestQRLooksAroundSelection(t *testing.T) {
	screen := mine.New(500, 260)
	screen.Fill(screen.Bounds(), 0, 0xFFFFFF, 1, screen.Bounds())
	put := func(text string, at image.Point) image.Rectangle {
		c := printed(t, text, 5, false)
		r := image.Rectangle{Min: at, Max: at.Add(c.Bounds().Size())}
		screen.Scale(r, c, c.Bounds(), screen.Bounds())
		return r
	}
	left, right := put("ma-ben-trai", image.Pt(40, 60)), put("ma-ben-phai", image.Pt(280, 60))
	g := Gray(screen)
	for name, c := range map[string]struct {
		pick image.Rectangle
		want string
	}{
		"lẹm hai ô mỗi cạnh":      {left.Inset(10), "ma-ben-trai"},
		"chỉ chọn mã bên phải":    {right.Inset(4), "ma-ben-phai"},
		"chọn chữ ở giữa hai mã":  {image.Rect(left.Max.X+5, 60, right.Min.X-5, 160), ""},
		"chọn cả hai, trái trước": {image.Rect(20, 40, 480, 200), "ma-ben-trai\nma-ben-phai"},
	} {
		if got := QR(g, c.pick); got != c.want {
			t.Errorf("%s: %q, muốn %q", name, got, c.want)
		}
	}
}
