package main

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"snip/internal/draw"
)

func decode(t *testing.T, b []byte) *draw.Image {
	t.Helper()
	src, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	m := draw.New(src.Bounds().Dx(), src.Bounds().Dy())
	for i := range m.Pix {
		r, g, b, _ := src.At(i%m.W, i/m.W).RGBA()
		m.Pix[i] = 0xFF000000 | r>>8<<16 | g>>8<<8 | b>>8
	}
	return m
}

// edit chụp vùng r rồi bấm vào ảnh thu nhỏ, trả cửa sổ vẽ vừa mở.
func (b *bench) edit(r image.Rectangle) *editor {
	b.Helper()
	b.drag(b.press(shoot), r.Min, r.Max.Sub(image.Pt(1, 1)))
	waitFor(b.T, "ảnh thu nhỏ", func() bool { return shown(classPreview) })
	var at rect
	b.ui(func() { at = windowRect(find(classPreview)) })
	b.mouse(find(classPreview), wmLUp, 0, int(3*at.l+at.r)/4, int(at.t+at.b)/2) // nửa trái là vẽ
	waitFor(b.T, "cửa sổ vẽ", func() bool { return shown(classEditor) && !shown(classPreview) })
	var e *editor
	b.ui(func() { e = b.a.editors[find(classEditor)] })
	return e
}

// sweep kéo chuột trong cửa sổ vẽ qua các điểm tính theo toạ độ ảnh.
func (b *bench) sweep(e *editor, pts ...image.Point) {
	b.ui(func() {
		for i, p := range pts {
			at := e.toClient(draw.Pt{X: float64(p.X), Y: float64(p.Y)})
			lp := uintptr(uint16(at.X)) | uintptr(uint16(at.Y))<<16
			if i == 0 {
				user("SendMessageW", e.hwnd, wmLDown, 1, lp)
			}
			user("SendMessageW", e.hwnd, wmMouseMove, 1, lp)
			if i == len(pts)-1 {
				user("SendMessageW", e.hwnd, wmLUp, 0, lp)
			}
		}
	})
}

