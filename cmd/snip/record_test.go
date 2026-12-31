package main

import (
	"encoding/json"
	"errors"
	"image"
	"image/gif"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/draw"
	"snip/internal/video"
)

// stage là màn hình giả để quay: nền phẳng, một ô đỏ chạy ngang theo thời gian. limit khác 0 thì hỏng sau chừng đó.
type stage struct {
	r     image.Rectangle
	since time.Time
	limit time.Duration
}

func (s *stage) Next(pix []uint32) (bool, error) {
	if s.limit > 0 && time.Since(s.since) > s.limit {
		return false, errors.New("card hình bị rút")
	}
	m := draw.Image{Pix: pix, W: s.r.Dx(), H: s.r.Dy()}
	m.Fill(m.Bounds(), 0, 0x204060, 1, m.Bounds())
	x := int(time.Since(s.since).Milliseconds()/5) % max(m.W-40, 1)
	m.Fill(image.Rect(x, 20, x+40, 60), 0, 0xE03030, 1, m.Bounds())
	return true, nil
}

func (s *stage) Close() {}

// filmRole: tiến trình này được mở để làm tiến trình phụ của việc quay chứ không phải để chạy test. Màn hình để quay là giả.
func filmRole() {
	if os.Getenv("SNIP_TEST_ROLE") != "film" {
		return
	}
	video.Hardware = false
	log.Print("tiến trình phụ báo cáo")
	limit, _ := time.ParseDuration(os.Getenv("SNIP_TEST_BREAK"))
	watch = func(r image.Rectangle) (source, error) { return &stage{r, time.Now(), limit}, nil }
	filmDir = func() (string, error) {
		if dir := os.Getenv("SNIP_TEST_FILMS"); dir != "" {
			return dir, nil
		}
		return "", fs.ErrPermission
	}
	var args []string
	json.Unmarshal([]byte(os.Getenv("SNIP_TEST_ARGS")), &args)
	serveFilm(args, os.Stdin, os.Stdout)
	os.Exit(0)
}

// studio là bệ thử có thêm tiến trình phụ quay màn hình giả vào một thư mục riêng.
type studio struct {
	*bench
	films string // rỗng thì coi như bị cấm ghi
	limit time.Duration
	crews chan *exec.Cmd
}

func newStudio(t *testing.T) *studio {
	s := &studio{bench: newBench(t), films: filepath.Join(t.TempDir(), "Screen Recordings"), crews: make(chan *exec.Cmd, 99)}
	crewCommand = func(args ...string) *exec.Cmd {
		raw, _ := json.Marshal(args)
		cmd := role(t, "film")
		cmd.Env = append(cmd.Env, "SNIP_TEST_ARGS="+string(raw), "SNIP_TEST_FILMS="+s.films, "SNIP_TEST_BREAK="+s.limit.String())
		s.crews <- cmd
		return cmd
	}
	setFile = func(path string) error { s.mu.Lock(); defer s.mu.Unlock(); s.text = append(s.text, path); return nil }
	return s
}

func (s *studio) saved(ext string) []string {
	l, _ := filepath.Glob(filepath.Join(s.films, "*"+ext))
	return l
}

func (s *studio) recording() (on bool) { s.ui(func() { on = s.a.rec != nil }); return }

// roll chọn vùng rồi quay trong chừng d, dừng bằng phím.
func (s *studio) roll(from, to image.Point, d time.Duration) {
	s.Helper()
	s.drag(s.press(film), from, to)
	waitFor(s.T, "đang quay", s.recording)
	time.Sleep(d)
	s.a.trigger("test", film)
	waitFor(s.T, "dừng quay", func() bool { return !s.recording() })
}

func affinity(h uintptr) (a uint32) {
	user("GetWindowDisplayAffinity", h, uintptr(unsafe.Pointer(&a)))
	return
}

// watchFilm đọc lại file video: cỡ, số khung, độ dài, và khung giữa.
func watchFilm(t *testing.T, path string) (size image.Point, frames int, length time.Duration, middle *draw.Image) {
	t.Helper()
	video.Session(func() {
		r, err := video.Open(path)
		if err != nil {
			t.Error(err)
			return
		}
		defer r.Close()
		size, length = image.Pt(r.W, r.H), r.Length
		for {
			m, at, err := r.Next()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Error(err)
				return
			}
			if frames++; at <= length/2 {
				middle = m
			}
		}
	})
	return
}

