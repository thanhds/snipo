package draw

import (
	"image"
	"math"
	"math/rand/v2"
	"testing"
)

const white, black = 0xFFFFFFFF, 0xFF000000

func filled(w, h int, c uint32) *Image {
	m := New(w, h)
	for i := range m.Pix {
		m.Pix[i] = c
	}
	return m
}

func (m *Image) at(x, y int) uint32 { return m.Pix[y*m.W+x] }

func gray(c uint32) float64 { return float64(c>>16&255+c>>8&255+c&255) / 3 }

// near: hai màu lệch nhau không quá tol ở mỗi kênh, kể cả độ đục.
func near(a, b uint32, tol int) bool {
	for s := 0; s < 32; s += 8 {
		if d := int(a>>s&255) - int(b>>s&255); d > tol || d < -tol {
			return false
		}
	}
	return true
}

// So với cách tính thẳng: độ phủ của mỗi điểm chỉ phụ thuộc khoảng cách tới đoạn gần nhất.
func TestStrokeMatchesDistance(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for n := range 60 {
		pts := make([]Pt, 1+n%6)
		for i := range pts {
			pts[i] = Pt{rng.Float64()*90 - 5, rng.Float64()*70 - 5} // có điểm nằm ngoài ảnh
		}
		if n%5 == 0 && len(pts) > 1 { // đoạn nằm ngang, đứng và đoạn dài bằng không
			pts[1] = Pt{pts[0].X, pts[1].Y}
			pts = append(pts, pts[len(pts)-1])
		}
		w := 1 + rng.Float64()*12
		m := filled(80, 60, white)
		m.Stroke(pts, w, 0, 1, m.Bounds())
		for y := range m.H {
			for x := range m.W {
				d := math.MaxFloat64
				for i := range pts {
					a, b := pts[max(i-1, 0)], pts[i]
					k, l := 0.0, (b.X-a.X)*(b.X-a.X)+(b.Y-a.Y)*(b.Y-a.Y)
					px, py := float64(x)+0.5, float64(y)+0.5
					if l > 0 {
						k = min(max(((px-a.X)*(b.X-a.X)+(py-a.Y)*(b.Y-a.Y))/l, 0), 1)
					}
					d = min(d, math.Hypot(px-a.X-k*(b.X-a.X), py-a.Y-k*(b.Y-a.Y)))
				}
				want := 255 * (1 - min(max(w/2+0.5-d, 0), 1))
				if got := gray(m.at(x, y)); math.Abs(got-want) > 1.5 {
					t.Fatalf("nét %d rộng %.1f, điểm (%d, %d): sáng %.0f, muốn %.0f", n, w, x, y, got, want)
				}
			}
		}
	}
}

// Bút dạ trong suốt tự đè lên mình thì chỗ đè không được đậm hơn.
func TestStrokeOverlapIsOneLayer(t *testing.T) {
	m := filled(60, 60, white)
	m.Stroke([]Pt{{5, 30}, {55, 30}, {30, 5}, {30, 55}}, 8, 0xFF0000, 0.4, m.Bounds())
	if cross, once := m.at(30, 30), m.at(12, 30); cross != once || once == white {
		t.Errorf("chỗ giao %08x, chỗ đi một lần %08x", cross, once)
	}
}

func TestStrokeStaysInClip(t *testing.T) {
	all, part := filled(50, 50, white), filled(50, 50, white)
	pts, clip := []Pt{{2, 3}, {47, 40}, {10, 45}}, image.Rect(12, 9, 33, 31)
	all.Stroke(pts, 7, 0x2080FF, 0.7, all.Bounds())
	part.Stroke(pts, 7, 0x2080FF, 0.7, clip)
	if part.at(21, 18) == white {
		t.Fatal("nét đi qua giữa vùng mà không thấy gì")
	}
	for y := range 50 {
		for x := range 50 {
			want := uint32(white)
			if (image.Point{X: x, Y: y}).In(clip) {
				want = all.at(x, y)
			}
			if part.at(x, y) != want {
				t.Fatalf("(%d, %d) = %08x, muốn %08x", x, y, part.at(x, y), want)
			}
		}
	}
}

