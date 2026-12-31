package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"snip/internal/draw"
)

// pressAt bấm một cái vào điểm p của cửa sổ vẽ (toạ độ cửa sổ).
func (e *editor) pressAt(p image.Point) {
	lp := uintptr(uint16(p.X)) | uintptr(uint16(p.Y))<<16
	user("SendMessageW", e.hwnd, wmLDown, 1, lp)
	user("SendMessageW", e.hwnd, wmLUp, 0, lp)
}

// choice là tâm của ô (cột, hàng) trong bảng chọn đang mở.
func (e *editor) choice(t *testing.T, col, row int) image.Point {
	t.Helper()
	i := slices.IndexFunc(e.buttons, func(b button) bool { return b.menu != 0 && b.menu == e.menu && b.cell == image.Pt(col, row) })
	if i < 0 || e.buttons[i].box.Empty() || !e.buttons[i].box.In(e.menuBox()) || !e.menuBox().In(e.back.Bounds()) {
		t.Fatalf("ô %d,%d không nằm trong bảng đang mở (%v)", col, row, e.menuBox())
	}
	b := e.buttons[i].box
	return b.Min.Add(b.Max).Div(2)
}

func TestStyleMenu(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	e := b.edit(image.Rect(40, 30, 140, 90)) // ảnh bé: bảng vẫn phải lọt trong cửa sổ
	b.ui(func() {
		arrow, box := e.buttons[draw.Arrow].box, e.buttons[draw.Box].box
		mid := func(r image.Rectangle) image.Point { return r.Min.Add(image.Pt(10, r.Dy()/2)) }

		// Bấm thân nút thì chỉ cầm công cụ; bấm dấu bên phải, hoặc bấm lại nút đang cầm, thì mở bảng.
		e.pressAt(mid(arrow))
		if e.tool != draw.Arrow || e.menu != 0 {
			t.Fatalf("bấm nút mũi tên: công cụ %d, bảng %d", e.tool, e.menu)
		}
		e.pressAt(mid(arrow))
		if e.menu != draw.Arrow {
			t.Fatal("bấm lại nút đang cầm phải mở bảng")
		}
		e.pressAt(mid(arrow))
		if e.menu != 0 {
			t.Fatal("bấm lần nữa phải đóng bảng")
		}
		e.pressAt(image.Pt(box.Max.X-5, mid(box).Y))
		if e.tool != draw.Box || e.menu != draw.Box {
			t.Fatalf("bấm dấu mở bảng của khung: công cụ %d, bảng %d", e.tool, e.menu)
		}

		// Chọn nhiều thứ liền nhau mà bảng vẫn mở.
		e.pressAt(e.choice(t, 2, 0)) // elip
		e.pressAt(e.choice(t, 1, 1)) // nét đứt
		e.pressAt(e.choice(t, 2, 2)) // đậm
		if s := e.a.styles[draw.Box]; e.menu != draw.Box || s != (style{shape: draw.Ellipse, dash: draw.Dashed, weight: 2}) {
			t.Errorf("chọn ra %+v, bảng %d", s, e.menu)
		}
		if e.a.styles[draw.Arrow] != (style{}) {
			t.Error("chọn kiểu khung mà mũi tên đổi theo")
		}
		e.key(vkEscape, false, false)
		if e.menu != 0 || !visible(e.hwnd) {
			t.Error("Esc khi bảng đang mở chỉ được đóng bảng")
		}
		e.openMenu(draw.Box)
	})

	// Bấm ra ảnh là vẽ luôn và bảng tự đóng.
	b.sweep(e, image.Pt(10, 50), image.Pt(90, 58))
	b.ui(func() {
		if e.menu != 0 || e.doc.Top() == 0 {
			t.Fatal("bấm ra ảnh phải đóng bảng và vẽ luôn")
		}
		op := e.a.styled(draw.Op{Tool: draw.Box}, e.width)
		if op.Width != 2*e.width || op.Shape != draw.Ellipse {
			t.Errorf("nét vẽ ra %+v", op)
		}
		if inked(e, e.live, image.Rect(5, 45, 12, 47)) != 0 || inked(e, e.live, e.live.Bounds()) == 0 {
			t.Error("elip không được chạm góc")
		}
	})

	// Giữ Shift thì ra hình tròn.
	b.ui(func() { e.key('Z', true, false); shiftDown = func() bool { return true } })
	b.sweep(e, image.Pt(20, 5), image.Pt(60, 12))
	b.ui(func() {
		shiftDown = func() bool { return false }
		if inked(e, e.live, image.Rect(0, 38, 100, 60)) == 0 {
			t.Error("giữ Shift mà hình vẫn dẹt")
		}
		e.kept = e.doc.Top()
		e.close()
	})

	// Cửa sổ sau nhớ kiểu cũ.
	e = b.edit(image.Rect(40, 30, 440, 330))
	b.ui(func() {
		if e.a.styles[draw.Box].shape != draw.Ellipse {
			t.Error("quên kiểu đã chọn")
		}
	})
}

// Ảnh giao diện của hai bảng chọn: SNIP_LOOK=<thư mục> go test . -run StyleLook
func TestStyleLook(t *testing.T) {
	dir := os.Getenv("SNIP_LOOK")
	if dir == "" {
		t.Skip()
	}
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	if raw, err := os.ReadFile(os.Getenv("SNIP_LOOK_SCREEN")); err == nil {
		shot := decode(t, raw)
		grab = func(r image.Rectangle) (*canvas, error) {
			c, err := newCanvas(r.Dx(), r.Dy())
			for i := range c.Pix {
				if x, y := i%c.W, i/c.W; x < shot.W && y < shot.H {
					c.Pix[i] = shot.Pix[y*shot.W+x]
				}
			}
			return c, err
		}
	}
	e := b.edit(image.Rect(230, 60, 930, 420))
	put := func(s style, tool draw.Tool, ink int, from, to image.Point) {
		b.ui(func() { e.choose(tool); e.dip(ink); e.a.styles[tool] = s })
		b.sweep(e, from, to)
	}
	put(style{shape: draw.Ellipse}, draw.Box, 0, image.Pt(300, 60), image.Pt(420, 105))
	put(style{shape: draw.Ellipse, dash: draw.Dashed}, draw.Box, 3, image.Pt(470, 180), image.Pt(560, 270))
	put(style{shape: draw.Rounded, dash: draw.Dotted}, draw.Box, 2, image.Pt(20, 300), image.Pt(260, 350))
	put(style{head: draw.SolidHead, weight: 2}, draw.Arrow, 0, image.Pt(300, 330), image.Pt(420, 280))
	put(style{head: draw.DoubleHead}, draw.Arrow, 3, image.Pt(440, 340), image.Pt(660, 340))
	put(style{head: draw.OpenHead, dash: draw.Dashed}, draw.Arrow, 0, image.Pt(560, 60), image.Pt(440, 90))
	b.ui(func() {
		for i, tool := range [...]draw.Tool{draw.Arrow, draw.Box} {
			e.menu = 0
			e.openMenu(tool)
			e.compose(e.back.Bounds())
			m := image.NewNRGBA(e.back.Bounds())
			for i, p := range e.back.Pix {
				copy(m.Pix[4*i:], []byte{byte(p >> 16), byte(p >> 8), byte(p), 255})
			}
			f, _ := os.Create(filepath.Join(dir, []string{"kieu-mui-ten.png", "kieu-khung.png"}[i]))
			png.Encode(f, m)
			f.Close()
		}
	})
}
