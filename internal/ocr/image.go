package ocr

import (
	"cmp"
	"image"
	"math"
	"slices"
	"strings"

	"github.com/makiuchi-d/gozxing"
	multiqr "github.com/makiuchi-d/gozxing/multi/qrcode"

	"snip/internal/draw"
)

// Gray đổi ảnh chụp ra ảnh xám.
func Gray(m *draw.Image) *image.Gray {
	g := image.NewGray(m.Bounds())
	for i, p := range m.Pix {
		g.Pix[i] = byte((114*(p&255) + 587*(p>>8&255) + 299*(p>>16&255) + 500) / 1000)
	}
	return g
}

// QR đọc mọi mã QR có tâm nằm trong within, mỗi mã một dòng theo thứ tự đọc; "" khi không có. g nên rộng hơn within một chút: người
// ta hay kéo sát, thậm chí lẹm vào mã, mà mất một góc là không đọc được nữa.
func QR(g *image.Gray, within image.Rectangle) string {
	for _, k := range []float64{1, 2, 3} { // mã nhỏ trên màn hình chỉ được một hai điểm ảnh mỗi ô, phải phóng to
		if n := float64(len(g.Pix)); k > 1 && n*k*k > 6e6 {
			break
		}
		v := g
		if k > 1 {
			v = Zoom(g, k)
		}
		if codes := scan(v, func(x, y float64) bool { return image.Pt(int(x/k), int(y/k)).In(within) }); len(codes) > 0 {
			return strings.Join(codes, "\n")
		}
	}
	return ""
}

// scan tìm mã có tâm thoả keep. Thử cả bản đảo màu cho mã nền tối, và luôn thêm lề trắng: chuẩn QR đòi lề rộng bốn ô, còn ảnh cắt
// ra từ màn hình thì không có.
func scan(g *image.Gray, keep func(x, y float64) bool) (texts []string) {
	type code struct {
		text string
		x, y float64
	}
	var found []code
	w, h := g.Rect.Dx(), g.Rect.Dy()
	pad := max(min(w, h)/8, 16)
	for _, flip := range []byte{0, 255} {
		framed := image.NewGray(image.Rect(0, 0, w+2*pad, h+2*pad))
		for i := range framed.Pix {
			framed.Pix[i] = 255
		}
		for y := range h {
			row := framed.Pix[(y+pad)*framed.Stride+pad:]
			for x, v := range g.Pix[y*g.Stride:][:w] {
				row[x] = v ^ flip
			}
		}
		src := gozxing.NewLuminanceSourceFromImage(framed)
		for _, b := range []gozxing.Binarizer{gozxing.NewHybridBinarizer(src), gozxing.NewGlobalHistgramBinarizer(src)} {
			bmp, err := gozxing.NewBinaryBitmap(b)
			if err != nil {
				continue
			}
			rs, _ := multiqr.NewQRCodeMultiReader().DecodeMultiple(bmp, map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true})
			for _, r := range rs {
				ps := r.GetResultPoints() // ba ô vuông ở góc: dưới trái, trên trái, trên phải
				if len(ps) < 3 {
					continue
				}
				c := code{r.GetText(), (ps[0].GetX()+ps[2].GetX())/2 - float64(pad), (ps[0].GetY()+ps[2].GetY())/2 - float64(pad)}
				if keep(c.x, c.y) && !slices.ContainsFunc(found, func(o code) bool { return o.text == c.text }) {
					found = append(found, c)
				}
			}
		}
	}
	slices.SortFunc(found, func(a, b code) int {
		if d := a.y - b.y; d > 40 || d < -40 { // lệch nhau ít thì coi như cùng hàng
			return cmp.Compare(a.y, b.y)
		}
		return cmp.Compare(a.x, b.x)
	})
	for _, c := range found {
		texts = append(texts, c.text)
	}
	return texts
}

// prepare đưa ảnh về dạng Tesseract đọc tốt và nhanh nhất: chữ sẫm nền sáng, tương phản tối đa, to gấp ba so với màn hình 100%.
func prepare(g *image.Gray, scale float64) *image.Gray {
	k := 3 / scale
	if n := float64(g.Rect.Dx() * g.Rect.Dy()); n*k*k > 5e6 { // vùng lớn: to hơn nữa chỉ chậm thêm
		k = max(2/scale, 1)
	}
	out := Zoom(g, k)
	var hist [256]int
	for _, v := range out.Pix {
		hist[v]++
	}
	lo, hi, bg := 255, 0, 0
	for v, n := range hist {
		if n > 0 {
			lo, hi = min(lo, v), max(hi, v)
		}
		if n > hist[bg] {
			bg = v
		}
	}
	var to [256]byte
	for v := range to {
		if hi > lo {
			to[v] = byte(min(max(v-lo, 0)*255/(hi-lo), 255))
		}
		if bg < 128 {
			to[v] = 255 - to[v]
		}
	}
	for i, v := range out.Pix {
		out.Pix[i] = to[v]
	}
	return out
}

// Zoom phóng ảnh xám lên k lần bằng nội suy bậc ba, để nét chữ mịn chứ không vỡ thành bậc thang.
func Zoom(g *image.Gray, k float64) *image.Gray {
	w, h := g.Rect.Dx(), g.Rect.Dy()
	nw, nh := max(int(float64(w)*k), 1), max(int(float64(h)*k), 1)
	// taps: mỗi điểm mới lấy từ 4 điểm cũ nào, với trọng số bao nhiêu (Catmull-Rom).
	type tap struct {
		at [4]int
		w  [4]float32
	}
	taps := func(n, to int) []tap {
		o := make([]tap, to)
		for i := range o {
			c := (float64(i)+0.5)*float64(n)/float64(to) - 0.5
			f := int(math.Floor(c))
			t := float32(c - float64(f))
			o[i].w = [4]float32{t * (t*(1-t/2) - 0.5), 1 + t*t*(1.5*t-2.5), t * (0.5 + t*(2-1.5*t)), t * t * (t - 1) / 2}
			for j := range 4 {
				o[i].at[j] = min(max(f-1+j, 0), n-1)
			}
		}
		return o
	}
	wide := make([]float32, nw*h) // ngang trước, dọc sau
	for y, xs := 0, taps(w, nw); y < h; y++ {
		src, dst := g.Pix[y*g.Stride:y*g.Stride+w], wide[y*nw:(y+1)*nw]
		for x := range dst {
			t := &xs[x]
			dst[x] = t.w[0]*float32(src[t.at[0]]) + t.w[1]*float32(src[t.at[1]]) + t.w[2]*float32(src[t.at[2]]) + t.w[3]*float32(src[t.at[3]])
		}
	}
	o := image.NewGray(image.Rect(0, 0, nw, nh))
	for y, t := range taps(h, nh) {
		a, b, c, d := wide[t.at[0]*nw:][:nw], wide[t.at[1]*nw:][:nw], wide[t.at[2]*nw:][:nw], wide[t.at[3]*nw:][:nw]
		dst := o.Pix[y*nw:][:nw]
		for x := range dst {
			dst[x] = byte(min(max(t.w[0]*a[x]+t.w[1]*b[x]+t.w[2]*c[x]+t.w[3]*d[x], 0), 255) + 0.5)
		}
	}
	return o
}
