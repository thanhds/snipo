package main

import (
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Phím nóng đăng ký từ desktop ẩn vẫn ăn phím của người đang dùng máy, nên không test nào được đăng ký thật.
func init() { hotkey = func(uintptr, uintptr, chord) bool { return true } }

// Test so lời bằng tiếng Việt, nên không được chạy theo ngôn ngữ của máy đang test.
func init() { windowsVietnamese = func() bool { return true } }

var spawning sync.Mutex

// onDesktop chạy lại đúng test này trong một tiến trình con trên desktop riêng, nên cửa sổ và phím tắt thật mà không đụng tới
// màn hình người đang dùng máy. Trả true khi đang ở trong tiến trình con đó.
func onDesktop(t *testing.T) bool {
	t.Helper()
	const env = "SNIP_TEST_DESKTOP"
	if os.Getenv(env) != "" {
		return true
	}
	t.Parallel() // mỗi tiến trình con có desktop riêng nên không đụng nhau
	name := fmt.Sprintf("snip-test-%d-%s", os.Getpid(), t.Name())
	desk := user("CreateDesktopW", uintptr(unsafe.Pointer(utf16(name))), 0, 0, 0, 0x10000000, 0)
	if desk == 0 {
		t.Skip("máy không cho tạo desktop riêng")
	}
	defer user("CloseDesktop", desk)
	log, err := os.Create(filepath.Join(t.TempDir(), "out.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	out := windows.Handle(log.Fd())
	si := windows.StartupInfo{Desktop: utf16(`WinSta0\` + name), Flags: windows.STARTF_USESTDHANDLES, StdOutput: out, StdErr: out}
	si.Cb = uint32(unsafe.Sizeof(si))
	var block []uint16
	for _, v := range append(os.Environ(), env+"=1", "LOCALAPPDATA="+filepath.Dir(log.Name())) { // nhật ký của app nằm chung chỗ này
		if !strings.EqualFold(v, "LOCALAPPDATA="+os.Getenv("LOCALAPPDATA")) {
			block = append(block, windows.StringToUTF16(v)...)
		}
	}
	block = append(block, 0)
	var pi windows.ProcessInformation
	spawning.Lock() // file log chỉ cho đúng tiến trình con này thừa kế, nếu không test khác giữ nó và không xoá được thư mục tạm
	windows.SetHandleInformation(out, windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT)
	err = windows.CreateProcess(nil, utf16(fmt.Sprintf(`"%s" -test.run=^%s$ -test.v -test.timeout=30s`, os.Args[0], t.Name())), nil, nil, true, windows.CREATE_UNICODE_ENVIRONMENT, &block[0], nil, &si, &pi)
	windows.SetHandleInformation(out, windows.HANDLE_FLAG_INHERIT, 0)
	spawning.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(pi.Process)
	defer windows.CloseHandle(pi.Thread)
	code := uint32(1)
	if ev, _ := windows.WaitForSingleObject(pi.Process, 40_000); ev == windows.WAIT_OBJECT_0 {
		windows.GetExitCodeProcess(pi.Process, &code)
	} else {
		windows.TerminateProcess(pi.Process, 1)
	}
	b, _ := os.ReadFile(log.Name())
	t.Logf("%s", b)
	if code != 0 {
		t.Fail()
	}
	return false
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !f(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("chờ mãi không thấy: " + what)
		}
	}
}

// next lấy thứ tiếp theo trong c, không chờ mãi.
func next(t *testing.T, c <-chan string) string {
	t.Helper()
	select {
	case s := <-c:
		return s
	case <-time.After(5 * time.Second):
		t.Fatal("chờ mãi không thấy")
		return ""
	}
}

func find(class string) uintptr { return user("FindWindowW", uintptr(unsafe.Pointer(utf16(class))), 0) }

func shown(class string) bool { h := find(class); return h != 0 && visible(h) }

// screenAt: màn hình giả, điểm (x, y) có màu riêng để đối chiếu.
func screenAt(x, y int) uint32 {
	return 0xFF000000 | uint32(x*37+y*11)&0xFF<<16 | uint32(x*5+y*71)&0xFF<<8 | uint32(x+y)&0xFF
}

// bench là app chạy thật trên desktop ẩn, chỉ thay chỗ chụp màn hình, clipboard và thư mục lưu.
type bench struct {
	*testing.T
	a    *app
	dir  string
	mu   sync.Mutex
	clip [][]byte // các ảnh PNG đã đưa vào clipboard
	text []string // các đoạn chữ đã đưa vào clipboard
}

func newBench(t *testing.T) *bench {
	b := &bench{T: t, dir: t.TempDir()}
	if hive == "Software" {
		ownHive(t)
	}
	grab = func(r image.Rectangle) (*canvas, error) {
		c, err := newCanvas(r.Dx(), r.Dy())
		if err != nil {
			return nil, err
		}
		for i := range c.Pix {
			c.Pix[i] = screenAt(r.Min.X+i%c.W, r.Min.Y+i/c.W)
		}
		return c, nil
	}
	setClipboard = func(png, _ []byte) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.clip = append(b.clip, png)
		return nil
	}
	setText = func(s string) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.text = append(b.text, s)
		return nil
	}
	saveDir = func() (string, error) { return b.dir, nil }
	ready := make(chan *app)
	go func() {
		a := newApp()
		a.warm, a.text = func() {}, func(*image.Gray, float64) (string, error) { return "", errors.New("bệ thử không có bộ đọc") }
		ready <- a
		a.loop()
	}()
	b.a = <-ready
	return b
}

func (b *bench) clips() int { b.mu.Lock(); defer b.mu.Unlock(); return len(b.clip) }

func (b *bench) texts() []string { b.mu.Lock(); defer b.mu.Unlock(); return slices.Clone(b.text) }

func (b *bench) files() []string { l, _ := filepath.Glob(filepath.Join(b.dir, "*.png")); return l }

// ui chạy f trên luồng giao diện rồi chờ xong.
func (b *bench) ui(f func()) {
	done := make(chan struct{})
	b.a.run(func() { f(); close(done) })
	<-done
}

// mouse gửi một sự kiện chuột tới cửa sổ, toạ độ màn hình.
func (b *bench) mouse(hwnd uintptr, msg, wp uintptr, x, y int) {
	var o struct{ x, y int32 }
	user("ClientToScreen", hwnd, uintptr(unsafe.Pointer(&o)))
	user("PostMessageW", hwnd, msg, wp, uintptr(uint16(x-int(o.x)))|uintptr(uint16(y-int(o.y)))<<16)
}

func (b *bench) drag(hwnd uintptr, pts ...image.Point) {
	b.mouse(hwnd, wmLDown, 1, pts[0].X, pts[0].Y)
	for _, p := range pts[1:] {
		b.mouse(hwnd, wmMouseMove, 1, p.X, p.Y)
	}
	last := pts[len(pts)-1]
	b.mouse(hwnd, wmLUp, 0, last.X, last.Y)
}

// press bấm phím rồi chờ tới khi lớp phủ của đúng lần bấm đó sẵn sàng, trả cửa sổ để kéo chuột.
func (b *bench) press(m mode) uintptr {
	b.Helper()
	var turn int
	b.ui(func() { turn = b.a.overlay.turn })
	b.a.trigger("test", m)
	waitFor(b.T, "lớp phủ", func() (ok bool) {
		b.ui(func() { ok = b.a.overlay.turn > turn && b.a.overlay.back != nil })
		return
	})
	if h := find(classShot); visible(h) && !shown(classDim) {
		return h
	}
	b.Fatal("cửa sổ ảnh chưa thay được lớp tối")
	return 0
}
