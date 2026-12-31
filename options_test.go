package main

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestFileName(t *testing.T) {
	at := time.Date(2026, 12, 31, 9, 4, 5, 0, time.Local)
	for _, c := range [][2]string{
		{defaultPattern, "Screenshot 2026-12-31 090405"}, // đúng như Snipping Tool và các bản Snip trước
		{"", "Screenshot 2026-12-31 090405"},
		{"   ", "Screenshot 2026-12-31 090405"},
		{"Ảnh {ngày}.{tháng}.{năm}", "Ảnh 31.12.2026"},
		{"{nam}{thang}{ngay}_{gio}{phut}{giay}", "20261231_090405"},
		{"{NĂM} {Giờ}", "2026 09"},
		{"{na\u0306m}-{gio\u031b\u0300}", "2026-09"}, // bộ gõ dựng sẵn hay tổ hợp đều nhận
		{"hoá đơn", "hoá đơn"},
		{"{khách} {năm}", "{khách} 2026"}, // ký hiệu lạ thì để nguyên, xem trước là thấy
		{"{năm", "{năm"},
		{"{{năm}}", "{2026}"},
		{`a/b\c:d*e?f"g<h>i|j`, "a-b-c-d-e-f-g-h-i-j"},
		{"{giờ}:{phút}", "09-04"},
		{`..\..\Windows\{năm}`, "-..-Windows-2026"},
		{"dòng\nmới\x00", "dòng-mới-"},
		{"  cách {năm} . . ", "cách 2026"},
		{"...", "Screenshot 2026-12-31 090405"},
		{"..", "Screenshot 2026-12-31 090405"},
	} {
		if got := fileName(c[0], at); got != c[1] {
			t.Errorf("mẫu %q ra %q, muốn %q", c[0], got, c[1])
		}
	}
	for _, long := range []string{strings.Repeat("dài ", 200), strings.Repeat("😀", 300)} {
		got := fileName(long, at)
		if n := len(utf16Of(got)); n > 200 || n < 150 {
			t.Errorf("tên quá dài phải cắt còn 150 tới 200 ký tự, đang %d", n)
		}
		if strings.ContainsRune(got, '\uFFFD') {
			t.Error("cắt đứt giữa một ký tự")
		}
	}
	// Tên nào ra cũng phải ghi được thành file thật, kể cả tên Windows dành riêng.
	dir := t.TempDir()
	for _, p := range []string{"NUL", "con", "COM1", "aux.{năm}", "a.", "%", "~", "."} {
		if _, err := savePNG(dir, fileName(p, at), []byte("x")); err != nil {
			t.Errorf("mẫu %q ra tên không ghi được: %v", p, err)
		}
	}
	if list, _ := readDir(dir); len(list) != 8 {
		t.Errorf("ghi 8 file mà trên đĩa có %d: %v", len(list), list)
	}
}

// Chưa chọn gì thì mọi thứ phải y như các bản trước; giá trị lạ trong registry coi như chưa chọn.
func TestOptions(t *testing.T) {
	ownHive(t)
	defer func(old func() (string, error)) { saveDir = old }(saveDir)
	saveDir = func() (string, error) { return `C:\Ảnh\Screenshots`, nil }
	for _, set := range []func(){func() {}, func() {
		for _, name := range []string{"Folder", "Name", "Save", "Thumbnail"} {
			setValue("Snip", name, "")
		}
	}, func() { setValue("Snip", "Save", "??"); setValue("Snip", "Thumbnail", "-3") }} {
		set()
		if dir, err := shelf(); err != nil || dir != `C:\Ảnh\Screenshots` || pattern() != defaultPattern || !autosave() || linger() != previewFor {
			t.Errorf("mặc định sai: %q %q %v %v", dir, pattern(), autosave(), linger())
		}
	}
	setValue("Snip", "Folder", `D:\Hình`)
	setValue("Snip", "Name", "Ảnh {giây}")
	setValue("Snip", "Save", "off")
	setValue("Snip", "Thumbnail", "10")
	if dir, _ := shelf(); dir != `D:\Hình` || pattern() != "Ảnh {giây}" || autosave() || linger() != 10*time.Second {
		t.Errorf("không đọc được lựa chọn: %q %q %v %v", dir, pattern(), autosave(), linger())
	}
	if setValue("Snip", "Thumbnail", "off"); linger() != 0 {
		t.Error("tắt ảnh thu nhỏ mà vẫn hiện")
	}
}

