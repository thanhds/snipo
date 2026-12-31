package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// TestCompare so Snip đang chạy với Snipping Tool trên màn hình thật: bấm, chờ lớp phủ lên, Esc, mỗi app mười lần. Nó CHIẾM bàn phím và
// màn hình khoảng một phút, nên chỉ chạy khi được gọi:
//
//	SNIP_COMPARE=1 go test ./cmd/snip -run Compare -v -count=1
func TestCompare(t *testing.T) {
	if os.Getenv("SNIP_COMPARE") == "" {
		t.Skip("đặt SNIP_COMPARE=1 để đo")
	}
	user("SetProcessDpiAwarenessContext", ^uintptr(3))
	screen := monitorAt(cursor()).full
	out, _ := os.Create(filepath.Join(os.TempDir(), "snip-compare.txt"))
	defer out.Close()

	// overlay cho biết app này đang có cửa sổ phủ kín màn hình chứa con trỏ không.
	names := map[uint32]string{}
	exe := func(pid uint32) string {
		if s, ok := names[pid]; ok {
			return s
		}
		if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); err == nil {
			var b [512]uint16
			n := uint32(len(b))
			windows.QueryFullProcessImageName(h, 0, &b[0], &n)
			windows.CloseHandle(h)
			names[pid] = strings.ToLower(strings.TrimSuffix(filepath.Base(windows.UTF16ToString(b[:n])), "~")) // go build đổi tên exe đang chạy thành snip.exe~
		}
		return names[pid]
	}
	var want string
	var found bool
	each := syscall.NewCallback(func(h, _ uintptr) uintptr {
		var pid, cloaked uint32
		if user("IsWindowVisible", h) == 0 || !screen.In(windowRect(h).image()) {
			return 1
		}
		user("GetWindowThreadProcessId", h, uintptr(unsafe.Pointer(&pid)))
		dwm("DwmGetWindowAttribute", h, 14 /*CLOAKED*/, uintptr(unsafe.Pointer(&cloaked)), 4)
		found = found || cloaked == 0 && exe(pid) == want
		return 1
	})
	up := func(app string) bool { want, found = app, false; user("EnumWindows", each, 0); return found }
	until := func(app string, state bool, limit time.Duration) bool {
		for end := time.Now().Add(limit); time.Now().Before(end); {
			if up(app) == state {
				return true
			}
		}
		return false
	}
	keys := func(list ...uint16) {
		type key struct {
			kind, _     uint32
			vk, scan    uint16
			flags, time uint32
			extra, _    uintptr
		}
		var in []key
		for _, k := range list {
			in = append(in, key{kind: 1, vk: k})
		}
		for _, k := range slices.Backward(list) {
			in = append(in, key{kind: 1, vk: k, flags: 2})
		}
		user("SendInput", uintptr(len(in)), uintptr(unsafe.Pointer(&in[0])), unsafe.Sizeof(in[0]))
	}
	// memory là RAM riêng (private bytes) và số tiến trình của app.
	memory := func(app string) (mb float64, pids []uint32) {
		snap, _ := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
		defer windows.CloseHandle(snap)
		p := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
		for err := windows.Process32First(snap, &p); err == nil; err = windows.Process32Next(snap, &p) {
			if !strings.EqualFold(windows.UTF16ToString(p.ExeFile[:]), app) {
				continue
			}
			pids = append(pids, p.ProcessID)
			if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, p.ProcessID); err == nil {
				c := struct {
					size, faults uint32
					rest         [9]uintptr
				}{size: 80}
				kernel("K32GetProcessMemoryInfo", uintptr(h), uintptr(unsafe.Pointer(&c)), 80)
				mb += float64(c.rest[8]) / (1 << 20)
				windows.CloseHandle(h)
			}
		}
		return
	}

	for _, app := range []struct {
		exe  string
		open func()
	}{
		{"snip.exe", func() { keys(vkLWin, vkShift, 'S') }},
		{"snippingtool.exe", func() { runtime.LockOSThread(); forwardTo(msProgID, "ms-screenclip:///?source=HotKey") }}, // Snip đang giữ phím, nên mở đúng link mà explorer mở
	} {
		idle, before := memory(app.exe)
		var ms []float64
		var peak float64
		missed := 0
		for range 10 {
			if up(app.exe) {
				t.Fatal(app.exe, " đang phủ màn hình sẵn, dừng")
			}
			start := time.Now()
			go app.open()
			if !until(app.exe, true, 3*time.Second) {
				if missed++; missed > 2 {
					t.Fatal(app.exe, " không lên, dừng")
				}
				keys(vkEscape)
				time.Sleep(time.Second)
				continue
			}
			dwm("DwmFlush")
			ms = append(ms, float64(time.Since(start).Microseconds())/1000)
			time.Sleep(700 * time.Millisecond)
			now, _ := memory(app.exe)
			peak = max(peak, now-idle)
			keys(vkEscape)
			if !until(app.exe, false, 4*time.Second) {
				t.Fatal(app.exe, ": Esc không đóng được lớp phủ")
			}
			time.Sleep(900 * time.Millisecond)
		}
		time.Sleep(3 * time.Second)
		_, after := memory(app.exe)
		left := 0
		for _, pid := range after {
			if !slices.Contains(before, pid) {
				left++
			}
		}
		if len(ms) == 0 {
			t.Errorf("%s: không lần nào lên", app.exe)
			continue
		}
		first := ms[0]
		slices.Sort(ms)
		line := fmt.Sprintf("%-17s lần đầu %.0f ms, trung vị %.0f, nhanh nhất %.0f, chậm nhất %.0f, trượt %d; RAM trước khi đo %.0f MB (%d tiến trình), lúc chụp thêm %.0f MB; 3 giây sau còn lại %d tiến trình mới",
			app.exe, first, ms[len(ms)/2], ms[0], ms[len(ms)-1], missed, idle, len(before), peak, left)
		t.Log(line)
		if out != nil { // ghi ngay ra file: bị dừng giữa chừng cũng không mất số
			fmt.Fprintln(out, line)
		}
	}
}
