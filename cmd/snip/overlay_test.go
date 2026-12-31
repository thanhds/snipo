package main

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"time"
)

func TestPicker(t *testing.T) {
	all := image.Rect(-1920, -200, 1920, 1080)
	front, behind := image.Rect(100, 100, 500, 400), image.Rect(300, 200, 900, 700)
	screens := []image.Rectangle{image.Rect(-1920, -200, 0, 880), image.Rect(0, 0, 1920, 1080)}
	pick := func(from, to image.Point) (image.Rectangle, bool) {
		p := picker{all: all, windows: []image.Rectangle{front, behind}, screen: func(q image.Point) image.Rectangle {
			for _, s := range screens {
				if q.In(s) {
					return s
				}
			}
			return all
		}}
		p.down(from)
		p.move(to)
		return p.up(to)
	}
	for name, c := range map[string]struct {
		from, to image.Point
		want     image.Rectangle
	}{
		"kéo xuôi":                       {image.Pt(10, 20), image.Pt(109, 69), image.Rect(10, 20, 110, 70)},
		"kéo ngược":                      {image.Pt(109, 69), image.Pt(10, 20), image.Rect(10, 20, 110, 70)},
		"màn hình bên trái, toạ độ âm":   {image.Pt(-1920, -200), image.Pt(-1821, -101), image.Rect(-1920, -200, -1820, -100)},
		"tới sát mép phải dưới":          {image.Pt(1820, 980), image.Pt(1919, 1079), image.Rect(1820, 980, 1920, 1080)},
		"kéo quá mép":                    {image.Pt(1900, 1000), image.Pt(2500, 3000), image.Rect(1900, 1000, 1920, 1080)},
		"vạch mỏng một điểm":             {image.Pt(200, 50), image.Pt(299, 50), image.Rect(200, 50, 300, 51)},
		"bấm vào cửa sổ trên cùng":       {image.Pt(350, 250), image.Pt(350, 250), front},
		"bấm hơi run tay":                {image.Pt(350, 250), image.Pt(352, 247), front},
		"bấm vào cửa sổ phía sau":        {image.Pt(600, 500), image.Pt(600, 500), behind},
		"bấm vào chỗ trống lấy màn hình": {image.Pt(-500, 100), image.Pt(-500, 100), screens[0]},
	} {
		if got, ok := pick(c.from, c.to); !ok || got != c.want {
			t.Errorf("%s: %v %v, muốn %v", name, got, ok, c.want)
		}
	}
	var p picker
	if _, ok := p.up(image.Pt(1, 1)); ok {
		t.Error("nhả chuột mà chưa bấm xuống thì không được chụp")
	}
}