func utf16Of(s string) []uint16 { u := windows.StringToUTF16(s); return u[:len(u)-1] }

func readDir(dir string) (names []string, err error) {
	list, err := os.ReadDir(dir)
	for _, e := range list {
		names = append(names, e.Name())
	}
	return
}

// deliverBench là bệ thử có thêm chỗ hứng thông báo.
func deliverBench(t *testing.T) (b *bench, notes chan string) {
	b, notes = newBench(t), make(chan string, 9)
	b.ui(func() { b.a.notify = func(title, text, _ string) { notes <- title + " | " + text } })
	return
}

func (b *bench) shoot() { b.Helper(); b.drag(b.press(shoot), image.Pt(10, 10), image.Pt(209, 109)) }

func count(dir string) int { l, _ := filepath.Glob(filepath.Join(dir, "*.png")); return len(l) }

// Đổi mẫu tên và nơi lưu là ảnh kế tiếp theo ngay. Thư mục vừa bị xoá thì tạo lại.
func TestChosenFolderAndName(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b, _ := deliverBench(t)
	mine := filepath.Join(t.TempDir(), "ảnh của tôi")
	setValue("Snip", "Folder", mine)
	setValue("Snip", "Name", "Quầy {năm}")
	want := "Quầy " + time.Now().Format("2006")
	b.shoot()
	waitFor(t, "ảnh ở thư mục đã chọn", func() bool { return count(mine) == 1 && b.clips() == 1 })
	os.RemoveAll(mine)
	b.shoot()
	b.shoot()
	waitFor(t, "hai ảnh trùng tên", func() bool { return count(mine) == 2 && b.clips() == 3 })
	if l, _ := readDir(mine); l[0] != want+" (1).png" || l[1] != want+".png" {
		t.Errorf("tên file: %v", l)
	}
	if len(b.files()) != 0 {
		t.Error("đã chọn chỗ khác mà ảnh vẫn vào Screenshots")
	}
}

// Thư mục đã chọn không nhận được ảnh (rút ổ, Defender chặn): ảnh vào clipboard, file nằm tạm trong Screenshots, và báo rõ.
func TestUnusableFolder(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b, notes := deliverBench(t)
	block := filepath.Join(t.TempDir(), "là file")
	os.WriteFile(block, nil, 0o600)
	gone := filepath.Join(block, "ảnh")
	setValue("Snip", "Folder", gone)
	b.shoot()
	if note := next(t, notes); !strings.Contains(note, gone) || !strings.Contains(note, b.dir) {
		t.Errorf("thông báo phải nói cả thư mục hỏng lẫn chỗ ảnh đang nằm: %q", note)
	}
	if b.clips() != 1 || len(b.files()) != 1 {
		t.Errorf("mất ảnh: %d trong clipboard, %d file", b.clips(), len(b.files()))
	}
	saveDir = func() (string, error) { return "", errors.New("không có Screenshots") } // cả chỗ dự phòng cũng hỏng
	b.shoot()
	if note := next(t, notes); !strings.Contains(note, "clipboard") {
		t.Errorf("không còn file nào thì phải nói ảnh nằm trong clipboard: %q", note)
	}
	if b.clips() != 2 {
		t.Error("mất cả ảnh trong clipboard")
	}
}

