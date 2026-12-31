package main

// Gõ chữ lên ảnh trong cửa sổ vẽ. Chữ do mình tự vẽ thẳng lên ảnh, nhưng việc gõ thì nhờ một ô EDIT của Windows nằm khuất ngoài mép cửa
// sổ: con trỏ, bôi chọn, dán, hoàn tác và UniKey đều chạy sẵn như mọi ô gõ khác. Ô đó dùng đúng phông và cỡ chữ trên ảnh.

import (
	"image"
	"math"
	"math/rand/v2"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/draw"
)

const (
	moveCursor = 32646
	editSide   = 8000 // ô gõ phải rộng hơn mọi ảnh, để nó không tự cuộn
	leastText  = 10   // cỡ chữ nhỏ nhất và lớn nhất, tính theo điểm ảnh
	mostText   = 240
)

// plate là kiểu nền dưới chữ.
type plate int

const (
	bare    plate = iota // không nền
	filled               // nền mang màu đang chọn, chữ trắng hoặc đen
	reverse              // chữ mang màu đang chọn, nền trắng hoặc đen
)

// typist là đoạn chữ đang gõ dở. Gõ xong thì thành một draw.Op như mọi nét khác.
type typist struct {
	edit, font uintptr
	op         draw.Op // Pts[0] là góc trái trên của chữ
	text       []uint16
	from, to   int // phần đang bôi chọn; bằng nhau là chỗ con trỏ
	row        int // chiều cao một dòng
	size       image.Point
	plate      image.Rectangle
	off        bool     // con trỏ đang ở nhịp tắt
	grip       *draw.Pt // đang giữ chuột trên chữ để dời nó
	moved      bool
}

// write mở chỗ gõ tại điểm p của cửa sổ.
func (e *editor) write(p image.Point) {
	at := e.toImage(p)
	at.Y -= e.letter * 0.66 // bấm vào đâu thì giữa dòng nằm ở đó
	w := &typist{op: draw.Op{Tool: draw.Text, Pts: []draw.Pt{at}, Seed: rand.Uint64() | 1}}
	w.edit = user("CreateWindowExW", 0, uintptr(unsafe.Pointer(utf16("EDIT"))), 0, 0x500000C4, /*CHILD | VISIBLE | MULTILINE | AUTOVSCROLL | AUTOHSCROLL*/
		^uintptr(editSide+99), ^uintptr(editSide+99), editSide, editSide, e.hwnd, 1, instance(), 0)
	if w.edit == 0 {
		return
	}
	user("SendMessageW", w.edit, 0xC5 /*LIMITTEXT*/, 2000, 0)
	e.word = w
	e.resize(0)
	user("SetFocus", w.edit)
	if blink := uint32(user("GetCaretBlinkTime")); blink != ^uint32(0) {
		user("SetTimer", e.hwnd, 1, uintptr(blink), 0)
	}
}

// resize đổi cỡ chữ đang gõ thêm n nấc.
func (e *editor) resize(n float64) {
	w := e.word
	e.letter = min(max(e.letter*math.Pow(1.12, n), leastText), mostText)
	old := w.font
	w.font = gdi("CreateFontW", uintptr(-int(e.letter+0.5)), 0, 0, 0, 600, 0, 0, 0, 1 /*DEFAULT_CHARSET*/, 0, 0, 4 /*ANTIALIASED*/, 0, uintptr(unsafe.Pointer(utf16("Segoe UI"))))
	user("SendMessageW", w.edit, 0x30 /*SETFONT*/, w.font, 0)
	user("SendMessageW", w.edit, 0xD3 /*SETMARGINS*/, 3, 0)
	gdi("DeleteObject", old)
	w.row = e.extent([]uint16{'A'}).Y
	e.reshape()
}

// echo xem ô gõ có gì mới không. Gọi sau mỗi thông điệp gửi tới nó.
func (e *editor) echo() {
	w := e.word
	var b [2001]uint16
	n := user("GetWindowTextW", w.edit, uintptr(unsafe.Pointer(&b)), uintptr(len(b)))
	var from, to uint32
	user("SendMessageW", w.edit, 0xB0 /*GETSEL*/, uintptr(unsafe.Pointer(&from)), uintptr(unsafe.Pointer(&to)))
	text := b[:n]
	if string(windows.UTF16ToString(text)) == windows.UTF16ToString(w.text) && int(from) == w.from && int(to) == w.to {
		return
	}
	w.text, w.from, w.to, w.off = append([]uint16(nil), text...), int(from), int(to), false
	e.reshape()
}

