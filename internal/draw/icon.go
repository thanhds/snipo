package draw

import (
	"image"
	"math"
)

type Icon int

// Bảy biểu tượng đầu theo đúng thứ tự của Tool.
const (
	IconPen Icon = iota
	IconArrow
	IconBox
	IconMarker
	IconBlur
	IconCrop
	IconType
	IconUndo
	IconRedo
	IconDone
	IconText
	IconQR
	IconPlay
	IconGIF
	IconPlate
	IconCopy
	IconCount
)

// arc là cung tròn từ góc a tới góc b (độ, 0 là sang phải, 90 là xuống dưới).
func arc(cx, cy, r, a, b float64) (out []Pt) {
	const n = 20
	for i := range n + 1 {
		s, c := math.Sincos((a + (b-a)*float64(i)/n) * math.Pi / 180)
		out = append(out, Pt{cx + r*c, cy + r*s})
	}
	return
}

// icons vẽ trên lưới 24 x 24, mỗi biểu tượng gồm vài đường.
var icons = func() (l [IconCount][][]Pt) {
	l[IconPen] = [][]Pt{{{4, 20}, {5.2, 15.6}, {16.2, 4.6}, {19.4, 7.8}, {8.4, 18.8}, {4, 20}}, {{13.4, 7.4}, {16.6, 10.6}}}
	l[IconArrow] = [][]Pt{{{6, 18}, {18, 6}}, {{9, 6}, {18, 6}, {18, 15}}}
	l[IconBox] = [][]Pt{{{4, 6}, {20, 6}, {20, 18}, {4, 18}, {4, 6}}}
	l[IconMarker] = [][]Pt{{{8, 11.5}, {15, 4}, {19.5, 8.5}, {12, 15.5}, {8, 11.5}}, {{8, 11.5}, {6.5, 17}, {12, 15.5}}, {{4, 21}, {20, 21}}}
	drop := append([]Pt{{12, 3}}, arc(12, 14.5, 6, -30, 210)...)
	l[IconBlur] = [][]Pt{append(drop, Pt{12, 3})}
	l[IconCrop] = [][]Pt{{{6.5, 2.5}, {6.5, 17.5}, {21.5, 17.5}}, {{2.5, 6.5}, {17.5, 6.5}, {17.5, 21.5}}}
	l[IconType] = [][]Pt{{{5, 7.5}, {5, 4.5}, {19, 4.5}, {19, 7.5}}, {{12, 4.5}, {12, 19.5}}, {{9, 19.5}, {15, 19.5}}}
	back := append([]Pt{{4, 8.5}}, arc(14.5, 14, 5.5, -90, 90)...)
	l[IconUndo] = [][]Pt{{{8.5, 4}, {4, 8.5}, {8.5, 13}}, append(back, Pt{9.5, 19.5})}
	for _, line := range l[IconUndo] {
		var m []Pt
		for _, p := range line {
			m = append(m, Pt{24 - p.X, p.Y})
		}
		l[IconRedo] = append(l[IconRedo], m)
	}
	l[IconDone] = [][]Pt{{{5, 12.5}, {10, 17.5}, {19.5, 7}}}
	l[IconText] = [][]Pt{{{3.5, 7.5}, {3.5, 3.5}, {7.5, 3.5}}, {{16.5, 3.5}, {20.5, 3.5}, {20.5, 7.5}}, {{20.5, 16.5}, {20.5, 20.5}, {16.5, 20.5}}, {{7.5, 20.5}, {3.5, 20.5}, {3.5, 16.5}},
		{{7.5, 8.5}, {14.5, 8.5}}, {{7.5, 12}, {16.5, 12}}, {{7.5, 15.5}, {12.5, 15.5}}}
	box := func(x, y, n float64) []Pt { return []Pt{{x, y}, {x + n, y}, {x + n, y + n}, {x, y + n}, {x, y}} }
	l[IconQR] = [][]Pt{box(3.5, 3.5, 6), box(14.5, 3.5, 6), box(3.5, 14.5, 6), {{14.5, 14.5}, {14.5, 17}}, {{17.5, 14.5}, {20.5, 14.5}}, {{20.5, 17.5}, {20.5, 20.5}}, {{14.5, 20.5}, {17, 20.5}}, {{17.5, 17.5}, {17.5, 17.5}}}
	l[IconPlay] = [][]Pt{{{8, 5}, {19, 12}, {8, 19}, {8, 5}}}
	l[IconGIF] = [][]Pt{append(append([]Pt{}, arc(6, 12, 4, -45, -315)...), Pt{8.8, 12.2}, Pt{6.4, 12.2}), {{13, 8}, {13, 16}}, {{21.5, 8}, {17, 8}, {17, 16}}, {{17, 12}, {20.5, 12}}}
	l[IconPlate] = [][]Pt{append(append(append(append(arc(6.5, 6.5, 3, 180, 270), arc(17.5, 6.5, 3, 270, 360)...), arc(17.5, 17.5, 3, 0, 90)...), arc(6.5, 17.5, 3, 90, 180)...), Pt{3.5, 6.5}),
		{{8.5, 8.5}, {15.5, 8.5}}, {{12, 8.5}, {12, 16}}}
	l[IconCopy] = [][]Pt{{{9, 9}, {20, 9}, {20, 20}, {9, 20}, {9, 9}}, {{5.5, 15}, {4, 15}, {4, 4}, {15, 4}, {15, 5.5}}}
	return
}()

// Icon vẽ biểu tượng i vào ô vuông cạnh size có góc trái trên ở (x, y), nét rộng w.
func (m *Image) Icon(i Icon, x, y, size, w float64, c uint32, clip image.Rectangle) {
	for _, line := range icons[i] {
		pts := make([]Pt, len(line))
		for j, p := range line {
			pts[j] = Pt{x + p.X*size/24, y + p.Y*size/24}
		}
		m.Stroke(pts, w, c, 1, clip)
	}
}
