package main

// Trang cài đặt. Chạy trong một tiến trình riêng (snip.exe --settings) vì hai lẽ: app chính tắt bộ gõ cho cả tiến trình để không khựng
// lúc đổi focus, mà ở đây thì phải gõ được chữ; và trang này có hỏng cũng không làm mất phím chụp. Đổi gì ghi ngay vào registry, app
// chính đọc lại lúc cần.

import (
	"errors"
	"image"
	"io/fs"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/com"
	"snip/internal/draw"
)

const (
	settingsFlag  = "--settings"
	classSettings = "SnipSettings"
	settingsStyle = 0x02CA0000 // CAPTION | SYSMENU | MINIMIZEBOX | CLIPCHILDREN: cỡ cố định, vẽ lại không đè lên ô gõ

	settingsWidth, settingsColumn = 600, 164 // bề rộng cửa sổ, và chỗ bắt đầu của cột bên phải
)

type kind int

const (
	option kind = iota // một trong vài lựa chọn của cùng một mục, id dạng "mục:giá trị"
	toggle             // bật hay tắt
	push               // nút bấm
	mark               // chèn ký hiệu vào mẫu tên file
	field              // khung của ô gõ mẫu tên; ô gõ là EDIT thật của Windows để bộ gõ nào cũng dùng được
	keybox             // ô phím tắt: bấm vào rồi bấm phím mới
)

type control struct {
	id, text string
	kind     kind
	box      image.Rectangle
	on       func() bool
	do       func()
}

type label struct {
	box  image.Rectangle
	text string
	tint uint32
	px   int
	how  uintptr // cờ cho canvas.line
	wrap bool
}

type settings struct {
	hwnd, edit  uintptr
	font, paper uintptr // phông chữ và nền của ô gõ
	back        *canvas
	dpi         float64 // tỉ lệ của màn hình
	scale       float64 // tỉ lệ đang vẽ, nhỏ hơn dpi khi màn hình thấp quá
	theme       *theme
	controls    []control
	labels      []label
	hot, held   string // nút đang trỏ, nút đang bấm giữ
	focus       string
	keys        bool    // đang đi bằng bàn phím, nên phải hiện viền quanh nút đang đứng
	trouble     string  // lời báo đang hiện
	spot        string  // nằm dưới dòng nào
	cure        string  // link tới chỗ sửa được chuyện đó
	calm        bool    // chỉ nhắc, không phải lỗi
	asking      string  // đang chờ phím mới cho việc nào, theo tên trong tasks
	ear, ears   uintptr // hook bàn phím, chỉ có trong lúc chờ; và hàm của nó
	filter      keyFilter
	pressed     chord // tổ hợp vừa nhấn, chưa nhả
	calls       chan func()
}

// openSettings mở trang cài đặt từ app chính.
func openSettings() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, settingsFlag)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// serveSettings là phần việc của tiến trình --settings. Trang đã mở sẵn thì chỉ đưa nó lên trước.
func serveSettings() {
	runtime.LockOSThread()
	user("SetProcessDpiAwarenessContext", ^uintptr(3))
	if _, err := windows.CreateMutex(nil, true, utf16(mutex+"Settings")); err != nil {
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			if h := user("FindWindowW", uintptr(unsafe.Pointer(utf16(classSettings))), 0); h != 0 {
				user("ShowWindow", h, 9 /*RESTORE*/)
				activate(h)
				return
			}
		}
	}
	newSettings().loop()
}

