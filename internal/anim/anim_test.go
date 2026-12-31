package anim

import (
	"bytes"
	"image"
	stddraw "image/draw"
	"image/gif"
	"math/rand/v2"
	"testing"
	"time"

	"snip/internal/draw"
)

// watch giải mã GIF bằng thư viện chuẩn rồi dựng lại từng khung như một trình xem, kèm lúc khung đó bắt đầu hiện.
func watch(t *testing.T, b []byte) (g *gif.GIF, frames []*draw.Image, starts []time.Duration, end time.Duration) {
	t.Helper()
	g, err := gif.DecodeAll(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	screen := image.NewNRGBA(image.Rect(0, 0, g.Config.Width, g.Config.Height))
	for i, m := range g.Image {
		stddraw.Draw(screen, m.Bounds(), m, m.Bounds().Min, stddraw.Over)
		f := draw.New(g.Config.Width, g.Config.Height)
		for k := range f.Pix {
			f.Pix[k] = 0xFF000000 | uint32(screen.Pix[k*4])<<16 | uint32(screen.Pix[k*4+1])<<8 | uint32(screen.Pix[k*4+2])
		}
		frames, starts = append(frames, f), append(starts, end)
		end += time.Duration(g.Delay[i]) * 10 * time.Millisecond
	}
	return
}

// off là độ lệch màu trung bình và lớn nhất ở mỗi kênh.
func off(a, b *draw.Image) (mean float64, worst int) {
	sum := 0
	for i, p := range a.Pix {
		for s := 0; s < 24; s += 8 {
			d := int(p>>s&255) - int(b.Pix[i]>>s&255)
			d = max(d, -d)
			sum, worst = sum+d, max(worst, d)
		}
	}
	return float64(sum) / float64(len(a.Pix)*3), worst
}

func flat(w, h int, c uint32) *draw.Image {
	m := draw.New(w, h)
	m.Fill(m.Bounds(), 0, c, 1, m.Bounds())
	return m
}

func encode(t *testing.T, w, h int, frames []*draw.Image, at func(i int) time.Duration) []byte {
	t.Helper()
	var b bytes.Buffer
	g := NewWriter(&b, w, h)
	for i, m := range frames {
		if err := g.Add(m, at(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.Close(at(len(frames))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Giao diện phẳng có vài thứ chuyển động: dựng lại phải ra đúng hình ở đúng lúc.
func TestLooksRight(t *testing.T) {
	const w, h, n = 320, 200, 40
	var src []*draw.Image
	for i := range n {
		m := flat(w, h, 0xF5F6F4)
		m.Fill(image.Rect(20, 20, 200, 90), 8, 0x1F8A70, 1, m.Bounds())
		m.Fill(image.Rect(i*6, 120, i*6+50, 160), 6, 0xE03030, 1, m.Bounds())
		m.Stroke([]draw.Pt{{X: 10, Y: 190}, {X: float64(10 + i*7), Y: 170}}, 3, 0x334155, 1, m.Bounds())
		src = append(src, m)
	}
	at := func(i int) time.Duration { return time.Duration(i) * time.Second / 12 } // 8,33 phần trăm giây: không chẵn
	g, got, starts, end := watch(t, encode(t, w, h, src, at))
	if len(got) != n || g.LoopCount != 0 {
		t.Fatalf("%d khung, lặp %d", len(got), g.LoopCount)
	}
	for i := range got {
		if d := starts[i] - at(i); d < -6*time.Millisecond || d > 6*time.Millisecond { // GIF chỉ tính được tới 10 ms, nhưng không được dồn sai số
			t.Fatalf("khung %d hiện lúc %v, muốn %v", i, starts[i], at(i))
		}
		if mean, worst := off(got[i], src[i]); mean > 1.5 || worst > 24 {
			t.Fatalf("khung %d lệch màu trung bình %.1f, lớn nhất %d", i, mean, worst)
		}
	}
	if d := end - at(n); d < -6*time.Millisecond || d > 6*time.Millisecond {
		t.Errorf("dài %v, muốn %v", end, at(n))
	}
}

// Ảnh nhiều màu hơn hẳn 255: màu bị rút gọn nhưng vẫn phải gần.
func TestManyColours(t *testing.T) {
	const w, h = 256, 256
	m := draw.New(w, h)
	for i := range m.Pix {
		x, y := uint32(i%w), uint32(i/w)
		m.Pix[i] = 0xFF000000 | x<<16 | y<<8 | (x+y)/2
	}
	_, got, _, _ := watch(t, encode(t, w, h, []*draw.Image{m}, func(i int) time.Duration { return time.Duration(i) * time.Second }))
	if mean, _ := off(got[0], m); mean > 7 {
		t.Errorf("lệch màu trung bình %.1f", mean)
	}
}

// Màn hình đứng yên, chỉ có nhiễu nhẹ do nén video: không sinh khung mới. Chỉ một góc đổi thì chỉ ghi góc đó.
func TestOnlyChanges(t *testing.T) {
	const w, h = 640, 400
	rng := rand.New(rand.NewPCG(1, 2))
	base := flat(w, h, 0x808890)
	base.Fill(image.Rect(100, 100, 300, 200), 0, 0x203040, 1, base.Bounds())
	var src []*draw.Image
	for i := range 30 {
		m := base.Crop(base.Bounds())
		for k := range m.Pix {
			if rng.IntN(3) == 0 {
				m.Pix[k] += 0x020103
			}
		}
		if i >= 20 {
			m.Fill(image.Rect(600, 10, 620, 30), 0, 0xFFFFFF, 1, m.Bounds())
		}
		src = append(src, m)
	}
	b := encode(t, w, h, src, func(i int) time.Duration { return time.Duration(i) * 100 * time.Millisecond })
	g, _, starts, end := watch(t, b)
	if len(g.Image) != 2 || starts[1] != 2*time.Second || end != 3*time.Second {
		t.Fatalf("%d khung, bắt đầu %v, dài %v", len(g.Image), starts, end)
	}
	if r := g.Image[1].Bounds(); !r.In(image.Rect(598, 8, 622, 32)) {
		t.Errorf("chỉ đổi một góc mà ghi cả vùng %v", r)
	}
}

// Đứng yên rất lâu: GIF chỉ ghi được tối đa 655 giây cho một khung.
func TestVeryLongPause(t *testing.T) {
	m := flat(8, 8, 0x123456)
	_, _, _, end := watch(t, encode(t, 8, 8, []*draw.Image{m}, func(i int) time.Duration { return time.Duration(i) * 1500 * time.Second }))
	if end != 1500*time.Second {
		t.Errorf("dài %v, muốn 25 phút", end)
	}
}

type full struct{ left int }

func (f *full) Write(b []byte) (int, error) {
	if f.left -= len(b); f.left < 0 {
		return 0, bytes.ErrTooLarge
	}
	return len(b), nil
}

func TestDiskFull(t *testing.T) {
	g := NewWriter(&full{2000}, 200, 200)
	var err error
	for i := 0; i < 50 && err == nil; i++ {
		m := draw.New(200, 200)
		for k := range m.Pix {
			m.Pix[k] = uint32(k*(i+3)) & 0xFFFFFF
		}
		err = g.Add(m, time.Duration(i)*time.Second)
	}
	if err == nil {
		err = g.Close(time.Minute)
	}
	if err == nil {
		t.Error("đĩa đầy mà không báo lỗi")
	}
}
