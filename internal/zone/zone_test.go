package zone

import (
	"image"
	"math/rand/v2"
	"testing"

	"snip/internal/draw"
)

// screen là giao diện giả để dò vùng trên đó.
type screen struct {
	*draw.Image
	rng *rand.Rand
}

func newScreen(w, h int, c uint32) screen {
	s := screen{draw.New(w, h), rand.New(rand.NewPCG(1, 2))}
	s.box(s.Bounds(), 0, c)
	return s
}

func (s screen) box(r image.Rectangle, radius float64, c uint32) { s.Fill(r, radius, c, 1, s.Bounds()) }

// card tô một thẻ có viền 1 điểm.
func (s screen) card(r image.Rectangle, radius float64, border, c uint32) {
	s.box(r, radius, border)
	s.box(r.Inset(1), radius-1, c)
}

// text rải các vạch ngắn giống chữ cỡ 14, mỗi dòng cách nhau 21 điểm.
func (s screen) text(r image.Rectangle, c uint32) {
	for y := r.Min.Y; y+10 <= r.Max.Y; y += 21 {
		for x := r.Min.X; x+3 < r.Max.X; x += 3 + s.rng.IntN(5) {
			top := s.rng.IntN(4)
			s.box(image.Rect(x, y+top, x+1+s.rng.IntN(2), y+10), 0, c)
		}
	}
}

func (s screen) photo(r image.Rectangle) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			s.Pix[y*s.W+x] = 0xFF000000 | s.rng.Uint32()&0x7F7F7F
		}
	}
}

// shadow: bóng đổ lan ra blur điểm, đậm nhất sát mép r.
func (s screen) shadow(r image.Rectangle, blur int, alpha float64) {
	for i := blur; i > 0; i-- {
		s.Fill(r.Inset(-i).Add(image.Pt(0, blur/4)), float64(i)+8, 0, alpha/float64(blur), s.Bounds())
	}
}

// at là các vùng chứa p, nhỏ trước lớn sau. Bỏ qua vùng quá nhỏ, như lớp phủ vẫn làm khi chưa lăn chuột.
func at(zones []image.Rectangle, p image.Point) (out []image.Rectangle) {
	for _, z := range zones {
		if p.In(z) && z.Dx() >= 200 && z.Dy() >= 80 {
			out = append(out, z)
		}
	}
	return
}

func close(a, b image.Rectangle, tol int) bool {
	d := func(v int) bool { return v <= tol && v >= -tol }
	return d(a.Min.X-b.Min.X) && d(a.Min.Y-b.Min.Y) && d(a.Max.X-b.Max.X) && d(a.Max.Y-b.Max.Y)
}