func TestFillRoundsCorners(t *testing.T) {
	m := filled(40, 30, white)
	m.Fill(image.Rect(5, 5, 35, 25), 8, 0, 1, m.Bounds())
	for _, c := range []struct {
		x, y int
		want uint32
	}{{5, 5, white}, {34, 24, white}, {20, 15, black}, {20, 5, black}, {5, 15, black}, {4, 15, white}, {35, 15, white}, {20, 25, white}} {
		if m.at(c.x, c.y) != c.want {
			t.Errorf("(%d, %d) = %08x, muốn %08x", c.x, c.y, m.at(c.x, c.y), c.want)
		}
	}
	m = filled(10, 10, white)
	m.Fill(image.Rect(2, 2, 8, 8), 0, 0, 0.5, m.Bounds())
	if !near(m.at(2, 2), 0xFF808080, 1) || !near(m.at(7, 7), 0xFF808080, 1) {
		t.Errorf("ô vuông đục một nửa: góc %08x %08x", m.at(2, 2), m.at(7, 7))
	}
}

// Vẽ lên nền trong suốt (icon) thì màu phải nguyên, chỉ độ đục thay đổi.
func TestBlendOnTransparent(t *testing.T) {
	m := New(20, 20)
	m.Fill(image.Rect(0, 0, 20, 20), 0, 0x6FDCB0, 0.5, m.Bounds())
	if !near(m.at(10, 10), 0x806FDCB0, 1) {
		t.Errorf("một lớp nửa đục: %08x", m.at(10, 10))
	}
	m.Fill(image.Rect(0, 0, 20, 20), 0, 0x6FDCB0, 1, m.Bounds())
	if m.at(10, 10) != 0xFF6FDCB0 {
		t.Errorf("phủ kín: %08x", m.at(10, 10))
	}
}

// Che mờ phải xoá hẳn nội dung: nửa trái đen, nửa phải trắng thì sau khi che không còn biết bên nào đen.
func TestMosaicHidesContent(t *testing.T) {
	r := image.Rect(10, 10, 130, 70)
	var left, right float64
	const runs = 40
	for seed := range uint64(runs) {
		m := filled(140, 80, 0xFF3366CC)
		m.Fill(image.Rect(10, 10, 70, 70), 0, 0, 1, m.Bounds())
		m.Fill(image.Rect(70, 10, 130, 70), 0, 0xFFFFFF, 1, m.Bounds())
		if m.at(20, 20) != black || m.at(120, 20) != white {
			t.Fatal("ảnh thử dựng sai")
		}
		m.Mosaic(r, seed)
		for y := range m.H {
			for x := range m.W {
				switch p := (image.Point{X: x, Y: y}); {
				case !p.In(r):
					if m.at(x, y) != 0xFF3366CC {
						t.Fatalf("lem ra ngoài tại (%d, %d)", x, y)
					}
				case x < 70:
					left += gray(m.at(x, y))
				default:
					right += gray(m.at(x, y))
				}
			}
		}
	}
	n := float64(runs * 60 * 60)
	if d := math.Abs(left-right) / n; d > 12 {
		t.Errorf("hai nửa vẫn khác nhau %.0f mức sáng: còn đoán lại được nội dung", d)
	}
	a, b := filled(60, 40, white), filled(60, 40, white)
	for _, m := range []*Image{a, b} {
		m.Fill(image.Rect(5, 5, 20, 20), 0, 0, 1, m.Bounds())
		m.Mosaic(image.Rect(0, 0, 60, 40), 7)
	}
	for i := range a.Pix {
		if a.Pix[i] != b.Pix[i] {
			t.Fatal("vẽ lại cùng một thao tác mà ra hình khác: hoàn tác sẽ làm chỗ che nhảy lung tung")
		}
	}
	filled(30, 30, white).Mosaic(image.Rect(-20, -20, 2, 2), 1) // chạm mép ảnh: không được sập
}