func newSettings() *settings {
	runtime.LockOSThread()
	mon := monitorAt(cursor())
	s := &settings{dpi: mon.scale, scale: mon.scale, theme: look(), calls: make(chan func(), 16)}
	s.ears = keyProc(s.hear)
	s.back, _ = newCanvas(1, 1)
	s.hwnd = newWindow(classSettings, tr("Cài đặt Snip", "Snip settings"), 0, settingsStyle, image.Rectangle{Min: mon.work.Min, Max: mon.work.Min.Add(image.Pt(1, 1))}, s.handle)
	s.edit = user("CreateWindowExW", 0, uintptr(unsafe.Pointer(utf16("EDIT"))), uintptr(unsafe.Pointer(utf16(pattern()))),
		0x50000080 /*CHILD | VISIBLE | AUTOHSCROLL*/, 0, 0, 1, 1, s.hwnd, 1, instance(), 0)
	user("SendMessageW", s.edit, 0xC5 /*LIMITTEXT*/, 200, 0)
	user("SendMessageW", s.edit, 0x1501 /*SETCUEBANNER*/, 1, uintptr(unsafe.Pointer(utf16(stock()))))
	s.dress()
	size := windowRect(s.hwnd).image().Size()
	at := mon.work.Min.Add(mon.work.Size().Sub(size).Div(2))
	user("SetWindowPos", s.hwnd, 0, uintptr(at.X), uintptr(at.Y), 0, 0, swpNoSize|swpNoZ|swpNoActivate)
	user("ShowWindow", s.hwnd, 1)
	activate(s.hwnd)
	return s
}

func (s *settings) loop() {
	var m struct {
		hwnd   uintptr
		msg    uint32
		wp, lp uintptr
		_      [5]uint32
	}
	for int32(user("GetMessageW", uintptr(unsafe.Pointer(&m)), 0, 0, 0)) > 0 {
		// Bắt phím ở đây vì lúc đang gõ thì phím đi thẳng tới ô gõ, cửa sổ không thấy.
		if m.msg == wmKeyDown && s.key(m.wp, int16(user("GetKeyState", vkShift)) < 0, m.hwnd == s.edit) {
			continue
		}
		user("TranslateMessage", uintptr(unsafe.Pointer(&m))) // không có dòng này thì ô gõ không nhận được chữ nào
		user("DispatchMessageW", uintptr(unsafe.Pointer(&m)))
	}
}

func (s *settings) run(f func()) {
	s.calls <- f
	user("PostMessageW", s.hwnd, wmRun, 0, 0)
}

func (s *settings) px(dip float64) int { return int(dip*s.scale + 0.5) }

// ---- lựa chọn ----

func (s *settings) set(name, v string) {
	text := "" // lời báo cũ hết thời
	if err := setValue("Snip", name, v); err != nil {
		text = tr("Chưa nhớ được lựa chọn này: ", "Couldn't save this setting: ") + err.Error()
	}
	s.say(name, text, "", false)
}

// say hiện lời báo dưới dòng row; calm là chỉ nhắc, không phải lỗi.
func (s *settings) say(row, text, cure string, calm bool) {
	s.spot, s.trouble, s.cure, s.calm = row, text, cure, calm
	s.refresh()
}

// tell báo app chính đọc lại giao diện và phím tắt.
func tell() {
	user("PostMessageW", user("FindWindowW", uintptr(unsafe.Pointer(utf16(classMain))), 0), wmChanged, 0, 0)
}

func (s *settings) wear(theme string) {
	s.set("Theme", theme)
	s.dress()
	tell()
}

// speak đổi ngôn ngữ của cả trang. Menu và thông báo của app chính tự đọc lựa chọn này mỗi lần hiện.
func (s *settings) speak(language string) {
	s.set("Language", language)
	user("SetWindowTextW", s.hwnd, uintptr(unsafe.Pointer(utf16(tr("Cài đặt Snip", "Snip settings")))))
	user("SendMessageW", s.edit, 0x1501 /*SETCUEBANNER*/, 1, uintptr(unsafe.Pointer(utf16(stock()))))
	if value("Snip", "Name") == "" { // mẫu tự đặt thì để nguyên, tên ký hiệu tiếng nào cũng dùng được
		user("SetWindowTextW", s.edit, uintptr(unsafe.Pointer(utf16(stock()))))
	}
}

// ---- phím tắt ----

// listen chờ người dùng bấm phím mới cho một việc. Phải nghe bằng hook, vì tổ hợp mà Windows hay app khác đang giữ không bao giờ tới cửa sổ.
func (s *settings) listen(name string) {
	s.hush()
	s.asking, s.filter = name, keyFilter{}
	s.ear = hookKeys(s.ears)
	hearing(s.hwnd, true)
	s.say(name, "", "", false)
}

