package main

import (
	"fmt"
	"image"
	"os"
	"slices"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// TestRealScreen đo độ trễ trên màn hình thật. Lớp tối gần như trong suốt, cửa sổ ảnh không bao giờ lộ ra, không nhận chuột,
// không lấy focus hay phím tắt, nên người đang dùng máy không thấy gì. Chỉ chạy khi được gọi:
//
//	SNIP_BENCH=1 go test . -run RealScreen -v -count=1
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
