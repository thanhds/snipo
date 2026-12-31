package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"

	"snip/internal/draw"
)

// tap bấm một cái ở điểm p của ảnh.
func (b *bench) tap(e *editor, p image.Point) { b.sweep(e, p) }

// say gõ chữ như bộ gõ vẫn làm: từng ký tự đi qua hàng đợi thông điệp.
func (b *bench) say(e *editor, s string) {
	var to uintptr
	b.ui(func() { to = e.word.edit })
	for _, c := range windows.StringToUTF16(s) {
		if c != 0 {
			user("PostMessageW", to, 0x102 /*WM_CHAR*/, uintptr(c), 1)
		}
	}
	b.ui(func() {})
}

func (b *bench) hitKey(e *editor, vk uintptr) {
	b.ui(func() { user("PostMessageW", user("GetFocus"), wmKeyDown, vk, 1) })
	b.ui(func() {})
	b.ui(func() {})
}

func typed(e *editor) string {
	if e.word == nil {
		return "(không gõ)"
	}
	return windows.UTF16ToString(e.word.text)
}

// inked đếm điểm khác ảnh gốc trong vùng r của ảnh m.
func inked(e *editor, m *draw.Image, r image.Rectangle) (n int) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if m.Pix[y*m.W+x] != e.doc.Base.Pix[y*m.W+x] {
				n++
			}
		}
	}
	return
}

func TestTyping(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	e := b.edit(image.Rect(40, 30, 640, 430))
	all := image.Rect(0, 0, 600, 400)
	ink := func(r image.Rectangle) (n int) { b.ui(func() { n = inked(e, e.live, r) }); return }
	b.ui(func() { e.key('7', false, false) })

	// Bấm rồi gõ: chữ hiện ngay trên ảnh, quanh chỗ bấm. UniKey sửa dấu bằng cách xoá lùi rồi gõ lại.
	b.tap(e, image.Pt(100, 100))
	b.say(e, "Bàn nam\b\b\bnăm")
	b.ui(func() {
		if got := typed(e); got != "Bàn năm" {
			t.Fatalf("gõ ra %q", got)
		}
		if user("GetFocus") != e.word.edit {
			t.Error("bấm xong phải gõ được ngay")
		}
	})
	one := ink(all)
	if one < 200 || ink(image.Rect(95, 80, 300, 125)) != one {
		t.Errorf("%d điểm dính mực, trong đó %d nằm đúng chỗ", one, ink(image.Rect(95, 80, 300, 125)))
	}
	b.say(e, "\rba")
	if two := ink(image.Rect(95, 122, 300, 150)); two < 40 {
		t.Errorf("dòng hai chỉ có %d điểm", two)
	}

	// Phím của cửa sổ vẽ không được ăn mất chữ: số 1 là chữ số, không phải công cụ bút.
	b.hitKey(e, '1')
	b.ui(func() {
		if e.tool != draw.Text || e.word == nil {
			t.Error("đang gõ mà phím số đổi công cụ")
		}
		if typed(e) != "Bàn năm\r\nba1" {
			t.Errorf("bấm phím 1 ra %q", typed(e))
		}
	})
	b.hitKey(e, 0x08) // xoá chữ số vừa rồi

	// Đổi màu, đổi cỡ áp ngay vào chữ đang gõ.
	b.ui(func() {
		e.dip(3)
		before := e.word.size
		user("SendMessageW", e.hwnd, wmWheel, 240<<16, 0)
		if e.word.op.Color != palette[3] || e.word.size.X <= before.X || e.word.size.Y <= before.Y {
			t.Errorf("màu %06x, cỡ %v rồi %v", e.word.op.Color, before, e.word.size)
		}
	})

	// Kéo thì dời chữ, giữ nguyên nội dung và cỡ.
	var size image.Point
	b.ui(func() { size = e.word.size })
	b.sweep(e, image.Pt(110, 105), image.Pt(200, 200), image.Pt(310, 255))
	b.ui(func() {
		if at := e.word.corner(); typed(e) != "Bàn năm\r\nba" || e.word.size != size || at.X < 295 || at.X > 305 {
			t.Errorf("sau khi dời: %q cỡ %v ở %v", typed(e), e.word.size, at)
		}
	})
	if n := ink(image.Rect(0, 0, 290, 200)); n != 0 {
		t.Errorf("chỗ cũ còn dính %d điểm", n)
	}

	// Bấm một cái trong chữ thì đặt con trỏ, rồi gõ chèn vào đúng chỗ đó.
	b.ui(func() {
		p := e.word.corner().Add(image.Pt(1, e.word.row/2))
		at := e.toClient(draw.Pt{X: float64(p.X), Y: float64(p.Y)})
		lp := uintptr(uint16(at.X)) | uintptr(uint16(at.Y))<<16
		user("SendMessageW", e.hwnd, wmLDown, 1, lp)
		user("SendMessageW", e.hwnd, wmLUp, 0, lp)
	})
	b.say(e, "→ ")
	b.ui(func() {
		if typed(e) != "→ Bàn năm\r\nba" {
			t.Errorf("chèn ở đầu ra %q", typed(e))
		}
	})

	// Bấm ra ngoài là xong: chữ thành một nét, không mở chỗ gõ mới. Hoàn tác, làm lại như mọi nét.
	b.tap(e, image.Pt(20, 380))
	b.ui(func() {
		if e.word != nil || inked(e, e.done, all) == 0 || user("GetFocus") != e.hwnd {
			t.Error("bấm ra ngoài phải chốt chữ và trả bàn phím cho cửa sổ vẽ")
		}
		shape := inked(e, e.live, all)
		e.key('Z', true, false)
		if n := inked(e, e.live, all); n != 0 {
			t.Errorf("hoàn tác còn %d điểm", n)
		}
		e.key('Y', true, false)
		if n := inked(e, e.live, all); n != shape {
			t.Errorf("làm lại ra %d điểm, trước là %d", n, shape)
		}
	})

	// Không gõ gì, hay chỉ có khoảng trắng, thì không thành nét.
	b.ui(func() { e.kept = e.doc.Top() })
	b.tap(e, image.Pt(50, 300))
	b.ui(func() {
		if e.loose() {
			t.Error("chưa gõ gì mà coi như còn chữ chưa lưu")
		}
	})
	b.say(e, "  ")
	b.hitKey(e, vkEscape)
	b.ui(func() {
		if e.word != nil || e.doc.Top() != e.kept {
			t.Error("chữ trống mà vẫn thành một nét")
		}
	})

	// Đang gõ dở thì bản Snip mới không được thay chỗ, và Ctrl+Enter lưu cả phần đang gõ.
	b.tap(e, image.Pt(50, 300))
	b.say(e, "xong")
	b.ui(func() {
		if r, _ := b.a.handle(b.a.hwnd, wmLeave, 0, 0); r != busy {
			t.Error("đang gõ dở mà chịu thoát")
		}
		if !e.typeKey(vkReturn, true) {
			t.Error("Ctrl+Enter không ăn")
		}
	})
	waitFor(t, "xong thì đóng", func() bool { return find(classEditor) == 0 })
	waitFor(t, "ảnh có chữ", func() bool { return b.clips() == 2 && len(b.files()) == 2 })
	if m := decode(t, b.clip[1]); inked(e, m, image.Rect(45, 280, 150, 325)) < 100 {
		t.Error("chữ đang gõ không có trong ảnh")
	}
}