// hush thôi chờ.
func (s *settings) hush() {
	if s.asking == "" {
		return
	}
	user("UnhookWindowsHookEx", s.ear)
	hearing(s.hwnd, false)
	s.asking = ""
	s.say("", "", "", false)
}

// hear nhận mọi phím bấm trong lúc chờ. Phím bổ trợ, Esc, Tab và phím nào không làm phím tắt được thì đi tiếp như thường. Nhả ra mới tính
// là xong: nhận ngay lúc nhấn thì app chính thấy phím đó lặp lại và chụp luôn.
func (s *settings) hear(msg, vk, ms uint32) bool {
	swallow, fire := s.filter.step(msg, vk, ms, func() bool { return keyNames[vk] != "" })
	if fire {
		s.pressed = chord{held(), vk}
		go maskWin()
	} else if swallow && (msg == wmKeyUp || msg == wmSysKeyUp) {
		name, c := s.asking, s.pressed
		s.run(func() { // hook phải trả lời ngay, nên việc để sau
			if name == s.asking && name != "" {
				s.assign(name, c)
			}
		})
	}
	return swallow
}

// assign đặt phím cho một việc; chord rỗng là tắt. Không nhận được thì nói vì sao, và nếu đang chờ thì vẫn chờ.
func (s *settings) assign(name string, c chord) {
	v, why := c.String(), ""
	for m, k := range tasks {
		if k.name == name && c == k.std {
			v = "" // đừng ghim phím mặc định
		}
		if k.name != name && c.vk != 0 && c == mode(m).key() {
			why = v + tr(" đang là phím ", " is already used to ") + k.does.String() + "."
		}
	}
	free := true
	if c.vk == 0 {
		v = "off"
	} else if r := c.refuse(); r != "" {
		why = r
	} else if v != "" && !slices.ContainsFunc(shortcuts(), func(k shortcut) bool { return k.chord == c }) {
		free = hotkey(s.hwnd, 1, c) // hỏi trước khi báo app chính, kẻo chính nó giữ mất
		hotkey(s.hwnd, 1, chord{})
	}
	if why != "" {
		s.say(name, why, "", false)
		return
	}
	s.hush()
	s.focus = name
	s.set(name, v)
	tell()
	if !free {
		s.say(name, tr("Windows hoặc app khác đang dùng phím này. Từ giờ Snip nhận thay.", "Windows or another app uses this shortcut. Snip takes it over from now on."), "", true)
	}
}

// ---- tên file và nơi lưu ----

// typed là mẫu tên đang nằm trong ô gõ.
func (s *settings) typed() string {
	var b [256]uint16
	user("GetWindowTextW", s.edit, uintptr(unsafe.Pointer(&b)), uintptr(len(b)))
	return windows.UTF16ToString(b[:])
}

// sample là tên file sẽ ra nếu chụp ngay lúc này.
func (s *settings) sample() string { return fileName(s.typed(), time.Now()) + ".png" }

func (s *settings) insert(m string) {
	user("SetFocus", s.edit)
	user("SendMessageW", s.edit, 0xC2 /*REPLACESEL*/, 1, uintptr(unsafe.Pointer(utf16("{"+m+"}"))))
}

// move hỏi thư mục mới, thử ghi vào đó rồi mới nhận. Thử ở goroutine riêng vì ổ mạng có thể im rất lâu.
func (s *settings) move() {
	from, _ := shelf()
	dir := pickFolder(s.hwnd, from)
	if dir == "" {
		return
	}
	go func() {
		err := within(func() error { return tryFolder(dir) })
		s.run(func() {
			if err != nil {
				_, text, link := saveTrouble("", err)
				if e := (*fs.PathError)(nil); link == "" && errors.As(err, &e) {
					text = e.Err.Error()
				}
				if link != "" {
					text = tr("Defender chặn. Cho phép snip.exe rồi chọn lại.", "Blocked by Defender. Allow snip.exe, then choose again.")
				}
				s.say("Folder", tr("Chưa dùng được ", "Can't use ")+dir+": "+text, link, false)
				return
			}
			if home, _ := saveDir(); strings.EqualFold(home, dir) {
				dir = "" // đúng chỗ mặc định thì đừng ghim, để còn đi theo khi Windows dời thư mục đó
			}
			s.set("Folder", dir)
		})
	}()
}

