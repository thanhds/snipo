package main

// Cửa sổ vẽ lên ảnh vừa chụp. Thao tác lưu trong draw.Doc theo toạ độ ảnh gốc; cửa sổ chỉ hiện lại kết quả, thu nhỏ nếu ảnh
// không vừa. Ảnh gốc đã nằm trong file từ lúc chụp và không bao giờ bị ghi đè.

import (
	"image"
	"math"
	"math/rand/v2"
	"runtime/debug"
	"unsafe"

	"snip/internal/draw"
)

const (
	classEditor = "SnipEditor"
	barHeight   = 48 // thanh công cụ
)

var palette = [...]uint32{0xFF4D4F, 0xFFD43B, 0x51CF66, 0x4C9AFF}

// confirm hỏi có hay không.
var confirm = func(hwnd uintptr, question string) bool {
	return user("MessageBoxW", hwnd, uintptr(unsafe.Pointer(utf16(question))), uintptr(unsafe.Pointer(utf16("Snip"))), 4 /*YESNO*/) == 6
}

type button struct {
	box  image.Rectangle
	gap  bool // đứng cách nút trước một quãng
	icon draw.Icon
	ink  int // màu thứ mấy trong palette; -1 là nút có biểu tượng
	tip  string
	lit  func() bool // đang được chọn
	do   func()
	hide func() bool // nil là luôn hiện

	sample func() draw.Op // có thì vẽ mẫu này thay cho icon
	menu   draw.Tool      // khác 0: đây là một ô trong bảng chọn kiểu của công cụ đó
	cell   image.Point    // cột và hàng trong bảng
}

type editor struct {
	a           *app
	hwnd        uintptr
	name        string // tên file gốc, chưa có đuôi
	doc         draw.Doc
	done        *draw.Image // ảnh cùng các nét đã chốt
	live        *draw.Image // done cộng nét đang kéo; đây là thứ hiện ra
	now         *draw.Op    // nét đang kéo
	tool        draw.Tool
	inks        [draw.Text + 1]int // màu đang chọn của từng công cụ
	width       float64            // nét bút
	letter      float64            // cỡ chữ, theo điểm ảnh của ảnh
	word        *typist            // chữ đang gõ dở
	menu        draw.Tool          // bảng chọn kiểu đang mở; 0 là không có
	copied      bool               // vừa chép xong: nút chép hiện dấu tích một lát
	kept, saved uint64             // Doc.Top lúc chép hoặc lưu gần nhất; lúc lưu file gần nhất

	back      *canvas
	scale     float64         // dpi của màn hình chứa cửa sổ
	at        image.Rectangle // chỗ ảnh nằm trong cửa sổ
	buttons   []button
	hot, held int // nút đang trỏ, nút đang bấm giữ; -1 là không có
	tips      uintptr
	theme     *theme
}