func TestFind(t *testing.T) {
	const white, page, line, ink = 0xFFFFFF, 0xF1F5F9, 0xE2E8F0, 0x334155
	type want struct {
		p     image.Point
		zones []image.Rectangle // các vùng phải có quanh p, nhỏ trước lớn sau; đứng đầu phải là vùng nhỏ nhất
	}
	r := image.Rect
	for name, c := range map[string]struct {
		draw func() screen
		want []want
		tol  int
	}{
		"thẻ có viền, bo góc, có chữ": {func() screen {
			s := newScreen(1000, 700, page)
			s.card(r(100, 80, 520, 300), 12, line, white)
			s.text(r(120, 100, 500, 280), ink)
			return s
		}, []want{{image.Pt(300, 200), []image.Rectangle{r(100, 80, 520, 300)}}}, 0},
		"thẻ không viền": {func() screen {
			s := newScreen(1000, 700, page)
			s.box(r(100, 80, 520, 300), 0, white)
			s.text(r(120, 100, 300, 130), ink)
			return s
		}, []want{{image.Pt(300, 200), []image.Rectangle{r(100, 80, 520, 300)}}}, 0},
		"bóng đổ không tính vào thẻ": {func() screen {
			s := newScreen(1000, 700, white)
			s.shadow(r(100, 80, 520, 300), 24, 0.25)
			s.box(r(100, 80, 520, 300), 8, white)
			s.text(r(120, 100, 500, 280), ink)
			return s
		}, []want{{image.Pt(110, 290), []image.Rectangle{r(100, 80, 520, 300)}}}, 1},
		"ảnh chụp trên nền phẳng": {func() screen {
			s := newScreen(1000, 700, white)
			s.photo(r(200, 150, 640, 420))
			s.text(r(200, 450, 640, 600), ink)
			return s
		}, []want{{image.Pt(400, 300), []image.Rectangle{r(200, 150, 640, 420)}}}, 0},
		"thẻ trong khung": {func() screen {
			s := newScreen(1000, 700, white)
			s.box(r(240, 0, 1000, 700), 0, page)
			s.card(r(300, 60, 600, 200), 8, line, white)
			s.card(r(640, 60, 940, 200), 8, line, white)
			s.text(r(20, 40, 200, 400), ink)
			return s
		}, []want{
			{image.Pt(400, 100), []image.Rectangle{r(300, 60, 600, 200), r(240, 0, 1000, 700)}},
			{image.Pt(800, 100), []image.Rectangle{r(640, 60, 940, 200), r(240, 0, 1000, 700)}},
			{image.Pt(230, 600), []image.Rectangle{r(0, 0, 240, 700)}},
		}, 0},
		"giao diện tối, lệch vài mức màu, thẻ đang mở liền với khung": {func() screen {
			const side, editor, edge = 0x181818, 0x1F1F1F, 0x2B2B2B // VS Code
			s := newScreen(1400, 900, side)
			s.box(r(300, 0, 1400, 640), 0, editor)
			s.box(r(300, 0, 1400, 35), 0, side) // dải tab
			s.box(r(300, 34, 1400, 35), 0, edge)
			s.box(r(300, 0, 460, 35), 0, editor) // tab đang mở
			s.box(r(299, 0, 300, 900), 0, edge)
			s.box(r(300, 640, 1400, 641), 0, edge)
			s.text(r(340, 60, 900, 600), 0xCCCCCC)
			s.text(r(320, 680, 900, 860), 0xCCCCCC)
			s.text(r(20, 60, 260, 600), 0xCCCCCC)
			return s
		}, []want{
			{image.Pt(1200, 400), []image.Rectangle{r(300, 35, 1400, 640)}},
			{image.Pt(1200, 800), []image.Rectangle{r(300, 641, 1400, 900)}},
			{image.Pt(280, 800), []image.Rectangle{r(0, 0, 299, 900)}},
		}, 1},
		"hộp thoại đè lên trang chữ": {func() screen {
			s := newScreen(1200, 800, 0x808080)
			s.text(r(40, 40, 1160, 780), 0x202020)
			s.shadow(r(350, 200, 850, 560), 30, 0.4)
			s.box(r(350, 200, 850, 560), 12, white)
			s.text(r(380, 230, 820, 400), ink)
			return s
		}, []want{{image.Pt(600, 500), []image.Rectangle{r(350, 200, 850, 560)}}}, 1},
		"khung có đầu và thân khác màu": {func() screen {
			s := newScreen(1000, 700, white)
			s.box(r(100, 100, 700, 500), 8, 0xD1D9E0)
			s.box(r(101, 101, 699, 499), 7, white)
			s.box(r(101, 108, 699, 150), 0, 0xF6F8FA)
			s.box(r(101, 150, 699, 151), 0, 0xD1D9E0)
			s.text(r(120, 170, 680, 480), ink)
			return s
		}, []want{{image.Pt(400, 125), []image.Rectangle{r(100, 100, 700, 500)}}}, 0},
		"khung cuộn dở, mép dưới nằm ngoài cửa sổ": {func() screen {
			s := newScreen(1000, 700, white)
			s.card(r(100, 400, 700, 900), 12, line, page)
			s.box(r(101, 560, 699, 561), 0, line)
			s.text(r(120, 420, 680, 690), ink)
			return s
		}, []want{{image.Pt(400, 680), []image.Rectangle{r(101, 561, 699, 700), r(100, 400, 700, 700)}}}, 0},
		"thẻ ghép từ thân và chân khác màu, không viền": {func() screen {
			s := newScreen(1000, 700, white)
			s.box(r(100, 100, 480, 220), 0, 0x0D6EFD)
			s.box(r(100, 220, 480, 252), 0, 0x0C63E4)
			s.text(r(120, 120, 300, 180), white)
			s.text(r(250, 230, 330, 245), white)
			return s
		}, []want{{image.Pt(200, 235), []image.Rectangle{r(100, 100, 480, 252)}}}, 0},
		"hộp thông báo đè ở góc không làm hụt khung bên dưới": {func() screen {
			s := newScreen(1400, 900, page)
			s.box(r(250, 0, 1400, 900), 0, white)
			s.box(r(249, 0, 250, 900), 0, line)
			s.text(r(290, 60, 900, 500), ink)
			s.text(r(20, 60, 200, 500), ink)
			s.shadow(r(1000, 780, 1384, 884), 20, 0.3)
			s.card(r(1000, 780, 1384, 884), 8, line, white)
			s.text(r(1020, 800, 1300, 860), ink)
			return s
		}, []want{
			{image.Pt(1200, 700), []image.Rectangle{r(250, 0, 1400, 900)}},
			{image.Pt(1350, 870), []image.Rectangle{r(1000, 780, 1384, 884), r(250, 0, 1400, 900)}},
		}, 1},
		"ảnh có mảng trời phẳng, không có viền": {func() screen {
			s := newScreen(1400, 900, white)
			s.box(r(500, 200, 900, 460), 0, 0xDDD6F3)
			s.photo(r(500, 330, 900, 460))
			s.photo(r(500, 200, 620, 330))
			s.text(r(500, 500, 900, 560), ink)
			return s
		}, []want{{image.Pt(560, 260), []image.Rectangle{r(500, 200, 900, 460)}}}, 0},
		"khung nền chuyển màu nhẹ": {func() screen {
			s := newScreen(1400, 900, white)
			for y := 100; y < 700; y++ {
				for x := 200; x < 1100; x++ {
					v := uint32(0xE8 - (x+y)/40)
					s.Pix[y*s.W+x] = 0xFF000000 | v<<16 | v<<8 | v
				}
			}
			s.text(r(240, 140, 700, 400), ink)
			return s
		}, []want{{image.Pt(900, 600), []image.Rectangle{r(200, 100, 1100, 700)}}}, 0},
		"hai thẻ chạm nhau đúng một góc": {func() screen {
			s := newScreen(1000, 700, page)
			s.box(r(100, 100, 400, 300), 0, white)
			s.box(r(400, 300, 700, 500), 0, white)
			s.text(r(120, 120, 300, 150), ink)
			s.text(r(420, 320, 600, 350), ink)
			return s
		}, []want{
			{image.Pt(200, 250), []image.Rectangle{r(100, 100, 400, 300)}},
			{image.Pt(600, 450), []image.Rectangle{r(400, 300, 700, 500)}},
		}, 0},
	} {
		s := c.draw()
		zones := Find(s.Image, s.Bounds())
		for _, w := range c.want {
			got := at(zones, w.p)
			i := 0
			for _, z := range got {
				if i < len(w.zones) && close(z, w.zones[i], c.tol) {
					i++
				} else if i == 0 {
					break
				}
			}
			if i < len(w.zones) {
				t.Errorf("%s: quanh %v có %v, muốn %v", name, w.p, got, w.zones)
			}
		}
	}
}