// tryFolder ghi thử một file rồi xoá.
func tryFolder(dir string) error {
	f, err := os.CreateTemp(dir, "snip-*.tmp")
	if err != nil {
		return err
	}
	f.Close()
	return os.Remove(f.Name())
}

// ---- bố cục ----

// arrange xếp mọi thứ từ trên xuống theo lựa chọn hiện tại, trả chiều cao cần có.
func (s *settings) arrange() int {
	px, t := s.px, s.theme
	left, right, y := px(settingsColumn), px(settingsWidth-24), px(20)
	s.controls, s.labels = nil, nil
	wide := func(text string) int { return s.back.line(image.Rect(0, 0, 9999, 99), text, px(14), 0, measureLine).X }
	row := func(name string) {
		s.labels = append(s.labels, label{box: image.Rect(px(24), y, left-px(8), y+px(32)), text: name, tint: t.text, px: px(14)})
	}
	options := func(name string, now func() string, pick func(string), list ...[2]string) {
		x := left
		for _, o := range list {
			w := wide(o[1]) + px(24)
			s.controls = append(s.controls, control{id: name + ":" + o[0], text: o[1], kind: option, box: image.Rect(x, y, x+w, y+px(32)),
				on: func() bool { return now() == o[0] }, do: func() { pick(o[0]) }})
			x += w + px(4)
		}
	}
	flip := func(id string, on func() bool, do func()) {
		s.controls = append(s.controls, control{id: id, kind: toggle, box: image.Rect(left, y+px(6), left+px(38), y+px(26)), on: on, do: do})
	}
	// buttons xếp các nút dồn về mép phải, trả mép trái của chúng.
	buttons := func(list ...control) int {
		x := right
		for i := len(list) - 1; i >= 0; i-- {
			list[i].kind, list[i].on = push, func() bool { return false }
			list[i].box = image.Rect(x-wide(list[i].text)-px(26), y, x, y+px(32))
			x = list[i].box.Min.X - px(6)
		}
		s.controls = append(s.controls, list...)
		return x
	}

	// next xuống dòng dưới. Dòng vừa xong có lời báo thì lời đó nằm ngay bên dưới.
	next := func(name string, gap float64) {
		y += px(32)
		if s.trouble != "" && s.spot == name {
			tint := t.warn
			if s.calm {
				tint = t.dim
			}
			box := image.Rect(left, y+px(6), right, y+px(6))
			box.Max.Y += s.back.write(box, s.trouble, px(13), 0, true).Y
			s.labels = append(s.labels, label{box: box, text: s.trouble, tint: tint, px: px(13), wrap: true})
			if y = box.Max.Y; s.cure != "" {
				y += px(8)
				buttons(control{id: "cure", text: tr("Mở Defender", "Open Defender"), do: func() { go open(s.cure) }})
				y += px(32)
			}
		}
		y += px(gap)
	}

	row(tr("Giao diện", "Theme"))
	options("theme", choice, s.wear, [2]string{"", tr("Theo Windows", "Match Windows")}, [2]string{"light", tr("Sáng", "Light")}, [2]string{"dark", tr("Tối", "Dark")})
	next("Theme", 14)

	row(tr("Ngôn ngữ", "Language"))
	options("language", language, s.speak, [2]string{"vi", "Tiếng Việt"}, [2]string{"en", "English"}) // ai lỡ chọn nhầm vẫn nhận ra tiếng của mình
	next("Language", 28)

	for m, k := range tasks {
		does := k.does.String()
		row(tr("Phím "+does, strings.ToUpper(does[:1])+does[1:]+" shortcut"))
		now, box := mode(m).key(), image.Rect(left, y, left+px(220), y+px(32))
		s.controls = append(s.controls, control{id: k.name, kind: keybox, box: box, on: func() bool { return false }, do: func() { s.listen(k.name) }})
		text, tint := now.String(), t.text
		if now.vk == 0 {
			text, tint = tr("Tắt", "Off"), t.dim
		}
		if s.asking == k.name {
			text, tint = tr("Bấm phím mới…", "Press new keys…"), t.dim
			buttons(control{id: k.name + ":off", text: tr("Tắt", "Off"), do: func() { s.assign(k.name, chord{}) }})
		} else if now != k.std {
			buttons(control{id: k.name + ":default", text: tr("Mặc định", "Default"), do: func() { s.assign(k.name, k.std) }})
		}
		s.labels = append(s.labels, label{box: image.Rect(box.Min.X+px(10), y, box.Max.X-px(6), box.Max.Y), text: text, tint: tint, px: px(14)})
		next(k.name, 8)
	}
	y += px(20)

	row(tr("Tự lưu ảnh", "Save images"))
	flip("save", autosave, func() {
		if autosave() {
			s.set("Save", "off")
		} else {
			s.set("Save", "")
		}
	})
	next("Save", 14)

	row(tr("Nơi lưu", "Save to"))
	list := []control{{id: "folder", text: tr("Chọn…", "Choose…"), do: s.move}}
	if value("Snip", "Folder") != "" {
		list = append(list, control{id: "folder:default", text: tr("Mặc định", "Default"), do: func() { s.set("Folder", "") }})
	}
	dir, _ := shelf()
	s.labels = append(s.labels, label{box: image.Rect(left, y, buttons(list...)-px(6), y+px(32)), text: dir, tint: t.dim, px: px(14), how: linePath})
	next("Folder", 14)

	row(tr("Tên file", "File name"))
	s.controls = append(s.controls, control{id: "name", kind: field, box: image.Rect(left, y, right, y+px(32)), on: func() bool { return false }, do: func() {}})
	next("Name", 8)
	x := left
	for _, m := range marks {
		name := tr(m.vi, m.en)
		w := wide(name) + px(18)
		s.controls = append(s.controls, control{id: "mark:" + m.vi, text: name, kind: mark, box: image.Rect(x, y, x+w, y+px(26)),
			on: func() bool { return false }, do: func() { s.insert(name) }})
		x += w + px(6)
	}
	y += px(26 + 8)
	s.labels = append(s.labels, label{box: image.Rect(left, y, right, y+px(18)), text: s.sample(), tint: t.dim, px: px(13)})
	y += px(18 + 28)

	row(tr("Ảnh thu nhỏ", "Thumbnail"))
	options("thumb", func() string {
		switch linger() {
		case 0:
			return "off"
		case 10 * time.Second:
			return "10"
		}
		return ""
	}, func(v string) { s.set("Thumbnail", v) }, [2]string{"", tr("4 giây", "4 seconds")}, [2]string{"10", tr("10 giây", "10 seconds")}, [2]string{"off", tr("Không hiện", "Hide")})
	next("Thumbnail", 14)

	row(tr("Chạy cùng Windows", "Start with Windows"))
	flip("startup", autostart, func() {
		text := ""
		exe, _ := os.Executable()
		if err := setAutostart(!autostart(), exe); err != nil {
			text = tr("Chưa đổi được: ", "Couldn't change this: ") + err.Error()
		}
		s.say("startup", text, "", false)
	})
	next("startup", 14)

	row(tr("App chụp mặc định", "Default app"))
	now := tr("Chưa phải Snip", "Not Snip")
	if linkHandler() == progID {
		now = "Snip"
	}
	end := buttons(control{id: "standard", text: tr("Đổi…", "Change…"), do: func() { go chooseDefault() }})
	s.labels = append(s.labels, label{box: image.Rect(left, y, end-px(6), y+px(32)), text: now, tint: t.dim, px: px(14)})
	return y + px(32+22)
}

