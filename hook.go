package main

import (
	"log"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// keyFilter nhận ra Win+Shift cộng với một phím trong dòng phím bấm. Nó chỉ nhìn phím đó và bốn phím bổ trợ, không giữ lại gì khác.
type keyFilter struct {
	vk    uint32
	eaten bool   // lần bấm này đã bị nuốt, nên lúc lặp phím và lúc nhả cũng phải nuốt theo
	last  uint32 // lần gần nhất thấy phím đó, mili giây
}

func (f *keyFilter) step(msg, vk, ms uint32, held func(int) bool) (swallow, fire bool) {
	if vk != f.vk {
		return
	}
	// Đang giữ phím thì Windows lặp lại trong vòng một giây. Lâu hơn nghĩa là đã hụt lúc nhả (cửa sổ quyền admin nhảy ra giữa
	// chừng thì hook không thấy phím), phải coi đây là một lần bấm mới.
	stale := ms-f.last > 1200
	f.last = ms
	if msg == wmKeyUp || msg == wmSysKeyUp {
		swallow, f.eaten = f.eaten, false
		return
	}
	if f.eaten && !stale {
		return true, false
	}
	f.eaten = (held(vkLWin) || held(vkRWin)) && held(vkShift) && !held(vkControl) && !held(vkAlt)
	return f.eaten, f.eaten
}

// shortcuts: Win+Shift cộng với phím nào thì làm gì. X nằm ngay dưới S nên tay trái với tới.
// T là phím đọc chữ có sẵn của Windows, nhận luôn để Snipping Tool khỏi nhảy ra.
var shortcuts = [...]struct {
	vk   uint32
	mode mode
}{{'S', shoot}, {'X', read}, {'T', read}, {'R', film}}

// watchKeys bắt các phím tắt rồi gọi trigger.
func (a *app) watchKeys() {
	var keys [len(shortcuts)]keyFilter
	startHook(func(msg, vk, ms uint32) bool {
		for i, s := range shortcuts {
			k := &keys[i]
			k.vk = s.vk
			swallow, fire := k.step(msg, vk, ms, down)
			if fire {
				if hung(a.hwnd) { // app đang kẹt: để phím đi tiếp, Windows sẽ mở một Snip mới qua link và Snip đó dọn cái này
					k.eaten = false
					return false
				}
				go func() { // không bao giờ để luồng này phải chờ
					a.trigger("phím", s.mode)
					maskWin()
				}()
			}
			if swallow {
				return true
			}
		}
		return false
	})
}

// hung: cửa sổ không trả lời Windows đã quá 5 giây.
func hung(hwnd uintptr) bool { return user("IsHungAppWindow", hwnd) != 0 }

// startHook đưa mọi phím bấm trong máy qua step; step trả true thì phím đó dừng lại ở đây. Hook chạy trên một luồng riêng không
// làm việc gì khác, vì phím nào cũng phải đợi nó trả lời.
func startHook(step func(msg, vk, ms uint32) (swallow bool)) {
	proc := windows.NewCallback(func(code, wp, lp uintptr) uintptr {
		if int32(code) == 0 {
			k := (*struct{ vk, scan, flags, time uint32 })(ptr(lp))
			if step(uint32(wp), k.vk, k.time) {
				return 1
			}
		}
		return user("CallNextHookEx", 0, code, wp, lp)
	})
	install := func() uintptr { return user("SetWindowsHookExW", 13 /*KEYBOARD_LL*/, proc, instance(), 0) }
	go func() {
		runtime.LockOSThread()
		kernel("SetThreadPriority", kernel("GetCurrentThread"), 15 /*TIME_CRITICAL*/)
		h := install()
		if h == 0 {
			log.Print("không nghe được bàn phím; Win+Shift+S chỉ còn đi đường app mặc định")
		}
		// Hook nào trả lời chậm quá mức thì Windows gỡ mà không báo, nên mỗi phút cài lại một lần. Cài cái mới rồi mới gỡ cái cũ.
		user("SetTimer", 0, 0, 60_000, 0)
		var m struct {
			hwnd uintptr
			msg  uint32
			_    [5]uintptr
		}
		for int32(user("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
			if m.msg == wmTimer {
				if next := install(); next != 0 {
					user("UnhookWindowsHookEx", h)
					h = next
				}
			}
		}
	}()
}

// maskWin gửi một phím vô nghĩa. Phím kia đã bị nuốt nên với Windows thì phím Win vừa được bấm một mình; không có phím này
// chen vào thì lúc nhả ra Start sẽ bật lên.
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