// Hai khối chữ cách nhau bằng khoảng trống, không có viền nào.
func TestWhitespace(t *testing.T) {
	s := newScreen(1200, 800, 0xFFFFFF)
	left, right := image.Rect(60, 60, 460, 400), image.Rect(560, 60, 1100, 700)
	s.text(left, 0x334155)
	s.text(right, 0x334155)
	zones := Find(s.Image, s.Bounds())
	for _, r := range []image.Rectangle{left, right} {
		got := at(zones, r.Min.Add(r.Max).Div(2))
		if len(got) == 0 || !close(got[0], r.Inset(-6), 14) || !r.Inset(12).In(got[0]) {
			t.Errorf("quanh khối %v có %v", r, got)
		}
	}
	if got := at(zones, image.Pt(1150, 750)); len(got) > 0 {
		t.Errorf("chỗ trống ngoài rìa mà vẫn ra vùng %v", got)
	}
}

// Các dòng sát nhau ghép thành cả bảng, chứ không ra từng cụm dở dang từ dòng này tới cuối.
func TestTable(t *testing.T) {
	s := newScreen(1400, 900, 0xFFFFFF)
	table := image.Rect(100, 100, 1000, 100+12*41)
	for y := table.Min.Y; y < table.Max.Y; y += 41 {
		s.box(image.Rect(100, y, 1000, y+40), 0, 0xF8FAFC)
		s.box(image.Rect(100, y+40, 1000, y+41), 0, 0xE2E8F0)
		s.text(image.Rect(120, y+14, 900, y+26), 0x334155)
	}
	for _, y := range []int{120, 300, 560} {
		if got := at(Find(s.Image, s.Bounds()), image.Pt(500, y)); len(got) == 0 || !close(got[0], table, 1) || len(got) > 1 && close(got[1], table, 60) {
			t.Errorf("quanh dòng ở y=%d có %v, muốn %v rồi tới thứ lớn hơn hẳn", y, got, table)
		}
	}
}