// refresh xếp lại theo lựa chọn hiện tại; cửa sổ cao thấp theo nội dung.
func (s *settings) refresh() {
	if s.edit == 0 {
		return
	}
	size := image.Pt(s.px(settingsWidth), s.arrange())
	if size != s.back.Bounds().Size() {
		if back, err := newCanvas(size.X, size.Y); err == nil {
			s.back.close()
			s.back = back
		}
		r := rect{0, 0, int32(size.X), int32(size.Y)}
		user("AdjustWindowRectExForDpi", uintptr(unsafe.Pointer(&r)), settingsStyle, 0, 0, uintptr(s.dpi*96))
		user("SetWindowPos", s.hwnd, 0, 0, 0, uintptr(r.r-r.l), uintptr(r.b-r.t), swpNoMove|swpNoZ|swpNoActivate)
	}
	box, tall := s.controls[s.find("name")].box, s.back.line(image.Rect(0, 0, 999, 99), "Ấg", s.px(14), 0, measureLine).Y
	user("SetWindowPos", s.edit, 0, uintptr(box.Min.X+s.px(10)), uintptr(box.Min.Y+(box.Dy()-tall)/2), uintptr(box.Dx()-s.px(20)), uintptr(tall), swpNoZ|swpNoActivate)
	invalidate(s.hwnd, s.back.Bounds())
}