// edit mở cửa sổ vẽ cho ảnh p trên màn hình mon.
func (a *app) edit(p picture, mon monitor) {
	e := &editor{a: a, name: p.name, doc: draw.Doc{Base: p.img}, width: 3 * mon.scale, letter: 22 * mon.scale, scale: mon.scale, hot: -1, held: -1, theme: look()}
	e.inks[draw.Marker] = 1
	if !p.save { // chưa có file nào: Ctrl+S phải lưu được cả khi chưa vẽ gì
		e.saved = ^uint64(0)
	}
	e.done, e.live = e.doc.Render(), e.doc.Render()
	leave := tr("Chép, lưu rồi đóng (Enter)", "Copy, save and close (Enter)")
	if !autosave() {
		leave = tr("Chép rồi đóng (Enter)", "Copy and close (Enter)")
	}
	never := func() bool { return false }
	for i, tip := range [...]string{tr("Bút (1)", "Pen (1)"), tr("Mũi tên (2)", "Arrow (2)"), tr("Khung (3)", "Shape (3)"), tr("Bút dạ (4)", "Highlighter (4)"), tr("Che mờ (5)", "Blur (5)"), tr("Cắt (6)", "Crop (6)"), tr("Chữ (7), lăn chuột để đổi cỡ", "Text (7), scroll to resize")} {
		t := draw.Tool(i)
		e.buttons = append(e.buttons, button{icon: draw.Icon(i), ink: -1, tip: tip, lit: func() bool { return e.tool == t }, do: func() { e.choose(t) }, sample: e.toolSample(t)})
	}
	for i, tip := range [...]string{tr("Đỏ", "Red"), tr("Vàng", "Yellow"), tr("Xanh lá", "Green"), tr("Xanh dương", "Blue")} {
		e.buttons = append(e.buttons, button{gap: i == 0, ink: i, tip: tip, lit: func() bool { return e.tool.Inked() && e.inks[e.tool] == i }, do: func() { e.dip(i) }})
	}
	e.buttons = append(e.buttons, e.styleButtons()...)
	e.buttons = append(e.buttons,
		button{gap: true, icon: draw.IconUndo, ink: -1, tip: tr("Hoàn tác (Ctrl+Z)", "Undo (Ctrl+Z)"), lit: never, do: func() { e.step(e.doc.Undo) }},
		button{icon: draw.IconRedo, ink: -1, tip: tr("Làm lại (Ctrl+Y)", "Redo (Ctrl+Y)"), lit: never, do: func() { e.step(e.doc.Redo) }},
		button{gap: true, icon: draw.IconPlate, ink: -1, tip: tr("Nền chữ (Ctrl+B): không nền, nền màu, chữ màu trên nền trắng hoặc đen", "Text background (Ctrl+B): none, colored, or colored text on white or black"), lit: never, do: e.turnPlate,
			hide: func() bool { return e.tool != draw.Text }},
		button{gap: true, icon: draw.IconCopy, ink: -1, tip: tr("Chép (Ctrl+C)", "Copy (Ctrl+C)"), lit: func() bool { return e.copied }, do: e.copyOut},
		button{icon: draw.IconDone, ink: -1, tip: leave, lit: never, do: e.finish})

	client := rect{0, 0, int32(max(p.img.W+e.px(32), e.arrange(0))), int32(p.img.H + e.px(barHeight+32))}
	user("AdjustWindowRectExForDpi", uintptr(unsafe.Pointer(&client)), wsOverlapped, 0, 0, uintptr(mon.scale*96))
	size := image.Pt(min(int(client.r-client.l), mon.work.Dx()*94/100), min(int(client.b-client.t), mon.work.Dy()*94/100))
	hwnd := newWindow(classEditor, p.name, 0, wsOverlapped, fit(size, mon.work), e.handle)
	if hwnd == 0 {
		a.notify(tr("Chưa mở được cửa sổ vẽ", "Couldn't open the editor"), errMemory.Error(), "")
		return
	}
	a.editors[hwnd] = e
	e.dress()
	user("ShowWindow", hwnd, 1)
	activate(hwnd)
}

// dress đặt thanh tiêu đề, tooltip và màu vẽ theo giao diện đang dùng.
func (e *editor) dress() {
	e.theme = look()
	e.theme.frame(e.hwnd)
	if e.tips != 0 {
		call(uxtheme, "SetWindowTheme", e.tips, uintptr(unsafe.Pointer(utf16(e.theme.controls()))), 0)
	}
	if e.back != nil {
		e.redraw(e.back.Bounds())
	}
}

func (e *editor) px(dip float64) int { return int(dip*e.scale + 0.5) }

// arrange xếp các nút từ trái sang, riêng hai nút cuối sát mép phải của cửa sổ rộng w. Trả bề rộng nhỏ nhất đủ chỗ cho mọi nút.
func (e *editor) arrange(w int) (least int) {
	x, top, bottom := e.px(8), e.px(7), e.px(barHeight-7)
	for i := range e.buttons {
		b := &e.buttons[i]
		if b.menu != 0 {
			b.box = image.Rectangle{}
			if at := e.menuBox().Min.Add(image.Pt(e.px(menuPad), e.px(menuPad))); b.menu == e.menu {
				b.box = image.Rect(0, 0, e.px(menuCell-2), e.px(menuCell-2)).Add(at).Add(image.Pt(b.cell.X*e.px(menuCell), b.cell.Y*e.px(menuCell)))
			}
			continue
		}
		if b.gap {
			x += e.px(14)
		}
		wide := bottom - top
		if b.ink >= 0 {
			wide = e.px(26)
		} else if i < len(e.inks) && hasMenu(draw.Tool(i)) {
			wide += e.px(chevron)
		}
		b.box = image.Rect(x, top, x+wide, bottom)
		if b.hide != nil && b.hide() { // vẫn chừa chỗ, để lúc hiện ra không phải nới cửa sổ
			b.box = image.Rectangle{}
		}
		x += wide + e.px(2)
	}
	least = x + e.px(20)
	last := &e.buttons[len(e.buttons)-1]
	last.box = image.Rect(max(w, least)-e.px(8+48), top, max(w, least)-e.px(8), bottom)
	side := &e.buttons[len(e.buttons)-2]
	side.box = side.box.Add(image.Pt(last.box.Min.X-e.px(6)-side.box.Max.X, 0))
	return least
}