// Bảng kẻ ô kín, chữ sát vạch kẻ như Excel hay lưới kết quả của Studio 3T: trỏ vào ô nào cũng ra cả bảng.
func TestGrid(t *testing.T) {
	s := newScreen(1400, 900, 0xF1F5F9)
	table := image.Rect(100, 150, 1101, 651)
	s.box(table, 0, 0xFFFFFF)
	for x := table.Min.X; x < table.Max.X; x += 100 {
		s.box(image.Rect(x, table.Min.Y, x+1, table.Max.Y), 0, 0xD4D4D4)
	}
	for y := table.Min.Y; y < table.Max.Y; y += 25 {
		s.box(image.Rect(table.Min.X, y, table.Max.X, y+1), 0, 0xD4D4D4)
	}
	for y := table.Min.Y; y+25 < table.Max.Y; y += 25 {
		for x := table.Min.X; x+100 < table.Max.X; x += 100 {
			s.text(image.Rect(x+3, y+7, x+70, y+18), 0x222222)
		}
	}
	s.text(image.Rect(100, 100, 400, 112), 0x334155)
	zones := Find(s.Image, s.Bounds())
	for _, p := range []image.Point{{130, 165}, {585, 410}, {1080, 640}} {
		if got := at(zones, p); len(got) == 0 || got[0] != table {
			t.Errorf("trỏ vào %v ra %v, muốn %v", p, got, table)
		}
	}
}

// Khung soạn thảo dính liền với thẻ đang mở phía trên: có cả khung soạn thảo lẫn khung kèm dải thẻ.
func TestEditorWithTabs(t *testing.T) {
	s := newScreen(1400, 900, 0x181818)
	s.box(image.Rect(300, 35, 1400, 900), 0, 0x1F1F1F)
	s.box(image.Rect(300, 0, 460, 35), 0, 0x1F1F1F)
	s.text(image.Rect(340, 60, 900, 860), 0xCCCCCC)
	s.text(image.Rect(320, 12, 420, 24), 0xCCCCCC)
	s.text(image.Rect(20, 60, 260, 600), 0xCCCCCC)
	want := []image.Rectangle{image.Rect(300, 35, 1400, 900), image.Rect(300, 0, 1400, 900)}
	if got := at(Find(s.Image, s.Bounds()), image.Pt(1200, 500)); len(got) < 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("có %v, muốn bắt đầu bằng %v", got, want)
	}
}