func TestScale(t *testing.T) {
	src := New(40, 30)
	for i := range src.Pix {
		src.Pix[i] = 0xFF000000 | uint32(i*2654435761)&0xFFFFFF
	}
	same := New(50, 40)
	same.Scale(image.Rect(3, 4, 43, 34), src, src.Bounds(), same.Bounds())
	for y := range 30 {
		for x := range 40 {
			if same.at(x+3, y+4) != src.at(x, y) {
				t.Fatalf("đúng cỡ thì phải chép y nguyên, sai ở (%d, %d)", x, y)
			}
		}
	}
	if same.at(2, 10) != 0 || same.at(43, 10) != 0 {
		t.Error("vẽ ra ngoài ô đích")
	}

	check := New(64, 64) // ô bàn cờ 1 điểm thu còn một nửa thì phải ra xám đều
	for i := range check.Pix {
		check.Pix[i] = black
		if (i%64+i/64)%2 == 0 {
			check.Pix[i] = white
		}
	}
	half := New(32, 32)
	half.Scale(half.Bounds(), check, check.Bounds(), half.Bounds())
	for i, p := range half.Pix {
		if !near(p, 0xFF808080, 1) {
			t.Fatalf("điểm %d = %08x", i, p)
		}
	}

	// Ảnh một màu thu theo tỉ lệ lẻ nào cũng phải giữ nguyên màu.
	for _, n := range []int{37, 23, 11, 5} {
		m := New(n, n)
		m.Scale(m.Bounds(), filled(40, 30, 0xFFC86432), image.Rect(0, 0, 40, 30), m.Bounds())
		for i, p := range m.Pix {
			if !near(p, 0xFFC86432, 1) {
				t.Fatalf("thu còn %d: điểm %d = %08x", n, i, p)
			}
		}
	}

	// Vẽ lại từng mảnh phải trùng khít với vẽ cả ảnh, tỉ lệ lẻ cũng vậy.
	all, parts := New(27, 19), New(27, 19)
	all.Scale(all.Bounds(), src, image.Rect(2, 1, 39, 28), all.Bounds())
	for _, clip := range []image.Rectangle{image.Rect(0, 0, 13, 7), image.Rect(13, 0, 27, 7), image.Rect(0, 7, 27, 19)} {
		parts.Scale(parts.Bounds(), src, image.Rect(2, 1, 39, 28), clip)
	}
	for i := range all.Pix {
		if all.Pix[i] != parts.Pix[i] {
			t.Fatalf("điểm %d: cả ảnh %08x, từng mảnh %08x", i, all.Pix[i], parts.Pix[i])
		}
	}
}

func TestCropCopies(t *testing.T) {
	m := filled(20, 20, white)
	c := m.Crop(image.Rect(15, 15, 40, 18))
	if c.W != 5 || c.H != 3 {
		t.Fatalf("cỡ %dx%d, muốn 5x3", c.W, c.H)
	}
	c.Pix[0] = black
	if m.at(15, 15) != white {
		t.Error("sửa bản cắt làm hỏng ảnh gốc")
	}
}

func line(tool Tool, pts ...Pt) Op { return Op{Tool: tool, Pts: pts, Color: 0xFF0000, Width: 4} }

func TestDocUndoRedo(t *testing.T) {
	d := Doc{Base: filled(60, 60, white)}
	if d.Top() != 0 {
		t.Error("chưa có thao tác nào")
	}
	if d.Undo() || d.Redo() {
		t.Error("chưa vẽ gì mà hoàn tác được")
	}
	for i, y := range []float64{10, 30} {
		op := line(Pen, Pt{5, y}, Pt{50, y})
		op.Seed = uint64(i + 1)
		d.Add(op)
	}
	if d.Top() != 2 {
		t.Errorf("thao tác cuối là %d", d.Top())
	}
	if m := d.Render(); m.at(20, 10) == white || m.at(20, 30) == white {
		t.Fatal("thiếu nét")
	}
	d.Undo()
	if m := d.Render(); d.Top() != 1 || m.at(20, 10) == white || m.at(20, 30) != white {
		t.Error("hoàn tác phải bỏ đúng nét cuối")
	}
	d.Redo()
	if d.Render().at(20, 30) == white {
		t.Error("làm lại phải hiện lại nét")
	}
	d.Undo()
	d.Add(line(Pen, Pt{5, 50}, Pt{50, 50})) // vẽ tiếp sau khi hoàn tác: nhánh cũ mất hẳn
	if d.Redo() {
		t.Error("nhánh cũ phải bị bỏ")
	}
	if m := d.Render(); m.at(20, 30) != white || m.at(20, 50) == white {
		t.Error("nét sau khi rẽ nhánh sai")
	}
	if d.Base.at(20, 10) != white {
		t.Error("ảnh gốc bị vẽ đè")
	}
}