// Win+Shift+R, kéo chọn, bấm phím lần nữa: ra một file MP4 đúng vùng, đúng độ dài, và khung nhỏ hiện lên để xem hay xuất GIF.
func TestRecord(t *testing.T) {
	filmRole()
	if !onDesktop(t) {
		return
	}
	s := newStudio(t)
	diary, _ := os.Create(filepath.Join(t.TempDir(), "snip.log"))
	log.SetOutput(diary)
	defer func() { log.SetOutput(os.Stderr); diary.Close() }()
	item := func(id uintptr) string {
		var text [64]uint16
		s.ui(func() {
			m := s.a.newMenu()
			user("GetMenuStringW", m, id, uintptr(unsafe.Pointer(&text)), 64, 0)
			user("DestroyMenu", m)
		})
		return windows.UTF16ToString(text[:])
	}
	if item(latest) != "" {
		t.Error("chưa quay gì mà menu đã có mục xuất GIF")
	}
	h := s.press(film)
	s.drag(h, image.Pt(100, 100), image.Pt(420, 340)) // 321 x 241, lẻ
	waitFor(t, "viền và thanh quay", func() bool { return shown(classRing) && shown(classBar) })
	s.ui(func() {
		if got := s.a.rec.area; got != image.Rect(100, 100, 420, 340) {
			t.Errorf("quay vùng %v: video cần hai cạnh chẵn", got)
		}
	})
	for _, class := range []string{classRing, classBar} {
		if a := affinity(find(class)); a != 0x11 {
			t.Errorf("%s có thể lọt vào video (%#x)", class, a)
		}
	}
	if ring := windowRect(find(classRing)).image(); !image.Rect(100, 100, 420, 340).In(ring) {
		t.Errorf("viền %v không bao quanh vùng quay", ring)
	}
	if got := item(filming); !strings.HasPrefix(got, "Dừng quay") {
		t.Errorf("đang quay mà menu ghi %q", got)
	}
	time.Sleep(1500 * time.Millisecond)
	s.shootAndRead(t)
	s.ui(func() {
		if r, _ := s.a.handle(s.a.hwnd, wmLeave, 0, 0); r != busy {
			t.Error("đang quay mà chịu nhường chỗ cho bản Snip khác")
		}
	})
	s.a.trigger("test", film)
	waitFor(t, "viền và thanh quay biến mất", func() bool { return !shown(classRing) && !shown(classBar) })
	waitFor(t, "file video", func() bool { return len(s.saved(".mp4")) == 1 })
	waitFor(t, "khung nhỏ có video", func() (ok bool) { s.ui(func() { ok = s.a.preview.film.path != "" }); return })
	path := s.saved(".mp4")[0]
	if !strings.HasPrefix(filepath.Base(path), "Screen Recording 20") {
		t.Errorf("tên file %s", filepath.Base(path))
	}
	size, frames, length, middle := watchFilm(t, path)
	if size != image.Pt(320, 240) || length < 1400*time.Millisecond || frames < int(length.Seconds()*20) {
		t.Errorf("video %v, %d khung, dài %v", size, frames, length)
	}
	red := 0
	for _, p := range middle.Pix {
		if p>>16&255 > 180 && p>>8&255 < 100 {
			red++
		}
	}
	if red < 1200 || red > 2000 { // ô đỏ 40 x 40
		t.Errorf("khung giữa có %d điểm đỏ", red)
	}
	waitFor(t, "đường dẫn video trong clipboard", func() bool { l := s.texts(); return l[len(l)-1] == path })
	if left, _ := os.ReadDir(partDir()); len(left) != 0 {
		t.Errorf("còn %d file dở", len(left))
	}
	if got := item(filming); !strings.HasPrefix(got, "Quay màn hình") || item(latest) == "" {
		t.Errorf("quay xong mà menu ghi %q, mục xuất GIF %q", got, item(latest))
	}
	if b, _ := os.ReadFile(diary.Name()); !strings.Contains(string(b), "tiến trình phụ báo cáo") {
		t.Error("lời của tiến trình phụ không vào nhật ký: nó sập hay phải quay cách chậm thì không ai biết")
	}
}