// layout tính lại mọi thứ theo cỡ cửa sổ và phần ảnh còn lại sau khi cắt, rồi vẽ lại tất cả.
func (e *editor) layout() {
	if e.back == nil {
		return
	}
	pad := e.px(16)
	e.arrange(e.back.W)
	e.at = fit(e.doc.View().Size(), image.Rect(pad, e.px(barHeight)+pad, max(e.back.W-pad, pad+1), max(e.back.H-pad, e.px(barHeight)+pad+1)))
	e.makeTips()
	e.redraw(e.back.Bounds())
}

// ---- toạ độ ----

func (e *editor) toImage(p image.Point) draw.Pt {
	v := e.doc.View()
	k := float64(v.Dx()) / float64(e.at.Dx())
	return draw.Pt{X: float64(v.Min.X) + float64(p.X-e.at.Min.X)*k, Y: float64(v.Min.Y) + float64(p.Y-e.at.Min.Y)*k}
}

func (e *editor) toClient(p draw.Pt) image.Point {
	v := e.doc.View()
	k := float64(e.at.Dx()) / float64(v.Dx())
	return e.at.Min.Add(image.Pt(int(math.Round((p.X-float64(v.Min.X))*k)), int(math.Round((p.Y-float64(v.Min.Y))*k))))
}

// onScreen là chỗ của vùng ảnh r trong cửa sổ.
func (e *editor) onScreen(r image.Rectangle) image.Rectangle {
	return image.Rectangle{
		Min: e.toClient(draw.Pt{X: float64(r.Min.X), Y: float64(r.Min.Y)}),
		Max: e.toClient(draw.Pt{X: float64(r.Max.X), Y: float64(r.Max.Y)}),
	}
}

// ---- thao tác ----

func (e *editor) choose(t draw.Tool) {
	e.settle()
	e.tool, e.menu = t, 0
	e.layout()
}

// dip đổi màu cho công cụ đang cầm; đang cầm công cụ không có màu thì chuyển sang bút.
func (e *editor) dip(ink int) {
	if !e.tool.Inked() {
		e.tool = draw.Pen
	}
	e.inks[e.tool] = ink
	if e.word != nil {
		e.reshape()
	}
	e.redrawBar()
}

var shiftDown = func() bool { return int16(user("GetKeyState", vkShift)) < 0 }

func freehand(t draw.Tool) bool { return t == draw.Pen || t == draw.Marker }

func (e *editor) press(p image.Point) {
	w := e.width
	if e.tool == draw.Marker {
		w *= 6
	}
	op := e.a.styled(draw.Op{Tool: e.tool, Pts: []draw.Pt{e.toImage(p)}, Color: palette[e.inks[e.tool]], Seed: rand.Uint64() | 1}, w)
	e.now = &op
	e.refresh(e.now.Reach())
}

func (e *editor) drag(p image.Point) {
	old, at := e.now.Reach(), e.toImage(p)
	switch {
	case !freehand(e.now.Tool):
		if shiftDown() {
			at = draw.Even(e.now.Tool, e.now.Pts[0], at)
		}
		e.now.Pts = []draw.Pt{e.now.Pts[0], at}
	case e.now.Pts[len(e.now.Pts)-1] != at:
		e.now.Pts = append(e.now.Pts, at)
	}
	e.refresh(old.Union(e.now.Reach()))
}

// release chốt nét đang kéo. Bấm một cái mà không kéo thì chỉ bút mới để lại dấu.
func (e *editor) release() {
	op := e.now
	r := op.Rect()
	switch op.Tool {
	case draw.Arrow, draw.Box:
		if r.Dx() < 4 && r.Dy() < 4 {
			e.drop()
			return
		}
	case draw.Blur, draw.Crop:
		if r = r.Intersect(e.doc.View()); r.Dx() < 4 || r.Dy() < 4 {
			e.drop()
			return
		}
	}
	e.now = nil
	e.doc.Add(*op)
	e.retitle()
	if op.Tool == draw.Crop {
		e.layout()
		return
	}
	op.Draw(e.done, e.done.Bounds())
	e.refresh(op.Reach())
}

