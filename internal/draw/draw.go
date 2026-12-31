// Package draw vẽ lên ảnh bằng Go thuần: nét khử răng cưa, ô bo góc, che mờ, thu ảnh. Không đụng tới Windows nên cùng một
// đoạn code vẽ lên màn hình, ra file và chạy trong test.
package draw

import (
	"image"
	"math"
	"math/rand/v2"
	"runtime"
	"sync"
)

// Image là ảnh 32 bit, hàng trên trước. Mỗi điểm là 0xAARRGGBB, đúng thứ tự byte của DIB nên Pix trỏ thẳng vào DIB được.
type Image struct {
	Pix  []uint32
	W, H int
}

type Pt struct{ X, Y float64 }

func New(w, h int) *Image { return &Image{make([]uint32, w*h), w, h} }

func (m *Image) Bounds() image.Rectangle { return image.Rect(0, 0, m.W, m.H) }

// Crop chép phần r ra một ảnh riêng.
func (m *Image) Crop(r image.Rectangle) *Image {
	r = r.Intersect(m.Bounds())
	out := New(r.Dx(), r.Dy())
	for y := range out.H {
		copy(out.Pix[y*out.W:][:out.W], m.Pix[(r.Min.Y+y)*m.W+r.Min.X:])
	}
	return out
}

// blend phủ màu c (0xRRGGBB) với độ đục a từ 0 tới 1 lên điểm p.
func blend(p, c uint32, a float64) uint32 {
	under := float64(p>>24) / 255
	total := a + under*(1-a)
	if total <= 0 {
		return 0
	}
	k := a / total // phần của màu mới trong kết quả
	mix := func(s int) uint32 {
		old, now := float64(p>>s&255), float64(c>>s&255)
		return uint32(old+(now-old)*k+0.5) << s
	}
	return uint32(total*255+0.5)<<24 | mix(16) | mix(8) | mix(0)
}

// reach là vùng điểm ảnh mà một nét rộng w đi qua pts có thể chạm tới.
func reach(pts []Pt, w float64) image.Rectangle {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range pts {
		x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
	}
	if len(pts) == 0 {
		return image.Rectangle{}
	}
	m := w/2 + 1
	return image.Rect(int(math.Floor(x0-m)), int(math.Floor(y0-m)), int(math.Ceil(x1+m)), int(math.Ceil(y1+m)))
}

// Stroke vẽ đường gấp khúc qua pts, rộng w, đầu và góc tròn; một điểm thì ra chấm tròn. Cả nét là một lớp duy nhất nên chỗ
// nó tự đè lên mình không đậm hơn, kể cả khi trong suốt. Chỉ đụng tới phần nằm trong clip.
func (m *Image) Stroke(pts []Pt, w float64, c uint32, alpha float64, clip image.Rectangle) {
	r := reach(pts, w).Intersect(clip).Intersect(m.Bounds())
	if r.Empty() {
		return
	}
	half := w/2 + 0.5 // xa đường hơn mức này là không còn dính mực
	row := make([]float64, r.Dx())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		py := float64(y) + 0.5
		lo, hi := r.Max.X, r.Min.X
		for i := range pts {
			a, b := pts[max(i-1, 0)], pts[i]
			dx, dy := b.X-a.X, b.Y-a.Y
			if py < min(a.Y, b.Y)-half || py > max(a.Y, b.Y)+half {
				continue
			}
			t0, t1 := 0.0, 1.0 // chỉ khúc này của đoạn mới đủ gần để chạm tới hàng y
			if dy != 0 {
				t0, t1 = (py-half-a.Y)/dy, (py+half-a.Y)/dy
				t0, t1 = max(min(t0, t1), 0), min(max(t0, t1), 1)
			}
			x0, x1 := a.X+t0*dx, a.X+t1*dx
			from := max(int(math.Floor(min(x0, x1)-half)), r.Min.X)
			to := min(int(math.Ceil(max(x0, x1)+half))+1, r.Max.X)
			for x := from; x < to; x++ {
				ex, ey, k := float64(x)+0.5-a.X, py-a.Y, 0.0
				if n := dx*dx + dy*dy; n > 0 {
					k = min(max((ex*dx+ey*dy)/n, 0), 1)
				}
				ex, ey = ex-k*dx, ey-k*dy
				row[x-r.Min.X] = max(row[x-r.Min.X], half-math.Sqrt(ex*ex+ey*ey))
			}
			lo, hi = min(lo, from), max(hi, to)
		}
		for x := lo; x < hi; x++ {
			if k := row[x-r.Min.X]; k > 0 {
				p := &m.Pix[y*m.W+x]
				*p = blend(*p, c, min(k, 1)*alpha)
				row[x-r.Min.X] = 0
			}
		}
	}
}

// Fill tô ô r, bốn góc bo bán kính radius.
func (m *Image) Fill(r image.Rectangle, radius float64, c uint32, alpha float64, clip image.Rectangle) {
	in := func(v, lo, hi int) float64 { // lấn vào phần góc bao xa; 0 là không nằm ở góc
		return max(float64(lo)+radius-float64(v)-0.5, float64(v)+0.5-float64(hi)+radius, 0)
	}
	d := r.Intersect(clip).Intersect(m.Bounds())
	for y := d.Min.Y; y < d.Max.Y; y++ {
		ey := in(y, r.Min.Y, r.Max.Y)
		for x := d.Min.X; x < d.Max.X; x++ {
			k := 1.0
			if ex := in(x, r.Min.X, r.Max.X); ex > 0 && ey > 0 {
				k = min(max(radius+0.5-math.Hypot(ex, ey), 0), 1)
			}
			if k > 0 {
				p := &m.Pix[y*m.W+x]
				*p = blend(*p, c, k*alpha)
			}
		}
	}
}