// shootAndRead chụp một ảnh rồi đọc chữ một vùng trong lúc đang quay: hai việc đó vẫn phải chạy, và không làm dừng việc quay.
func (s *studio) shootAndRead(t *testing.T) {
	t.Helper()
	s.drag(s.press(shoot), image.Pt(10, 10), image.Pt(59, 39))
	waitFor(t, "ảnh chụp lúc đang quay", func() bool { return s.clips() == 1 })
	s.ui(func() { s.a.text = func(*image.Gray, float64) (string, error) { return "chữ trên màn hình", nil } })
	s.drag(s.press(read), image.Pt(100, 100), image.Pt(299, 149))
	waitFor(t, "chữ đọc được lúc đang quay", func() bool { return slices.Contains(s.texts(), "chữ trên màn hình") })
	if !s.recording() {
		t.Error("chụp ảnh hay đọc chữ làm dừng việc quay")
	}
}

// Xuất GIF từ khung nhỏ: bấm nửa phải.
func TestExportGIF(t *testing.T) {
	filmRole()
	if !onDesktop(t) {
		return
	}
	s := newStudio(t)
	s.roll(image.Pt(0, 0), image.Pt(1007, 629), 1200*time.Millisecond) // rộng hơn gifWide mà vẫn lọt trong màn hình 1024x768 của máy build
	waitFor(t, "khung nhỏ có video", func() (ok bool) { s.ui(func() { ok = s.a.preview.film.path != "" }); return })
	r := windowRect(find(classPreview)).image()
	s.mouse(find(classPreview), wmLUp, 0, r.Max.X-10, r.Min.Y+20)
	waitFor(t, "báo đã xuất", func() (ok bool) {
		s.ui(func() { ok = strings.HasPrefix(s.a.preview.said, "GIF") && s.a.preview.link != "" })
		return
	})
	files := s.saved(".gif")
	if len(files) != 1 {
		t.Fatalf("có %d file GIF", len(files))
	}
	f, err := os.Open(files[0])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	g, err := gif.DecodeAll(f)
	if err != nil {
		t.Fatal(err)
	}
	cs := 0
	for _, d := range g.Delay {
		cs += d
	}
	if g.Config.Width != gifWide || g.Config.Height != 600 || cs < 100 || len(g.Image) > cs*gifRate/100+2 || len(g.Image) < 8 {
		t.Errorf("GIF %dx%d, %d khung, %d phần trăm giây", g.Config.Width, g.Config.Height, len(g.Image), cs)
	}
	if l := s.texts(); l[len(l)-1] != files[0] {
		t.Errorf("clipboard có %q", l)
	}
}

// Defender chặn thư mục Videos: bản quay không được mất, phải nói rõ vì sao, và lần mở app sau nó tự về đúng chỗ.
func TestBlockedFolder(t *testing.T) {
	filmRole()
	if !onDesktop(t) {
		return
	}
	s := newStudio(t)
	folderGuard = func() bool { return true }
	notes := make(chan string, 9)
	s.ui(func() { s.a.notify = func(title, _, link string) { notes <- title + "|" + link } })
	films := s.films
	s.films = ""
	s.roll(image.Pt(0, 0), image.Pt(319, 239), 700*time.Millisecond)
	if got := next(t, notes); got != "Defender chặn Snip lưu video|windowsdefender://allowappthroughfolder/" {
		t.Errorf("báo %q", got)
	}
	left, _ := os.ReadDir(partDir())
	if len(left) != 1 {
		t.Fatalf("còn %d bản quay ở chỗ tạm, muốn 1", len(left))
	}
	s.films = films
	s.a.rescue()
	if got := next(t, notes); !strings.HasPrefix(got, "Đã cứu") {
		t.Errorf("báo %q", got)
	}
	if l := s.saved(".mp4"); len(l) != 1 {
		t.Fatalf("về đúng chỗ %d file", len(l))
	} else if _, n, _, _ := watchFilm(t, l[0]); n < 10 {
		t.Errorf("bản cứu được có %d khung", n)
	}
	if left, _ := os.ReadDir(partDir()); len(left) != 0 {
		t.Error("đã cứu mà chỗ tạm vẫn còn file")
	}
	s.a.rescue() // không còn gì để cứu thì im lặng
	select {
	case got := <-notes:
		t.Errorf("không có gì để cứu mà báo %q", got)
	case <-time.After(200 * time.Millisecond):
	}
}