// Thẻ là một khối: các đoạn chữ bên trong không tách thành vùng riêng, và chấm báo tin mới dính ở góc không sinh thêm một vùng
// gần y hệt thẻ.
func TestCardIsOneBlock(t *testing.T) {
	s := newScreen(1400, 900, 0xF1F5F9)
	card := image.Rect(200, 150, 800, 550)
	s.card(card, 8, 0xE2E8F0, 0xFFFFFF)
	s.text(image.Rect(230, 180, 760, 300), 0x334155)
	s.text(image.Rect(230, 400, 760, 520), 0x334155)
	s.box(image.Rect(796, 142, 808, 154), 6, 0xEF4444)
	s.text(image.Rect(200, 650, 800, 800), 0x334155)
	got := at(Find(s.Image, s.Bounds()), image.Pt(400, 240))
	if len(got) == 0 || !close(got[0], card, 1) || len(got) > 1 && close(got[1], card, 40) {
		t.Errorf("có %v, muốn %v rồi tới thứ lớn hơn hẳn", got, card)
	}
}

// Khe rộng được cắt trước, nên tiêu đề đi cùng đoạn văn của nó: trỏ vào tiêu đề thì lấy cả mục, trỏ vào đoạn thì lấy riêng đoạn.
func TestSections(t *testing.T) {
	s := newScreen(1200, 900, 0xFFFFFF)
	for y := 60; y < 800; y += 250 {
		s.text(image.Rect(100, y, 400, y+12), 0x111111)
		s.text(image.Rect(100, y+30, 900, y+30+94), 0x334155)
	}
	zones := Find(s.Image, s.Bounds())
	section, body := image.Rect(100, 310, 900, 434), image.Rect(100, 340, 900, 434)
	if got := at(zones, image.Pt(200, 316)); len(got) == 0 || !close(got[0], section.Inset(-7), 5) {
		t.Errorf("trỏ vào tiêu đề ra %v, muốn cả mục %v", got, section)
	}
	if got := at(zones, image.Pt(500, 400)); len(got) < 2 || !close(got[0], body.Inset(-7), 5) || !close(got[1], section.Inset(-7), 5) {
		t.Errorf("trỏ vào đoạn văn ra %v, muốn %v rồi tới cả mục", got, body)
	}
}

// Biểu đồ đường: ô lưới bị đường biểu diễn cắt ngang không phải là một vùng. Trỏ vào đâu cũng ra cả khung biểu đồ rồi tới thẻ.
func TestChart(t *testing.T) {
	s := newScreen(1400, 900, 0xF1F5F9)
	card, plot := image.Rect(100, 100, 1300, 800), image.Rect(150, 170, 1251, 771)
	s.card(card, 8, 0xE2E8F0, 0xFFFFFF)
	s.text(image.Rect(130, 120, 400, 134), 0x334155)
	for x := 150; x <= 1250; x += 220 {
		s.box(image.Rect(x, 170, x+1, 771), 0, 0xE5E5E5)
	}
	for y := 170; y <= 770; y += 100 {
		s.box(image.Rect(150, y, 1251, y+1), 0, 0xE5E5E5)
	}
	s.Stroke([]draw.Pt{{X: 150, Y: 700}, {X: 370, Y: 610}, {X: 590, Y: 420}, {X: 810, Y: 330}, {X: 1030, Y: 240}, {X: 1250, Y: 210}}, 3, 0x3B82F6, 1, s.Bounds())
	zones := Find(s.Image, s.Bounds())
	for _, p := range []image.Point{{260, 700}, {480, 500}, {700, 400}, {920, 250}, {920, 700}} {
		if got := at(zones, p); len(got) != 2 || !close(got[0], plot, 2) || !close(got[1], card, 1) {
			t.Errorf("trỏ vào %v ra %v, muốn %v rồi %v", p, got, plot, card)
		}
	}
}