// extent đo một dòng chữ bằng phông đang gõ.
func (e *editor) extent(s []uint16) image.Point {
	dc := e.back.dc
	defer gdi("SelectObject", dc, gdi("SelectObject", dc, e.word.font))
	var size [2]int32
	if len(s) > 0 {
		gdi("GetTextExtentPoint32W", dc, uintptr(unsafe.Pointer(&s[0])), uintptr(len(s)), uintptr(unsafe.Pointer(&size)))
	}
	return image.Pt(int(size[0]), int(size[1]))
}

// lines cắt chữ thành từng dòng; starts là vị trí ký tự đầu của mỗi dòng.
func (w *typist) lines() (rows [][]uint16, starts []int) {
	from := 0
	for i := 0; i <= len(w.text); i++ {
		if i < len(w.text) && w.text[i] != '\n' {
			continue
		}
		row := w.text[from:i]
		if n := len(row); n > 0 && row[n-1] == '\r' {
			row = row[:n-1]
		}
		rows, starts = append(rows, row), append(starts, from)
		from = i + 1
	}
	return
}

func (w *typist) corner() image.Point {
	return image.Pt(int(math.Round(w.op.Pts[0].X)), int(math.Round(w.op.Pts[0].Y)))
}

// reshape dựng lại hình của chữ rồi vẽ lại cả chỗ cũ lẫn chỗ mới.
func (e *editor) reshape() {
	w := e.word
	old, frame := w.op.Reach(), e.wordBox()
	rows, _ := w.lines()
	w.size = image.Pt(1, len(rows)*w.row)
	for _, r := range rows {
		w.size.X = max(w.size.X, e.extent(r).X)
	}
	w.op.Stamp, w.plate = nil, image.Rectangle{}
	ink, paper := e.colours()
	w.op.Color = ink
	if at := w.corner(); e.a.plate != bare {
		x, y := int(e.letter*0.45), int(e.letter*0.18)
		w.plate = image.Rectangle{Min: at.Sub(image.Pt(x, y)), Max: at.Add(w.size).Add(image.Pt(x, y))}
	}
	at, pad := w.corner(), int(e.letter/3) // nét của vài chữ thò ra ngoài ô đo được
	if box := (image.Rectangle{Min: at, Max: at.Add(w.size)}).Inset(-pad).Intersect(e.doc.Base.Bounds()); len(w.text) > 0 && !box.Empty() {
		if c, err := newCanvas(box.Dx(), box.Dy()); err == nil {
			font := gdi("SelectObject", c.dc, w.font)
			gdi("SetBkMode", c.dc, 1 /*TRANSPARENT*/)
			gdi("SetTextColor", c.dc, 0xFFFFFF)
			for i, r := range rows {
				if len(r) > 0 {
					gdi("TextOutW", c.dc, uintptr(at.X-box.Min.X), uintptr(at.Y-box.Min.Y+i*w.row), uintptr(unsafe.Pointer(&r[0])), uintptr(len(r)))
				}
			}
			gdi("GdiFlush")
			s := &draw.Stamp{Rect: box, Cover: make([]uint8, len(c.Pix))}
			for i, p := range c.Pix {
				s.Cover[i] = uint8(p >> 8)
			}
			gdi("SelectObject", c.dc, font)
			c.close()
			s.Plate, s.Paper, s.Round = w.plate, paper, e.letter*0.3
			w.op.Stamp = s
		}
	}
	e.refresh(old.Union(w.op.Reach()))
	e.redraw(frame.Union(e.wordBox()))
}

// colours là màu chữ và màu nền theo màu đang chọn và kiểu nền. Màu còn lại là trắng hoặc đen, bên nào dễ đọc hơn.
func (e *editor) colours() (ink, paper uint32) {
	c, other := palette[e.inks[draw.Text]], uint32(0xFFFFFF)
	if 299*(c>>16&255)+587*(c>>8&255)+114*(c&255) > 150_000 {
		other = 0x1F2328
	}
	if e.a.plate == filled {
		return other, c
	}
	return c, other
}

// turnPlate sang kiểu nền kế tiếp, áp ngay cho chữ đang gõ.
func (e *editor) turnPlate() {
	e.a.plate = (e.a.plate + 1) % 3
	if e.word != nil {
		e.reshape()
	}
	e.redrawBar()
}