// Nguồn hình hỏng giữa chừng: dừng, giữ phần đã quay, báo lỗi, và lần sau vẫn quay được.
func TestSourceBreaks(t *testing.T) {
	filmRole()
	if !onDesktop(t) {
		return
	}
	s := newStudio(t)
	notes := make(chan string, 9)
	s.ui(func() { s.a.notify = func(title, _, _ string) { notes <- title } })
	s.limit = time.Second
	s.drag(s.press(film), image.Pt(0, 0), image.Pt(319, 239))
	if got := next(t, notes); got != "Quay bị dừng giữa chừng" {
		t.Errorf("báo %q", got)
	}
	waitFor(t, "tự dừng", func() bool { return !s.recording() && !shown(classBar) })
	waitFor(t, "phần đã quay", func() bool { return len(s.saved(".mp4")) == 1 })
	s.limit = 0
	s.roll(image.Pt(0, 0), image.Pt(319, 239), 300*time.Millisecond)
	waitFor(t, "bản thứ hai", func() bool { return len(s.saved(".mp4")) == 2 })
}

// Đang chọn vùng để quay mà bỏ: tiến trình phụ mở sẵn phải nghỉ, không quay gì cả.
func TestCancelRecording(t *testing.T) {
	filmRole()
	if !onDesktop(t) {
		return
	}
	s := newStudio(t)
	alive := func(cmd *exec.Cmd) bool {
		if cmd.Process == nil { // còn chưa kịp mở
			return true
		}
		h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(cmd.Process.Pid))
		windows.CloseHandle(h)
		return err == nil
	}
	for name, do := range map[string]func(){
		"Esc":          func() { user("PostMessageW", s.a.hwnd, wmHotkey, vkEscape, 0) },
		"bấm chụp ảnh": func() { s.press(shoot); user("PostMessageW", s.a.hwnd, wmHotkey, vkEscape, 0) },
	} {
		s.press(film)
		do()
		waitFor(t, name+": lớp phủ đóng", func() bool { return !shown(classShot) && !shown(classDim) })
		crew := <-s.crews
		waitFor(t, name+": tiến trình phụ nghỉ", func() bool { return !alive(crew) })
		if s.recording() || shown(classBar) {
			t.Error(name, "mà vẫn quay")
		}
	}
	if left, _ := os.ReadDir(partDir()); len(left) != 0 || len(s.saved(".mp4")) != 0 {
		t.Error("không quay mà vẫn có file")
	}
}

// Tiến trình phụ sập giữa chừng (trình điều khiển card hình lỗi): app chính vẫn sống, báo ra, và cứu phần đã quay.
func TestCrewCrash(t *testing.T) {
	filmRole()
	if !onDesktop(t) {
		return
	}
	s := newStudio(t)
	notes := make(chan string, 9)
	s.ui(func() { s.a.notify = func(title, _, _ string) { notes <- title } })
	s.drag(s.press(film), image.Pt(0, 0), image.Pt(319, 239))
	waitFor(t, "đang quay", s.recording)
	time.Sleep(2500 * time.Millisecond)
	for len(s.crews) > 0 { // cái mở sẵn, và cái mở thêm nếu chọn vùng quá nhanh
		(<-s.crews).Process.Kill()
	}
	if got := next(t, notes); got != "Quay bị dừng giữa chừng" {
		t.Errorf("báo %q", got)
	}
	if shown(classBar) || shown(classRing) || s.recording() {
		t.Error("tiến trình phụ đã chết mà vẫn hiện là đang quay")
	}
	if got := next(t, notes); got != "Đã cứu bản quay dở" {
		t.Errorf("báo %q", got)
	}
	if l := s.saved(".mp4"); len(l) != 1 {
		t.Fatalf("cứu được %d video", len(l))
	} else if _, n, _, _ := watchFilm(t, l[0]); n < 30 {
		t.Errorf("bản cứu được có %d khung", n)
	}
}