// dress mặc lại giao diện: màu, thanh tiêu đề, và phông chữ của ô gõ theo tỉ lệ màn hình. Trang này không cuộn được, nên màn hình thấp quá
// thì thu nhỏ cả trang cho vừa.
func (s *settings) dress() {
	s.theme = look()
	var bar rect // phần Windows vẽ quanh trang
	user("AdjustWindowRectExForDpi", uintptr(unsafe.Pointer(&bar)), settingsStyle, 0, 0, uintptr(s.dpi*96))
	room := monitorAt(windowRect(s.hwnd).image().Min).work.Dy() - int(bar.b-bar.t)
	for s.scale = s.dpi; s.arrange()+s.px(40) > room && s.scale > 0.75; s.scale *= 0.97 { // 40 là chỗ cho một lời báo hiện ra sau; nhỏ hơn 0,75 thì khó đọc
	}
	menuMode()
	s.theme.frame(s.hwnd)
	font, paper := s.font, s.paper
	s.font = gdi("CreateFontW", uintptr(-s.px(14)), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5 /*CLEARTYPE*/, 0, uintptr(unsafe.Pointer(utf16("Segoe UI"))))
	s.paper = gdi("CreateSolidBrush", uintptr(colorRef(s.theme.ground)))
	user("SendMessageW", s.edit, 0x30 /*SETFONT*/, s.font, 1)
	call(uxtheme, "SetWindowTheme", s.edit, uintptr(unsafe.Pointer(utf16(s.theme.controls()))), 0)
	gdi("DeleteObject", font)
	gdi("DeleteObject", paper)
	s.refresh()
}

func (s *settings) compose() {
	b, t := &s.back.Image, s.theme
	all := b.Bounds()
	b.Fill(all, 0, t.bar, 1, all)
	for _, c := range s.controls {
		round, tint := 7*s.scale, t.icon
		switch c.kind {
		case field, keybox:
			b.Fill(c.box, round, t.ground, 1, all)
			frame(b, c.box, round, s.scale, t.edge)
		case option:
			if c.on() {
				tint = t.accent
				b.Fill(c.box, round, t.accent, 0.12, all)
			}
		case toggle:
			round = float64(c.box.Dy()) / 2
			mid := draw.Pt{X: float64(c.box.Min.X) + round, Y: float64(c.box.Min.Y) + round}
			if c.on() {
				b.Fill(c.box, round, t.accent, 1, all)
				mid.X = float64(c.box.Max.X) - round
				tint = t.bar
			} else {
				frame(b, c.box, round, 1.5*s.scale, t.dim)
				tint = t.dim
			}
			b.Stroke([]draw.Pt{mid}, round*1.2, tint, 1, all)
		case push, mark:
			b.Fill(c.box, round, t.ground, 1, all)
		}
		if c.id == s.hot && c.kind != field {
			b.Fill(c.box, round, t.veil, 0.08, all)
		}
		if c.id == s.asking || c.id == s.focus && (s.keys || c.kind == field && user("GetFocus") == s.edit) {
			frame(b, c.box.Inset(-s.px(3)), round+3*s.scale, 2*s.scale, t.accent)
		}
		if c.text != "" {
			s.back.line(c.box, c.text, s.px(14), tint, lineCenter)
		}
	}
	for _, l := range s.labels {
		if l.wrap {
			s.back.write(l.box, l.text, l.px, l.tint, false)
		} else {
			s.back.line(l.box, l.text, l.px, l.tint, l.how)
		}
	}
}

