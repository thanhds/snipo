package main

// Lớp phủ để chọn vùng. Chụp cả hai màn hình mất cỡ 80 ms nên không thể chụp xong mới hiện: một lớp tối đơn giản lên trước
// (khoảng 20 ms), rồi cửa sổ mang ảnh đứng yên lặng lẽ thay vào khi ảnh về. Ảnh đứng yên nên chọn được cả thứ chỉ hiện thoáng
// qua như menu, tooltip hay video.

import (
	"image"
	"log"
	"slices"
	"time"
	"unsafe"

	"snip/internal/draw"
	"snip/internal/zone"
)

const (
	classDim, classShot = "SnipDim", "SnipShot"

	accent = 0x6FDCB0
	slack  = 4 // nhích chuột ít hơn mức này thì là bấm, không phải kéo

	// Vùng nhỏ hơn mức này thì phải lăn chuột vào mới chọn tới. Trong 3.199 ảnh chụp thật, 98% đều lớn hơn.
	leastW, leastH = 200, 80
	titleBar       = 32 // trỏ vào phần trên cùng này của cửa sổ thì lấy cả cửa sổ
)

// picker quyết định vùng nào được chọn. Mọi toạ độ là toạ độ màn hình.
type picker struct {
	all      image.Rectangle                         // khung bao mọi màn hình
	windows  []image.Rectangle                       // cửa sổ, trên trước dưới sau
	screen   func(image.Point) image.Rectangle       // màn hình chứa một điểm
	zones    func(image.Rectangle) []image.Rectangle // các vùng bên trong một cửa sổ, nhỏ trước lớn sau
	scale    float64                                 // 1 là 96 dpi
	from, at image.Point
	pressed  bool
	held     image.Rectangle // vùng đã lăn chuột tới, giữ nguyên cho tới khi con trỏ ra khỏi nó
}

// dragging: đang kéo thật chứ không phải mới bấm xuống.
func (p *picker) dragging() bool {
	d := p.at.Sub(p.from)
	return p.pressed && max(d.X, -d.X, d.Y, -d.Y) >= slack
}

// levels là các vùng chồng lên nhau tại at, nhỏ trước lớn sau, cuối cùng là cả cửa sổ; first là vùng được chọn sẵn. Ngoài mọi
// cửa sổ thì chỉ có cả màn hình.
func (p *picker) levels(at image.Point) (list []image.Rectangle, first int) {
	i := slices.IndexFunc(p.windows, func(w image.Rectangle) bool { return at.In(w) })
	if i < 0 {
		return []image.Rectangle{p.screen(at)}, 0
	}
	w := p.windows[i]
	if p.zones != nil {
		for _, z := range p.zones(w) {
			if at.In(z) {
				list = append(list, z)
			}
		}
	}
	px := func(n int) int { return int(float64(n) * max(p.scale, 1)) }
	list = append(list, w)
	for first < len(list)-1 && (list[first].Dx() < px(leastW) || list[first].Dy() < px(leastH) || at.Y < w.Min.Y+px(titleBar)) {
		first++
	}
	return
}

// target là vùng sẽ lấy nếu nhả chuột ngay lúc này: vùng đang kéo, không thì vùng, cửa sổ hay màn hình đang trỏ.
func (p *picker) target() image.Rectangle {
	if p.dragging() { // gồm cả điểm đầu và điểm cuối, nếu không thì chẳng bao giờ lấy được cột sát mép phải
		return image.Rect(min(p.from.X, p.at.X), min(p.from.Y, p.at.Y), max(p.from.X, p.at.X)+1, max(p.from.Y, p.at.Y)+1).Intersect(p.all)
	}
	at := p.at
	if p.pressed { // bấm vào vùng nào thì lấy vùng đó, dù tay có run sang bên cạnh
		at = p.from
	}
	list, first := p.levels(at)
	if slices.Contains(list, p.held) {
		return p.held
	}
	return list[first]
}

// step chuyển sang vùng rộng hơn n nấc (n âm: hẹp hơn).
func (p *picker) step(n int) {
	if !p.pressed {
		list, _ := p.levels(p.at)
		p.held = list[min(max(slices.Index(list, p.target())+n, 0), len(list)-1)]
	}
}

func (p *picker) down(at image.Point) { p.from, p.at, p.pressed = at, at, true }

func (p *picker) move(at image.Point) {
	p.at = at
	if p.pressed { // đang kéo thì không cần biết ở đó có vùng nào
		return
	}
	if list, _ := p.levels(at); !slices.Contains(list, p.held) {
		p.held = image.Rectangle{}
	}
}

func (p *picker) up(at image.Point) (r image.Rectangle, ok bool) {
	if !p.pressed {
		return
	}
	p.at = at
	r = p.target()
	p.pressed = false
	return r, !r.Empty()
}