// App chính chết ngang, hay người dùng thoát app, trong lúc đang quay: tiến trình phụ tự lưu nốt, trọn vẹn.
func TestAppDiesWhileRecording(t *testing.T) {
	filmRole()
	if !onDesktop(t) {
		return
	}
	films := filepath.Join(os.Getenv("LOCALAPPDATA"), "phim")
	if how := os.Getenv("SNIP_TEST_ROLE"); how != "" {
		s := newStudio(t)
		s.films = films + how
		s.drag(s.press(film), image.Pt(0, 0), image.Pt(319, 239))
		waitFor(t, "đang quay", s.recording)
		time.Sleep(1500 * time.Millisecond)
		if how == "chết" {
			p, _ := os.FindProcess(os.Getpid())
			p.Kill()
		}
		s.a.run(func() { s.a.quit() })
		s.a.finish()
		os.Exit(0)
	}
	for _, how := range []string{"chết", "thoát"} {
		role(t, how).Run()
		saved := func() []string { l, _ := filepath.Glob(filepath.Join(films+how, "*.mp4")); return l }
		waitFor(t, how+": video", func() bool { return len(saved()) == 1 && !busyFile(saved()[0]) })
		if _, n, _, _ := watchFilm(t, saved()[0]); n < 25 {
			t.Errorf("%s: video có %d khung", how, n)
		}
	}
}

func TestFilmArea(t *testing.T) {
	full := image.Rect(1920, -1, 3840, 1079)
	for name, c := range map[string]struct{ r, want image.Rectangle }{
		"cạnh lẻ thì bớt một điểm":    {image.Rect(2000, 100, 2321, 341), image.Rect(2000, 100, 2320, 340)},
		"lấn sang màn hình khác":      {image.Rect(1800, 100, 2400, 500), image.Rect(1920, 100, 2400, 500)},
		"bé quá thì nới ra":           {image.Rect(2000, 100, 2010, 110), image.Rect(2000, 100, 2064, 164)},
		"bé quá, nằm ở góc dưới phải": {image.Rect(3835, 1070, 3840, 1079), image.Rect(3776, 1015, 3840, 1079)},
	} {
		if got := filmArea(c.r, full); got != c.want {
			t.Errorf("%s: %v, muốn %v", name, got, c.want)
		}
	}
}

func TestBarPlace(t *testing.T) {
	work, size := image.Rect(0, 0, 1920, 1040), image.Pt(120, 36)
	for name, c := range map[string]struct{ area, want image.Rectangle }{
		"dưới vùng quay":                {image.Rect(100, 100, 900, 700), image.Rect(780, 712, 900, 748)},
		"hết chỗ bên dưới thì lên trên": {image.Rect(100, 300, 900, 1030), image.Rect(780, 252, 900, 288)},
		"cả màn hình thì nằm bên trong": {image.Rect(0, 0, 1920, 1080), image.Rect(1788, 992, 1908, 1028)},
		"vùng hẹp sát mép trái":         {image.Rect(0, 100, 64, 200), image.Rect(0, 212, 120, 248)},
	} {
		if got := barPlace(c.area, work, size, 12); got != c.want {
			t.Errorf("%s: %v, muốn %v", name, got, c.want)
		}
	}
}

// Con trỏ chuột phải có trong video, đúng chỗ, và phần nó báo là đã đụng tới phải trùm hết những điểm thật sự đổi: khung sau dựa
// vào đó để xoá con trỏ cũ.
func TestMouseInFrame(t *testing.T) {
	filmRole()
	origin := image.Pt(1000, 500)
	for name, id := range map[string]uintptr{"mũi tên": arrowCursor, "chữ I": textCursor, "bàn tay": handCursor} {
		c, err := newCanvas(200, 150)
		if err != nil {
			t.Fatal(err)
		}
		clean := c.Crop(c.Bounds())
		m := mouse{user("LoadCursorW", 0, id), origin.Add(image.Pt(100, 70))}
		touched, changed := m.draw(c, origin), image.Rectangle{}
		for i, p := range c.Pix {
			if p&0xFFFFFF != clean.Pix[i]&0xFFFFFF {
				changed = changed.Union(image.Rect(i%200, i/200, i%200+1, i/200+1))
			}
		}
		if changed.Empty() || !changed.In(touched) || !changed.Overlaps(image.Rect(90, 60, 112, 82)) {
			t.Errorf("%s: đổi ở %v, báo %v", name, changed, touched)
		}
		if r := (mouse{m.cursor, image.Pt(0, 0)}).draw(c, origin); !r.Empty() {
			t.Errorf("%s ở ngoài vùng quay mà báo đụng tới %v", name, r)
		}
		c.close()
	}
	if r := (mouse{}).draw(&canvas{}, origin); !r.Empty() {
		t.Error("con trỏ đang ẩn mà vẫn vẽ")
	}
}