func TestDocCrop(t *testing.T) {
	d := Doc{Base: filled(100, 80, white)}
	if d.View() != image.Rect(0, 0, 100, 80) {
		t.Fatal("chưa cắt thì thấy cả ảnh")
	}
	d.Add(line(Crop, Pt{90, 70}, Pt{10, 20})) // kéo ngược
	if d.View() != image.Rect(10, 20, 90, 70) {
		t.Fatalf("lần một: %v", d.View())
	}
	d.Add(line(Crop, Pt{0, 0}, Pt{40, 40})) // cắt tiếp, phần ngoài vùng còn lại không tính
	if d.View() != image.Rect(10, 20, 40, 40) {
		t.Fatalf("lần hai: %v", d.View())
	}
	d.Undo()
	if d.View() != image.Rect(10, 20, 90, 70) {
		t.Errorf("hoàn tác lần cắt: %v", d.View())
	}
}

// Vùng Reach báo phải trùm hết những điểm Draw đụng tới, nếu không màn hình còn vệt cũ.
func TestReachCoversDraw(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	for n := range 200 {
		op := Op{Tool: Tool(n % 5), Color: 0x112233, Width: 1 + rng.Float64()*20, Seed: uint64(n), Head: Head(n / 5 % 4), Shape: Shape(n / 5 % 3), Dash: Dash(n / 20 % 3)}
		for range 2 + n%4 {
			op.Pts = append(op.Pts, Pt{rng.Float64() * 120, rng.Float64() * 90})
		}
		m := filled(120, 90, white)
		op.Draw(m, m.Bounds())
		touched := false
		for i, p := range m.Pix {
			if p != white {
				touched = true
				if at := (image.Point{X: i % 120, Y: i / 120}); !at.In(op.Reach()) {
					t.Fatalf("công cụ %d chạm %v, ngoài %v", op.Tool, at, op.Reach())
				}
			}
		}
		if !touched && op.Tool != Blur { // che mờ trên nền trắng thì vẫn trắng
			t.Fatalf("công cụ %d không vẽ gì", op.Tool)
		}
	}
}

func TestToolShapes(t *testing.T) {
	paint := func(op Op) *Image { m := filled(100, 100, white); op.Draw(m, m.Bounds()); return m }
	box := paint(line(Box, Pt{80, 70}, Pt{20, 30}))
	if box.at(50, 30) == white || box.at(20, 50) == white || box.at(80, 50) == white || box.at(50, 50) != white {
		t.Error("khung phải có bốn cạnh và rỗng ruột")
	}
	arrow := paint(line(Arrow, Pt{10, 50}, Pt{90, 50}))
	thick := func(x int) (n int) {
		for y := range 100 {
			if arrow.at(x, y) != white {
				n++
			}
		}
		return
	}
	if thick(20) == 0 || thick(82) <= thick(20) || thick(96) != 0 {
		t.Errorf("mũi tên phải xoè ở đầu nhọn: gốc %d, gần đầu %d, quá đầu %d", thick(20), thick(82), thick(96))
	}
	mark := filled(100, 100, white)
	mark.Fill(image.Rect(40, 0, 60, 100), 0, 0, 1, mark.Bounds())
	op := line(Marker, Pt{5, 50}, Pt{95, 50})
	op.Color, op.Width = 0xFFE14D, 20
	op.Draw(mark, mark.Bounds())
	if gray(mark.at(20, 50))-gray(mark.at(50, 50)) < 90 {
		t.Error("bôi vàng mà chữ đen bên dưới mờ mất")
	}
}