type overlay struct {
	a          *app
	mode       mode
	dim, win   uintptr // lớp tối hiện ngay; cửa sổ mang ảnh đứng yên
	early      bool    // lớp tối không lọt vào ảnh chụp, nên được hiện trước khi chụp
	open       bool
	turn       int // số thứ tự lần bấm phím, để bỏ ảnh của lần đã huỷ
	since      time.Time
	shot, back *canvas // ảnh gốc; ảnh ghép sẵn để đưa ra cửa sổ, nhờ vậy không nhấp nháy
	pick       picker
	found      map[image.Rectangle][]image.Rectangle // các vùng đã dò, theo khung cửa sổ
	spin       int                                   // phần lăn chuột chưa đủ một nấc
	want       image.Rectangle                       // đã chọn xong nhưng ảnh chưa về; đúng một điểm thì là một cú bấm
	edge       int
	before     uintptr    // cửa sổ đang dùng trước đó, để trả lại focus
	pointers   [3]uintptr // con trỏ chuột theo mode
}

func newOverlay(a *app) *overlay {
	o := &overlay{a: a}
	o.pointers[shoot] = pointer([]draw.Pt{{X: -10}, {X: 10}}, []draw.Pt{{Y: -10}, {Y: 10}})
	o.pointers[film] = o.pointers[shoot]
	o.pointers[read] = pointer([]draw.Pt{{Y: -7}, {Y: 7}}, []draw.Pt{{X: -3, Y: -8}, {X: -1, Y: -8}}, []draw.Pt{{X: 1, Y: -8}, {X: 3, Y: -8}},
		[]draw.Pt{{X: -3, Y: 8}, {X: -1, Y: 8}}, []draw.Pt{{X: 1, Y: 8}, {X: 3, Y: 8}})
	o.dim = newWindow(classDim, "", exLayered|exTopmost|exTool|exNoActivate, wsPopup, image.Rectangle{}, o.handle)
	user("SetLayeredWindowAttributes", o.dim, 0, 128, 2 /*LWA_ALPHA*/)
	o.early = user("SetWindowDisplayAffinity", o.dim, 0x11 /*WDA_EXCLUDEFROMCAPTURE*/) != 0
	// Cửa sổ này thì không loại khỏi ảnh chụp: người dùng máy qua Parsec hay đang chia sẻ màn hình vẫn phải nhìn thấy nó.
	o.win = newWindow(classShot, "", exTopmost|exTool, wsPopup, image.Rectangle{}, o.handle)
	return o
}

// pointer tạo con trỏ trắng viền tối từ các nét, gốc toạ độ là điểm trỏ. Không dùng con trỏ có sẵn vì chữ thập và chữ I của Windows
// đảo màu nền, mà trắng làm tối một nửa rồi đảo lại vẫn y nguyên, nên trên lớp phủ không nhìn thấy chúng.
// ponytail: cỡ cố định 32 điểm, nhân theo tỉ lệ màn hình khi có màn hình trên 150%.
func pointer(strokes ...[]draw.Pt) uintptr {
	const size, spot = 32, 15
	c, err := newCanvas(size, size)
	if err != nil {
		return user("LoadCursorW", 0, crossCursor)
	}
	defer c.close()
	for _, pen := range [...]struct {
		width, alpha float64
		tint         uint32
	}{{3, 0.75, 0}, {1, 1, 0xFFFFFF}} {
		for _, s := range strokes {
			var at []draw.Pt
			for _, p := range s {
				at = append(at, draw.Pt{X: spot + 0.5 + p.X, Y: spot + 0.5 + p.Y})
			}
			c.Stroke(at, pen.width, pen.tint, pen.alpha, c.Bounds())
		}
	}
	gdi("GdiFlush")
	gdi("SelectObject", c.dc, c.old) // ảnh còn nằm trong DC thì không làm con trỏ được
	var opaque [size * size / 8]byte
	mask := gdi("CreateBitmap", size, size, 1, 1, uintptr(unsafe.Pointer(&opaque)))
	defer gdi("DeleteObject", mask)
	return user("CreateIconIndirect", uintptr(unsafe.Pointer(&struct {
		icon        int32 // 0: con trỏ
		x, y        uint32
		mask, color uintptr
	}{0, spot, spot, mask, c.bmp})))
}

