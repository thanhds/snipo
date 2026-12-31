package draw

import (
	"image"
	"math"
)

// Head là kiểu đầu mũi tên.
type Head int

const (
	OpenHead   Head = iota // hai nét xoè
	SolidHead              // tam giác đặc
	DoubleHead             // hai nét xoè ở cả hai đầu
	NoHead                 // chỉ là đường thẳng
)

// Shape là hình mà công cụ khung vẽ ra.
type Shape int

const (
	Square Shape = iota
	Rounded
	Ellipse
)

// Dash là kiểu nét của mũi tên và khung.
type Dash int

const (
	Solid Dash = iota
	Dashed
	Dotted
)

// trace là các nét, và tam giác đặc nếu có, của mũi tên hay khung.
func (o Op) trace() (lines [][]Pt, solid []Pt) {
	a, b := o.Pts[0], o.Pts[len(o.Pts)-1]
	if o.Tool == Box {
		return dashes(o.outline(a, b), o.Dash, o.Width), nil
	}
	long, dir := math.Hypot(b.X-a.X, b.Y-a.Y), math.Atan2(b.Y-a.Y, b.X-a.X)
	from := func(p Pt, turn, n float64) Pt { // cách p một quãng n, về phía sau mũi nhọn rồi lệch đi một góc
		s, c := math.Sincos(dir + turn)
		return Pt{p.X - n*c, p.Y - n*s}
	}
	body := []Pt{a, b}
	switch o.Head {
	case OpenHead:
		n := min(o.Width*4.5, long/2)
		if o.Dash == Solid {
			return [][]Pt{{a, b, from(b, 0.6, n), b, from(b, -0.6, n)}}, nil
		}
		lines = [][]Pt{{from(b, 0.6, n), b, from(b, -0.6, n)}}
	case DoubleHead:
		n := min(o.Width*4.5, long/3)
		lines = [][]Pt{{from(b, 0.6, n), b, from(b, -0.6, n)}, {from(a, math.Pi+0.6, n), a, from(a, math.Pi-0.6, n)}}
	case SolidHead:
		n := min(o.Width*5.5, long*0.7)
		solid = []Pt{b, from(b, 0.45, n), from(b, -0.45, n)}
		body[1] = from(b, 0, n*0.8) // thân dừng trong lòng tam giác, kẻo đầu tròn của nét thò ra ngoài mũi nhọn
	}
	return append(lines, dashes(body, o.Dash, o.Width)...), solid
}

// outline là đường khép kín của khung nằm giữa hai góc a và b.
func (o Op) outline(a, b Pt) (out []Pt) {
	x0, y0, x1, y1 := min(a.X, b.X), min(a.Y, b.Y), max(a.X, b.X), max(a.Y, b.Y)
	rx, ry := (x1-x0)/2, (y1-y0)/2
	switch o.Shape {
	case Square:
		return []Pt{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}, {x0, y0}}
	case Rounded:
		rx = min(rx/2, ry/2, o.Width*5)
		ry = rx
	}
	n := min(max(int(math.Sqrt(max(rx, ry))*2), 6), 64) // số đoạn của mỗi góc phần tư: hình to thì nhiều hơn cho khỏi gãy
	for q, c := range [...]Pt{{x1 - rx, y1 - ry}, {x0 + rx, y1 - ry}, {x0 + rx, y0 + ry}, {x1 - rx, y0 + ry}} {
		for i := range n + 1 {
			s, k := math.Sincos((float64(q) + float64(i)/float64(n)) * math.Pi / 2)
			out = append(out, Pt{c.X + rx*k, c.Y + ry*s})
		}
	}
	return append(out, out[0])
}

// dashes cắt đường p thành từng gạch hay từng chấm, chia đều để hai đầu đường luôn dính mực.
func dashes(p []Pt, d Dash, w float64) (out [][]Pt) {
	total := 0.0
	for i := 1; i < len(p); i++ {
		total += math.Hypot(p[i].X-p[i-1].X, p[i].Y-p[i-1].Y)
	}
	on, step := w*2.2, w*4.6 // đầu gạch bo tròn nên khoảng trống nhìn thấy hẹp hơn một bề nét
	if d == Dotted {
		on, step = 0, w*2.2
	}
	n := math.Round((total - on) / max(step, 0.5))
	if d == Solid || n < 1 {
		return [][]Pt{p}
	}
	step = (total - on) / n
	at := 0.0 // đã đi được bao xa tính tới đầu đoạn hiện tại
	k := 0.0  // gạch thứ mấy
	var now []Pt
	for i := 1; i < len(p); i++ {
		a, b := p[i-1], p[i]
		long := math.Hypot(b.X-a.X, b.Y-a.Y)
		if long == 0 {
			continue
		}
		on1 := func(s float64) Pt { t := min(max((s-at)/long, 0), 1); return Pt{a.X + (b.X-a.X)*t, a.Y + (b.Y-a.Y)*t} }
		for k <= n {
			from, to := k*step, k*step+on
			if from > at+long+1e-6 {
				break
			}
			if now == nil {
				now = []Pt{on1(from)}
			}
			if to > at+long+1e-6 { // gạch này vắt sang đoạn sau
				now = append(now, b)
				break
			}
			out = append(out, append(now, on1(to)))
			now = nil
			k++
		}
		at += long
	}
	if now != nil {
		out = append(out, now)
	}
	return
}

// wedge tô tam giác đặc p.
func (m *Image) wedge(p []Pt, c uint32, clip image.Rectangle) {
	area := (p[1].X-p[0].X)*(p[2].Y-p[0].Y) - (p[1].Y-p[0].Y)*(p[2].X-p[0].X)
	if area == 0 {
		return
	}
	r := reach(p, 1).Intersect(clip).Intersect(m.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			k := 1.0
			for i := range p { // cách mỗi cạnh bao xa, dương là ở phía trong
				a, b := p[i], p[(i+1)%3]
				d := ((b.X-a.X)*(float64(y)+0.5-a.Y) - (b.Y-a.Y)*(float64(x)+0.5-a.X)) / math.Hypot(b.X-a.X, b.Y-a.Y)
				k = min(k, math.Copysign(d, d*area)+0.5)
			}
			if k > 0 {
				q := &m.Pix[y*m.W+x]
				*q = blend(*q, c, k)
			}
		}
	}
}

// Even chỉnh điểm b khi người dùng giữ Shift: khung thành vuông hay tròn đều, mũi tên thành ngang, dọc hoặc chéo 45 độ.
func Even(t Tool, a, b Pt) Pt {
	dx, dy := b.X-a.X, b.Y-a.Y
	switch t {
	case Box:
		n := max(math.Abs(dx), math.Abs(dy))
		return Pt{a.X + math.Copysign(n, dx), a.Y + math.Copysign(n, dy)}
	case Arrow:
		s, c := math.Sincos(math.Round(math.Atan2(dy, dx)/(math.Pi/4)) * math.Pi / 4)
		n := dx*c + dy*s
		return Pt{a.X + n*c, a.Y + n*s}
	}
	return b
}