// ---- chuột và phím ----

func (s *settings) find(id string) int {
	return slices.IndexFunc(s.controls, func(c control) bool { return c.id == id })
}

func (s *settings) hit(p image.Point) string {
	for _, c := range s.controls {
		if p.In(c.box) {
			return c.id
		}
	}
	return ""
}

func (s *settings) press(id string) {
	if id != s.asking+":off" { // bấm chỗ khác là thôi đổi phím
		s.hush()
	}
	if i := s.find(id); i >= 0 {
		s.focus = id
		s.controls[i].do()
		invalidate(s.hwnd, s.back.Bounds())
	}
}

// key xử lý một phím; typing là đang gõ trong ô mẫu tên. Trả false thì phím đi tiếp như thường.
func (s *settings) key(vk uintptr, shift, typing bool) bool {
	i := s.find(s.focus)
	switch {
	case vk == vkTab:
		s.hush()
		s.step(shift)
	case s.asking != "":
		if vk == vkEscape {
			s.hush()
		} else if vk == vkBack {
			s.assign(s.asking, chord{})
		}
	case vk == vkEscape:
		user("PostMessageW", s.hwnd, wmClose, 0, 0)
	case typing:
		return vk == vkReturn // nuốt đi, nếu không ô gõ kêu bíp
	case i < 0:
		return false
	case vk == vkReturn || vk == vkSpace:
		s.keys = true
		s.press(s.focus)
	case s.controls[i].kind == option && vk >= vkLeft && vk <= vkDown:
		if vk == vkLeft || vk == vkUp {
			i--
		} else {
			i++
		}
		s.keys = true
		if name, _, _ := strings.Cut(s.focus, ":"); i >= 0 && i < len(s.controls) && strings.HasPrefix(s.controls[i].id, name+":") {
			s.press(s.controls[i].id)
		}
	default:
		return false
	}
	return true
}

// step đưa focus sang chỗ kế tiếp, hết thì quay vòng. Các lựa chọn của cùng một mục chỉ tính là một chỗ: cái đang được chọn.
func (s *settings) step(back bool) {
	var stops []string
	for _, c := range s.controls {
		if c.kind != option || c.on() {
			stops = append(stops, c.id)
		}
	}
	i := slices.Index(stops, s.focus)
	if back {
		i = max(i, 0) - 1 + len(stops)
	} else {
		i++
	}
	s.focus, s.keys = stops[i%len(stops)], true
	if s.focus == "name" {
		user("SetFocus", s.edit)
		user("SendMessageW", s.edit, 0xB1 /*SETSEL*/, 0, ^uintptr(0))
	} else {
		user("SetFocus", s.hwnd)
	}
	invalidate(s.hwnd, s.back.Bounds())
}