func TestEditor(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	key := func(e *editor, vk uintptr, ctrl bool) { b.ui(func() { e.key(vk, ctrl, false) }) }
	red := uint32(0xFF000000 | palette[0])

	r := image.Rect(40, 30, 440, 330)
	e := b.edit(r)
	first := b.files()[0]
	original, _ := os.ReadFile(first)

	key(e, '3', false) // khung
	b.sweep(e, image.Pt(50, 40), image.Pt(200, 160))
	key(e, '2', false) // mũi tên, rồi đổi ý
	b.sweep(e, image.Pt(300, 50), image.Pt(380, 250))
	key(e, 'Z', true)
	key(e, vkReturn, false)
	waitFor(t, "xong thì đóng", func() bool { return find(classEditor) == 0 })
	waitFor(t, "ảnh đã vẽ", func() bool { return b.clips() == 2 && len(b.files()) == 2 })
	m := decode(t, b.clip[1])
	if m.W != 400 || m.H != 300 {
		t.Fatalf("cỡ %dx%d", m.W, m.H)
	}
	if m.Pix[100*400+50] != red || m.Pix[40*400+120] != red {
		t.Error("thiếu cạnh khung")
	}
	for _, p := range []image.Point{{X: 120, Y: 100}, {X: 340, Y: 150}, {X: 380, Y: 250}, {X: 5, Y: 5}, {X: 399, Y: 299}} {
		if got, want := m.Pix[p.Y*400+p.X], screenAt(r.Min.X+p.X, r.Min.Y+p.Y); got != want {
			t.Errorf("%v là %08x, muốn nguyên bản %08x (nét đã hoàn tác vẫn còn, hoặc vẽ lem)", p, got, want)
		}
	}
	if now, _ := os.ReadFile(first); !bytes.Equal(now, original) {
		t.Error("ảnh gốc bị ghi đè")
	}
	if name := filepath.Base(b.files()[0]); filepath.Base(first)[:len("Screenshot 2026-12-30 162049")] != name[:len("Screenshot 2026-12-30 162049")] {
		t.Errorf("ảnh vẽ phải nằm cạnh ảnh gốc: %q và %q", first, name)
	}

	// Cắt hai lần, che mờ, rồi chỉ chép chứ không lưu.
	e = b.edit(r)
	key(e, '6', false)
	b.sweep(e, image.Pt(350, 250), image.Pt(100, 50))
	key(e, '5', false)
	b.sweep(e, image.Pt(120, 70), image.Pt(260, 130))
	files := len(b.files())
	key(e, 'C', true)
	waitFor(t, "ảnh đã cắt", func() bool { return b.clips() == 4 })
	m = decode(t, b.clip[3])
	if m.W != 250 || m.H != 200 {
		t.Fatalf("sau khi cắt: %dx%d, muốn 250x200", m.W, m.H)
	}
	if got, want := m.Pix[5*250+5], screenAt(r.Min.X+105, r.Min.Y+55); got != want {
		t.Errorf("góc ảnh sau khi cắt là %08x, muốn %08x", got, want)
	}
	same := 0
	for y := 25; y < 75; y++ {
		for x := 25; x < 155; x++ {
			if m.Pix[y*250+x] == screenAt(r.Min.X+100+x, r.Min.Y+50+y) {
				same++
			}
		}
	}
	if same > 50 {
		t.Errorf("%d điểm trong vùng che vẫn y nguyên", same)
	}
	time.Sleep(100 * time.Millisecond)
	if len(b.files()) != files {
		t.Error("Ctrl+C mà lại sinh thêm file")
	}

	// Đã chép rồi thì đóng thẳng. Còn nét chưa giữ thì hỏi, trả lời không thì ở lại.
	asked, answer := 0, false
	b.ui(func() { confirm = func(uintptr, string) bool { asked++; return answer } })
	b.sweep(e, image.Pt(150, 150), image.Pt(200, 200))
	key(e, vkEscape, false)
	if asked != 1 || find(classEditor) == 0 {
		t.Errorf("hỏi %d lần, cửa sổ còn mở: %v", asked, find(classEditor) != 0)
	}
	key(e, 'Z', true) // hoàn tác về đúng bản đã chép
	key(e, vkEscape, false)
	if asked != 1 || find(classEditor) != 0 {
		t.Errorf("không còn gì để mất mà vẫn hỏi (%d lần)", asked)
	}

	// Đang kéo mà Esc thì chỉ bỏ nét đó.
	e = b.edit(r)
	b.ui(func() {
		at := e.toClient(draw.Pt{X: 100, Y: 100})
		user("SendMessageW", e.hwnd, wmLDown, 1, uintptr(at.X)|uintptr(at.Y)<<16)
		user("SendMessageW", e.hwnd, wmMouseMove, 1, uintptr(at.X+50)|uintptr(at.Y+50)<<16)
	})
	key(e, vkEscape, false)
	if find(classEditor) == 0 || e.now != nil {
		t.Error("Esc lúc đang kéo phải bỏ nét, không đóng cửa sổ")
	}
	b.ui(func() {
		for i := range e.live.Pix {
			if e.live.Pix[i] != e.doc.Base.Pix[i] {
				t.Errorf("nét đã bỏ còn dính ở điểm %d", i)
				break
			}
		}
	})
	key(e, vkEscape, false)
}

