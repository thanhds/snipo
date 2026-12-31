package main

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/video"
)

// TestRealScreen đo độ trễ trên màn hình thật. Lớp tối gần như trong suốt, cửa sổ ảnh không bao giờ lộ ra, không nhận chuột,
// không lấy focus hay phím tắt, nên người đang dùng máy không thấy gì. Chỉ chạy khi được gọi:
//
//	SNIP_BENCH=1 go test ./cmd/snip -run RealScreen -v -count=1
func TestRealScreen(t *testing.T) {
	if os.Getenv("SNIP_BENCH") == "" {
		t.Skip("đặt SNIP_BENCH=1 để đo")
	}
	a := newApp()
	o := a.overlay
	for _, h := range []uintptr{o.dim, o.win} {
		user("SetWindowLongPtrW", h, ^uintptr(19), user("GetWindowLongPtrW", h, ^uintptr(19))|exTransparent|exNoActivate|exLayered)
		user("SetLayeredWindowAttributes", h, 0, 1, 2)
	}
	pump := func() {
		var m [48]byte
		for user("PeekMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1) != 0 {
			user("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
		}
	}
	memory := func() (mb float64) {
		var c struct {
			size, faults uint32
			_, working   uintptr
			_            [6]uintptr
		}
		c.size = uint32(unsafe.Sizeof(c))
		kernel("K32GetProcessMemoryInfo", uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&c)), uintptr(c.size))
		return float64(c.working) / (1 << 20)
	}
	type lap [5]time.Duration // lớp tối lên hình, liệt kê cửa sổ, ảnh về, dò xong vùng trong cửa sổ đang trỏ, cửa sổ ảnh vẽ xong
	once := func() (l lap) {
		all, start := desktop(), time.Now()
		o.pick = picker{all: all, at: cursor(), zones: o.zones, screen: func(p image.Point) image.Rectangle { return monitorAt(p).full }}
		o.edge, o.found = 2, map[image.Rectangle][]image.Rectangle{}
		place(o.dim, all, swpShow|swpNoActivate)
		dwm("DwmFlush")
		l[0] = time.Since(start)
		o.pick.windows = windowRects(o.dim, o.win)
		l[1] = time.Since(start)
		shot, err := grab(all)
		if err != nil {
			t.Fatal(err)
		}
		l[2] = time.Since(start)
		o.shot = shot
		o.pick.target()
		l[3] = time.Since(start)
		if o.back, err = newCanvas(shot.W, shot.H); err != nil {
			t.Fatal(err)
		}
		dwmSet(o.win, dwmCloak, 1)
		place(o.win, all, swpShow|swpNoActivate)
		user("UpdateWindow", o.win)
		gdi("GdiFlush")
		l[4] = time.Since(start)
		hide(o.win)
		hide(o.dim)
		o.shot.close()
		o.back.close()
		o.shot, o.back = nil, nil
		pump()
		return
	}
	print := func(name string, laps []lap) {
		s := fmt.Sprintf("%-34s", name)
		for i, part := range [...]string{"lớp tối", "cửa sổ", "ảnh về", "dò xong", "thay xong"} {
			v := make([]float64, len(laps))
			for j, l := range laps {
				v[j] = float64(l[i].Microseconds()) / 1000
			}
			slices.Sort(v)
			s += fmt.Sprintf("  %s %5.1f (tệ nhất %5.1f)", part, v[len(v)/2], v[len(v)-1])
		}
		t.Log(s)
	}
	t.Logf("RAM lúc mới mở %.1f MB, màn hình %v", memory(), desktop())
	print("lần đầu", []lap{once()})
	repeat := func(before func()) (laps []lap) {
		for range 15 {
			before()
			laps = append(laps, once())
			time.Sleep(120 * time.Millisecond)
		}
		return
	}
	print("dùng liên tục", repeat(func() {}))
	trim := func() { kernel("K32EmptyWorkingSet", uintptr(windows.CurrentProcess())) }
	print("sau khi bị ép nhả hết RAM", repeat(trim))
	once()
	t.Logf("RAM sau khi dùng %.1f MB", memory())

	// Hook thật, thử bằng phím 0xE8 không gán cho việc gì (AutoHotkey cũng dùng phím này làm phím giả).
	seen := make(chan time.Time, 64)
	startHook(func(msg, vk, _ uint32) bool {
		if vk == 0xE8 {
			if msg == wmKeyDown {
				seen <- time.Now()
			}
			return true
		}
		return false
	})
	time.Sleep(200 * time.Millisecond)
	var lag []float64
	for range 20 {
		start := time.Now()
		go maskWin()
		select {
		case at := <-seen:
			lag = append(lag, float64(at.Sub(start).Microseconds())/1000)
		case <-time.After(time.Second):
			t.Fatal("hook không thấy phím")
		}
		time.Sleep(20 * time.Millisecond)
	}
	slices.Sort(lag)
	t.Logf("từ lúc phím vào hệ thống tới lúc hook thấy: trung vị %.2f ms, tệ nhất %.2f ms", lag[len(lag)/2], lag[len(lag)-1])
}