// drop bỏ nét đang kéo.
func (e *editor) drop() {
	r := e.now.Reach()
	e.now = nil
	e.refresh(r)
}

// step hoàn tác hoặc làm lại.
func (e *editor) step(f func() bool) {
	e.settle()
	if e.now != nil || !f() {
		return
	}
	e.done = e.doc.Render()
	e.live = e.done.Crop(e.done.Bounds())
	e.retitle()
	e.layout()
}

// keep đưa phần ảnh đang thấy vào clipboard, ra file, hoặc cả hai, rồi gọi then. Chỉ khi ảnh thật sự tới nơi mới coi là đã
// giữ, để lưu hỏng thì đóng cửa sổ vẫn còn được hỏi.
func (e *editor) keep(copy, save bool, then func()) {
	e.settle()
	top := e.doc.Top()
	e.a.out <- picture{img: e.done.Crop(e.doc.View()), name: e.name, copy: copy, save: save, done: func(copied, saved bool) {
		if copied || saved {
			e.kept = top
		}
		if saved {
			e.saved = top
		}
		e.retitle()
		then()
	}}
}

// copyOut chỉ chép, cửa sổ vẫn mở để vẽ tiếp.
func (e *editor) copyOut() {
	e.keep(true, false, func() {
		if e.back != nil && e.doc.Top() == e.kept { // chép hỏng thì đã có thông báo
			e.copied = true
			user("SetTimer", e.hwnd, 2, 1500, 0)
			e.redrawBar()
		}
	})
}

func (e *editor) changed() bool { return e.doc.Top() != e.saved }

// finish ẩn cửa sổ ngay cho nhanh, nhưng chỉ đóng hẳn khi ảnh đã tới nơi; không tới được đâu thì hiện lại.
func (e *editor) finish() {
	e.settle()
	hide(e.hwnd)
	e.keep(true, autosave() && e.changed(), func() {
		if e.doc.Top() == e.kept {
			user("DestroyWindow", e.hwnd)
		} else {
			user("ShowWindow", e.hwnd, 5)
		}
	})
}

func (e *editor) close() {
	e.settle()
	if e.doc.Top() == e.kept || confirm(e.hwnd, tr("Bỏ các nét vừa vẽ?", "Discard your changes?")) {
		user("DestroyWindow", e.hwnd)
	}
}

func (e *editor) key(vk uintptr, ctrl, shift bool) {
	switch {
	case ctrl && vk == 'Z' && !shift:
		e.step(e.doc.Undo)
	case ctrl && (vk == 'Y' || vk == 'Z'):
		e.step(e.doc.Redo)
	case ctrl && vk == 'B' && e.tool == draw.Text:
		e.turnPlate()
	case ctrl && vk == 'C':
		e.copyOut()
	case ctrl && vk == 'S':
		if e.settle(); e.changed() { // không có gì mới thì file đã nằm sẵn đó
			e.keep(false, true, func() {})
		}
	case ctrl:
	case vk >= '1' && vk <= '7':
		e.choose(draw.Tool(vk - '1'))
	case vk == vkReturn:
		e.finish()
	case vk == vkEscape && e.now != nil:
		e.drop()
	case vk == vkEscape && e.menu != 0:
		e.closeMenu()
	case vk == vkEscape:
		e.close()
	}
}

// retitle thêm một chấm vào tên cửa sổ khi còn nét chưa chép hay lưu.
func (e *editor) retitle() {
	title := e.name
	if e.doc.Top() != e.kept {
		title += " •"
	}
	user("SetWindowTextW", e.hwnd, uintptr(unsafe.Pointer(utf16(title))))
}

// ---- vẽ ----

func (e *editor) redraw(r image.Rectangle) { invalidate(e.hwnd, r) }

// redrawBar vẽ lại thanh công cụ và bảng chọn đang mở.
func (e *editor) redrawBar() {
	e.redraw(image.Rect(0, 0, e.back.W, e.px(barHeight)))
	e.redraw(e.menuBox())
}