// Không có gì để dò thì không được bịa ra vùng.
func TestFindNothing(t *testing.T) {
	flat := newScreen(800, 600, 0x202020)
	noisy := newScreen(800, 600, 0)
	noisy.photo(noisy.Bounds())
	for name, s := range map[string]screen{"nền trơn": flat, "toàn hoạ tiết": noisy} {
		if got := Find(s.Image, s.Bounds()); len(got) > 0 {
			t.Errorf("%s: ra %v", name, got)
		}
	}
}

// Bộ dò chạy trên luồng giao diện nên không được phép sập, dù ảnh gì và khung nào. Kết quả luôn nằm trong khung, đủ lớn, nhỏ
// trước lớn sau và không trùng nhau.
func TestFindAnything(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	for n := range 3000 {
		w, h := 1+rng.IntN(300), 1+rng.IntN(300)
		if n%10 == 0 { // mỏng dính
			w = 1 + rng.IntN(9)
		}
		if n%10 == 1 {
			h = 1 + rng.IntN(9)
		}
		spot := func() image.Rectangle {
			x, y := rng.IntN(w+40)-20, rng.IntN(h+40)-20
			return image.Rect(x, y, x+rng.IntN(w+40), y+rng.IntN(h+40))
		}
		colors := []uint32{0xFFFFFF, 0xFFFFFF, 0xF1F5F9, 0xFDFDFD, 0x181818, 0x3366CC}
		s := newScreen(w, h, colors[rng.IntN(len(colors))])
		for range rng.IntN(9) {
			switch r, c := spot(), colors[rng.IntN(len(colors))]; rng.IntN(5) {
			case 0:
				s.box(r, float64(rng.IntN(20)), c)
			case 1:
				s.card(r, float64(rng.IntN(12)), c, 0xFFFFFF)
			case 2:
				s.text(r, c)
			case 3:
				s.photo(r.Intersect(s.Bounds()))
			case 4:
				s.shadow(r, 1+rng.IntN(20), 0.3)
			}
		}
		r := s.Bounds()
		if n%3 == 0 {
			r = spot()
		}
		zones := Find(s.Image, r)
		for i, z := range zones {
			if !z.In(r.Intersect(s.Bounds())) || z.Dx() < minW || z.Dy() < minH || i > 0 && area(z) < area(zones[i-1]) {
				t.Fatalf("lần %d, ảnh %dx%d, khung %v: vùng thứ %d sai trong %v", n, w, h, r, i, zones)
			}
			for _, o := range zones[:i] {
				if o == z {
					t.Fatalf("lần %d: vùng %v lặp lại", n, z)
				}
			}
		}
	}
}

// Chỉ dò trong r: thứ ở cửa sổ bên cạnh, dù cùng màu và thẳng hàng, không được dính vào.
func TestFindStaysInside(t *testing.T) {
	s := newScreen(1600, 700, 0xF1F5F9)
	for x := 0; x < 1600; x += 800 { // hai cửa sổ xếp cạnh nhau, cùng bố cục
		s.box(image.Rect(x, 100, x+800, 500), 0, 0xFFFFFF)
		s.text(image.Rect(x+40, 140, x+200, 170), 0x334155)
	}
	window := image.Rect(800, 0, 1600, 700)
	got := at(Find(s.Image, window), image.Pt(1200, 300))
	if len(got) != 1 || got[0] != image.Rect(800, 100, 1600, 500) {
		t.Errorf("ra %v", got)
	}
	if got := at(Find(s.Image, window), image.Pt(1200, 50)); len(got) > 0 { // dải nền trống phía trên
		t.Errorf("chỗ trống mà ra vùng %v", got)
	}
	if got := at(Find(s.Image, image.Rect(-50, -50, 5000, 5000)), image.Pt(700, 300)); len(got) != 1 || got[0] != image.Rect(0, 100, 1600, 500) {
		t.Errorf("khung thò ra ngoài ảnh: %v", got)
	}
	if n := len(Find(s.Image, image.Rect(3000, 0, 4000, 100))); n != 0 {
		t.Errorf("khung nằm ngoài ảnh: %d vùng", n)
	}
}