func TestIcons(t *testing.T) {
	for i := range IconCount {
		m := New(60, 60)
		m.Icon(i, 10, 10, 40, 2, 0xFFFFFF, m.Bounds())
		n := 0
		for j, p := range m.Pix {
			if p>>24 == 0 {
				continue
			}
			n++
			if at := (image.Point{X: j % 60, Y: j / 60}); !at.In(image.Rect(10, 10, 50, 50)) {
				t.Fatalf("biểu tượng %d vẽ ra ngoài ô tại %v", i, at)
			}
		}
		if n < 40 {
			t.Errorf("biểu tượng %d gần như trống (%d điểm)", i, n)
		}
	}
}

// Chữ chỉ dính mực đúng chỗ hình của nó, theo đúng độ phủ, và hoàn tác được như mọi nét khác.
func TestText(t *testing.T) {
	d := Doc{Base: New(20, 10)}
	d.Base.Fill(d.Base.Bounds(), 0, 0xFFFFFF, 1, d.Base.Bounds())
	s := &Stamp{Rect: image.Rect(17, 4, 21, 6), Cover: []uint8{0, 255, 128, 255, 255, 0, 0, 255}} // cột cuối nằm ngoài ảnh
	op := Op{Tool: Text, Pts: []Pt{{17, 4}}, Color: 0xFF0000, Seed: 7, Stamp: s}
	if op.Reach() != s.Rect || (Op{Tool: Text, Pts: []Pt{{1, 1}}}).Reach() != (image.Rectangle{}) {
		t.Error("Reach sai")
	}
	d.Add(op)
	m := d.Render()
	want := map[image.Point]uint32{{X: 18, Y: 4}: 0xFFFF0000, {X: 19, Y: 4}: 0xFFFF7F7F, {X: 17, Y: 5}: 0xFFFF0000}
	for i, p := range m.Pix {
		w, ok := want[image.Pt(i%20, i/20)]
		if !ok {
			w = 0xFFFFFFFF
		}
		if p != w {
			t.Errorf("điểm %d,%d là %08x, muốn %08x", i%20, i/20, p, w)
		}
	}
	op.Stamp = &Stamp{Rect: s.Rect, Cover: s.Cover, Plate: image.Rect(14, 2, 25, 8), Paper: 0x0000FF}
	if op.Reach() != op.Stamp.Plate {
		t.Error("Reach không tính phần nền")
	}
	d.Add(op)
	if m := d.Render(); m.Pix[4*20+18] != 0xFFFF0000 || m.Pix[4*20+17] != 0xFF0000FF || m.Pix[2*20+14] != 0xFF0000FF || m.Pix[2*20+13] != 0xFFFFFFFF {
		t.Error("nền phải nằm dưới chữ và đúng ô của nó")
	}
	d.Undo()
	if d.Undo(); d.Render().Pix[4*20+18] != 0xFFFFFFFF {
		t.Error("hoàn tác mà chữ còn")
	}
}