// Thư mục mạng treo: ảnh sau vẫn vào clipboard ngay, và ảnh trước không chờ mãi mà nằm tạm trong Screenshots.
func TestStuckFolder(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b, notes := deliverBench(t)
	share := filepath.Join(t.TempDir(), "ổ mạng")
	release, asked := make(chan struct{}), make(chan string, 9)
	putFile = func(dir, name string, png []byte) (string, error) {
		if dir == share {
			asked <- name
			<-release
		}
		return savePNG(dir, name, png)
	}
	setValue("Snip", "Folder", share)
	patience = time.Minute
	b.shoot()
	next(t, asked)
	b.shoot() // ảnh trước còn kẹt ở ổ mạng
	waitFor(t, "ảnh sau vào clipboard", func() bool { return b.clips() == 2 })
	close(release)
	waitFor(t, "ổ mạng sống lại thì cả hai file tới nơi", func() bool { return count(share) == 2 })
	if len(b.files()) != 0 || len(notes) != 0 {
		t.Error("ổ mạng chỉ chậm mà đã báo hỏng")
	}

	release, patience = make(chan struct{}), 50*time.Millisecond
	b.shoot()
	if note := next(t, notes); !strings.Contains(note, share) || !strings.Contains(note, b.dir) {
		t.Errorf("thông báo: %q", note)
	}
	if len(b.files()) != 1 || b.clips() != 3 {
		t.Errorf("mất ảnh: %d file, %d trong clipboard", len(b.files()), b.clips())
	}
	close(release)
}

// Tắt tự lưu: chỉ vào clipboard. Trong cửa sổ vẽ thì Enter cũng chỉ chép, còn Ctrl+S lưu được cả khi chưa vẽ gì.
func TestAutosaveOff(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	b, notes := deliverBench(t)
	setValue("Snip", "Save", "off")
	e := b.edit(image.Rect(10, 10, 300, 200))
	waitFor(t, "ảnh trong clipboard", func() bool { return b.clips() == 1 })
	b.ui(func() { e.key('S', true, false) })
	waitFor(t, "Ctrl+S ra file dù chưa vẽ gì", func() bool { return len(b.files()) == 1 })
	b.ui(func() { e.key('S', true, false) })
	b.sweep(e, image.Pt(20, 20), image.Pt(80, 80))
	b.ui(func() { e.key(vkReturn, false, false) })
	waitFor(t, "Enter chép rồi đóng", func() bool { return b.clips() == 2 && !shown(classEditor) })
	time.Sleep(50 * time.Millisecond)
	if n := len(b.files()); n != 1 {
		t.Errorf("tắt tự lưu mà có %d file, muốn đúng 1 file do Ctrl+S", n)
	}

	// Clipboard hỏng thì không còn bản nào khác: phải lưu thành file dù đang tắt tự lưu.
	setClipboard = func(_, _ []byte) error { return errClipboard }
	b.shoot()
	if note := next(t, notes); !strings.Contains(note, "file") {
		t.Errorf("phải nói ảnh đã thành file: %q", note)
	}
	waitFor(t, "ảnh được cứu ra file", func() bool { return len(b.files()) == 2 })
}

// Tắt ảnh thu nhỏ thì chụp xong không hiện gì, nhưng chữ đọc được vẫn phải hiện để còn biết đọc có đúng không.
func TestThumbnailOff(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	previewFor = 500 * time.Millisecond
	b := newBench(t)
	setValue("Snip", "Thumbnail", "off")
	b.ui(func() {
		b.a.text = func(*image.Gray, float64) (string, error) { return "chữ đọc được", nil }
	})
	b.shoot()
	waitFor(t, "ảnh", func() bool { return b.clips() == 1 && len(b.files()) == 1 })
	b.ui(func() {
		if b.a.preview.back != nil {
			t.Error("đã tắt mà ảnh thu nhỏ vẫn hiện")
		}
	})
	b.drag(b.press(read), image.Pt(10, 10), image.Pt(209, 109))
	waitFor(t, "chữ đọc được hiện ra", func() (ok bool) { b.ui(func() { ok = b.a.preview.said == "chữ đọc được" }); return })
	waitFor(t, "rồi tự ẩn chứ không đứng lại mãi", func() (ok bool) { b.ui(func() { ok = b.a.preview.back == nil }); return })
}