// refresh dựng lại phần r của ảnh đang hiện từ các nét đã chốt và nét đang kéo.
func (e *editor) refresh(r image.Rectangle) {
	r = r.Intersect(e.live.Bounds())
	for y := r.Min.Y; y < r.Max.Y; y++ {
		from, to := y*e.live.W+r.Min.X, y*e.live.W+r.Max.X
		copy(e.live.Pix[from:to], e.done.Pix[from:to])
	}
	if e.now != nil && e.now.Tool < draw.Blur {
		e.now.Draw(e.live, r)
	}
	if e.word != nil {
		e.word.op.Draw(e.live, r)
	}
	if e.tool == draw.Crop { // lúc cắt thì cả phần ngoài khung cũng đổi độ sáng
		r = e.doc.View()
	}
	e.redraw(e.onScreen(r).Inset(-e.px(3)))
}

func (e *editor) compose(r image.Rectangle) {
	b, s := &e.back.Image, e.theme
	b.Fill(b.Bounds(), 0, s.ground, 1, r)
	b.Scale(e.at, e.live, e.doc.View(), r)
	if e.now != nil && e.now.Tool >= draw.Blur { // che mờ và cắt: lúc kéo chỉ hiện khung
		box := e.onScreen(e.now.Rect())
		if e.now.Tool == draw.Crop {
			in := box.Intersect(e.at)
			for _, out := range [...]image.Rectangle{
				{Min: e.at.Min, Max: image.Pt(e.at.Max.X, in.Min.Y)}, {Min: image.Pt(e.at.Min.X, in.Max.Y), Max: e.at.Max},
				{Min: image.Pt(e.at.Min.X, in.Min.Y), Max: image.Pt(in.Min.X, in.Max.Y)}, {Min: image.Pt(in.Max.X, in.Min.Y), Max: image.Pt(e.at.Max.X, in.Max.Y)},
			} {
				b.Fill(out, 0, 0, 0.55, r)
			}
		}
		outline(b, box, e.px(1.5), accent, r)
	}
	if e.word != nil {
		e.drawWord(r)
	}
	whole, menu := image.Rect(0, 0, b.W, e.px(barHeight)).Intersect(r), e.menuBox()
	b.Fill(whole, 0, s.bar, 1, whole)
	if menu = menu.Intersect(r); !menu.Empty() {
		b.Fill(e.menuBox(), 8*e.scale, s.bar, 1, menu)
		frame(b, e.menuBox(), 8*e.scale, e.scale, s.edge)
	}
	for i, t := range e.buttons {
		bar := whole
		if t.menu != 0 {
			bar = menu
		}
		if !t.box.Overlaps(bar) {
			continue
		}
		tint, side, mid := s.icon, 20*e.scale, draw.Pt{X: float64(t.box.Min.X+t.box.Max.X) / 2, Y: float64(t.box.Min.Y+t.box.Max.Y) / 2}
		dot := func(d float64, c uint32) { b.Stroke([]draw.Pt{mid}, d*e.scale, c, 1, bar) }
		switch {
		case t.ink >= 0:
			if t.lit() {
				dot(21, s.ring)
				dot(17.5, s.bar)
			} else if i == e.hot {
				dot(18, s.hotInk)
			}
			dot(13, palette[t.ink])
			continue
		case t.icon == draw.IconDone:
			tint = s.bar
			b.Fill(t.box, 7*e.scale, s.accent, 1, bar)
			if i == e.hot {
				b.Fill(t.box, 7*e.scale, s.veil, 0.25, bar)
			}
		case t.icon == draw.IconPlate && e.a.plate != bare: // nút là mẫu thu nhỏ của chữ sẽ ra
			ink, paper := e.colours()
			r := int(11 * e.scale)
			m := image.Pt(int(mid.X), int(mid.Y))
			b.Fill(image.Rectangle{Min: m.Sub(image.Pt(r, r)), Max: m.Add(image.Pt(r, r))}, 5*e.scale, paper, 1, bar)
			b.Icon(draw.IconType, mid.X-7*e.scale, mid.Y-7*e.scale, 14*e.scale, 1.6*e.scale, ink, bar)
			continue
		case t.lit():
			tint = s.accent
			b.Fill(t.box, 7*e.scale, s.accent, 0.16, bar)
		case i == e.hot:
			b.Fill(t.box, 7*e.scale, s.veil, 0.08, bar)
		}
		if t.sample != nil {
			if t.menu == 0 { // nút trên thanh: mẫu nằm bên trái, dấu mở bảng bên phải
				x, y := float64(t.box.Max.X)-11*e.scale, mid.Y
				mid.X -= chevron / 2 * e.scale
				b.Stroke([]draw.Pt{{X: x - 3*e.scale, Y: y - 1.5*e.scale}, {X: x, Y: y + 1.5*e.scale}, {X: x + 3*e.scale, Y: y - 1.5*e.scale}}, 1.4*e.scale, tint, 1, bar)
			}
			e.drawSample(t.sample(), mid, tint, bar)
			continue
		}
		icon := t.icon
		if icon == draw.IconCopy && e.copied {
			icon = draw.IconDone
		}
		b.Icon(icon, mid.X-side/2, mid.Y-side/2, side, 1.6*e.scale, tint, bar)
	}
}