// Ảnh to hơn cửa sổ thì hiện thu nhỏ, nhưng nét phải rơi đúng chỗ trên ảnh thật.
func TestEditorScalesBigImages(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	full := monitorAt(image.Pt(5, 5)).full
	e := b.edit(full)
	b.ui(func() {
		if e.at.Dx() >= full.Dx() || !e.at.In(image.Rect(0, 0, e.back.W, e.back.H)) {
			t.Errorf("ảnh %v phải thu vừa cửa sổ %dx%d, đang là %v", full.Size(), e.back.W, e.back.H, e.at)
		}
		if a, z := float64(e.at.Dx())/float64(e.at.Dy()), float64(full.Dx())/float64(full.Dy()); a/z > 1.01 || z/a > 1.01 {
			t.Errorf("méo tỉ lệ: %.3f, muốn %.3f", a, z)
		}
		e.key('3', false, false)
	})
	b.sweep(e, image.Pt(400, 300), image.Pt(1500, 800))
	b.ui(func() { e.key(vkReturn, false, false) })
	waitFor(t, "ảnh đã vẽ", func() bool { return b.clips() == 2 })
	m, found := decode(t, b.clip[1]), 0
	for x := 390; x < 411; x++ { // cạnh trái nằm quanh x = 400, sai số một điểm màn hình
		if m.Pix[550*m.W+x] == 0xFF000000|palette[0] {
			found++
		}
	}
	if m.W != full.Dx() || found < 2 {
		t.Errorf("ảnh rộng %d, cạnh khung dày %d điểm quanh x=400", m.W, found)
	}
}

func TestPreview(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	previewFor = 300 * time.Millisecond
	clean, dirty := grab, false
	grab = func(r image.Rectangle) (*canvas, error) {
		dirty = dirty || shown(classPreview)
		return clean(r)
	}
	b.drag(b.press(shoot), image.Pt(10, 10), image.Pt(900, 500))
	waitFor(t, "ảnh thu nhỏ", func() bool { return shown(classPreview) })
	h, at := find(classPreview), rect{}
	b.ui(func() { at = windowRect(h) })
	if work := monitorAt(image.Pt(10, 10)).work; !at.image().In(work) || work.Max.X-int(at.r) > 40 || work.Max.Y-int(at.b) > 40 {
		t.Errorf("phải nằm gọn ở góc dưới phải %v, đang ở %v", work, at.image())
	}
	k := monitorAt(image.Pt(10, 10)).scale
	if w := float64(at.r-at.l) / k; w < thumbWide-1 || w > thumbWide+1 { // vùng chụp 891x491: bề ngang chạm mức lớn nhất trước
		t.Errorf("ảnh thu nhỏ rộng %.0f, muốn %d", w, thumbWide)
	}
	if user("GetForegroundWindow") == h {
		t.Error("ảnh thu nhỏ không được lấy focus của app đang dùng")
	}
	b.press(shoot) // chụp tiếp ngay: ảnh thu nhỏ không được lọt vào ảnh mới
	if dirty || shown(classPreview) {
		t.Error("ảnh thu nhỏ còn nằm trên màn hình lúc chụp")
	}
	b.drag(find(classShot), image.Pt(10, 10), image.Pt(12, 300)) // ảnh rất mảnh
	waitFor(t, "ảnh thu nhỏ", func() bool { return shown(classPreview) })
	waitFor(t, "ảnh thu nhỏ tự ẩn", func() bool { return !shown(classPreview) })
}