// Các vùng bên trong cửa sổ: trỏ vào đâu thì chọn vùng nhỏ nhất đủ lớn ở đó, lăn chuột để ra vùng ngoài hay vào vùng trong.
func TestPickerZones(t *testing.T) {
	window, other := image.Rect(100, 100, 1100, 900), image.Rect(600, 500, 1300, 1000)
	page, card, button := image.Rect(100, 150, 1100, 900), image.Rect(200, 200, 700, 450), image.Rect(220, 400, 300, 430)
	asked := map[image.Rectangle]int{}
	p := picker{all: image.Rect(0, 0, 1920, 1080), windows: []image.Rectangle{window, other},
		screen: func(image.Point) image.Rectangle { return image.Rect(0, 0, 1920, 1080) },
		zones: func(w image.Rectangle) []image.Rectangle {
			asked[w]++
			if w == window {
				return []image.Rectangle{button, card, page}
			}
			return nil
		}}
	is := func(what string, want image.Rectangle) {
		t.Helper()
		if got := p.target(); got != want {
			t.Errorf("%s: %v, muốn %v", what, got, want)
		}
	}
	p.move(image.Pt(500, 300))
	is("trỏ vào thẻ", card)
	p.move(image.Pt(250, 415))
	is("trỏ vào nút: nút quá nhỏ nên lấy thẻ", card)
	p.step(-1)
	is("lăn vào trong tới nút", button)
	p.step(-1)
	is("hết cỡ thì đứng yên", button)
	p.move(image.Pt(500, 300))
	is("ra khỏi nút thì chọn lại từ đầu", card)
	p.step(1)
	is("lăn ra ngoài", page)
	p.move(image.Pt(260, 250))
	is("vẫn ở trong vùng đã lăn tới thì giữ nguyên", page)
	p.step(5)
	is("lăn mạnh ra ngoài là cả cửa sổ", window)
	p.move(image.Pt(1200, 950))
	is("sang cửa sổ khác", other)
	p.step(1)
	p.step(-1)
	is("cửa sổ không dò ra vùng nào", other)
	p.move(image.Pt(500, 300))
	is("quay lại thì chọn lại từ đầu", card)
	p.move(image.Pt(500, 110))
	is("trỏ vào thanh tiêu đề là cả cửa sổ", window)
	p.move(image.Pt(50, 50))
	is("chỗ trống là cả màn hình", image.Rect(0, 0, 1920, 1080))
	p.step(1)
	p.step(-1)

	p.move(image.Pt(698, 300))
	p.down(image.Pt(698, 300))
	p.move(image.Pt(701, 300)) // run tay sang bên ngoài thẻ
	p.step(1)                  // chạm con lăn lúc đang bấm
	if r, ok := p.up(image.Pt(701, 300)); !ok || r != card {
		t.Errorf("bấm vào thẻ mà ra %v", r)
	}
	p.down(image.Pt(300, 300))
	clear(asked)
	p.move(image.Pt(399, 349))
	is("kéo thì lấy đúng chỗ kéo, không dính vào vùng nào", image.Rect(300, 300, 400, 350))
	if len(asked) > 0 {
		t.Error("đang kéo mà vẫn đi dò vùng")
	}

	p = picker{all: p.all, windows: p.windows, screen: p.screen, zones: p.zones, scale: 2, at: image.Pt(500, 160)}
	is("màn hình 200%: thanh tiêu đề cao gấp đôi", window)
	p.move(image.Pt(500, 300))
	is("màn hình 200%: thẻ này vẫn đủ lớn", card)
	p.scale = 3
	is("màn hình 300%: thẻ này coi như nhỏ", page)
}

