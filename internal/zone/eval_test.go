package zone

import (
	"encoding/json"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"snip/internal/draw"
)

// TestEval chấm bộ dò trên ảnh thật, để chỉnh các hằng số. Chỉ chạy khi được gọi:
//
//	node tools/zones/shoot.mjs <thư mục>
//	ZONES=<thư mục> go test ./internal/zone -run Eval -v -count=1
//
// Mỗi ảnh PNG trong thư mục ra thêm một ảnh map-*.png: mỗi điểm tô theo vùng sẽ được chọn sẵn khi trỏ vào đó. Ảnh nào có file
// .json cùng tên (toạ độ các phần tử của trang) thì được chấm: "khung thật" là phần tử nhìn thấy rõ cả bốn cạnh trên ảnh,
// "tới được" là có trong các lớp vùng khi trỏ vào nó, "chọn sẵn" là khỏi phải lăn chuột. Bỏ ảnh chụp cửa sổ của mình vào
// cũng được, chỉ là không có điểm.
func TestEval(t *testing.T) {
	dir := os.Getenv("ZONES")
	if dir == "" {
		t.Skip("đặt ZONES để chấm")
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.png"))
	var all, reached, chosen int
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".png")
		if strings.HasPrefix(name, "map-") {
			continue
		}
		m := readPNG(t, file)
		start := time.Now()
		zones := Find(m, m.Bounds())
		took := time.Since(start)
		paint(t, m, zones, filepath.Join(dir, "map-"+name+".png"))

		var boxes [][4]int
		b, _ := os.ReadFile(strings.TrimSuffix(file, ".png") + ".json")
		json.Unmarshal(b, &boxes)
		var truth []image.Rectangle
		for _, e := range boxes {
			r := image.Rect(e[0], e[1], e[2], e[3])
			if r.Dx() >= 200 && r.Dy() >= 80 && !close(r, m.Bounds(), 4) && edged(m, r) &&
				!slices.ContainsFunc(truth, func(o image.Rectangle) bool { return close(o, r, 4) }) {
				truth = append(truth, r)
			}
		}
		rng, hit, first := rand.New(rand.NewPCG(3, 4)), 0, 0
		var missed []image.Rectangle
		for _, r := range truth {
			n, in, top := 0, 0, 0
			for range 400 { // chỉ hỏi những điểm thuộc về chính r, không thuộc khung nào nhỏ hơn nằm trong nó
				p := image.Pt(r.Min.X+rng.IntN(r.Dx()), r.Min.Y+rng.IntN(r.Dy()))
				if n == 40 || slices.ContainsFunc(truth, func(o image.Rectangle) bool { return o != r && o.In(r) && p.In(o) }) {
					continue
				}
				n++
				if i := slices.IndexFunc(at(zones, p), func(z image.Rectangle) bool { return close(z, r, 5) }); i >= 0 {
					in++
					if i == 0 {
						top++
					}
				}
			}
			if in*2 > n {
				hit++
			} else {
				missed = append(missed, r)
			}
			if top*2 > n {
				first++
			}
		}
		t.Logf("%-20s %3d ms  %3d vùng  khung thật %2d, tới được %2d, chọn sẵn %2d  hụt %v", name, took.Milliseconds(), len(zones), len(truth), hit, first, missed)
		all, reached, chosen = all+len(truth), reached+hit, chosen+first
	}
	if all > 0 {
		t.Logf("%d khung thật: tới được %d%%, chọn sẵn %d%%", all, reached*100/all, chosen*100/all)
	}
}

// edged: cả bốn cạnh của r đều thấy được trên ảnh, tức hai bên cạnh khác màu nhau gần hết chiều dài, hoặc cạnh trùng mép ảnh.
func edged(m *draw.Image, r image.Rectangle) bool {
	side := func(v, limit, from, to, along, across int) bool {
		skip := min(24, (to-from)/4)       // góc bo
		for at := v - 1; at <= v+1; at++ { // toạ độ đã làm tròn nên có thể lệch một điểm
			if at <= 1 || at >= limit-1 {
				return true
			}
			n := 0
			for i := from + skip; i < to-skip; i++ {
				if p := at*across + i*along; !same(m.Pix[p], m.Pix[p-across]) {
					n++
				}
			}
			if n*10 >= (to-from-2*skip)*9 {
				return true
			}
		}
		return false
	}
	return side(r.Min.Y, m.H, r.Min.X, r.Max.X, 1, m.W) && side(r.Max.Y, m.H, r.Min.X, r.Max.X, 1, m.W) &&
		side(r.Min.X, m.W, r.Min.Y, r.Max.Y, m.W, 1) && side(r.Max.X, m.W, r.Min.Y, r.Max.Y, m.W, 1)
}

func readPNG(t *testing.T, file string) *draw.Image {
	h, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	p, err := png.Decode(h)
	if err != nil {
		t.Fatal(file, err)
	}
	m := draw.New(p.Bounds().Dx(), p.Bounds().Dy())
	for i := range m.Pix {
		r, g, b, _ := p.At(p.Bounds().Min.X+i%m.W, p.Bounds().Min.Y+i/m.W).RGBA()
		m.Pix[i] = 0xFF000000 | r>>8<<16 | g>>8<<8 | b>>8
	}
	return m
}

// paint tô mỗi điểm của m theo vùng chọn sẵn của nó rồi ghi ra file.
func paint(t *testing.T, m *draw.Image, zones []image.Rectangle, file string) {
	out := image.NewNRGBA(m.Bounds())
	owner := make([]int, len(m.Pix))
	for i := len(zones) - 1; i >= 0; i-- { // lớn trước, nhỏ đè lên
		if z := zones[i]; z.Dx() >= 200 && z.Dy() >= 80 {
			for y := z.Min.Y; y < z.Max.Y; y++ {
				for x := z.Min.X; x < z.Max.X; x++ {
					owner[y*m.W+x] = i + 1
				}
			}
		}
	}
	for i, p := range m.Pix {
		c, k := p, owner[i]
		if k > 0 {
			tint := uint32(k) * 0x9E3779 // mỗi vùng một màu bất kỳ
			c = p>>1&0x7F7F7F + p>>2&0x3F3F3F + tint>>2&0x3F3F3F
		}
		if i%m.W > 0 && owner[i-1] != k || i >= m.W && owner[i-m.W] != k {
			c = 0xFF0000
		}
		copy(out.Pix[i*4:], []byte{byte(c >> 16), byte(c >> 8), byte(c), 255})
	}
	h, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(h, out); err != nil {
		t.Fatal(err)
	}
}