// begin mở lớp phủ. Đang mở mà bấm lại thì làm lại từ đầu, nên không có trạng thái nào làm phím này mất tác dụng. Riêng phím quay
// thì đang quay mà bấm lại là dừng.
func (o *overlay) begin(src string, m mode, pressed time.Time) {
	if m == film && o.a.rec != nil {
		o.a.cut()
		return
	}
	o.close()
	o.a.preview.hide() // kẻo nó lọt vào ảnh mới
	o.open, o.mode, o.since = true, m, pressed
	o.turn++
	turn, all, at := o.turn, desktop(), cursor()
	scale := monitorAt(at).scale
	o.pick = picker{all: all, at: at, zones: o.zones, scale: scale, screen: func(p image.Point) image.Rectangle { return monitorAt(p).full }}
	o.edge, o.spin, o.found = max(int(2*scale), 2), 0, map[image.Rectangle][]image.Rectangle{}
	if o.early {
		place(o.dim, all, swpShow|swpNoActivate)
		dwm("DwmFlush") // lên hình rồi mới chụp; chụp song song thì nó phải chờ theo
	}
	log.Printf("%s: lớp phủ %d ms", src, time.Since(pressed).Milliseconds())
	for _, k := range [...]uintptr{vkEscape, vkReturn} { // nhận phím mà không cần focus
		user("RegisterHotKey", o.a.hwnd, k, 0x4000 /*NOREPEAT*/, k)
	}
	switch m {
	case read:
		go o.a.warm() // nạp bộ đọc trong lúc người dùng còn đang chọn
	case film:
		o.a.ready()
	}
	go func() {
		windows := windowRects(o.dim, o.win)
		shot, err := grab(all)
		o.a.run(func() { o.ready(turn, shot, windows, err) })
	}()
}

// ready nhận ảnh vừa chụp và cho cửa sổ ảnh thay lớp tối.
func (o *overlay) ready(turn int, shot *canvas, windows []image.Rectangle, err error) {
	if !o.open || turn != o.turn {
		shot.close()
		return
	}
	o.shot, o.pick.windows = shot, windows
	if err == nil && o.want.Empty() {
		o.back, err = newCanvas(shot.W, shot.H)
	}
	if err != nil {
		o.close()
		o.a.notify("Chưa chụp được", err.Error(), "")
		return
	}
	log.Printf("  ảnh %d ms", time.Since(o.since).Milliseconds())
	if !o.want.Empty() {
		if o.want.Size() == image.Pt(1, 1) { // lúc bấm chưa biết ở đó có gì, giờ mới chọn được
			o.pick.at = o.want.Min
			o.want = o.pick.target()
		}
		o.finish(o.want)
		return
	}
	dwmSet(o.win, dwmCloak, 1) // giấu cho tới khi vẽ xong, nếu không sẽ chớp một khung hình trống
	place(o.win, o.pick.all, swpShow|swpNoActivate)
	user("UpdateWindow", o.win)
	gdi("GdiFlush")
	dwmSet(o.win, dwmCloak, 0)
	if o.pick.pressed {
		user("SetCapture", o.win)
	}
	dwm("DwmFlush")
	hide(o.dim)
	o.before = user("GetForegroundWindow")
	activate(o.win) // để menu, Start đang mở tự đóng lại; chúng đã nằm trong ảnh rồi
}

// zones dò các vùng bên trong cửa sổ w trên ảnh đứng yên. Mỗi cửa sổ dò một lần, lúc con trỏ vào nó lần đầu; cửa sổ kín màn
// hình mất khoảng 10 ms nên làm luôn trên luồng giao diện, khỏi lo ảnh bị đóng giữa chừng.
func (o *overlay) zones(w image.Rectangle) []image.Rectangle {
	if o.shot == nil {
		return nil
	}
	list, ok := o.found[w]
	if !ok {
		start := time.Now()
		for _, z := range zone.Find(&o.shot.Image, w.Sub(o.pick.all.Min)) {
			list = append(list, z.Add(o.pick.all.Min))
		}
		o.found[w] = list
		log.Printf("  dò %d vùng trong cửa sổ %dx%d: %d ms", len(list), w.Dx(), w.Dy(), time.Since(start).Milliseconds())
	}
	return list
}

func (o *overlay) close() {
	if !o.open {
		return
	}
	o.open, o.want, o.pick.pressed = false, image.Rectangle{}, false
	o.a.spare.rest()
	o.a.spare = nil
	for _, k := range [...]uintptr{vkEscape, vkReturn} {
		user("UnregisterHotKey", o.a.hwnd, k)
	}
	if o.before != 0 && user("GetForegroundWindow") == o.win {
		user("SetForegroundWindow", o.before)
	}
	o.before = 0
	hide(o.win)
	hide(o.dim)
	o.shot.close()
	o.back.close()
	o.shot, o.back = nil, nil
}

