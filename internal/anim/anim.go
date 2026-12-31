// Package anim ghi ảnh động GIF thẳng ra file, từng khung một, nên dài bao nhiêu cũng không tốn thêm RAM.
package anim

import (
	"bufio"
	"compress/lzw"
	"image"
	"io"
	"slices"
	"time"

	"snip/internal/draw"
)

// Writer ghi một ảnh động lặp mãi. Mỗi khung chỉ gồm phần khác khung trước, với bảng màu riêng.
type Writer struct {
	w, h  int
	out   *bufio.Writer
	last  []uint32      // màu gốc của từng điểm vào lần cuối nó được vẽ
	shown time.Duration // khung đang chờ bắt đầu hiện lúc nào
	wait  *frame        // khung chưa ghi vì chưa biết nó đứng bao lâu
	bins  []bin         // đếm màu, xem reduce
	index []uint8       // ô màu -> số thứ tự trong bảng màu
}

type frame struct {
	box     image.Rectangle
	pix     []uint8
	palette []uint32 // số 0 là trong suốt: giữ nguyên khung trước
}

// steady: điểm lệch mỗi kênh không quá chừng này so với lần vẽ trước thì coi như không đổi, để nhiễu do nén video không sinh khung mới.
const steady = 6

// NewWriter bắt đầu một ảnh động cỡ w x h.
func NewWriter(out io.Writer, w, h int) *Writer {
	g := &Writer{w: w, h: h, out: bufio.NewWriter(out), last: make([]uint32, w*h), bins: make([]bin, 1<<18), index: make([]uint8, 1<<18)}
	g.out.WriteString("GIF89a")
	g.out.Write([]byte{byte(w), byte(w >> 8), byte(h), byte(h >> 8), 0, 0, 0})
	g.out.WriteString("\x21\xFF\x0BNETSCAPE2.0\x03\x01\x00\x00\x00") // lặp mãi
	return g
}

// Add thêm khung hình m, bắt đầu hiện lúc at và đứng tới khung sau.
func (g *Writer) Add(m *draw.Image, at time.Duration) error {
	first := g.wait == nil
	var box image.Rectangle
	for y := range g.h {
		now, old := m.Pix[y*g.w:][:g.w], g.last[y*g.w:][:g.w]
		lo, hi := 0, g.w
		if !first {
			for ; lo < hi && same(now[lo], old[lo]); lo++ {
			}
			for ; hi > lo && same(now[hi-1], old[hi-1]); hi-- {
			}
		}
		if lo < hi {
			box = box.Union(image.Rect(lo, y, hi, y+1))
		}
	}
	if box.Empty() {
		return nil
	}
	if err := g.flush(at); err != nil {
		return err
	}
	g.wait, g.shown = g.shrink(m, box, first), at
	return nil
}

func same(a, b uint32) bool {
	if a&0xFFFFFF == b&0xFFFFFF {
		return true
	}
	for s := 0; s < 24; s += 8 {
		if d := int(a>>s&255) - int(b>>s&255); d > steady || d < -steady {
			return false
		}
	}
	return true
}

// shrink rút phần box của m xuống bảng màu; điểm nào không đổi thì để trong suốt.
func (g *Writer) shrink(m *draw.Image, box image.Rectangle, first bool) *frame {
	f := &frame{box: box, pix: make([]uint8, 0, box.Dx()*box.Dy())}
	var used []uint32
	for y := box.Min.Y; y < box.Max.Y; y++ {
		now, old := m.Pix[y*g.w:][box.Min.X:box.Max.X], g.last[y*g.w:][box.Min.X:box.Max.X]
		for x, p := range now {
			if first || !same(p, old[x]) {
				if b := &g.bins[key(p)]; b.add(p) {
					used = append(used, key(p))
				}
			}
		}
	}
	f.palette = g.reduce(used)
	for y := box.Min.Y; y < box.Max.Y; y++ {
		now, old := m.Pix[y*g.w:][box.Min.X:box.Max.X], g.last[y*g.w:][box.Min.X:box.Max.X]
		for x, p := range now {
			if first || !same(p, old[x]) {
				f.pix, old[x] = append(f.pix, g.index[key(p)]), p
			} else {
				f.pix = append(f.pix, 0)
			}
		}
	}
	return f
}

// flush ghi khung đang chờ, cho nó đứng tới lúc until.
func (g *Writer) flush(until time.Duration) error {
	if g.wait == nil {
		return nil
	}
	cs := func(d time.Duration) int { return int((d + 5*time.Millisecond) / (10 * time.Millisecond)) } // làm tròn từng mốc, không làm tròn từng quãng
	hold := cs(until) - cs(g.shown)
	f := g.wait
	for ; hold > 65535; hold -= 65535 { // đứng quá lâu thì chêm khung trong suốt
		g.write(f, 65535)
		f = &frame{box: image.Rect(0, 0, 1, 1), pix: []uint8{0}, palette: []uint32{0}}
	}
	g.write(f, hold)
	return g.out.Flush()
}

