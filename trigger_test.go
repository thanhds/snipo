package main

import (
	"maps"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func TestKeyFilter(t *testing.T) {
	const s, other = 'S', 'D'
	type ev struct {
		msg, vk, ms   uint32
		held          string // W Win, S Shift, C Ctrl, A Alt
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
	} {
		f := keyFilter{vk: s}
		for i, e := range evs {
			held := func(vk int) bool {
				return strings.Contains(e.held, map[int]string{vkLWin: "W", vkRWin: "?", vkShift: "S", vkControl: "C", vkAlt: "A"}[vk])
			}
			if swallow, fire := f.step(e.msg, e.vk, e.ms, held); swallow != e.swallow || fire != e.fire {
				t.Errorf("%s, bước %d: nuốt=%v chụp=%v, muốn %v %v", name, i+1, swallow, fire, e.swallow, e.fire)
			}
		}
	}
	right := func(vk int) bool { return vk == vkRWin || vk == vkShift }
	f := keyFilter{vk: s}
	if _, fire := f.step(wmKeyDown, s, 1, right); !fire {
		t.Error("phím Win bên phải cũng phải dùng được")
	}
	f = keyFilter{vk: 'T'}
	if swallow, fire := f.step(wmKeyDown, s, 1, right); swallow || fire {
		t.Error("bộ lọc của T không được đụng vào S")
	}
	if _, fire := f.step(wmKeyDown, 'T', 1, right); !fire {
		t.Error("Win+Shift+T")
	}
}

// X phải là đọc chữ vì tay trái với tới; D thì không được đụng vào, PowerToys Mouse Jump dùng nó.
func TestShortcuts(t *testing.T) {
	got := map[uint32]mode{}
	for _, s := range shortcuts {
		got[s.vk] = s.mode
	}
	if want := (map[uint32]mode{'S': shoot, 'X': read, 'T': read}); !maps.Equal(got, want) {
		t.Errorf("%v, muốn %v", got, want)
	}
}

// Chỉ nhận phần chụp ảnh và đọc chữ. Quay video và lời gọi từ app khác phải trả lại cho Snipping Tool, nếu không là làm hỏng
// Win+Shift+R.
func TestPurpose(t *testing.T) {
	const none = -1
	for uri, want := range map[string]mode{
		"ms-screenclip:///?source=HotKey":                                          shoot,
		"ms-screenclip://?source=HotKey":                                           shoot,
		"ms-screenclip:?source=QuickActions":                                       shoot,
		"ms-screenclip:":                                                           shoot,
		"MS-SCREENCLIP:///?source=HotKey":                                          shoot,
		"ms-screenclip:///?source=HotKey&type=recording":                           none,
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