// still là màn hình không có gì nhúc nhích: chỉ đưa hình đúng một lần.
type still struct{ shown bool }

const wall = 0xFF204060

func (s *still) Next(pix []uint32) (bool, error) {
	if s.shown {
		return false, nil
	}
	s.shown = true
	for i := range pix {
		pix[i] = wall
	}
	return true, nil
}

func (*still) Close() {}

// Màn hình đứng yên thì vẫn ghi đều khung: app có sập, đoạn đứng yên cũng không mất.
func TestStillScreen(t *testing.T) {
	filmRole()
	video.Hardware = false
	watch = func(image.Rectangle) (source, error) { return &still{}, nil }
	mouseNow = func() mouse { return mouse{} }
	part := filepath.Join(t.TempDir(), "a.mp4")
	video.Session(func() {
		stop := make(chan struct{})
		time.AfterFunc(time.Second, func() { close(stop) })
		if _, _, err := roll(order{image.Rect(0, 0, 320, 240), part}, stop, func() {}); err != nil {
			t.Fatal(err)
		}
	})
	if _, n, long, middle := watchFilm(t, part); n < 20 || long < 700*time.Millisecond || middle.Pix[0]>>8&255 < 0x30 {
		t.Errorf("%d khung, dài %v, màu %06x", n, long, middle.Pix[0]&0xFFFFFF)
	}
}

// slow là card hình yếu: mỗi hình mất hơn một nhịp quay mới có.
type slow struct{ still }

func (s *slow) Next(pix []uint32) (bool, error) {
	time.Sleep(45 * time.Millisecond)
	s.shown = false
	return s.still.Next(pix)
}

// Lấy hình không kịp một nhịp thì chậm bao nhiêu giảm bấy nhiêu, chứ không tụt hẳn xuống còn một nửa số khung.
func TestSlowSource(t *testing.T) {
	filmRole()
	video.Hardware = false
	watch = func(image.Rectangle) (source, error) { return &slow{}, nil }
	mouseNow = func() mouse { return mouse{} }
	part := filepath.Join(t.TempDir(), "a.mp4")
	video.Session(func() {
		stop := make(chan struct{})
		time.AfterFunc(1500*time.Millisecond, func() { close(stop) })
		if _, _, err := roll(order{image.Rect(0, 0, 320, 240), part}, stop, func() {}); err != nil {
			t.Fatal(err)
		}
	})
	if _, n, long, _ := watchFilm(t, part); float64(n)/long.Seconds() < 18 {
		t.Errorf("%d khung trong %v", n, long)
	}
}

// Lúc mở app: bản quay dở thì cứu, bản rỗng thì dọn, file lạ thì để yên chứ không tự ý xoá.
func TestRescueFilms(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir()) // chỗ tạm thật có thể đang giữ bản quay của người dùng
	video.Hardware = false
	films := t.TempDir()
	filmDir = func() (string, error) { return films, nil }
	os.MkdirAll(partDir(), 0o755)
	os.WriteFile(filepath.Join(partDir(), "rỗng.mp4"), nil, 0o600)
	os.WriteFile(filepath.Join(partDir(), "lạ.mp4"), []byte("không phải video"), 0o600)
	video.Session(func() {
		shoot := func(name string, frames int) *video.Writer {
			v, err := video.Create(filepath.Join(partDir(), name), 320, 240, 30)
			if err != nil {
				t.Fatal(err)
			}
			m := draw.New(320, 240)
			for i := range frames {
				m.Fill(image.Rect(i%300, 0, i%300+20, 20), 0, 0xFFFFFF, 1, m.Bounds())
				v.Add(m.Pix, time.Duration(i)*time.Second/30)
			}
			return v
		}
		shoot("dở.mp4", 10).Close(time.Second / 3)
		busy := shoot("đang quay.mp4", 90) // tiến trình phụ của bản Snip trước còn đang quay
		defer busy.Close(3 * time.Second)
		if n := rescueFilms(); n != 1 {
			t.Errorf("cứu được %d bản, muốn 1", n)
		}
	})
	names := func(dir string) (l []string) {
		list, _ := os.ReadDir(dir)
		for _, f := range list {
			l = append(l, f.Name())
		}
		return
	}
	if l := names(films); len(l) != 1 || l[0] != "dở.mp4" {
		t.Errorf("thư mục video có %q", l)
	}
	if l := names(partDir()); len(l) != 2 || slices.Contains(l, "rỗng.mp4") || slices.Contains(l, "dở.mp4") {
		t.Errorf("chỗ tạm còn %q", l)
	}
}