// Nền chữ: Ctrl+B hoặc nút trên thanh đổi qua ba kiểu, áp ngay cho chữ đang gõ, và cửa sổ vẽ sau vẫn nhớ.
func TestTextPlate(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	e := b.edit(image.Rect(40, 30, 640, 430))
	button := func() (r image.Rectangle) {
		b.ui(func() {
			for _, k := range e.buttons {
				if k.icon == draw.IconPlate {
					r = k.box
				}
			}
		})
		return
	}
	if !button().Empty() {
		t.Error("chưa cầm công cụ chữ mà đã có nút nền")
	}
	b.ui(func() { e.key('7', false, false); e.dip(1) }) // vàng
	b.tap(e, image.Pt(200, 200))
	b.say(e, "Hỏi")
	corner := func() (c uint32) { // điểm nằm trong lề nền, ngay cạnh chữ
		b.ui(func() {
			at := e.word.corner()
			c = e.live.Pix[(at.Y+e.word.row/2)*e.live.W+at.X-5]
		})
		return
	}
	count := func(c uint32) (n int) {
		b.ui(func() {
			for _, p := range e.live.Pix {
				if p == c {
					n++
				}
			}
		})
		return
	}
	yellow := 0xFF000000 | palette[1]
	if corner() == yellow || count(yellow) < 50 {
		t.Error("lúc đầu phải là chữ vàng không nền")
	}
	at := button()
	if at.Empty() {
		t.Fatal("không có nút nền chữ")
	}
	b.ui(func() {
		p := at.Min.Add(at.Max).Div(2)
		lp := uintptr(uint16(p.X)) | uintptr(uint16(p.Y))<<16
		user("SendMessageW", e.hwnd, wmLDown, 1, lp)
		user("SendMessageW", e.hwnd, wmLUp, 0, lp)
	})
	if typed(e) != "Hỏi" || corner() != yellow || count(0xFF1F2328) < 50 {
		t.Errorf("bấm nút phải ra nền vàng chữ đen: %q, lề %08x, %d điểm chữ đen", typed(e), corner(), count(0xFF1F2328))
	}
	b.ui(func() { e.dip(0) }) // đỏ: chữ phải thành trắng
	if corner() != 0xFF000000|palette[0] || count(0xFFFFFFFF) < 50 {
		t.Error("đổi sang đỏ phải ra nền đỏ chữ trắng")
	}
	b.ui(func() { e.typeKey('B', true) })
	if corner() != 0xFFFFFFFF || count(0xFF000000|palette[0]) < 50 {
		t.Error("kiểu thứ ba phải là chữ đỏ nền trắng")
	}

	// Chốt rồi thì nền là một phần của nét, hoàn tác là hết sạch. Cửa sổ sau vẫn dùng kiểu đó.
	b.ui(func() {
		e.settle()
		if e.done.Pix[(200)*600+197] == e.doc.Base.Pix[(200)*600+197] {
			t.Error("chốt xong mất nền")
		}
		e.key('Z', true, false)
		if n := inked(e, e.live, e.live.Bounds()); n != 0 {
			t.Errorf("hoàn tác còn %d điểm", n)
		}
		e.kept = e.doc.Top()
		e.close()
	})
	e = b.edit(image.Rect(40, 30, 640, 430))
	b.ui(func() {
		e.key('7', false, false)
		if e.a.plate != reverse {
			t.Error("cửa sổ sau quên kiểu nền")
		}
		e.key('B', true, false)
		if e.a.plate != bare {
			t.Error("Ctrl+B lúc không gõ phải đổi kiểu nền")
		}
	})
}