// Dò thật trên ảnh đứng yên: bấm vào một thẻ trong cửa sổ thì chỉ lấy thẻ đó, lăn chuột thì lấy cả cửa sổ.
func TestCaptureZone(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	window, card := image.Rect(300, 200, 1000, 700), image.Rect(360, 280, 760, 480)
	grab = func(r image.Rectangle) (*canvas, error) {
		c, err := newCanvas(r.Dx(), r.Dy())
		if err != nil {
			return nil, err
		}
		c.Fill(c.Bounds(), 0, 0x336699, 1, c.Bounds())
		c.Fill(window.Sub(r.Min), 0, 0xF1F5F9, 1, c.Bounds())
		c.Fill(card.Sub(r.Min), 8, 0xE2E8F0, 1, c.Bounds())
		c.Fill(card.Sub(r.Min).Inset(1), 7, 0xFFFFFF, 1, c.Bounds())
		c.Fill(image.Rect(400, 320, 520, 332).Sub(r.Min), 0, 0x334155, 1, c.Bounds())
		return c, nil
	}
	b.ui(func() {
		h := newWindow("SnipTestTarget", "", exTool, wsPopup, window, func(uintptr, uint32, uintptr, uintptr) (uintptr, bool) { return 0, false })
		user("ShowWindow", h, 4)
	})
	size := func(n int) image.Point {
		t.Helper()
		waitFor(t, "ảnh", func() bool { return b.clips() == n && len(b.files()) == n })
		b.mu.Lock()
		defer b.mu.Unlock()
		m, err := png.Decode(bytes.NewReader(b.clip[n-1]))
		if err != nil {
			t.Fatal(err)
		}
		return m.Bounds().Size()
	}
	in := image.Pt(600, 400)

	h := b.press(shoot)
	b.mouse(h, wmMouseMove, 0, in.X, in.Y)
	b.drag(h, in)
	if got := size(1); got != card.Size() {
		t.Errorf("bấm vào thẻ ra cỡ %v, muốn %v", got, card.Size())
	}

	spin := func(h uintptr, delta int) { // con lăn báo toạ độ màn hình, khác các sự kiện chuột còn lại
		user("PostMessageW", h, wmWheel, uintptr(uint16(int16(delta)))<<16, uintptr(uint16(in.X))|uintptr(uint16(in.Y))<<16)
	}
	h = b.press(shoot)
	b.mouse(h, wmMouseMove, 0, in.X, in.Y)
	for range 3 { // bàn di chuột gửi từng nấc nhỏ
		spin(h, 40)
	}
	b.drag(h, in)
	if got := size(2); got != window.Size() {
		t.Errorf("lăn một nấc rồi bấm ra cỡ %v, muốn cả cửa sổ %v", got, window.Size())
	}

	h = b.press(shoot)
	b.mouse(h, wmMouseMove, 0, in.X, in.Y)
	spin(h, 120)
	spin(h, -120)
	b.drag(h, in)
	if got := size(3); got != card.Size() {
		t.Errorf("lăn ra rồi lăn vào thì ra cỡ %v, muốn %v", got, card.Size())
	}

	h = b.press(read) // đọc chữ cũng theo vùng đó
	b.mouse(h, wmMouseMove, 0, in.X, in.Y)
	b.ui(func() {
		if got := b.a.overlay.pick.target(); got != card {
			t.Errorf("chế độ đọc chữ trỏ vào %v, muốn %v", got, card)
		}
	})
	user("PostMessageW", b.a.hwnd, wmHotkey, vkEscape, 0)
}