// wordBox là khung quanh chữ đang gõ, theo toạ độ cửa sổ.
func (e *editor) wordBox() image.Rectangle {
	at := e.word.corner()
	return e.onScreen(e.word.plate.Union(image.Rectangle{Min: at, Max: at.Add(e.word.size)})).Inset(-e.px(6))
}

// drawWord vẽ những thứ chỉ có lúc đang gõ: khung, phần bôi chọn, con trỏ.
func (e *editor) drawWord(clip image.Rectangle) {
	w, b := e.word, &e.back.Image
	clip = clip.Intersect(image.Rect(0, e.px(barHeight), b.W, b.H))
	outline(b, e.wordBox(), e.px(1), accent, clip)
	rows, starts := w.lines()
	for i, r := range rows {
		from, to := w.from-starts[i], w.to-starts[i]
		if to < 0 || from > len(r) {
			continue
		}
		spot := func(n int) image.Point {
			return w.corner().Add(image.Pt(e.extent(r[:min(max(n, 0), len(r))]).X, i*w.row))
		}
		if w.from != w.to {
			b.Fill(e.onScreen(image.Rectangle{Min: spot(from), Max: spot(to).Add(image.Pt(0, w.row))}), 0, accent, 0.35, clip)
		} else if !w.off {
			at := e.onScreen(image.Rectangle{Min: spot(to), Max: spot(to).Add(image.Pt(0, w.row))})
			at.Max.X = at.Min.X + max(e.px(1.5), 1)
			b.Fill(at, 0, w.op.Color, 1, clip)
		}
	}
}

// take nhận chuột trên chữ đang gõ: kéo thì dời chữ, bấm một cái thì đặt con trỏ. Trả false khi p nằm ngoài khung.
func (e *editor) take(p image.Point) bool {
	if !p.In(e.wordBox()) {
		return false
	}
	at := e.toImage(p)
	e.word.grip, e.word.moved = &at, false
	return true
}

func (e *editor) carry(p image.Point) {
	w, at := e.word, e.toImage(p)
	dx, dy := at.X-w.grip.X, at.Y-w.grip.Y
	if !w.moved && math.Hypot(dx, dy) < 4*e.scale {
		return
	}
	w.moved, w.grip = true, &at
	w.op.Pts = []draw.Pt{{X: w.op.Pts[0].X + dx, Y: w.op.Pts[0].Y + dy}}
	e.reshape()
}

func (e *editor) let(p image.Point) {
	w := e.word
	w.grip = nil
	if !w.moved {
		at := e.toImage(p)
		x, y := max(int(at.X-w.op.Pts[0].X), 0), max(int(at.Y-w.op.Pts[0].Y), 0)
		i := user("SendMessageW", w.edit, 0xD7 /*CHARFROMPOS*/, 0, uintptr(uint16(x))|uintptr(uint16(y))<<16) & 0xFFFF
		user("SendMessageW", w.edit, 0xB1 /*SETSEL*/, i, i)
	}
	user("SetFocus", w.edit)
	e.echo()
}

// settle chốt chữ đang gõ thành một nét. Chưa gõ gì thì thôi, không để lại dấu.
func (e *editor) settle() {
	w := e.word
	if w == nil {
		return
	}
	e.echo()
	frame := e.wordBox()
	e.word = nil
	user("KillTimer", e.hwnd, 1)
	user("SetFocus", e.hwnd)
	user("DestroyWindow", w.edit)
	gdi("DeleteObject", w.font)
	if w.op.Stamp != nil && strings.TrimSpace(windows.UTF16ToString(w.text)) != "" {
		e.doc.Add(w.op)
		w.op.Draw(e.done, e.done.Bounds())
		e.retitle()
	}
	e.refresh(w.op.Reach())
	e.redraw(frame)
}

// typeKey xử lý những phím không thuộc về ô gõ; trả false thì ô gõ nhận như thường.
func (e *editor) typeKey(vk uintptr, ctrl bool) bool {
	switch {
	case vk == vkEscape: // xong đoạn này; muốn bỏ thì Ctrl+Z
		e.settle()
	case ctrl && vk == vkReturn:
		e.finish()
	case ctrl && vk == 'B':
		e.turnPlate()
	case ctrl && (vk == 'S' || vk == 'C' && e.word.from == e.word.to):
		e.key(vk, true, false)
	default:
		return false
	}
	return true
}

// loose: còn nét hay chữ chưa chép hoặc lưu.
func (e *editor) loose() bool {
	return e.doc.Top() != e.kept || e.word != nil && len(e.word.text) > 0
}