// TestRealFilm quay thật từng màn hình trong vài giây vào file tạm rồi xoá, để biết có đủ 30 khung mỗi giây không và tốn bao nhiêu
// CPU; sau đó tới lúc nặng nhất, khi khung nào cũng khác hẳn khung trước. Không có cửa sổ nào hiện ra. Chỉ chạy khi được gọi:
//
//	SNIP_BENCH=1 go test ./cmd/snip -run RealFilm -v -count=1
func TestRealFilm(t *testing.T) {
	if os.Getenv("SNIP_BENCH") == "" {
		t.Skip("đặt SNIP_BENCH=1 để đo")
	}
	user("SetProcessDpiAwarenessContext", ^uintptr(3))
	video.Session(func() {
		start := time.Now()
		video.Warm()
		t.Logf("nạp bộ mã hoá lần đầu: %v", time.Since(start).Round(time.Millisecond))
		for all, p := desktop(), desktop().Min; p.X < all.Max.X; {
			r := monitorAt(p.Add(image.Pt(1, all.Dy()/2))).full
			filmed(t, fmt.Sprint("màn hình ", r), r)
			p.X = r.Max.X
		}
		const w, h = 1920, 1080
		for name, colour := range map[string]func(x, y, i int) uint32{
			"cuộn trang chữ": func(x, y, i int) uint32 {
				if y += i * 36; y%21 < 10 && (x*7+y/21*13)%5 < 2 {
					return 0x303030
				}
				return 0xFFFFFF
			},
			"phim": func(x, y, i int) uint32 {
				v := uint32(128 + 60*math.Sin(float64(x)/90+float64(i)) + 50*math.Cos(float64(y)/70-float64(i)))
				return v<<16 | (255-v)<<8 | uint32(x*255/w)
			},
		} {
			m := &movie{}
			for i := range m.pages {
				m.pages[i] = make([]uint32, w*h)
				for k := range m.pages[i] {
					m.pages[i][k] = colour(k%w, k/w, i)
				}
			}
			watch = func(image.Rectangle) (source, error) { return m, nil }
			filmed(t, name, image.Rect(0, 0, w, h))
		}
	})
}

// movie là màn hình đổi liên tục. Chờ 9 ms rồi mới đưa hình, bằng thời gian card NVIDIA của máy này chép một khung 1080p.
type movie struct {
	pages [8][]uint32
	n     int
}

func (m *movie) Next(pix []uint32) (bool, error) {
	time.Sleep(9 * time.Millisecond)
	m.n++
	copy(pix, m.pages[m.n%len(m.pages)])
	return true, nil
}

func (*movie) Close() {}

// filmed quay vùng r trong bốn giây bằng đúng mã của app rồi kể lại nhịp khung và phần CPU đã tốn.
func filmed(t *testing.T, name string, r image.Rectangle) {
	busy := func() time.Duration {
		var a, b, k, u windows.Filetime
		windows.GetProcessTimes(windows.CurrentProcess(), &a, &b, &k, &u)
		full := func(f windows.Filetime) int64 { return int64(f.HighDateTime)<<32 + int64(f.LowDateTime) }
		return time.Duration(full(k)+full(u)) * 100
	}
	part, stop := filepath.Join(t.TempDir(), "a.mp4"), make(chan struct{})
	start, used := time.Now(), busy()
	var first time.Duration
	time.AfterFunc(4*time.Second, func() { close(stop) })
	_, length, err := roll(order{r, part}, stop, func() { first = time.Since(start) })
	used = busy() - used
	if err != nil {
		t.Error(name, err)
		return
	}
	st, _ := os.Stat(part)
	in, err := video.Open(part)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	var times []time.Duration
	for {
		_, at, err := in.Next()
		if err != nil {
			break
		}
		times = append(times, at)
	}
	var gaps []float64
	for i := 2; i < len(times); i++ {
		gaps = append(gaps, float64((times[i]-times[i-1]).Microseconds())/1000)
	}
	slices.Sort(gaps)
	t.Logf("%s: %.1f khung/giây, khoảng cách trung vị %.1f ms, p95 %.1f, lớn nhất %.1f; khung đầu sau %v, khung hai ở %v; CPU %.0f%% một nhân; %.1f Mbps",
		name, float64(len(times))/length.Seconds(), gaps[len(gaps)/2], gaps[len(gaps)*95/100], gaps[len(gaps)-1], first.Round(time.Millisecond), times[1].Round(time.Millisecond),
		100*used.Seconds()/length.Seconds(), float64(st.Size())*8/length.Seconds()/1e6)
}