// Chỉ gõ chữ rồi bấm nút xong: chữ phải có trong file, dù chưa vẽ nét nào khác.
func TestTypingThenDone(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	e := b.edit(image.Rect(40, 30, 440, 330))
	b.ui(func() { e.key('7', false, false) })
	b.tap(e, image.Pt(100, 100))
	b.say(e, "chỉ có chữ")
	b.ui(func() { e.finish() })
	waitFor(t, "xong thì đóng", func() bool { return find(classEditor) == 0 })
	waitFor(t, "file có chữ", func() bool { return len(b.files()) == 2 })
}

// Ảnh thu nhỏ trong cửa sổ, chữ sát mép và rất dài: không sập, không lem ra ngoài.
func TestTypingAtEdges(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	e := b.edit(monitorAt(image.Pt(5, 5)).full)
	b.ui(func() { e.key('7', false, false) })
	w, h := 0, 0
	b.ui(func() { w, h = e.doc.Base.W, e.doc.Base.H })
	for _, p := range []image.Point{{X: w - 5, Y: h - 5}, {X: 1, Y: 1}} {
		b.tap(e, p)
		var long string
		for range 300 {
			long += "Ờ g"
		}
		b.say(e, long+"\r\r\r"+long)
		b.ui(func() {
			if e.word == nil || !e.word.op.Reach().In(e.doc.Base.Bounds()) {
				t.Error("chữ tràn ra ngoài ảnh")
			}
			e.settle()
		})
	}
	b.ui(func() {
		if inked(e, e.done, e.done.Bounds()) == 0 {
			t.Error("không thấy chữ")
		}
	})
}

// Ảnh giao diện lúc đang gõ, để xem bằng mắt: SNIP_LOOK=<thư mục> go test . -run TypingLook
func TestTypingLook(t *testing.T) {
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
	e := b.edit(image.Rect(230, 60, 830, 420))
	b.ui(func() { e.key('2', false, false) })
	b.sweep(e, image.Pt(330, 235), image.Pt(290, 290))
	b.ui(func() { e.key('7', false, false); e.turnPlate() })
	b.tap(e, image.Pt(300, 215))
	b.say(e, "Đơn này giao trước 10 giờ")
	b.ui(func() { e.settle(); e.dip(3); e.turnPlate() })
	b.tap(e, image.Pt(330, 60))
	b.say(e, "Bấm vào đây,\rrồi chọn Lưu")
	b.ui(func() {
		user("SendMessageW", e.word.edit, 0xB1, 14, 17)
		e.echo()
		e.compose(e.back.Bounds())
		m := image.NewNRGBA(e.back.Bounds())
		for i, p := range e.back.Pix {
			copy(m.Pix[4*i:], []byte{byte(p >> 16), byte(p >> 8), byte(p), 255})
		}
		f, _ := os.Create(filepath.Join(dir, "go-chu.png"))
		png.Encode(f, m)
		f.Close()
	})
}