// Màn hình đứng yên mà chuột chạy: khung nào cũng chỉ có đúng một con trỏ, không kéo theo vệt.
func TestMouseTrail(t *testing.T) {
	filmRole()
	video.Hardware = false
	watch = func(image.Rectangle) (source, error) { return &still{}, nil }
	start, arrow := time.Now(), user("LoadCursorW", 0, arrowCursor)
	mouseNow = func() mouse {
		run := int(time.Since(start).Milliseconds() / 6)
		return mouse{arrow, image.Pt(20+run, 20+run/3)}
	}
	video.Session(func() {
		part, stop := filepath.Join(t.TempDir(), "a.mp4"), make(chan struct{})
		time.AfterFunc(time.Second, func() { close(stop) })
		if _, _, err := roll(order{image.Rect(0, 0, 400, 240), part}, stop, func() {}); err != nil {
			t.Fatal(err)
		}
		in, err := video.Open(part)
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		var first, last image.Rectangle
		for n := 0; ; n++ {
			m, _, err := in.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			var seen image.Rectangle
			for i, p := range m.Pix {
				for s := 0; s < 24; s += 8 {
					if d := int(p>>s&255) - wall>>s&255; d > 60 || d < -60 {
						seen = seen.Union(image.Rect(i%m.W, i/m.W, i%m.W+1, i/m.W+1))
					}
				}
			}
			if seen.Empty() || seen.Dx() > 40 || seen.Dy() > 40 {
				t.Fatalf("khung %d: con trỏ chiếm %v", n, seen)
			}
			if n == 0 {
				first = seen
			}
			last = seen
		}
		if last.Min.X-first.Min.X < 80 {
			t.Errorf("con trỏ đi từ %v tới %v, chưa theo kịp chuột", first, last)
		}
	})
}

// GIF chỉ lấy một phút đầu; xuất hỏng thì không để lại file dở.
func TestGIFLimits(t *testing.T) {
	filmRole()
	video.Hardware = false
	video.Session(func() {
		path := filepath.Join(t.TempDir(), "dài.mp4")
		v, err := video.Create(path, 320, 240, 30)
		if err != nil {
			t.Fatal(err)
		}
		m := draw.New(320, 240)
		for i, at := range []time.Duration{0, 30 * time.Second, 70 * time.Second} {
			m.Fill(image.Rect(i*50, 0, i*50+40, 40), 0, 0xFFFFFF, 1, m.Bounds())
			v.Add(m.Pix, at)
		}
		if err := v.Close(90 * time.Second); err != nil {
			t.Fatal(err)
		}
		out, err := toGIF(path, func(float64) {})
		if err != nil {
			t.Fatal(err)
		}
		f, _ := os.Open(out)
		defer f.Close()
		g, err := gif.DecodeAll(f)
		if err != nil {
			t.Fatal(err)
		}
		cs := 0
		for _, d := range g.Delay {
			cs += d
		}
		if len(g.Image) != 2 || cs != 6000 {
			t.Errorf("GIF có %d khung, dài %d phần trăm giây; muốn 2 khung, đúng một phút", len(g.Image), cs)
		}
		if again, err := toGIF(path, func(float64) {}); err != nil || filepath.Base(again) != "dài (1).gif" {
			t.Errorf("xuất lần hai ra %s %v: không được ghi đè lần một", again, err)
		}
		junk := filepath.Join(t.TempDir(), "hỏng.mp4")
		os.WriteFile(junk, []byte("không phải video"), 0o600)
		if _, err := toGIF(junk, func(float64) {}); err == nil {
			t.Error("file hỏng mà vẫn báo xuất được")
		}
		if l, _ := filepath.Glob(filepath.Join(filepath.Dir(junk), "*.gif")); len(l) != 0 {
			t.Error("xuất hỏng mà để lại file GIF")
		}
	})
}
