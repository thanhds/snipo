package main

// Bảng chọn kiểu nằm dưới nút mũi tên và nút khung: đầu mũi tên hay hình, kiểu nét, độ dày. Mỗi ô là một nút như trên thanh công cụ, chỉ
// hiện khi bảng của nó đang mở, và tự vẽ mẫu bằng đúng mã vẽ lên ảnh.

import (
	"image"

	"snip/internal/draw"
)

// style là kiểu đang chọn của một công cụ. Giá trị 0 là kiểu mặc định.
type style struct {
	head   draw.Head
	shape  draw.Shape
	dash   draw.Dash
	weight int // số thứ tự trong weights
}

var weights = [...]float64{1, 0.55, 2} // vừa, mảnh, đậm

const (
	menuCell = 38 // cạnh một ô trong bảng
	menuPad  = 6
	menuTall = 3*menuCell + 2*menuPad
	chevron  = 14 // phần thêm bên phải của nút có bảng chọn
)

// styled cho op mang kiểu đang chọn của công cụ nó dùng. Nét rộng width khi chọn độ dày vừa.
func (a *app) styled(op draw.Op, width float64) draw.Op {
	s := a.styles[op.Tool]
	op.Head, op.Shape, op.Dash, op.Width = s.head, s.shape, s.dash, width*weights[s.weight]
	return op
}

func hasMenu(t draw.Tool) bool { return t == draw.Arrow || t == draw.Box }

// styleButtons là các ô trong hai bảng chọn.
func (e *editor) styleButtons() (list []button) {
	flat := func() draw.Op {
		return draw.Op{Tool: draw.Arrow, Pts: []draw.Pt{{X: -11}, {X: 11}}, Head: draw.NoHead, Width: 2}
	}
	for _, t := range [...]draw.Tool{draw.Arrow, draw.Box} {
		s := &e.a.styles[t]
		add := func(col, row int, tip string, sample draw.Op, lit func() bool, pick func()) {
			list = append(list, button{ink: -1, tip: tip, menu: t, cell: image.Pt(col, row), sample: func() draw.Op { return sample }, lit: lit,
				do: func() { pick(); e.redrawBar() }})
		}
		if t == draw.Arrow {
			for i, tip := range [...]string{tr("Mũi tên", "Arrow"), tr("Mũi tên đầu đặc", "Solid arrow"), tr("Mũi tên hai đầu", "Double arrow"), tr("Đường thẳng", "Line")} {
				op, h := pointing(), draw.Head(i)
				op.Head = h
				add(i, 0, tip, op, func() bool { return s.head == h }, func() { s.head = h })
			}
		} else {
			for i, tip := range [...]string{tr("Chữ nhật, giữ Shift ra hình vuông", "Rectangle, hold Shift for a square"), tr("Bo góc", "Rounded corners"), tr("Elip, giữ Shift ra hình tròn", "Ellipse, hold Shift for a circle")} {
				op, h := framing(), draw.Shape(i)
				op.Shape = h
				add(i, 0, tip, op, func() bool { return s.shape == h }, func() { s.shape = h })
			}
		}
		for i, tip := range [...]string{tr("Nét liền", "Solid"), tr("Nét đứt", "Dashed"), tr("Nét chấm", "Dotted")} {
			op, d := flat(), draw.Dash(i)
			op.Dash = d
			add(i, 1, tip, op, func() bool { return s.dash == d }, func() { s.dash = d })
		}
		for col, w := range [...]int{1, 0, 2} {
			op := flat()
			op.Width = 2.6 * weights[w]
			add(col, 2, [...]string{tr("Vừa", "Medium"), tr("Mảnh", "Thin"), tr("Đậm", "Thick")}[w], op, func() bool { return s.weight == w }, func() { s.weight = w })
		}
	}
	return
}

// pointing, framing là hình mẫu của hai công cụ, tâm ở gốc toạ độ, tính theo dip.
func pointing() draw.Op {
	return draw.Op{Tool: draw.Arrow, Pts: []draw.Pt{{X: -8, Y: 7}, {X: 8, Y: -7}}, Width: 1.6}
}

func framing() draw.Op {
	return draw.Op{Tool: draw.Box, Pts: []draw.Pt{{X: -9, Y: -6.5}, {X: 9, Y: 6.5}}, Width: 1.6}
}

// toolSample là mẫu trên thanh công cụ, theo kiểu đang chọn; luôn vẽ bằng nét mảnh cho hợp với các biểu tượng bên cạnh.
func (e *editor) toolSample(t draw.Tool) func() draw.Op {
	if !hasMenu(t) {
		return nil
	}
	return func() draw.Op {
		op := pointing()
		if t == draw.Box {
			op = framing()
		}
		op = e.a.styled(op, 0)
		op.Width = 1.6
		return op
	}
}

// openMenu mở bảng chọn của công cụ t, hoặc đóng nếu nó đang mở.
func (e *editor) openMenu(t draw.Tool) {
	was := e.menu
	e.choose(t)
	if was != t {
		e.menu = t
		e.layout()
	}
}

func (e *editor) closeMenu() {
	if e.menu != 0 {
		e.menu = 0
		e.layout()
	}
}

// menuBox là chỗ của bảng đang mở; rỗng khi không có.
func (e *editor) menuBox() image.Rectangle {
	if e.menu == 0 {
		return image.Rectangle{}
	}
	at := image.Pt(e.buttons[e.menu].box.Min.X, e.px(barHeight+4))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(e.px(4*menuCell+2*menuPad), e.px(menuTall)))}
}

// drawSample vẽ hình mẫu op với tâm ở mid.
func (e *editor) drawSample(op draw.Op, mid draw.Pt, tint uint32, clip image.Rectangle) {
	at := make([]draw.Pt, len(op.Pts)) // mẫu dùng lại cho lần vẽ sau, không sửa tại chỗ
	for i, p := range op.Pts {
		at[i] = draw.Pt{X: mid.X + p.X*e.scale, Y: mid.Y + p.Y*e.scale}
	}
	op.Pts = at
	op.Color, op.Width = tint, op.Width*e.scale
	op.Draw(&e.back.Image, clip)
}
