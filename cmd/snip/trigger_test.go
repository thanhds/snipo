package main

import (
	"image"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// hold giả như đang giữ các phím bổ trợ: W Win, V Win bên phải, S Shift, C Ctrl, A Alt.
func hold(keys string) {
	down = func(vk int) bool {
		return strings.Contains(keys, map[int]string{vkLWin: "W", vkRWin: "V", vkShift: "S", vkControl: "C", vkAlt: "A"}[vk])
	}
}

func TestKeyFilter(t *testing.T) {
	const s, other, prt = 'S', 'D', 0x2C
	keys := []shortcut{{chord{modWin | modShift, s}, shoot}, {chord{0, prt}, shoot}, {chord{modShift, prt}, read}, {chord{modCtrl | modAlt, prt}, film}}
	real := down
	defer func() { down = real }()
	type ev struct {
		msg, vk, ms   uint32
		held          string
		swallow, fire bool
	}
	for name, evs := range map[string][]ev{
		"bấm một lần, giữ phím thì chỉ chụp một lần": {
			{wmKeyDown, s, 1000, "WS", true, true}, {wmKeyDown, s, 1500, "WS", true, false}, {wmKeyDown, s, 1533, "WS", true, false}, {wmKeyUp, s, 1600, "WS", true, false},
		},
		"bấm hai lần nhanh thì chụp hai lần": {
			{wmKeyDown, s, 1000, "WS", true, true}, {wmKeyUp, s, 1060, "WS", true, false}, {wmKeyDown, s, 1120, "WS", true, true}, {wmKeyUp, s, 1180, "WS", true, false},
		},
		"nhả Win trước rồi mới nhả S": {
			{wmKeyDown, s, 1000, "WS", true, true}, {wmKeyUp, s, 1100, "", true, false}, {wmKeyDown, s, 1200, "", false, false}, {wmKeyUp, s, 1300, "", false, false},
		},
		// Cửa sổ quyền admin nhảy ra giữa chừng thì hook không thấy lúc nhả S. Lần bấm sau vẫn phải lên.
		"hụt lúc nhả phím": {
			{wmKeyDown, s, 1000, "WS", true, true}, {wmKeyDown, s, 9000, "WS", true, true},
		},
		"hụt lúc nhả phím rồi gõ chữ s bình thường": {
			{wmKeyDown, s, 1000, "WS", true, true}, {wmKeyDown, s, 9000, "", false, false}, {wmKeyUp, s, 9050, "", false, false},
		},
		"đồng hồ của Windows quay vòng": {
			{wmKeyDown, s, 0xFFFFFF00, "WS", true, true}, {wmKeyDown, s, 0x20, "WS", true, false}, {wmKeyUp, s, 0x60, "WS", true, false},
		},
		"tổ hợp khác không bị đụng tới": {
			{wmKeyDown, s, 1, "", false, false}, {wmKeyDown, s, 2, "S", false, false}, {wmKeyDown, s, 3, "W", false, false}, {wmKeyDown, s, 4, "WSC", false, false},
			{wmKeyDown, s, 5, "WSA", false, false}, {wmSysKeyDown, s, 6, "SA", false, false}, {wmKeyUp, s, 7, "WS", false, false}, {wmKeyDown, other, 8, "WS", false, false},
		},
		"phím khác trong lúc đang giữ vẫn đi qua": {
			{wmKeyDown, s, 1000, "WS", true, true}, {wmKeyDown, other, 1050, "WS", false, false}, {wmKeyUp, other, 1080, "WS", false, false}, {wmKeyUp, s, 1100, "WS", true, false},
		},
		"phím Win bên phải cũng dùng được": {
			{wmKeyDown, s, 1, "VS", true, true}, {wmKeyUp, s, 60, "VS", true, false},
		},
		"phím đứng một mình thì không được dính phím bổ trợ nào": {
			{wmKeyDown, prt, 1, "", true, true}, {wmKeyUp, prt, 60, "", true, false}, {wmSysKeyDown, prt, 100, "A", false, false}, {wmSysKeyUp, prt, 160, "A", false, false},
		},
		// Ba việc cùng dùng một phím chính. Nhả Shift trước trong lúc còn giữ PrtSc thì lần lặp phím kế tiếp giống hệt một lần bấm PrtSc.
		"chung phím chính, nhả phím bổ trợ trước": {
			{wmKeyDown, prt, 1000, "S", true, true}, {wmKeyDown, prt, 1500, "", true, false}, {wmKeyUp, prt, 1600, "", true, false}, {wmKeyDown, prt, 1700, "", true, true},
		},
		"hai phím cùng lúc": {
			{wmKeyDown, s, 1000, "WS", true, true}, {wmKeyDown, prt, 1050, "S", true, true}, {wmKeyUp, s, 1100, "S", true, false}, {wmKeyUp, prt, 1150, "", true, false},
		},
	} {
		f := keyFilter{}
		for i, e := range evs {
			hold(e.held)
			swallow, fire := f.step(e.msg, e.vk, e.ms, func() bool { _, ok := wanted(keys, e.vk); return ok })
			if swallow != e.swallow || fire != e.fire {
				t.Errorf("%s, bước %d: nuốt=%v chụp=%v, muốn %v %v", name, i+1, swallow, fire, e.swallow, e.fire)
			}
		}
	}
	for held, want := range map[string]mode{"": shoot, "S": read, "CA": film} {
		hold(held)
		if m, ok := wanted(keys, prt); !ok || m != want {
			t.Errorf("PrtSc kèm %q ra việc %v, muốn %v", held, m, want)
		}
	}
}

func TestChord(t *testing.T) {
	seen := map[string]bool{}
	for vk, name := range keyNames {
		if seen[name] || strings.ContainsAny(name, "+ ") {
			t.Errorf("tên phím %q bị trùng hay có ký tự không tách ra được", name)
		}
		seen[name] = true
		for mods := range uint32(16) {
			c := chord{mods, vk}
			if got, ok := parseChord(c.String()); !ok || got != c {
				t.Errorf("%v đọc lại thành %v", c, got)
			}
		}
	}
	if got := (chord{modAlt | modCtrl | modShift | modWin, 'S'}).String(); got != "Win+Ctrl+Alt+Shift+S" {
		t.Errorf("thứ tự phím: %s", got)
	}
	if got := (chord{}).String(); got != "" {
		t.Errorf("không có phím mà lại ra %q", got)
	}
	for _, bad := range []string{"", "+", "Win+", "Win+Shift", "S+Win", "Hyper+S", "Win+Shift+SS", "Win Shift S"} {
		if c, ok := parseChord(bad); ok {
			t.Errorf("%q mà vẫn đọc ra %v", bad, c)
		}
	}
	// Nhận phím gì cũng được miễn là không làm hỏng việc gõ chữ, chép, dán; và Windows cho bắt.
	for _, ok := range []string{"Win+Shift+S", "PrtSc", "Shift+PrtSc", "F1", "Ctrl+F5", "Pause", "Alt+A", "Alt+Shift+2", "Ctrl+Shift+A", "Ctrl+Alt+X", "Win+Z", "Win+Shift+F23", "Ctrl+Alt+Num5"} {
		if c, known := parseChord(ok); !known || c.refuse() != "" {
			t.Errorf("%s phải dùng được: %q", ok, c.refuse())
		}
	}
	for _, bad := range []string{"A", "Shift+A", "Ctrl+C", "5", "Shift+5", "Space", "Ctrl+Space", "Delete", "Shift+Insert", "Left", "-", "Num5", "Win+L", "Ctrl+Alt+Delete", "Alt+F4"} {
		if c, known := parseChord(bad); !known || c.refuse() == "" {
			t.Errorf("%s không được nhận", bad)
		}
	}
}

// Phím mặc định: X phải là đọc chữ vì tay trái với tới; D thì không được đụng vào, PowerToys Mouse Jump dùng nó. T là phím đọc chữ sẵn
// có của Windows, nhận luôn chừng nào người dùng chưa đổi phím đọc chữ.
func TestShortcuts(t *testing.T) {
	ownHive(t)
	real := down
	defer func() { down = real }()
	std := map[string]string{"Win+Shift+S": "chụp", "Win+Shift+X": "đọc chữ", "Win+Shift+T": "đọc chữ", "Win+Shift+R": "quay", "Win+Shift+D": "", "PrtSc": ""}
	for _, c := range []struct {
		set  [3]string         // chụp, đọc chữ, quay
		want map[string]string // phím bấm: việc
	}{
		{[3]string{}, std},
		{[3]string{"rác", "Win+", "+"}, std},
		{[3]string{"S", "Ctrl+C", "Win+L"}, std}, // sửa tay trong registry thành thứ trang cài đặt không nhận
		{[3]string{"PrtSc"}, map[string]string{"PrtSc": "chụp", "Win+Shift+S": "", "Win+Shift+X": "đọc chữ", "Win+Shift+T": "đọc chữ"}},
		{[3]string{"", "Ctrl+Alt+Z"}, map[string]string{"Win+Shift+S": "chụp", "Ctrl+Alt+Z": "đọc chữ", "Win+Shift+X": "", "Win+Shift+T": ""}},
		{[3]string{"off", "off", "off"}, map[string]string{"Win+Shift+S": "", "Win+Shift+X": "", "Win+Shift+T": "", "Win+Shift+R": ""}},
		{[3]string{"Win+Shift+T"}, map[string]string{"Win+Shift+T": "chụp", "Win+Shift+X": "đọc chữ"}}, // phím tự chọn thắng phím cho kèm
	} {
		for m, v := range c.set {
			setValue("Snip", tasks[m].name, v)
		}
		for key, want := range c.want {
			k, _ := parseChord(key)
			down = func(vk int) bool {
				return k.mods&map[int]uint32{vkLWin: modWin, vkShift: modShift, vkControl: modCtrl, vkAlt: modAlt}[vk] != 0
			}
			got := ""
			if m, ok := wanted(shortcuts(), k.vk); ok {
				got = tasks[m].does.String()
			}
			if got != want {
				t.Errorf("đặt %q, bấm %s: ra %q, muốn %q", c.set, key, got, want)
			}
		}
	}
	setValue("Snip", "KeyShoot", "PrtSc")
	setValue("Snip", "KeyRead", "off")
	setValue("Snip", "KeyFilm", "")
	if got := tips(); got != "PrtSc chụp, Win+Shift+R quay" {
		t.Errorf("thông báo nhắc phím: %q", got)
	}
}

// Đổi phím trong trang cài đặt là có hiệu lực ngay: phím mới mở đúng việc, phím cũ trả lại cho Windows. Phím nào cũng đi được hai đường,
// hook và phím nóng của Windows, để lúc hook bị gỡ mà chưa kịp cài lại thì vẫn lên.
func TestNewKeys(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	given := map[uintptr]chord{}
	hotkey = func(_, id uintptr, c chord) bool { given[id] = c; return true }
	b := newBench(t)
	press := b.a.onKey()
	opened := func(what string, m mode) {
		t.Helper()
		waitFor(t, what, func() (ok bool) { b.ui(func() { ok = b.a.overlay.back != nil && b.a.overlay.mode == m }); return })
		b.ui(b.a.overlay.close)
	}
	tap := func(held string, vk uint32) bool {
		hold(held)
		swallow := press(wmKeyDown, vk, 1000)
		if up := press(wmKeyUp, vk, 1050); up != swallow {
			t.Errorf("nhấn nuốt %v mà nhả nuốt %v", swallow, up)
		}
		return swallow
	}
	registered := func(c chord) (id uintptr) {
		b.ui(func() {
			for i, k := range given {
				if k == c && i > 0xFF {
					id = i
				}
			}
		})
		return
	}
	const prt = 0x2C
	if !tap("WS", 'X') || tap("", prt) {
		t.Error("phím mặc định")
	}
	opened("phím mặc định", read)
	if registered(chord{modWin | modShift, 'X'}) == 0 {
		t.Error("chưa đăng ký phím nóng với Windows")
	}
	for _, vk := range []uint32{'S', 'T', 'R'} {
		if registered(chord{modWin | modShift, vk}) != 0 {
			t.Errorf("Win+Shift+%c là của explorer, giành mất thì lúc Snip tắt phím đó không mở gì nữa", vk)
		}
	}

	setValue("Snip", "KeyShoot", "PrtSc")
	user("SendMessageW", b.a.hwnd, wmChanged, 0, 0)
	if tap("WS", 'S') {
		t.Error("phím cũ phải trả lại cho Windows")
	}
	if !tap("", prt) {
		t.Error("phím mới chưa ăn")
	}
	opened("phím mới", shoot)
	user("PostMessageW", b.a.hwnd, wmHotkey, registered(chord{0, prt}), 0)
	opened("phím nóng của Windows, khi hook không thấy phím", shoot)
	setValue("Snip", "KeyRead", "off")
	user("SendMessageW", b.a.hwnd, wmChanged, 0, 0)
	if registered(chord{modWin | modShift, 'X'}) != 0 {
		t.Error("phím nóng cũ còn nằm lại")
	}

	// Trang cài đặt đang chờ bấm phím mới: phím phải tới tay nó chứ không mở lớp phủ.
	page := newWindow("Trang", "", 0, wsPopup, image.Rectangle{}, func(uintptr, uint32, uintptr, uintptr) (uintptr, bool) { return 0, false })
	front = func() uintptr { return page }
	if !tap("", prt) {
		t.Error("trang cài đặt chỉ mở đó, chưa chờ phím, thì phím vẫn phải ăn")
	}
	opened("phím khi trang cài đặt đang mở", shoot)
	hearing(page, true)
	if tap("", prt) {
		t.Error("đang chờ phím mới mà app chính vẫn giành")
	}
	hearing(page, false)
	if !tap("", prt) {
		t.Error("đổi phím xong thì phải nghe lại")
	}
	opened("phím sau khi đổi xong", shoot)
}

// Nhận phần chụp ảnh, đọc chữ và quay. Lời gọi từ app khác có chờ kết quả thì phải trả lại cho Snipping Tool.
func TestPurpose(t *testing.T) {
	const none = -1
	for uri, want := range map[string]mode{
		"ms-screenclip:///?source=HotKey":                                          shoot,
		"ms-screenclip://?source=HotKey":                                           shoot,
		"ms-screenclip:?source=QuickActions":                                       shoot,
		"ms-screenclip:":                                                           shoot,
		"MS-SCREENCLIP:///?source=HotKey":                                          shoot,
		"ms-screenclip:///?source=HotKey&type=recording":                           film,
		"ms-screenclip://?source=HotKey&type=textExtractor":                        read,
		"ms-screenclip://capture/image?rectangle&redirect-uri=app%3A%2F%2Fdone":    none,
		"ms-screenclip://capture/video?user-agent=x&redirect-uri=app%3A%2F%2Fdone": none,
		"ms-screenclip:///?source=%zz":                                             shoot, // link hỏng: mở lớp phủ vẫn hơn là im lặng
	} {
		got, ours := purpose(uri)
		if !ours {
			got = none
		}
		if got != want {
			t.Errorf("%s: %v, muốn %v", uri, got, want)
		}
	}
}

func TestSetup(t *testing.T) {
	hive = `Software\SnipTest`
	wipe := func() {
		windows.NewLazySystemDLL("advapi32.dll").NewProc("RegDeleteTreeW").Call(uintptr(registry.CURRENT_USER), uintptr(unsafe.Pointer(utf16(hive))))
	}
	wipe()
	t.Cleanup(wipe)
	get := func(key, name string) string {
		k, err := registry.OpenKey(registry.CURRENT_USER, hive+`\`+key, registry.QUERY_VALUE)
		if err != nil {
			return "không có khoá"
		}
		defer k.Close()
		v, _, err := k.GetStringValue(name)
		if err != nil {
			return "không có giá trị"
		}
		return v
	}
	const run, cmd = `Microsoft\Windows\CurrentVersion\Run`, `Classes\Snip.Screenclip\shell\open\command`
	refreshed := 0
	refreshShell = func() { refreshed++ }

	if first, err := setup(`C:\cũ\snip.exe`); err != nil || !first {
		t.Fatal("lần đầu:", first, err)
	}
	if got := get(run, "Snip"); got != `"C:\cũ\snip.exe"` {
		t.Errorf("chạy cùng Windows: %s", got)
	}
	if got := get(cmd, ""); got != `"C:\cũ\snip.exe" "%1"` {
		t.Errorf("lệnh mở link: %s", got)
	}
	if a, b := get(`Snip\Capabilities\URLAssociations`, "ms-screenclip"), get("RegisteredApplications", "Snip"); a != "Snip.Screenclip" || b != hive+`\Snip\Capabilities` {
		t.Errorf("khai báo app: %q %q", a, b)
	}
	if get(`Classes\Snip.Screenclip`, "URL Protocol") != "" {
		t.Error("thiếu URL Protocol thì Windows không coi đây là link")
	}

	// Mở lại mà không có gì đổi thì đừng bắt explorer nạp lại mọi liên kết và biểu tượng.
	if setup(`C:\cũ\snip.exe`); refreshed != 1 {
		t.Errorf("làm mới explorer %d lần, muốn 1", refreshed)
	}

	// Dời file exe rồi mở lại: đường dẫn phải theo.
	if first, _ := setup(`D:\mới\snip.exe`); first {
		t.Error("không còn là lần đầu nữa")
	}
	if a, b := get(run, "Snip"), get(cmd, ""); a != `"D:\mới\snip.exe"` || b != `"D:\mới\snip.exe" "%1"` {
		t.Errorf("sau khi dời: %s, %s", a, b)
	}

	if refreshed != 2 {
		t.Errorf("đường dẫn đổi mà explorer chưa được báo (%d lần)", refreshed)
	}

	// Người dùng đã tắt chạy cùng Windows thì lần sau không được tự bật lại.
	if err := setAutostart(false, ""); err != nil || autostart() {
		t.Error("tắt không được:", err)
	}
	if err := setAutostart(false, ""); err != nil {
		t.Error("tắt khi đã tắt:", err)
	}
	setup(`D:\mới\snip.exe`)
	if autostart() {
		t.Error("tự bật lại dù người dùng đã tắt")
	}
}