// Lưu hỏng thì nét vẽ phải còn đó: chưa được coi là đã giữ, và Enter không được đóng mất cửa sổ.
func TestEditorSurvivesFailedSave(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	notes := make(chan string, 9)
	e := b.edit(image.Rect(40, 30, 440, 330))
	good, copied := saveDir, setClipboard
	asked := 0
	b.ui(func() {
		b.a.notify = func(title, _, _ string) { notes <- title }
		confirm = func(uintptr, string) bool { asked++; return false }
	})
	saveDir = func() (string, error) { return "", errors.New("ổ đĩa đã rút") }
	b.sweep(e, image.Pt(50, 40), image.Pt(200, 160))
	b.ui(func() { e.key('S', true, false) })
	if got := next(t, notes); got != "Chưa lưu được ảnh" {
		t.Errorf("báo %q", got)
	}
	b.ui(func() { e.key(vkEscape, false, false) })
	if asked != 1 || !shown(classEditor) {
		t.Errorf("lưu hỏng mà Esc đóng luôn không hỏi (%d lần hỏi)", asked)
	}

	setClipboard = func(_, _ []byte) error { return errClipboard } // cả hai cùng hỏng
	b.ui(func() { e.key(vkReturn, false, false) })
	next(t, notes)
	next(t, notes)
	waitFor(t, "cửa sổ vẽ hiện lại", func() bool { return shown(classEditor) })

	saveDir, setClipboard = good, copied
	files := len(b.files())
	b.ui(func() { e.key(vkReturn, false, false) })
	waitFor(t, "lưu được rồi thì đóng", func() bool { return find(classEditor) == 0 && len(b.files()) == files+1 })
}

// Nút chép: ảnh cùng nét vẽ vào clipboard, không sinh file, cửa sổ vẫn mở; chép xong nút báo một lát. Chép hỏng thì không báo xong.
func TestEditorCopyButton(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	e := b.edit(image.Rect(40, 30, 440, 330))
	b.sweep(e, image.Pt(50, 40), image.Pt(200, 160))
	click := func() {
		b.ui(func() {
			k, last := e.buttons[len(e.buttons)-2], e.buttons[len(e.buttons)-1]
			if k.icon != draw.IconCopy || k.box.Overlaps(last.box) || last.box.Max.X > e.back.W || k.box.Min.X < e.buttons[len(e.buttons)-3].box.Max.X {
				t.Errorf("nút chép nằm sai chỗ: %v, nút xong %v", k.box, last.box)
			}
			p := k.box.Min.Add(k.box.Max).Div(2)
			lp := uintptr(uint16(p.X)) | uintptr(uint16(p.Y))<<16
			user("SendMessageW", e.hwnd, wmLDown, 1, lp)
			user("SendMessageW", e.hwnd, wmLUp, 0, lp)
		})
	}
	good, notes := setClipboard, make(chan string, 9)
	b.ui(func() { b.a.notify = func(title, _, _ string) { notes <- title } })
	setClipboard = func(_, _ []byte) error { return errClipboard }
	click()
	next(t, notes)
	b.ui(func() {
		if e.copied || !e.loose() {
			t.Error("chép hỏng mà báo xong")
		}
	})
	setClipboard = good
	click()
	copied := func() (ok bool) { b.ui(func() { ok = e.copied }); return }
	waitFor(t, "nút báo đã chép", copied)
	if b.clips() != 2 || len(b.files()) != 1 || !shown(classEditor) {
		t.Errorf("%d ảnh trong clipboard, %d file", b.clips(), len(b.files()))
	}
	if m := decode(t, b.clip[1]); inked(e, m, m.Bounds()) == 0 {
		t.Error("ảnh chép ra không có nét vẽ")
	}
	waitFor(t, "nút trở lại như cũ", func() bool { return !copied() })
}

// Bấm vào thông báo thì mở đúng trang mà thông báo nói tới.
func TestNoticeOpensLink(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b := newBench(t)
	opened := make(chan string, 9)
	b.ui(func() {
		open = func(target string) { opened <- target }
		b.a.say("có link", "bấm đi", "windowsdefender://allowappthroughfolder/")
	})
	click := func() { user("PostMessageW", b.a.hwnd, wmTray, 1, 0x405 /*NIN_BALLOONUSERCLICK*/) }
	click()
	if got := next(t, opened); got != "windowsdefender://allowappthroughfolder/" {
		t.Errorf("mở %q", got)
	}
	b.ui(func() { b.a.say("không link", "bấm cũng thế", "") })
	click()
	select {
	case got := <-opened:
		t.Errorf("thông báo không có link mà mở %q", got)
	case <-time.After(150 * time.Millisecond):
	}
}