// Chạy cả lượt trên desktop ẩn: bấm phím, kéo, ảnh vào clipboard và ra file.
func TestCapture(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	open := func() uintptr { return b.press(shoot) }
	closed := func() bool { return !shown(classShot) && !shown(classDim) }
	last := func(n int) image.Image {
		t.Helper()
		waitFor(t, "ảnh trong clipboard và file", func() bool { return b.clips() == n && len(b.files()) == n })
		b.mu.Lock()
		defer b.mu.Unlock()
		m, err := png.Decode(bytes.NewReader(b.clip[n-1]))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	same := func(m image.Image, r image.Rectangle) {
		t.Helper()
		if m.Bounds().Size() != r.Size() {
			t.Fatalf("cỡ %v, muốn %v", m.Bounds().Size(), r.Size())
		}
		for y := range r.Dy() {
			for x := range r.Dx() {
				cr, cg, cb, _ := m.At(x, y).RGBA()
				if got, want := 0xFF000000|cr>>8<<16|cg>>8<<8|cb>>8, screenAt(r.Min.X+x, r.Min.Y+y); got != want {
					t.Fatalf("điểm (%d, %d) là %08x, muốn %08x: sai vùng, hoặc lấy nhầm bản đã làm tối", x, y, got, want)
				}
			}
		}
	}

	h := open()
	b.drag(h, image.Pt(240, 150), image.Pt(200, 140), image.Pt(101, 91)) // kéo ngược
	same(last(1), image.Rect(101, 91, 241, 151))
	waitFor(t, "lớp phủ đóng", closed)

	// Enter: cả màn hình đang trỏ.
	open()
	user("PostMessageW", b.a.hwnd, wmHotkey, vkReturn, 0)
	same(last(2), monitorAt(cursor()).full)
	waitFor(t, "lớp phủ đóng", closed)

	// Bấm vào một cửa sổ.
	r := image.Rect(300, 200, 620, 410)
	var target uintptr
	b.ui(func() {
		target = newWindow("SnipTestTarget", "", exTool, wsPopup, r, func(uintptr, uint32, uintptr, uintptr) (uintptr, bool) { return 0, false })
		user("ShowWindow", target, 4)
	})
	h = open()
	b.drag(h, image.Pt(400, 300))
	same(last(3), r)
	b.ui(func() { user("DestroyWindow", target) })

	// Các cách bỏ đều phải đóng lớp phủ và không ra ảnh.
	for name, do := range map[string]func(h uintptr){
		"Esc":              func(uintptr) { user("PostMessageW", b.a.hwnd, wmHotkey, vkEscape, 0) },
		"Esc khi có focus": func(h uintptr) { user("PostMessageW", h, wmKeyDown, vkEscape, 0) },
		"chuột phải":       func(h uintptr) { b.mouse(h, wmRDown, 2, 50, 50); b.mouse(h, wmRUp, 0, 50, 50) },
		"Alt+F4":           func(h uintptr) { user("PostMessageW", h, wmClose, 0, 0) },
		"đang kéo thì Esc": func(h uintptr) {
			b.mouse(h, wmLDown, 1, 20, 20)
			b.mouse(h, wmMouseMove, 1, 90, 90)
			user("PostMessageW", b.a.hwnd, wmHotkey, vkEscape, 0)
			b.mouse(h, wmLUp, 0, 90, 90)
		},
	} {
		do(open())
		waitFor(t, name+" đóng lớp phủ", closed)
	}
	time.Sleep(100 * time.Millisecond)
	if b.clips() != 3 || len(b.files()) != 3 {
		t.Errorf("bỏ rồi mà vẫn ra ảnh: %d clipboard, %d file", b.clips(), len(b.files()))
	}

	// Hụt sự kiện nhả chuột (app khác giành mất): không được kẹt ở trạng thái đang kéo.
	h = open()
	b.mouse(h, wmLDown, 1, 20, 20)
	b.mouse(h, wmMouseMove, 1, 90, 90)
	b.mouse(h, wmMouseMove, 0, 120, 120)
	b.ui(func() {
		if b.a.overlay.pick.dragging() {
			t.Error("tay đã rời chuột mà vùng chọn vẫn chạy theo")
		}
	})
	b.drag(h, image.Pt(10, 10), image.Pt(59, 39))
	same(last(4), image.Rect(10, 10, 60, 40))

	// Bấm phím lại khi đang kéo: làm lại từ đầu và vẫn chụp được; không rò GDI sau nhiều lượt.
	objects := func() uintptr { return user("GetGuiResources", ^uintptr(0), 0) }
	h = open()
	b.mouse(h, wmLDown, 1, 20, 20)
	before := objects()
	for range 20 {
		b.a.trigger("test", shoot)
	}
	open()
	waitFor(t, "trả lại hết đối tượng GDI của các lượt bị bỏ", func() bool { return objects() <= before })
	b.drag(find(classShot), image.Pt(30, 30), image.Pt(129, 79))
	same(last(5), image.Rect(30, 30, 130, 80))
}

// Chọn xong trước cả khi ảnh kịp về (máy chậm, tay nhanh) thì vẫn phải ra đúng vùng đó.
func TestCaptureBeforeShotArrives(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	fast := grab
	grab = func(r image.Rectangle) (*canvas, error) { time.Sleep(400 * time.Millisecond); return fast(r) }
	b.a.trigger("test", shoot)
	waitFor(t, "lớp tối", func() bool { return shown(classDim) })
	b.drag(find(classDim), image.Pt(100, 100), image.Pt(149, 119))
	waitFor(t, "ảnh", func() bool { return b.clips() == 1 && len(b.files()) == 1 })
	m, _ := png.Decode(bytes.NewReader(b.clip[0]))
	if m.Bounds().Size() != image.Pt(50, 20) {
		t.Errorf("cỡ %v", m.Bounds().Size())
	}

	// Bấm một cái chứ không kéo: lúc đó chưa biết có cửa sổ nào, nhưng vẫn phải ra cửa sổ dưới con trỏ chứ không phải cả màn hình.
	target := image.Rect(300, 200, 620, 410)
	b.ui(func() {
		h := newWindow("SnipTestTarget", "", exTool, wsPopup, target, func(uintptr, uint32, uintptr, uintptr) (uintptr, bool) { return 0, false })
		user("ShowWindow", h, 4)
	})
	b.a.trigger("test", shoot)
	waitFor(t, "lớp tối", func() bool { return shown(classDim) })
	b.drag(find(classDim), image.Pt(400, 300))
	b.mouse(find(classDim), wmMouseMove, 0, 900, 600) // chuột đi tiếp trong lúc chờ
	waitFor(t, "ảnh", func() bool { return b.clips() == 2 && len(b.files()) == 2 })
	m, _ = png.Decode(bytes.NewReader(b.clip[1]))
	if m.Bounds().Size() != target.Size() {
		t.Errorf("bấm sớm vào cửa sổ ra cỡ %v, muốn %v", m.Bounds().Size(), target.Size())
	}

	b.a.trigger("test", shoot) // huỷ khi ảnh còn đang trên đường về
	waitFor(t, "lớp tối", func() bool { return shown(classDim) })
	b.ui(func() {}) // lớp tối hiện trước khi Esc được đăng ký xong; gửi sớm hơn thì Windows bỏ mất phím
	user("PostMessageW", b.a.hwnd, wmHotkey, vkEscape, 0)
	time.Sleep(700 * time.Millisecond)
	if shown(classDim) || shown(classShot) || b.clips() != 2 {
		t.Error("đã huỷ mà lớp phủ hiện lại khi ảnh về tới")
	}
}

func TestCaptureFailures(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	notes := make(chan string, 9)
	b.ui(func() { b.a.notify = func(title, _, _ string) { notes <- title } })
	good := grab
	grab = func(image.Rectangle) (*canvas, error) { return nil, errGrab }
	b.a.trigger("test", shoot)
	if got := next(t, notes); got != "Chưa chụp được" {
		t.Errorf("báo %q", got)
	}
	waitFor(t, "lớp phủ đóng", func() bool { return !shown(classDim) && !shown(classShot) })

	grab = good
	setClipboard = func(_, _ []byte) error { return errClipboard } // app khác giữ clipboard: file vẫn phải có
	b.drag(b.press(shoot), image.Pt(10, 10), image.Pt(60, 60))
	if got := next(t, notes); got != "Chưa chép được" {
		t.Errorf("báo %q", got)
	}
	waitFor(t, "file", func() bool { return len(b.files()) == 1 })
}

// Nền tối đi một nửa, vùng đang kéo giữ nguyên độ sáng, viền không đè lên vùng đó.
func TestCompose(t *testing.T) {
	size := image.Rect(-50, -20, 250, 180) // màn hình có toạ độ âm
	o := overlay{edge: 2, pick: picker{all: size, screen: func(image.Point) image.Rectangle { return size }}}
	var err error
	if o.shot, err = newCanvas(300, 200); err != nil {
		t.Fatal(err)
	}
	if o.back, err = newCanvas(300, 200); err != nil {
		t.Fatal(err)
	}
	defer o.shot.close()
	defer o.back.close()
	for i := range o.shot.Pix {
		o.shot.Pix[i] = screenAt(i%300, i/300)
	}
	check := func(what string, bright, ring image.Rectangle) {
		t.Helper()
		for y := range 200 {
			for x := range 300 {
				at, src := image.Pt(x, y), screenAt(x, y)
				want := src >> 1 & 0x7F7F7F
				switch {
				case at.In(bright):
					want = src
				case at.In(ring) && !at.In(ring.Inset(2)):
					want = 0xFF<<24 | accent
				}
				if got := o.back.Pix[y*300+x]; got&0xFFFFFF != want&0xFFFFFF {
					t.Fatalf("%s: %v là %06x, muốn %06x", what, at, got&0xFFFFFF, want&0xFFFFFF)
				}
			}
		}
	}
	o.pick.windows = []image.Rectangle{image.Rect(0, 0, 100, 90)}
	o.pick.move(image.Pt(10, 10))
	o.compose(o.back.Bounds())
	check("trỏ vào cửa sổ", image.Rectangle{}, image.Rect(50, 20, 150, 110))

	// Đổi trạng thái rồi chỉ ghép lại phần change báo: kết quả phải y như ghép lại tất cả.
	step := func(f func()) {
		look := func() image.Rectangle { return o.pick.target().Sub(size.Min).Inset(-o.edge) }
		old := look()
		f()
		o.compose(old)
		o.compose(look())
	}
	step(func() { o.pick.down(image.Pt(20, 30)) })
	step(func() { o.pick.move(image.Pt(120, 80)) })
	step(func() { o.pick.move(image.Pt(60, 140)) })
	check("đang kéo", image.Rect(70, 50, 111, 161), image.Rect(68, 48, 113, 163))
	step(func() { o.pick.move(image.Pt(400, 400)) }) // quá mép
	check("kéo quá mép", image.Rect(70, 50, 300, 200), image.Rect(68, 48, 302, 202))

	seen := map[uint32]bool{} // mỗi việc một màu viền, để nhìn là biết đang chụp, đọc chữ hay quay
	for m := range o.pointers {
		o.mode = mode(m)
		o.compose(o.back.Bounds())
		seen[o.back.Pix[48*300+100]] = true
	}
	if len(seen) != len(o.pointers) {
		t.Errorf("%d việc mà chỉ có %d màu viền", len(o.pointers), len(seen))
	}
}

// Con trỏ phải thấy rõ trên mọi nền, nhất là nền trắng đã làm tối một nửa: con trỏ có sẵn của Windows đảo màu nền nên ở đó nó tàng
// hình, vì xám giữa đảo lại vẫn là xám giữa.
func TestPointerStandsOut(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	o := newApp().overlay
	for m, name := range [...]string{shoot: "chụp", read: "đọc chữ"} {
		for _, paper := range []uint32{0x7F7F7F, 0x000000, 0xFFFFFF, 0x1F8A70} {
			c, err := newCanvas(64, 64)
			if err != nil {
				t.Fatal(err)
			}
			c.Fill(c.Bounds(), 0, paper, 1, c.Bounds())
			user("DrawIconEx", c.dc, 16, 16, o.pointers[m], 0, 0, 0, 0, 3)
			gdi("GdiFlush")
			clear := 0
			for _, p := range c.Pix {
				if d := int(p>>8&255) - int(paper>>8&255); d >= 100 || d <= -100 {
					clear++
				}
			}
			if clear < 20 {
				t.Errorf("con trỏ %s trên nền %06x chỉ có %d điểm nhìn rõ", name, paper, clear)
			}
			c.close()
		}
	}
}

// App khác treo mà đang giữ clipboard thì Windows bắt người ghi sau phải chờ vài giây. Trong lúc đó lớp phủ vẫn phải lên
// ngay, và các ảnh vẫn vào clipboard đúng thứ tự đã chụp.
func TestSlowClipboard(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	fast, stuck, release := setClipboard, make(chan string, 9), make(chan struct{})
	setClipboard = func(png, raw []byte) error {
		stuck <- "clipboard đang bị giữ"
		<-release
		return fast(png, raw)
	}
	b.drag(b.press(shoot), image.Pt(0, 0), image.Pt(1500, 900)) // ảnh lớn, nén lâu
	next(t, stuck)
	h := b.press(shoot) // clipboard vẫn đang bị giữ mà lớp phủ phải lên được
	if b.clips() != 0 {
		t.Error("bệ thử sai: clipboard không bị giữ")
	}
	b.drag(h, image.Pt(0, 0), image.Pt(9, 9))
	close(release)
	waitFor(t, "hai ảnh", func() bool { return b.clips() == 2 && len(b.files()) == 2 })
	if a, z := len(b.clip[0]), len(b.clip[1]); a < z {
		t.Errorf("clipboard giữ ảnh cũ: ảnh sau cùng nặng %d byte, ảnh trước đó %d byte", z, a)
	}
}