// outline vẽ khung rộng w nằm sát trong mép r.
func outline(m *draw.Image, r image.Rectangle, w int, tint uint32, clip image.Rectangle) {
	for _, side := range [...]image.Rectangle{
		{Min: r.Min, Max: image.Pt(r.Max.X, r.Min.Y+w)}, {Min: image.Pt(r.Min.X, r.Max.Y-w), Max: r.Max},
		{Min: r.Min, Max: image.Pt(r.Min.X+w, r.Max.Y)}, {Min: image.Pt(r.Max.X-w, r.Min.Y), Max: r.Max},
	} {
		m.Fill(side, 0, tint, 1, clip)
	}
}

// makeTips đặt lời giải thích cho từng nút, dùng tooltip của Windows.
func (e *editor) makeTips() {
	if e.hwnd == 0 {
		return
	}
	if e.tips == 0 {
		load := struct{ size, classes uint32 }{8, 4 /*BAR*/}
		call(comctl32, "InitCommonControlsEx", uintptr(unsafe.Pointer(&load)))
		e.tips = user("CreateWindowExW", exTopmost, uintptr(unsafe.Pointer(utf16("tooltips_class32"))), 0, wsPopup|3 /*ALWAYSTIP | NOPREFIX*/, 0, 0, 0, 0, e.hwnd, 0, instance(), 0)
		e.dress()
	}
	for i, b := range e.buttons {
		tool := struct {
			size, flags uint32
			hwnd, id    uintptr
			box         rect
			inst        uintptr
			text        *uint16
			param       uintptr
		}{64, 0x10 /*SUBCLASS*/, e.hwnd, uintptr(i), *toRect(b.box), 0, utf16(b.tip), 0}
		user("SendMessageW", e.tips, 0x433 /*DELTOOL*/, 0, uintptr(unsafe.Pointer(&tool)))
		user("SendMessageW", e.tips, 0x432 /*ADDTOOL*/, 0, uintptr(unsafe.Pointer(&tool)))
	}
}

// ---- thông điệp ----

func (e *editor) hit(p image.Point) int {
	for i, b := range e.buttons {
		if p.In(b.box) {
			return i
		}
	}
	return -1
}

func (e *editor) hover(i int) {
	if i != e.hot {
		e.hot = i
		e.redrawBar()
	}
}