// Mosaic che vùng r bằng các ô màu. Màu mỗi ô lấy ngẫu nhiên từ khắp vùng chứ không phải từ chỗ ô đó nằm, nên nhìn vẫn hợp
// màu mà không còn dấu vết nội dung ở đâu; làm mờ hay làm vỡ ô thông thường thì dò ngược lại được. Cùng seed ra cùng một hình.
func (m *Image) Mosaic(r image.Rectangle, seed uint64) {
	r = r.Intersect(m.Bounds())
	if r.Empty() {
		return
	}
	rng := rand.New(rand.NewPCG(seed, 0))
	var pool [256]uint32 // lấy mẫu hết trước khi vẽ đè lên
	for i := range pool {
		pool[i] = m.Pix[(r.Min.Y+rng.IntN(r.Dy()))*m.W+r.Min.X+rng.IntN(r.Dx())]
	}
	cell := min(max(min(r.Dx(), r.Dy())/3, 6), 16)
	for y := r.Min.Y; y < r.Max.Y; y += cell {
		for x := r.Min.X; x < r.Max.X; x += cell {
			const picks = 5
			var sum [3]uint32
			for range picks {
				p := pool[rng.IntN(len(pool))]
				for i := range sum {
					sum[i] += p >> (8 * i) & 255
				}
			}
			m.Fill(image.Rect(x, y, x+cell, y+cell), 0, sum[2]/picks<<16|sum[1]/picks<<8|sum[0]/picks, 1, r)
		}
	}
}

// span: một điểm đích lấy từ những điểm nguồn nào, mỗi điểm góp bao nhiêu phần.
type span struct {
	from int
	w    []float32
}

// spans tính cho các điểm đích từ lo tới hi, khi đoạn đích [d0, d0+dn) ứng với đoạn nguồn [s0, s0+sn).
func spans(lo, hi, d0, dn, s0, sn int) []span {
	out := make([]span, 0, hi-lo)
	k := float64(sn) / float64(dn)
	for v := lo; v < hi; v++ {
		a, b := float64(v-d0)*k, float64(v-d0+1)*k
		s := span{from: s0 + int(a)}
		for i := int(a); i < sn && float64(i) < b; i++ {
			s.w = append(s.w, float32((min(b, float64(i+1))-max(a, float64(i)))/k))
		}
		out = append(out, s)
	}
	return out
}

// Scale vẽ phần sr của src vào ô dr, chỉ trong clip. Thu nhỏ thì lấy trung bình cả phần nguồn mà điểm đích phủ lên nên chữ
// không bị gãy nét; đúng cỡ thì chép y nguyên. Kết quả luôn đục hoàn toàn.
func (m *Image) Scale(dr image.Rectangle, src *Image, sr, clip image.Rectangle) {
	d, sr := dr.Intersect(clip).Intersect(m.Bounds()), sr.Intersect(src.Bounds())
	if d.Empty() || sr.Empty() {
		return
	}
	if dr.Size() == sr.Size() {
		at := sr.Min.Add(d.Min.Sub(dr.Min))
		for y := range d.Dy() {
			copy(m.Pix[(d.Min.Y+y)*m.W+d.Min.X:][:d.Dx()], src.Pix[(at.Y+y)*src.W+at.X:])
		}
		return
	}
	xs := spans(d.Min.X, d.Max.X, dr.Min.X, dr.Dx(), sr.Min.X, sr.Dx())
	ys := spans(d.Min.Y, d.Max.Y, dr.Min.Y, dr.Dy(), sr.Min.Y, sr.Dy())
	x0, end := xs[0].from, xs[len(xs)-1]
	x1 := end.from + len(end.w)
	rows := func(from, to int) {
		sum := make([][3]float32, x1-x0) // các hàng nguồn đã cộng theo chiều dọc
		for y := from; y < to; y++ {
			clear(sum)
			for i, w := range ys[y].w {
				for x, p := range src.Pix[(ys[y].from+i)*src.W+x0:][:x1-x0] {
					s := &sum[x]
					s[0] += w * float32(p&255)
					s[1] += w * float32(p>>8&255)
					s[2] += w * float32(p>>16&255)
				}
			}
			out := m.Pix[(d.Min.Y+y)*m.W+d.Min.X:][:len(xs)]
			for x, sp := range xs {
				var b, g, r float32
				for i, w := range sp.w {
					s := &sum[sp.from-x0+i]
					b, g, r = b+w*s[0], g+w*s[1], r+w*s[2]
				}
				out[x] = 0xFF000000 | uint32(r+0.5)<<16 | uint32(g+0.5)<<8 | uint32(b+0.5)
			}
		}
	}
	var wg sync.WaitGroup
	step := max((len(ys)+runtime.GOMAXPROCS(0)-1)/runtime.GOMAXPROCS(0), 32)
	for y := 0; y < len(ys); y += step {
		wg.Go(func() { rows(y, min(y+step, len(ys))) })
	}
	wg.Wait()
}
