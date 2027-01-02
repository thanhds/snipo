package main

// Khai báo với Windows: chạy cùng Windows, và đứng tên nhận link ms-screenclip mà explorer mở khi bấm Win+Shift+S.

import (
	"errors"
	"net/url"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	scheme = "ms-screenclip"
	progID = "Snip.Screenclip"
	runKey = `Microsoft\Windows\CurrentVersion\Run`

	// Tên của Snipping Tool cho link này. Windows tính ra từ tên gói nên máy nào cũng giống nhau.
	msProgID = "AppXfeq5vwnakrw6cy02kzhq8ekhhsremh62"
)

var hive = "Software" // gốc trong HKEY_CURRENT_USER; test đổi sang chỗ riêng

func setValue(key, name, value string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, hive+`\`+key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, value)
}

func value(key, name string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, hive+`\`+key, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(name)
	return v
}

// refreshShell báo explorer nạp lại các liên kết và biểu tượng.
var refreshShell = func() { shell("SHChangeNotify", 0x8000000 /*ASSOCCHANGED*/, 0, 0, 0) }

func autostart() bool { return value(runKey, "Snip") != "" }

func setAutostart(on bool, exe string) error {
	if on {
		return setValue(runKey, "Snip", `"`+exe+`"`)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, hive+`\`+runKey, registry.SET_VALUE)
	if err != nil {
		return nil // chưa có khoá thì cũng chưa có mục
	}
	defer k.Close()
	if err := k.DeleteValue("Snip"); !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// setup chạy mỗi lần mở app. Lần đầu thì bật chạy cùng Windows; các lần sau chỉ sửa đường dẫn cho khớp chỗ file exe đang nằm,
// không bật lại thứ người dùng đã tắt.
func setup(exe string) (first bool, err error) {
	first = value("Snip", "Exe") == ""
	if first || autostart() {
		err = setAutostart(true, exe)
	}
	if now := linkHandler(); now != "" && now != progID {
		err = errors.Join(err, setValue("Snip", "Previous", now)) // để trả lại những link Snip không làm được
	}
	changed := false
	for _, v := range [...][3]string{
		{`Classes\` + progID, "", "Snip"},
		{`Classes\` + progID, "URL Protocol", ""},
		{`Classes\` + progID + `\DefaultIcon`, "", `"` + exe + `",0`},
		{`Classes\` + progID + `\shell\open\command`, "", `"` + exe + `" "%1"`},
		{`Snip\Capabilities`, "ApplicationName", "Snip"},
		{`Snip\Capabilities`, "ApplicationDescription", tr("Chụp màn hình", "Screen capture")},
		{`Snip\Capabilities`, "ApplicationIcon", `"` + exe + `",0`},
		{`Snip\Capabilities\URLAssociations`, scheme, progID},
		{`RegisteredApplications`, "Snip", hive + `\Snip\Capabilities`},
		{`Snip`, "Exe", exe},
	} {
		if v[2] != "" && value(v[0], v[1]) == v[2] {
			continue
		}
		changed = changed || v[2] != ""
		err = errors.Join(err, setValue(v[0], v[1], v[2]))
	}
	if changed {
		refreshShell()
	}
	return first, err
}

// linkHandler là tên app đang được chọn để mở link ms-screenclip.
func linkHandler() string {
	var b [200]uint16
	n := uint32(len(b))
	if call(shlwapi, "AssocQueryStringW", 0, 20 /*PROGID*/, uintptr(unsafe.Pointer(utf16(scheme))), 0, uintptr(unsafe.Pointer(&b)), uintptr(unsafe.Pointer(&n))) != 0 {
		return ""
	}
	return windows.UTF16ToString(b[:])
}

// purpose cho biết link này nhờ làm gì. ours là false với lời gọi từ app khác có chờ kết quả trả về (ms-screenclip://capture/...):
// thứ đó Snip không làm được.
func purpose(uri string) (m mode, ours bool) {
	u, err := url.Parse(uri)
	if err != nil {
		return shoot, true
	}
	q, _ := url.ParseQuery(u.RawQuery)
	if u.Host != "" || q.Has("redirect-uri") {
		return shoot, false
	}
	switch q.Get("type") {
	case "":
		return shoot, true
	case "textExtractor":
		return read, true
	case "recording":
		return film, true
	}
	return shoot, false
}

func isLink(arg string) bool { return strings.HasPrefix(strings.ToLower(arg), scheme+":") }

// forward chuyển link cho app nhận nó trước khi có Snip, thường là Snipping Tool.
func forward(uri string) {
	to := value("Snip", "Previous")
	if to == "" {
		to = msProgID
	}
	forwardTo(to, uri)
}

// forwardTo mở link bằng đúng app có tên class, không cần biết app nào đang là mặc định.
func forwardTo(class, uri string) {
	info := struct {
		size, mask            uint32
		hwnd                  uintptr
		verb, file, args, dir *uint16
		show                  int32
		inst, ids             uintptr
		class                 *uint16
		key                   uintptr
		hotkey                uint32
		icon, process         uintptr
	}{mask: 0x1 | 0x100 /*CLASSNAME | NOASYNC*/, file: utf16(uri), show: 1, class: utf16(class)}
	info.size = uint32(unsafe.Sizeof(info))
	windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	shell("ShellExecuteExW", uintptr(unsafe.Pointer(&info)))
}

var open = func(target string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	defer windows.CoUninitialize()
	shell("ShellExecuteW", 0, 0, uintptr(unsafe.Pointer(utf16(target))), 0, 0, 1)
}

// chooseDefault mở đúng trang của Snip trong Settings. Windows không cho app tự đặt mình làm mặc định.
func chooseDefault() { open("ms-settings:defaultapps?registeredAppUser=Snip") }
