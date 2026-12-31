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
)

// Op là một thao tác trên ảnh. Pts của bút và bút dạ là cả đường đi; của các công cụ khác là điểm đầu và điểm cuối.
type Op struct {
	Tool  Tool
	Pts   []Pt
	Color uint32
	Width float64
	Seed  uint64 // khác 0 và mỗi thao tác một khác; che mờ dựa vào nó để vẽ lại vẫn ra đúng hình cũ
}

// Rect là ô nằm giữa điểm đầu và điểm cuối, kéo theo chiều nào cũng được.
func (o Op) Rect() image.Rectangle {
	a, b := o.Pts[0], o.Pts[len(o.Pts)-1]
	n := func(v float64) int { return int(math.Round(v)) }
	return image.Rect(n(a.X), n(a.Y), n(b.X), n(b.Y))
}

// line là đường mà nét của thao tác đi theo.
func (o Op) line() []Pt {
	a, b := o.Pts[0], o.Pts[len(o.Pts)-1]
	switch o.Tool {
	case Arrow:
		long, dir := math.Hypot(b.X-a.X, b.Y-a.Y), math.Atan2(b.Y-a.Y, b.X-a.X)
		wing := func(turn float64) Pt {
			s, c := math.Sincos(dir + turn)
			n := min(o.Width*4.5, long/2)
			return Pt{b.X - n*c, b.Y - n*s}
		}
		return []Pt{a, b, wing(0.6), b, wing(-0.6)}
	case Box:
		return []Pt{a, {b.X, a.Y}, b, {a.X, b.Y}, a}
	}
	return smooth(o.Pts)
}

// Draw vẽ thao tác lên m, chỉ trong clip. Che mờ thì luôn vẽ trọn vùng của nó; cắt không vẽ gì, xem Doc.View.
func (o Op) Draw(m *Image, clip image.Rectangle) {
	switch o.Tool {
	case Pen, Arrow, Box:
		m.Stroke(o.line(), o.Width, o.Color, 1, clip)
	case Marker:
		m.Stroke(o.line(), o.Width, o.Color, 0.4, clip)
	case Blur:
		m.Mosaic(o.Rect(), o.Seed)
	}
}

// Reach là vùng ảnh mà Draw có thể đụng tới.
func (o Op) Reach() image.Rectangle {
	if o.Tool == Blur || o.Tool == Crop {
		return o.Rect()
	}
	return reach(o.line(), o.Width)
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

// Render trả ảnh gốc cùng mọi nét, chưa cắt.
func (d *Doc) Render() *Image {
	m := d.Base.Crop(d.Base.Bounds())
	for _, o := range d.ops[:d.n] {
		o.Draw(m, m.Bounds())
	}
	return m
}