func (o *overlay) finish(r image.Rectangle) {
	if o.shot == nil { // tay nhanh hơn máy: chờ ảnh về rồi cắt
		o.want = r
		return
	}
	m, wide := o.mode, r
	if m == film {
		c := o.a.spare
		o.a.spare = nil // nếu không thì đóng lớp phủ là cho nó nghỉ
		o.close()
		dwm("DwmFlush") // lớp phủ biến khỏi màn hình rồi mới quay
		o.a.record(r, c)
		return
	}
	if m == read { // lấy dư ra xung quanh: kéo lẹm vào mã QR thì vẫn đọc được
		wide = r.Inset(-24 - max(r.Dx(), r.Dy())/5).Intersect(o.pick.all)
	}
	img := o.shot.Crop(wide.Sub(o.pick.all.Min))
	o.close()
	if m == read {
		o.a.read(img, r.Sub(wide.Min), monitorAt(r.Min.Add(r.Max).Div(2)))
	} else {
		o.a.captured(img, r)
	}
}

// key nhận Esc và Enter, dù tới từ phím tắt toàn cục hay từ cửa sổ.
func (o *overlay) key(vk uintptr) {
	switch {
	case !o.open:
	case vk == vkEscape:
		o.close()
	case vk == vkReturn:
		o.finish(monitorAt(o.pick.at).full)
	}
}

func (o *overlay) handle(hwnd uintptr, msg uint32, wp, lp uintptr) (uintptr, bool) {
	at := pointOf(lp).Add(o.pick.all.Min)
	switch msg {
	case wmPaint:
		if o.back == nil {
			return 0, false // lớp tối: nền đen của cửa sổ là đủ
		}
		painting(hwnd, func(dc uintptr, r image.Rectangle) {
			o.compose(r)
			o.back.blit(dc, r)
		})
	case wmErase:
		return 1, hwnd == o.win
	case wmSetCursor:
		user("SetCursor", o.pointers[o.mode])
		return 1, true
	case wmMouseMove:
		o.change(func() {
			if wp&1 == 0 {
				o.pick.pressed = false // hụt mất lúc nhả chuột
			}
			o.pick.move(at)
		})
	case wmLDown:
		user("SetCapture", hwnd)
		o.change(func() { o.pick.down(at) })
	case wmLUp:
		tap := !o.pick.dragging()
		r, ok := o.pick.up(at)
		user("ReleaseCapture")
		if tap && o.shot == nil {
			r = image.Rectangle{Min: o.pick.from, Max: o.pick.from.Add(image.Pt(1, 1))}
		}
		if ok && o.open {
			o.finish(r)
		}
	case wmWheel: // một nấc là 120; bàn di chuột gửi từng chút một
		o.spin += int(int16(wp >> 16))
		if n := o.spin / 120; n != 0 {
			o.spin %= 120
			o.change(func() { o.pick.step(n) })
		}
	case wmRUp, wmClose: // lúc nhả chứ không phải lúc bấm, nếu không lần nhả sẽ mở menu của app bên dưới
		o.close()
	case wmKeyDown:
		o.key(wp)
	default:
		return 0, false
	}
	return 0, true
}

// change đổi trạng thái chọn rồi vẽ lại đúng phần khác đi.
func (o *overlay) change(f func()) {
	look := func() image.Rectangle { return o.pick.target().Sub(o.pick.all.Min).Inset(-o.edge) }
	old := look()
	f()
	if now := look(); now != old || o.pick.dragging() {
		invalidate(o.win, old)
		invalidate(o.win, now)
	}
}

// compose ghép phần r của lớp phủ: ảnh tối đi một nửa, vùng đang kéo thì giữ nguyên độ sáng, có viền quanh vùng sẽ lấy.
func (o *overlay) compose(r image.Rectangle) {
	r = r.Intersect(o.back.Bounds())
	ring, lit := o.pick.target().Sub(o.pick.all.Min), image.Rectangle{}
	if o.pick.dragging() {
		lit = ring.Intersect(r)
		ring = ring.Inset(-o.edge) // viền nằm ngoài để không che gì; của cửa sổ thì nằm trong, vì có cửa sổ kín cả màn hình
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		from, to := o.shot.Pix[y*o.shot.W+r.Min.X:][:r.Dx()], o.back.Pix[y*o.back.W+r.Min.X:][:r.Dx()]
		for i, p := range from {
			to[i] = p >> 1 & 0x7F7F7F
		}
		if y >= lit.Min.Y && y < lit.Max.Y {
			copy(to[lit.Min.X-r.Min.X:lit.Max.X-r.Min.X], from[lit.Min.X-r.Min.X:])
		}
	}
	tint := [...]uint32{shoot: accent, read: palette[1], film: palette[0]}[o.mode] // nhìn màu viền là biết đang chụp, đọc chữ hay quay
	outline(&o.back.Image, ring, o.edge, tint, r)
}
