package draw

import (
	"image"
	"math"
)

type Tool int

const (
	Pen Tool = iota
	Arrow
	Box
	Marker
	Blur
	Crop
	Text
)

// Inked: công cụ này có màu để chọn.
func (t Tool) Inked() bool { return t != Blur && t != Crop }

// Stamp là hình của một đoạn chữ: mỗi điểm trong Rect dính mực bao nhiêu, 255 là kín. Gói này không biết tới phông chữ nên người gọi
// dựng sẵn.
type Stamp struct {
	Rect  image.Rectangle
	Cover []uint8

	Plate image.Rectangle // nền dưới chữ; rỗng là không có
	Paper uint32
	Round float64
}

// Op là một thao tác trên ảnh. Pts của bút và bút dạ là cả đường đi; của các công cụ khác là điểm đầu và điểm cuối.
type Op struct {
	Tool  Tool
	Pts   []Pt
	Color uint32
	Width float64
	Seed  uint64 // khác 0 và mỗi thao tác một khác; che mờ dựa vào nó để vẽ lại vẫn ra đúng hình cũ
	Stamp *Stamp // hình của chữ; chỉ Text có
	Head  Head   // của mũi tên
	Shape Shape  // của khung
	Dash  Dash   // của mũi tên và khung
}

// Rect là ô nằm giữa điểm đầu và điểm cuối, kéo theo chiều nào cũng được.
func (o Op) Rect() image.Rectangle {
	a, b := o.Pts[0], o.Pts[len(o.Pts)-1]
	n := func(v float64) int { return int(math.Round(v)) }
	return image.Rect(n(a.X), n(a.Y), n(b.X), n(b.Y))
}

// Draw vẽ thao tác lên m, chỉ trong clip. Che mờ thì luôn vẽ trọn vùng của nó; cắt không vẽ gì, xem Doc.View.
func (o Op) Draw(m *Image, clip image.Rectangle) {
	switch o.Tool {
	case Arrow, Box:
		lines, solid := o.trace()
		for _, l := range lines {
			m.Stroke(l, o.Width, o.Color, 1, clip)
		}
		if solid != nil {
			m.wedge(solid, o.Color, clip)
		}
	case Pen:
		m.Stroke(smooth(o.Pts), o.Width, o.Color, 1, clip)
	case Marker:
		m.Stroke(smooth(o.Pts), o.Width, o.Color, 0.4, clip)
	case Blur:
		m.Mosaic(o.Rect(), o.Seed)
	case Text:
		if o.Stamp != nil {
			if s := o.Stamp; !s.Plate.Empty() {
				m.Fill(s.Plate, s.Round, s.Paper, 1, clip)
			}
			m.stamp(o.Stamp, o.Color, clip)
		}
	}
}

// Reach là vùng ảnh mà Draw có thể đụng tới.
func (o Op) Reach() image.Rectangle {
	switch {
	case o.Tool == Blur || o.Tool == Crop:
		return o.Rect()
	case o.Tool == Text && o.Stamp == nil:
		return image.Rectangle{}
	case o.Tool == Text:
		return o.Stamp.Rect.Union(o.Stamp.Plate)
	}
	if o.Tool == Pen || o.Tool == Marker {
		return reach(smooth(o.Pts), o.Width)
	}
	lines, solid := o.trace()
	r := reach(solid, 1)
	for _, l := range lines {
		r = r.Union(reach(l, o.Width))
	}
	return r
}

// smooth bo góc cho nét vẽ tay: đường cong đi qua trung điểm các đoạn và lấy điểm chuột làm điểm kéo.
func smooth(p []Pt) []Pt {
	if len(p) < 3 {
		return p
	}
	out, from := []Pt{p[0]}, p[0]
	for i := 1; i < len(p)-1; i++ {
		c, to := p[i], Pt{(p[i].X + p[i+1].X) / 2, (p[i].Y + p[i+1].Y) / 2}
		n := min(max(int(math.Hypot(to.X-from.X, to.Y-from.Y)/4), 1), 16)
		for j := 1; j <= n; j++ {
			t := float64(j) / float64(n)
			u := 1 - t
			out = append(out, Pt{u*u*from.X + 2*u*t*c.X + t*t*to.X, u*u*from.Y + 2*u*t*c.Y + t*t*to.Y})
		}
		from = to
	}
	return append(out, p[len(p)-1])
}

// Doc là ảnh gốc cùng các thao tác đã làm. Ảnh gốc không bao giờ bị sửa, nên hoàn tác chỉ là vẽ lại với ít thao tác hơn.
type Doc struct {
	Base *Image
	ops  []Op
	n    int // số thao tác đang có hiệu lực; phần sau là để làm lại
}

func (d *Doc) Add(o Op) {
	d.ops = append(d.ops[:d.n], o)
	d.n++
}

func (d *Doc) Undo() bool {
	if d.n == 0 {
		return false
	}
	d.n--
	return true
}

func (d *Doc) Redo() bool {
	if d.n == len(d.ops) {
		return false
	}
	d.n++
	return true
}

// Top là Seed của thao tác cuối đang có hiệu lực, 0 khi chưa có. Seed của mỗi thao tác một khác nên so hai giá trị Top là biết
// ảnh có đổi giữa hai lúc đó không.
func (d *Doc) Top() uint64 {
	if d.n == 0 {
		return 0
	}
	return d.ops[d.n-1].Seed
}

// View là phần ảnh còn lại sau các lần cắt. Toạ độ của mọi thao tác luôn tính theo ảnh gốc.
func (d *Doc) View() image.Rectangle {
	v := d.Base.Bounds()
	for _, o := range d.ops[:d.n] {
		if o.Tool == Crop {
			v = v.Intersect(o.Rect())
		}
	}
	return v
}

// stamp in hình s lên m bằng màu c, chỉ trong clip.
func (m *Image) stamp(s *Stamp, c uint32, clip image.Rectangle) {
	r := s.Rect.Intersect(clip).Intersect(m.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if k := s.Cover[(y-s.Rect.Min.Y)*s.Rect.Dx()+x-s.Rect.Min.X]; k > 0 {
				p := &m.Pix[y*m.W+x]
				*p = blend(*p, c, float64(k)/255)
			}
		}
	}
}

// Render trả ảnh gốc cùng mọi nét, chưa cắt.
func (d *Doc) Render() *Image {
	m := d.Base.Crop(d.Base.Bounds())
	for _, o := range d.ops[:d.n] {
		o.Draw(m, m.Bounds())
	}
	return m
}
