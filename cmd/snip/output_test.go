package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/draw"
)

// sample: ảnh nhỏ mà điểm nào cũng khác điểm nào, độ đục cố tình để 0 như BitBlt trả về.
func sample(w, h int) *draw.Image {
	m := draw.New(w, h)
	for i := range m.Pix {
		m.Pix[i] = uint32(i*2654435761) & 0xFFFFFF
	}
	return m
}

func TestDIB(t *testing.T) {
	m := sample(5, 3)
	b := dib(m)
	if len(b) != 40+5*3*4 {
		t.Fatalf("dài %d byte", len(b))
	}
	le := binary.LittleEndian
	if le.Uint32(b) != 40 || le.Uint32(b[4:]) != 5 || int32(le.Uint32(b[8:])) != 3 || le.Uint16(b[12:]) != 1 || le.Uint16(b[14:]) != 32 || le.Uint32(b[16:]) != 0 {
		t.Errorf("tiêu đề sai: % x", b[:40]) // cao phải dương: DIB từ trên xuống làm vài app dán ra ảnh lộn ngược
	}
	for y := range 3 {
		for x := range 5 {
			got := le.Uint32(b[40+((2-y)*5+x)*4:])
			if want := m.Pix[y*5+x] | 0xFF000000; got != want {
				t.Fatalf("(%d, %d) = %08x, muốn %08x", x, y, got, want)
			}
		}
	}
}

func TestPNG(t *testing.T) {
	m := sample(31, 17)
	got, err := png.Decode(bytes.NewReader(encodePNG(m)))
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds().Dx() != 31 || got.Bounds().Dy() != 17 {
		t.Fatalf("cỡ %v", got.Bounds())
	}
	for y := range 17 {
		for x := range 31 {
			r, g, b, a := got.At(x, y).RGBA()
			p := m.Pix[y*31+x]
			if r>>8 != p>>16&255 || g>>8 != p>>8&255 || b>>8 != p&255 || a>>8 != 255 {
				t.Fatalf("(%d, %d): %x %x %x %x, gốc %06x", x, y, r>>8, g>>8, b>>8, a>>8, p)
			}
		}
	}
}

// Hai ảnh trong cùng một giây phải ra hai file; file có sẵn không bao giờ bị ghi đè.
func TestSaveNeverOverwrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "chưa có", "Screenshots") // thư mục bị xoá mất thì tự tạo lại
	var paths []string
	for i := range 3 {
		p, err := savePNG(dir, "Screenshot 2026-12-30 143228", []byte{byte(i)})
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	for i, name := range []string{"Screenshot 2026-12-30 143228.png", "Screenshot 2026-12-30 143228 (1).png", "Screenshot 2026-12-30 143228 (2).png"} {
		if filepath.Base(paths[i]) != name {
			t.Errorf("lần %d: %q, muốn %q", i, filepath.Base(paths[i]), name)
		}
		if b, _ := os.ReadFile(paths[i]); len(b) != 1 || b[0] != byte(i) {
			t.Errorf("lần %d: nội dung % x", i, b)
		}
	}
	if _, err := savePNG(filepath.Join(paths[0], "không thể"), "x", nil); err == nil {
		t.Error("ghi vào chỗ không được mà không báo lỗi")
	}
}

// Thiếu icon thì ô ở khay hệ thống trống trơn: không thấy app, không mở được menu, không thoát được.
func TestIconIsEmbedded(t *testing.T) {
	for _, n := range []int{16, 20, 24, 32} {
		if appIcon(n) == 0 {
			t.Errorf("không có icon cỡ %d", n)
		}
	}
}

// Controlled folder access của Defender chặn app lạ ghi vào thư mục ảnh, và Windows chỉ trả về "Access is denied". Phải nói rõ
// ai chặn và đưa tới đúng chỗ cho phép; lỗi khác thì giữ nguyên lời của Windows.
func TestSaveTrouble(t *testing.T) {
	dir := t.TempDir()
	acl := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("icacls", append([]string{dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("icacls: %v %s", err, out)
		}
	}
	acl("/deny", "*S-1-1-0:(WD)")
	t.Cleanup(func() { acl("/remove:d", "*S-1-1-0") })
	_, denied := savePNG(dir, "x", []byte{1})
	if denied == nil {
		t.Fatal("thư mục cấm ghi mà vẫn ghi được")
	}
	_, other := savePNG(filepath.Join(dir, "a\x00b"), "x", nil)
	for name, c := range map[string]struct {
		err     error
		guard   bool
		blocked bool
	}{"Defender chặn": {denied, true, true}, "thư mục cấm ghi, Defender không bật": {denied, false, false}, "lỗi khác khi Defender bật": {other, true, false}} {
		folderGuard = func() bool { return c.guard }
		title, text, link := saveTrouble("ảnh", c.err)
		if blocked := link != ""; blocked != c.blocked {
			t.Errorf("%s: %q %q %q", name, title, text, link)
		}
		if c.blocked && (!strings.Contains(title, "Defender") || !strings.Contains(text, "snip.exe") || link != "windowsdefender://allowappthroughfolder/") {
			t.Errorf("%s: %q %q %q", name, title, text, link)
		}
		if !c.blocked && text != c.err.Error() {
			t.Errorf("%s: lời của Windows bị mất: %q", name, text)
		}
	}
}

// Nội dung CF_HDROP phải được chính Windows đọc ra đúng đường dẫn, kể cả tên tiếng Việt.
func TestDropped(t *testing.T) {
	const path = "D:\\Ảnh động\\bản quay (1).gif"
	b := dropped(path)
	h := kernel("GlobalAlloc", 0 /*FIXED*/, uintptr(len(b)))
	defer kernel("GlobalFree", h)
	copy(unsafe.Slice((*byte)(ptr(h)), len(b)), b)
	if n := shell("DragQueryFileW", h, 0xFFFFFFFF, 0, 0); n != 1 {
		t.Fatalf("có %d file", n)
	}
	var got [260]uint16
	shell("DragQueryFileW", h, 0, uintptr(unsafe.Pointer(&got)), uintptr(len(got)))
	if s := windows.UTF16ToString(got[:]); s != path {
		t.Errorf("đọc ra %q", s)
	}
}

func TestSaveDirIsScreenshots(t *testing.T) {
	want, err := windows.KnownFolderPath(windows.FOLDERID_Screenshots, windows.KF_FLAG_DEFAULT)
	if err != nil {
		t.Skip("máy này chưa có thư mục Screenshots")
	}
	if got, err := saveDir(); err != nil || got != want {
		t.Errorf("%q %v, muốn %q", got, err, want)
	}
}

func TestTextBytes(t *testing.T) {
	want := []byte("a\x00\r\x00\n\x00\xEA\x1E\r\x00\n\x00b\x00\x00\x00") // a, xuống dòng, ê có dấu nặng, xuống dòng, b, số 0 kết thúc
	want[6], want[7] = 0xC7, 0x1E
	if got := textBytes("a\nệ\r\nb\x00"); !bytes.Equal(got, want) {
		t.Errorf("% x, muốn % x", got, want)
	}
}
