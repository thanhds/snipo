// Snip: chụp màn hình thay Snipping Tool. Xem docs/design.md.
package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var mutex = `Local\Snip`

// stamp phân biệt các bản build với nhau: giờ sửa của file exe.
var stamp = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	st, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	return st.ModTime().UTC().Format("2006-01-02 15:04:05.000")
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == readFlag {
		serveReader()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == settingsFlag {
		serveSettings()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == filmFlag {
		serveFilm(os.Args[2:], os.Stdin, os.Stdout)
		return
	}
	runtime.LockOSThread() // cửa sổ, COM và quyền giữ mutex đều gắn với luồng này
	var link string
	if len(os.Args) > 1 && isLink(os.Args[1]) {
		link = os.Args[1]
	}
	m, ours := shoot, true
	if link != "" {
		if m, ours = purpose(link); !ours {
			forward(link)
			return
		}
	}
	// Đã có Snip đang chạy thì nhờ nó chụp. Chưa có thì phải giữ được mutex mới thành app chính: hai tiến trình cùng khởi động
	// thì chỉ một cái giữ được, cái kia chờ nó lên rồi nhờ. Tiến trình giữ mutex chết đi thì Windows trao mutex cho cái đang chờ.
	lock, err := windows.CreateMutex(nil, true, utf16(mutex))
	newer := false
	for mine := err == nil; ; {
		switch signal(age(), m, link != "") {
		case answered:
			return
		case replaced:
			newer = true
		}
		if mine || age() > 5*time.Second { // có nơi giữ mutex mà mãi không lên cửa sổ: kệ nó, tự làm
			break
		}
		ev, _ := windows.WaitForSingleObject(lock, 20)
		mine = ev != uint32(windows.WAIT_TIMEOUT)
	}

	openLog()
	a := newApp()
	a.notify = a.say
	a.showTray()
	a.watchKeys()
	go a.rescue()
	if link != "" {
		a.overlay.begin("link, app chưa chạy", m, time.Now().Add(-age()))
	} else {
		go func() { // lần chụp đầu tiên của một tiến trình chậm hơn hẳn các lần sau, nên làm trước một lần rồi bỏ
			if c, err := grab(desktop()); err == nil {
				c.close()
			}
		}()
	}
	go func() {
		exe, err := os.Executable()
		if err != nil {
			return
		}
		first, err := setup(exe)
		if err != nil {
			log.Print("đăng ký với Windows: ", err)
		}
		title := ""
		if first {
			title = "Snip đang chạy"
		} else if newer {
			title = "Đã lên bản mới"
		}
		if title != "" {
			a.run(func() {
				a.notify(title, "Win+Shift+S chụp, Win+Shift+X đọc chữ và mã QR, Win+Shift+R quay", "")
			})
		}
	}()
	a.loop()
	a.finish()
}

// age là thời gian từ lúc tiến trình này được tạo: phần độ trễ mà Windows đã tiêu trước khi code chạy.
func age() time.Duration {
	var created, exited, kern, usr windows.Filetime
	if windows.GetProcessTimes(windows.CurrentProcess(), &created, &exited, &kern, &usr) != nil {
		return 0
	}
	return time.Since(time.Unix(0, created.Nanoseconds()))
}

type outcome int

const (
	alone    outcome = iota // không có Snip nào khác đang chạy
	answered                // Snip đang chạy đã lo việc này
	replaced                // Snip đang chạy là bản khác, và đã nhường chỗ
)

// signal nhờ Snip đang chạy mở lớp phủ, hoặc bảo nó nhường chỗ nếu nó là bản build khác. late là thời gian đã trôi qua kể từ lúc bấm.
// pressed là false khi người dùng tự mở file exe chứ không phải bấm phím.
func signal(late time.Duration, m mode, pressed bool) outcome {
	h := user("FindWindowW", uintptr(unsafe.Pointer(utf16(classMain))), 0)
	if h == 0 {
		return alone
	}
	var pid uint32
	windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
	if hung(h) { // Snip cũ đã treo: dọn nó đi rồi tự thay chỗ
		if p, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pid); err == nil {
			windows.TerminateProcess(p, 1)
			windows.CloseHandle(p)
		}
		return alone
	}
	var title [80]uint16
	user("GetWindowTextW", h, uintptr(unsafe.Pointer(&title)), uintptr(len(title)))
	if windows.UTF16ToString(title[:]) != "Snip "+stamp() {
		if leave(h, pid) {
			return replaced
		}
		if !pressed {
			return answered // nó chưa đi được và đã tự nói vì sao
		}
	}
	user("AllowSetForegroundWindow", uintptr(pid)) // explorer vừa cho tiến trình này quyền lên trước; nhường lại
	if user("PostMessageW", h, wmTrigger, uintptr(late.Milliseconds()), uintptr(m)) == 0 {
		return alone
	}
	return answered
}

// leave xin một bản Snip khác đang chạy nhường chỗ, rồi chờ nó lưu xong ảnh đang dở và thoát. Nó chỉ được từ chối khi còn nét vẽ
// chưa lưu; bản đời đầu không hiểu lời xin này, hay bản đang treo, thì bị kết thúc.
func leave(h uintptr, pid uint32) bool {
	p, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(p)
	var answer uintptr
	user("SendMessageTimeoutW", h, wmLeave, 0, 0, 2 /*ABORTIFHUNG*/, 3000, uintptr(unsafe.Pointer(&answer)))
	if answer == busy {
		return false
	}
	if answer == leaving {
		if ev, _ := windows.WaitForSingleObject(p, 12_000); ev == windows.WAIT_OBJECT_0 {
			return true
		}
	}
	(&app{hwnd: h}).tray(2, notifyIcon{}) // gỡ biểu tượng của nó, nếu không khay hệ thống còn một cái chết
	windows.TerminateProcess(p, 1)
	windows.WaitForSingleObject(p, 3000)
	return true
}

// openLog mở nhật ký ở %LOCALAPPDATA%\snip. App chết vì lỗi gì thì dấu vết cũng nằm ở đó.
func openLog() {
	base, err := os.UserCacheDir()
	if err != nil {
		return
	}
	path := filepath.Join(base, "snip", "snip.log")
	os.MkdirAll(filepath.Dir(path), 0o755)
	mode := os.O_CREATE | os.O_APPEND | os.O_WRONLY
	if st, err := os.Stat(path); err == nil && st.Size() > 1<<20 {
		mode |= os.O_TRUNC
	}
	f, err := os.OpenFile(path, mode, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(f)
	debug.SetCrashOutput(f, debug.CrashOptions{})
}
