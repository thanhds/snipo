package main

import (
	"fmt"
	"log"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Các phím bổ trợ, đúng số mà RegisterHotKey dùng.
const modAlt, modCtrl, modShift, modWin = 1, 2, 4, 8

// chord là một tổ hợp phím: các phím bổ trợ và đúng một phím chính. Rỗng nghĩa là không có phím tắt.
type chord struct{ mods, vk uint32 }

// shortcut: bấm tổ hợp nào thì làm việc gì.
type shortcut struct {
	chord
	mode mode
}

var modNames = [...]struct {
	bit  uint32
	name string
}{{modWin, "Win"}, {modCtrl, "Ctrl"}, {modAlt, "Alt"}, {modShift, "Shift"}}

// keyNames là các phím dùng làm phím chính được. Ký hiệu theo bàn phím kiểu Mỹ.
var keyNames = func() map[uint32]string {
	m := map[uint32]string{0x13: "Pause", 0x20: "Space", 0x21: "PageUp", 0x22: "PageDown", 0x23: "End", 0x24: "Home", 0x25: "Left", 0x26: "Up",
		0x27: "Right", 0x28: "Down", 0x2C: "PrtSc", 0x2D: "Insert", 0x2E: "Delete", 0xBA: ";", 0xBB: "=", 0xBC: ",", 0xBD: "-", 0xBE: ".",
		0xBF: "/", 0xC0: "`", 0xDB: "[", 0xDC: `\`, 0xDD: "]", 0xDE: "'"}
	for c := uint32('A'); c <= 'Z'; c++ {
		m[c] = string(rune(c))
	}
	for c := uint32('0'); c <= '9'; c++ {
		m[c], m[c+0x30] = string(rune(c)), "Num"+string(rune(c))
	}
	for i := uint32(1); i <= 24; i++ {
		m[0x6F+i] = fmt.Sprint("F", i)
	}
	return m
}()

func (c chord) String() (s string) {
	for _, m := range modNames {
		if c.mods&m.bit != 0 {
			s += m.name + "+"
		}
	}
	return s + keyNames[c.vk]
}

// parseChord đọc lại thứ String viết ra.
func parseChord(s string) (chord, bool) {
	for vk, name := range keyNames {
		for mods := uint32(0); mods < 16 && strings.HasSuffix(s, name); mods++ {
			if c := (chord{mods, vk}); c.String() == s {
				return c, true
			}
		}
	}
	return chord{}, false
}

// refuse nói vì sao không nhận tổ hợp này làm phím tắt; rỗng là nhận được.
func (c chord) refuse() string {
	switch c.String() {
	case "Win+L", "Ctrl+Alt+Delete", "Alt+F4": // hai cái đầu hook không chặn được
		return c.String() + tr(" là phím riêng của Windows.", " is reserved by Windows.")
	}
	alone := c.vk >= 0x70 && c.vk <= 0x87 || c.vk == 0x2C || c.vk == 0x13 // F1-F24, PrtSc, Pause
	if !alone && (c.mods&^modShift == 0 || c.mods == modCtrl) {
		return tr("Thêm Win, Alt hoặc Ctrl+Shift, kẻo vướng lúc gõ, chép, dán.", "Add Win, Alt or Ctrl+Shift so it stays clear of typing, copying and pasting.")
	}
	return ""
}

// held là các phím bổ trợ đang giữ.
func held() (mods uint32) {
	for _, k := range [...]struct {
		vk  int
		bit uint32
	}{{vkLWin, modWin}, {vkRWin, modWin}, {vkControl, modCtrl}, {vkAlt, modAlt}, {vkShift, modShift}} {
		if down(k.vk) {
			mods |= k.bit
		}
	}
	return
}

// wanted tìm việc ứng với phím vk vừa nhấn cùng các phím bổ trợ đang giữ.
func wanted(keys []shortcut, vk uint32) (m mode, ok bool) {
	for _, k := range keys {
		if k.vk == vk && k.mods == held() {
			return k.mode, true
		}
	}
	return
}

// keyFilter nuốt trọn một lần bấm phím: lúc nhấn, lúc lặp và lúc nhả. Nó chỉ nhớ những phím đang bị nuốt, và lần gần nhất thấy phím đó
// (mili giây); mọi phím khác đi qua không để lại gì.
type keyFilter map[uint32]uint32

// step xét một sự kiện phím; ours chỉ được hỏi khi có một lần nhấn mới.
func (f keyFilter) step(msg, vk, ms uint32, ours func() bool) (swallow, fire bool) {
	last, eaten := f[vk]
	if msg == wmKeyUp || msg == wmSysKeyUp {
		delete(f, vk)
		return eaten, false
	}
	// Đang giữ phím thì Windows lặp lại trong vòng một giây. Lâu hơn nghĩa là đã hụt lúc nhả (cửa sổ quyền admin nhảy ra giữa
	// chừng thì hook không thấy phím), phải coi đây là một lần bấm mới.
	if !eaten || ms-last > 1200 {
		if fire = ours(); !fire {
			delete(f, vk)
			return false, false
		}
	}
	f[vk] = ms
	return true, fire
}

const hotBase = 0x100 // số của phím nóng đầu tiên; số nhỏ hơn là Esc và Enter của lớp phủ

// hotkey đặt phím nóng số id của cửa sổ, thay cái cũ; chord rỗng thì chỉ bỏ cái cũ. Trả false khi Windows hay app khác đã giữ tổ hợp đó.
var hotkey = func(hwnd, id uintptr, c chord) bool {
	user("UnregisterHotKey", hwnd, id)
	return c.vk != 0 && user("RegisterHotKey", hwnd, id, uintptr(c.mods)|0x4000 /*NOREPEAT*/, uintptr(c.vk)) != 0
}

// bind nạp phím tắt theo lựa chọn hiện tại. Đường chính là hook; đăng ký thêm phím nóng để khi hook vừa bị Windows gỡ mà chưa kịp cài lại
// thì phím vẫn lên. Win+Shift+S, T, R thì không đăng ký, vì đã có đường link ms-screenclip: lỡ giành được trước explorer thì sau này Snip tắt
// đi là phím đó không mở gì nữa.
func (a *app) bind() {
	keys := shortcuts()
	a.keys.Store(&keys)
	for i := range tasks {
		c := chord{}
		if i < len(keys) && (keys[i].mods != modWin|modShift || !strings.ContainsRune("STR", rune(keys[i].vk))) {
			c = keys[i].chord
		}
		hotkey(a.hwnd, hotBase+uintptr(i), c)
	}
}

// watchKeys bắt các phím tắt rồi gọi trigger.
func (a *app) watchKeys() { startHook(a.onKey()) }

func (a *app) onKey() func(msg, vk, ms uint32) (swallow bool) {
	f := keyFilter{}
	return func(msg, vk, ms uint32) bool {
		var m mode
		swallow, fire := f.step(msg, vk, ms, func() (ok bool) {
			m, ok = wanted(*a.keys.Load(), vk)
			// App đang kẹt thì để phím đi tiếp: Windows sẽ mở một Snip mới qua link và Snip đó dọn cái này.
			return ok && !listening() && !hung(a.hwnd)
		})
		if fire {
			go func() { // không bao giờ để luồng này phải chờ
				a.trigger("phím", m)
				maskWin()
			}()
		}
		return swallow
	}
}

// Dấu trang cài đặt để trên cửa sổ của nó trong lúc chờ người dùng bấm phím mới, để hook của app chính đứng sang một bên.
var listenMark = utf16("SnipListening")

func hearing(page uintptr, on bool) {
	if on {
		user("SetPropW", page, uintptr(unsafe.Pointer(listenMark)), 1)
	} else {
		user("RemovePropW", page, uintptr(unsafe.Pointer(listenMark)))
	}
}

// listening: trang cài đặt đang ở trước và đang chờ phím mới. Chỉ tính khi nó ở trước, nên nó có treo thì sang cửa sổ khác là phím lại ăn.
func listening() bool {
	return user("GetPropW", front(), uintptr(unsafe.Pointer(listenMark))) != 0
}

var front = func() uintptr { return user("GetForegroundWindow") }

// hung: cửa sổ không trả lời Windows đã quá 5 giây.
func hung(hwnd uintptr) bool { return user("IsHungAppWindow", hwnd) != 0 }

// keyProc đổi step thành hàm cho hook bàn phím; step trả true thì phím đó dừng lại ở đây. Windows không cho thu hồi, nên chỉ gọi một lần.
func keyProc(step func(msg, vk, ms uint32) (swallow bool)) uintptr {
	return windows.NewCallback(func(code, wp, lp uintptr) uintptr {
		if int32(code) == 0 {
			k := (*struct{ vk, scan, flags, time uint32 })(ptr(lp))
			if step(uint32(wp), k.vk, k.time) {
				return 1
			}
		}
		return user("CallNextHookEx", 0, code, wp, lp)
	})
}

// hookKeys đưa mọi phím bấm trong máy qua proc, trên luồng gọi hàm này. Cái cài sau được hỏi trước.
func hookKeys(proc uintptr) uintptr {
	return user("SetWindowsHookExW", 13 /*KEYBOARD_LL*/, proc, instance(), 0)
}

// startHook nghe bàn phím suốt đời app. Hook chạy trên một luồng riêng không làm việc gì khác, vì phím nào cũng phải đợi nó trả lời.
func startHook(step func(msg, vk, ms uint32) (swallow bool)) {
	proc := keyProc(step)
	go func() {
		runtime.LockOSThread()
		kernel("SetThreadPriority", kernel("GetCurrentThread"), 15 /*TIME_CRITICAL*/)
		h := hookKeys(proc)
		if h == 0 {
			log.Print("không nghe được bàn phím; phím tắt chỉ còn đi đường của Windows")
		}
		// Hook nào trả lời chậm quá mức thì Windows gỡ mà không báo, nên mỗi phút cài lại một lần. Cài cái mới rồi mới gỡ cái cũ.
		user("SetTimer", 0, 0, uintptr(time.Minute.Milliseconds()), 0)
		var m struct {
			hwnd uintptr
			msg  uint32
			_    [5]uintptr
		}
		for int32(user("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
			if m.msg == wmTimer {
				if next := hookKeys(proc); next != 0 {
					user("UnhookWindowsHookEx", h)
					h = next
				}
			}
		}
	}()
}

// maskWin gửi một phím vô nghĩa. Phím chính đã bị nuốt nên với Windows và app đang mở thì phím bổ trợ vừa được bấm một mình; không có phím
// này chen vào thì lúc nhả ra, Win bật Start lên, Alt mở menu của app, Ctrl+Shift đổi bộ gõ.
func maskWin() {
	type key struct {
		kind        uint32
		_           uint32
		vk, scan    uint16
		flags, time uint32
		extra       uintptr
		_           uintptr
	}
	in := [2]key{{kind: 1, vk: 0xE8}, {kind: 1, vk: 0xE8, flags: 2 /*KEYUP*/}}
	user("SendInput", 2, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in[0]))
}