// Mỗi kiểu mũi tên, kiểu hình và kiểu nét phải ra đúng hình của nó.
func TestStyles(t *testing.T) {
	paint := func(op Op) *Image {
		op.Width = 3
		m := filled(200, 120, white)
		op.Draw(m, m.Bounds())
		return m
	}
	arrow := func(h Head, d Dash) *Image {
		op := line(Arrow, Pt{20, 60}, Pt{180, 60})
		op.Head, op.Dash = h, d
		return paint(op)
	}
	tall := func(m *Image, x int) (n int) {
		for y := range m.H {
			if m.at(x, y) != white {
				n++
			}
		}
		return
	}
	open, solid, double, none := arrow(OpenHead, Solid), arrow(SolidHead, Solid), arrow(DoubleHead, Solid), arrow(NoHead, Solid)
	if none.at(100, 60) == white || tall(none, 172) > 5 {
		t.Error("đường thẳng không được có đầu nhọn")
	}
	if tall(double, 28) <= 5 || tall(double, 172) <= 5 || tall(open, 28) > 5 {
		t.Error("hai đầu nhọn thì phải xoè ở cả hai đầu")
	}
	for y := 58; y < 62; y++ { // tam giác đặc: cột nào cũng liền mạch, không hở như hai nét xoè
		if solid.at(170, y) == white {
			t.Error("đầu đặc bị rỗng")
		}
	}
	if tall(solid, 168) <= 6 || tall(solid, 181) != 0 {
		t.Errorf("đầu đặc: chỗ rộng %d, quá mũi %d", tall(solid, 168), tall(solid, 181))
	}

	gaps := func(m *Image) (n int) { // số khoảng trống dọc thân
		for x := 21; x < 150; x++ {
			if m.at(x, 60) == white && m.at(x-1, 60) != white {
				n++
			}
		}
		return
	}
	if a, b, c := gaps(open), gaps(arrow(OpenHead, Dashed)), gaps(arrow(OpenHead, Dotted)); a != 0 || b < 6 || c <= b {
		t.Errorf("khoảng trống: liền %d, đứt %d, chấm %d", a, b, c)
	}
	if m := arrow(NoHead, Dashed); m.at(20, 60) == white || m.at(179, 60) == white {
		t.Error("nét đứt phải dính mực ở cả hai đầu")
	}

	shape := func(s Shape, d Dash) *Image {
		op := line(Box, Pt{180, 100}, Pt{20, 20})
		op.Shape, op.Dash = s, d
		return paint(op)
	}
	square, round, oval := shape(Square, Solid), shape(Rounded, Solid), shape(Ellipse, Solid)
	for name, m := range map[string]*Image{"vuông": square, "bo góc": round, "elip": oval} {
		if m.at(100, 20) == white || m.at(100, 100) == white || m.at(20, 60) == white || m.at(180, 60) == white || m.at(100, 60) != white {
			t.Errorf("%s: phải chạm đủ bốn cạnh và rỗng ruột", name)
		}
	}
	if square.at(20, 20) == white || round.at(20, 20) != white || oval.at(20, 20) != white || round.at(40, 20) == white || oval.at(40, 20) != white {
		t.Error("ba hình phải khác nhau ở góc")
	}
	if x, y := 100+int(80*0.6), 60+int(40*0.8); oval.at(x, y) == white { // điểm (3/5, 4/5) nằm trên elip
		t.Error("elip lệch khỏi đường của nó")
	}
	count := func(m *Image) (n int) {
		for _, p := range m.Pix {
			if p != white {
				n++
			}
		}
		return
	}
	if a, b := count(oval), count(shape(Ellipse, Dashed)); b < a/2 || b > a*9/10 {
		t.Errorf("elip nét đứt có %d điểm, nét liền %d", b, a)
	}

	// Hình bé hay dẹt tới đâu cũng không được hỏng.
	for _, p := range []Pt{{20, 20}, {20.1, 20}, {21, 90}, {150, 20}, {24, 24}} {
		for i := range 36 {
			op := line(Tool(1+i%2), Pt{20, 20}, p)
			op.Head, op.Shape, op.Dash = Head(i/2%4), Shape(i/2%3), Dash(i/6%3)
			for _, l := range paint(op).Pix {
				if l>>24 != 255 {
					t.Fatalf("%+v ra điểm %08x", op, l)
				}
			}
			if r := op.Reach(); r.Dx() > 200 || r.Dy() > 200 {
				t.Fatalf("%+v với tới %v", op, r)
			}
		}
	}
}

func TestEven(t *testing.T) {
	near := func(a, b Pt) bool { return math.Hypot(a.X-b.X, a.Y-b.Y) < 1e-9 }
	for _, c := range []struct {
		tool    Tool
		b, want Pt
	}{{Box, Pt{30, 12}, Pt{30, 30}}, {Box, Pt{-5, 30}, Pt{-30, 30}}, {Arrow, Pt{50, 4}, Pt{50, 0}}, {Arrow, Pt{40, 30}, Pt{35, 35}}, {Pen, Pt{7, 3}, Pt{7, 3}}} {
		if got := Even(c.tool, Pt{}, c.b); !near(got, c.want) {
			t.Errorf("%v tới %v ra %v, muốn %v", c.tool, c.b, got, c.want)
		}
	}
}