func (g *Writer) write(f *frame, hold int) {
	word := func(v int) []byte { return []byte{byte(v), byte(v >> 8)} }
	bits := 1 // bảng màu dài 2^bits
	for 1<<bits < len(f.palette) {
		bits++
	}
	g.out.Write([]byte{0x21, 0xF9, 4, 1<<2 | 1}) // khung sau vẽ đè lên khung này; có màu trong suốt
	g.out.Write(append(word(hold), 0, 0))
	g.out.WriteByte(0x2C)
	for _, v := range [...]int{f.box.Min.X, f.box.Min.Y, f.box.Dx(), f.box.Dy()} {
		g.out.Write(word(v))
	}
	g.out.WriteByte(0x80 | byte(bits-1))
	for i := range 1 << bits {
		var c uint32
		if i < len(f.palette) {
			c = f.palette[i]
		}
		g.out.Write([]byte{byte(c >> 16), byte(c >> 8), byte(c)})
	}
	lit := max(bits, 2)
	g.out.WriteByte(byte(lit))
	b := &blocks{out: g.out}
	z := lzw.NewWriter(b, lzw.LSB, lit)
	z.Write(f.pix)
	z.Close()
	b.end()
}

// Close ghi nốt; ảnh động dài tới end.
func (g *Writer) Close(end time.Duration) error {
	if err := g.flush(end); err != nil {
		return err
	}
	g.out.WriteByte(0x3B)
	return g.out.Flush()
}

// blocks cắt dữ liệu thành các khúc không quá 255 byte, mỗi khúc có một byte độ dài đứng trước.
type blocks struct {
	out *bufio.Writer
	buf [255]byte
	n   int
}

func (b *blocks) Write(p []byte) (int, error) {
	for _, c := range p {
		b.buf[b.n] = c
		if b.n++; b.n == len(b.buf) {
			b.send()
		}
	}
	return len(p), nil
}

func (b *blocks) send() {
	b.out.WriteByte(byte(b.n))
	b.out.Write(b.buf[:b.n])
	b.n = 0
}

func (b *blocks) end() {
	if b.n > 0 {
		b.send()
	}
	b.out.WriteByte(0)
}

// ---- rút màu ----

// bin gom những màu gần y hệt nhau (chung sáu bit đầu ở mỗi kênh): đếm theo ô nhanh hơn hẳn đếm từng màu.
type bin struct{ n, r, g, b uint32 }

func key(p uint32) uint32 { return p>>18&63<<12 | p>>10&63<<6 | p>>2&63 }

// add tính thêm điểm màu p; trả true nếu ô này vừa được dùng lần đầu.
func (b *bin) add(p uint32) bool {
	b.n++
	b.r, b.g, b.b = b.r+p>>16&255, b.g+p>>8&255, b.b+p&255
	return b.n == 1
}

func (b *bin) colour() uint32 {
	h := b.n / 2
	return (b.r+h)/b.n<<16 | (b.g+h)/b.n<<8 | (b.b+h)/b.n
}

// reduce chọn bảng màu cho các ô đã dùng, điền index rồi dọn các ô cho lần sau. Màu hay gặp giữ nguyên, phần còn lại chia đôi dần
// theo kênh trải rộng nhất.
func (g *Writer) reduce(used []uint32) (palette []uint32) {
	const most = 255 // chừa số 0 cho trong suốt
	palette = []uint32{0}
	slices.SortFunc(used, func(a, b uint32) int {
		if d := int(g.bins[b].n) - int(g.bins[a].n); d != 0 {
			return d
		}
		return int(a) - int(b)
	})
	exact := len(used)
	if exact > most {
		exact = most * 2 / 3
	}
	for _, k := range used[:exact] {
		g.index[k] = uint8(len(palette))
		palette = append(palette, g.bins[k].colour())
	}
	groups := [][]uint32{used[exact:]}
	for len(used) > exact && len(groups) < most-exact {
		best, widest, shift := -1, uint32(0), 0
		for i, l := range groups {
			for s := 0; s < 18; s += 6 {
				lo, hi := uint32(63), uint32(0)
				for _, k := range l {
					lo, hi = min(lo, k>>s&63), max(hi, k>>s&63)
				}
				if hi > lo && hi-lo > widest {
					best, widest, shift = i, hi-lo, s
				}
			}
		}
		if best < 0 {
			break
		}
		l := groups[best]
		slices.SortFunc(l, func(a, b uint32) int { return int(a>>shift&63) - int(b>>shift&63) })
		groups[best] = l[:len(l)/2]
		groups = append(groups, l[len(l)/2:])
	}
	for _, l := range groups {
		if len(l) == 0 {
			continue
		}
		var sum bin
		for _, k := range l {
			b := g.bins[k]
			sum.n, sum.r, sum.g, sum.b = sum.n+b.n, sum.r+b.r, sum.g+b.g, sum.b+b.b
			g.index[k] = uint8(len(palette))
		}
		palette = append(palette, sum.colour())
	}
	for _, k := range used {
		g.bins[k] = bin{}
	}
	return
}