func (e *editor) handle(hwnd uintptr, msg uint32, wp, lp uintptr) (uintptr, bool) {
	e.hwnd = hwnd
	at := pointOf(lp)
	switch msg {
	case 0x24: // WM_GETMINMAXINFO: không cho thu nhỏ hơn thanh công cụ
		least := rect{0, 0, int32(e.arrange(0)), int32(e.px(barHeight + menuTall + 12))}
		user("AdjustWindowRectExForDpi", uintptr(unsafe.Pointer(&least)), wsOverlapped, 0, 0, uintptr(e.scale*96))
		*(*[2]int32)(ptr(lp + 24)) = [2]int32{least.r - least.l, least.b - least.t}
	case wmSize:
		w, h := int(uint16(lp)), int(uint16(lp>>16))
		if w == 0 || h == 0 { // đang thu xuống taskbar
			return 0, true
		}
		back, err := newCanvas(w, h)
		if err != nil {
			return 0, true
		}
		e.back.close()
		e.back = back
		e.layout()
	case wmDPIChanged:
		e.scale = float64(uint16(wp)) / 96
		r := (*rect)(ptr(lp)).image()
		user("SetWindowPos", hwnd, 0, uintptr(r.Min.X), uintptr(r.Min.Y), uintptr(r.Dx()), uintptr(r.Dy()), swpNoZ|swpNoActivate)
		e.layout()
	case wmPaint:
		if e.back == nil {
			return 0, false
		}
		painting(hwnd, func(dc uintptr, r image.Rectangle) {
			e.compose(r)
			e.back.blit(dc, r)
		})
	case wmErase:
		return 1, true
	case wmSetCursor:
		if uint16(lp) != 1 { // ngoài phần ruột cửa sổ: để Windows đặt mũi tên kéo cỡ
			return 0, false
		}
		var p struct{ x, y int32 }
		user("GetCursorPos", uintptr(unsafe.Pointer(&p)))
		user("ScreenToClient", hwnd, uintptr(unsafe.Pointer(&p)))
		if int(p.y) < e.px(barHeight) || image.Pt(int(p.x), int(p.y)).In(e.menuBox()) {
			setCursor(arrowCursor)
		} else if e.word != nil && image.Pt(int(p.x), int(p.y)).In(e.wordBox()) {
			setCursor(moveCursor)
		} else if e.tool == draw.Text {
			user("SetCursor", e.a.overlay.pointers[read])
		} else {
			setCursor(crossCursor)
		}
		return 1, true
	case wmLDown:
		user("SetCapture", hwnd)
		if at.Y < e.px(barHeight) || at.In(e.menuBox()) {
			e.held = e.hit(at)
			break
		}
		e.closeMenu() // bấm ra ảnh thì vẽ luôn, không phải bấm thêm lần nữa
		if e.word != nil {
			if !e.take(at) { // bấm ra ngoài là gõ xong
				e.settle()
			}
		} else if e.tool == draw.Text {
			e.write(at)
		} else {
			e.press(at)
		}
	case wmMouseMove:
		switch {
		case e.word != nil && e.word.grip != nil:
			e.carry(at)
		case e.now == nil:
			if e.hot < 0 {
				trackLeave(hwnd)
			}
			e.hover(e.hit(at))
		case wp&1 == 0: // hụt mất lúc nhả chuột
			e.release()
		default:
			e.drag(at)
		}
	case wmMouseLeave:
		e.hover(-1)
	case wmLUp:
		held := e.held
		e.held = -1
		if e.now != nil {
			e.release()
		}
		if e.word != nil && e.word.grip != nil {
			e.let(at)
		}
		user("ReleaseCapture")
		if held >= 0 && held == e.hit(at) {
			k := e.buttons[held]
			if t := draw.Tool(held); held < len(e.inks) && hasMenu(t) && (at.X >= k.box.Max.X-e.px(chevron+4) || e.tool == t) {
				e.openMenu(t)
			} else {
				k.do()
			}
		}
	case wmCaptureLost:
		if e.now != nil { // app khác giành chuột giữa chừng
			e.drop()
		}
		if e.word != nil {
			e.word.grip = nil
		}
	case wmWheel:
		if e.word != nil {
			e.resize(float64(int16(wp>>16)) / 120) // bàn di chuột gửi từng phần nhỏ của một nấc
		}
	case wmTimer:
		if wp == 2 {
			user("KillTimer", hwnd, 2)
			e.copied = false
			e.redrawBar()
			return 0, true
		}
		if e.word != nil {
			e.word.off = !e.word.off
			e.redraw(e.wordBox())
		}
	case 0x07: // WM_SETFOCUS: quay lại từ cửa sổ khác thì gõ tiếp được ngay
		if e.word != nil {
			user("SetFocus", e.word.edit)
		}
	case wmKeyDown:
		pressed := func(vk uintptr) bool { return int16(user("GetKeyState", vk)) < 0 }
		e.key(wp, pressed(vkControl), pressed(vkShift))
	case wmClose:
		e.close()
	case wmDestroy:
		delete(e.a.editors, hwnd)
		if e.word != nil {
			gdi("DeleteObject", e.word.font)
			e.word = nil
		}
		e.back.close()
		e.back = nil
		go debug.FreeOSMemory()
		return 0, false
	default:
		return 0, false
	}
	return 0, true
}