func (s *settings) handle(hwnd uintptr, msg uint32, wp, lp uintptr) (uintptr, bool) {
	if s.edit == 0 { // đang dựng dở
		return 0, false
	}
	at := pointOf(lp)
	switch msg {
	case wmRun:
		select {
		case f := <-s.calls:
			f()
		default:
		}
	case wmPaint:
		painting(hwnd, func(dc uintptr, r image.Rectangle) {
			s.compose()
			s.back.blit(dc, r)
		})
	case wmErase:
		return 1, true
	case 0x133: // WM_CTLCOLOREDIT
		gdi("SetTextColor", wp, uintptr(colorRef(s.theme.text)))
		gdi("SetBkColor", wp, uintptr(colorRef(s.theme.ground)))
		return s.paper, true
	case wmCommand:
		switch wp >> 16 {
		case 0x300: // EN_CHANGE
			p := s.typed()
			if strings.TrimSpace(p) == "" || p == defaultPattern || p == defaultPatternEN {
				p = ""
			}
			s.set("Name", p)
		case 0x100: // EN_SETFOCUS
			s.hush()
			s.focus = "name"
			fallthrough
		case 0x200: // EN_KILLFOCUS
			invalidate(hwnd, s.back.Bounds())
		}
	case 0x07: // WM_SETFOCUS: quay lại từ cửa sổ khác thì đứng đúng chỗ cũ
		if s.focus == "name" && wp != s.edit {
			user("SetFocus", s.edit)
		}
	case 0x06: // WM_ACTIVATE: có thể vừa đổi app mặc định trong Settings của Windows
		if uint16(wp) == 0 { // sang cửa sổ khác
			s.hush()
		}
		s.refresh()
		return 0, false
	case wmSetting:
		s.dress()
	case wmDPIChanged:
		s.dpi = float64(uint16(wp)) / 96
		r := (*rect)(ptr(lp)).image()
		user("SetWindowPos", hwnd, 0, uintptr(r.Min.X), uintptr(r.Min.Y), 0, 0, swpNoSize|swpNoZ|swpNoActivate)
		s.dress()
	case wmSetCursor:
		if wp != hwnd || uint16(lp) != 1 { // ô gõ và viền cửa sổ tự lo con trỏ của mình
			return 0, false
		}
		setCursor(arrowCursor)
		return 1, true
	case wmMouseMove:
		if s.hot == "" {
			trackLeave(hwnd)
		}
		if h := s.hit(at); h != s.hot {
			s.hot = h
			invalidate(hwnd, s.back.Bounds())
		}
	case wmMouseLeave:
		s.hot = ""
		invalidate(hwnd, s.back.Bounds())
	case wmLDown:
		s.held, s.keys = s.hit(at), false
		if s.held == "name" {
			user("SetFocus", s.edit)
		} else {
			s.focus = ""
			user("SetFocus", hwnd)
		}
		invalidate(hwnd, s.back.Bounds())
	case wmLUp:
		held := s.held
		if s.held = ""; held == s.hit(at) { // kể cả bấm vào chỗ trống
			s.press(held)
		}
	case wmClose:
		user("DestroyWindow", hwnd)
	case wmDestroy:
		user("PostQuitMessage", 0)
		return 0, false
	default:
		return 0, false
	}
	return 0, true
}

// ---- hộp chọn thư mục ----

// pickFolder mở hộp chọn thư mục của Windows, bắt đầu từ from. Trả rỗng khi người dùng bấm Huỷ.
var pickFolder = func(owner uintptr, from string) string {
	windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	defer windows.CoUninitialize()
	var dialog, item, path uintptr
	if call(ole32, "CoCreateInstance", uintptr(unsafe.Pointer(com.ID("{DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7}"))), 0, 1,
		uintptr(unsafe.Pointer(com.ID("{D57C7288-D4AD-4768-BE02-9D969532D960}"))), uintptr(unsafe.Pointer(&dialog))) != 0 {
		return ""
	}
	defer com.Free(dialog)
	var flags uint32
	com.Call(dialog, 10 /*GetOptions*/, uintptr(unsafe.Pointer(&flags)))
	com.Call(dialog, 9 /*SetOptions*/, uintptr(flags|0x20|0x40 /*PICKFOLDERS | FORCEFILESYSTEM*/))
	if shell("SHCreateItemFromParsingName", uintptr(unsafe.Pointer(utf16(from))), 0, uintptr(unsafe.Pointer(com.ID("{43826D1E-E718-42EE-BC55-A1E261C37BFE}"))),
		uintptr(unsafe.Pointer(&item))) == 0 {
		com.Call(dialog, 12 /*SetFolder*/, item)
		com.Free(item)
	}
	if com.Call(dialog, 3 /*Show*/, owner) != nil || com.Call(dialog, 20 /*GetResult*/, uintptr(unsafe.Pointer(&item))) != nil {
		return ""
	}
	defer com.Free(item)
	if com.Call(item, 5 /*GetDisplayName*/, 0x80058000 /*FILESYSPATH*/, uintptr(unsafe.Pointer(&path))) != nil {
		return ""
	}
	defer windows.CoTaskMemFree(ptr(path))
	return windows.UTF16PtrToString((*uint16)(ptr(path)))
}
