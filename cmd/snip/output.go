package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"snip/internal/draw"
	"snip/internal/lang"
)

// encodePNG nén ở mức nhanh: đo trên ảnh chụp thật thì file bằng của Snipping Tool, và nhanh hơn mức thường khoảng 1/3.
func encodePNG(m *draw.Image) []byte {
	out := image.NewNRGBA(m.Bounds())
	for i, p := range m.Pix {
		binary.LittleEndian.PutUint32(out.Pix[i*4:], p&0xFF00|p>>16&255|p&255<<16|0xFF000000)
	}
	var b bytes.Buffer
	_ = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, out) // ghi vào RAM nên không có lỗi
	return b.Bytes()
}

// dib dựng nội dung CF_DIB. Hàng dưới trước, vì vài app dán DIB từ trên xuống ra ảnh lộn ngược; độ đục luôn là 255, vì có app
// (Chromium) đọc byte đó và dán ra ảnh trong suốt nếu nó bằng 0.
func dib(m *draw.Image) []byte {
	b := make([]byte, 40, 40+len(m.Pix)*4)
	le := binary.LittleEndian
	le.PutUint32(b, 40)
	le.PutUint32(b[4:], uint32(m.W))
	le.PutUint32(b[8:], uint32(m.H))
	le.PutUint16(b[12:], 1)
	le.PutUint16(b[14:], 32)
	le.PutUint32(b[20:], uint32(len(m.Pix)*4))
	for y := m.H - 1; y >= 0; y-- {
		for _, p := range m.Pix[y*m.W:][:m.W] {
			b = le.AppendUint32(b, p|0xFF000000)
		}
	}
	return b
}

// savePNG ghi b vào dir với tên name, trùng tên thì thêm " (1)", " (2)"; không bao giờ ghi đè file có sẵn.
func savePNG(dir, name string, b []byte) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for i := 0; ; i++ {
		p := filepath.Join(dir, name+".png")
		if i > 0 {
			p = filepath.Join(dir, fmt.Sprintf("%s (%d).png", name, i))
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(b)
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			os.Remove(p) // file dở dang: bỏ
			return "", err
		}
		return p, nil
	}
}

var (
	putFile  = savePNG         // test thay bằng thư mục giả treo
	patience = 5 * time.Second // thư mục mạng im lâu hơn chừng này thì coi như không lưu được
	errSlow  = lang.Err("Thư mục không trả lời.", "The folder isn't responding.")
)

// put lưu ảnh nhưng không chờ mãi. Quá giờ thì việc ghi vẫn chạy nốt ở nền: cùng lắm là có thêm một bản ở thư mục chậm đó.
func put(dir, name string, png []byte) error {
	return within(func() error { _, err := putFile(dir, name, png); return err })
}

// within chạy f nhưng chỉ chờ tới hạn.
func within(f func() error) error {
	done := make(chan error, 1)
	go func() { done <- f() }()
	select {
	case err := <-done:
		return err
	case <-time.After(patience):
		return errSlow
	}
}

// folderGuard: Controlled folder access của Windows Defender đang bật ở mức chặn. Khi đó app nào Defender chưa tin đều không
// ghi được vào Pictures, và lỗi nhận về chỉ là "Access is denied".
var folderGuard = func() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows Defender\Windows Defender Exploit Guard\Controlled Folder Access`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("EnableControlledFolderAccess")
	return err == nil && v == 1
}

// saveTrouble giải thích vì sao chưa lưu được what (ảnh, video, GIF); link là chỗ sửa được nó, nếu có.
func saveTrouble(what string, err error) (title, text, link string) {
	if errors.Is(err, fs.ErrPermission) && folderGuard() {
		return tr("Defender chặn Snip lưu ", "Defender kept Snip from saving ") + what,
			tr("Bấm vào đây để cho phép snip.exe, rồi thoát và mở lại Snip.", "Click here to allow snip.exe, then quit Snip and open it again."), "windowsdefender://allowappthroughfolder/"
	}
	return tr("Chưa lưu được ", "Couldn't save ") + what, err.Error(), ""
}

// saveDir là thư mục Screenshots của Windows, dù người dùng đã dời nó đi đâu (ví dụ sang OneDrive). Chỉ hỏi đường dẫn chứ
// không để Windows kiểm hay tạo thư mục: việc đó đụng vào Pictures nên bị Defender chặn, và lỗi trả về không nói là vì sao.
var saveDir = func() (string, error) {
	return windows.KnownFolderPath(windows.FOLDERID_Screenshots, windows.KF_FLAG_DONT_VERIFY)
}

var errClipboard = lang.Err("clipboard đang bị app khác giữ", "another app is holding the clipboard")

// setClipboard thay nội dung clipboard bằng ảnh. Có thể phải chờ vài giây nếu app đang giữ clipboard bị treo, nên đừng gọi
// trên luồng giao diện. Cửa sổ đứng tên chủ clipboard chỉ sống trong lúc ghi: để nó sống tiếp thì app nào copy sau đó cũng
// phải chờ nó trả lời; hủy rồi thì dữ liệu vẫn còn, chỉ là không có chủ.
var setClipboard = func(png, dib []byte) error {
	return fillClipboard(clip{user("RegisterClipboardFormatW", uintptr(unsafe.Pointer(utf16("PNG")))), png}, clip{8 /*CF_DIB*/, dib})
}

// setText thay nội dung clipboard bằng chữ.
var setText = func(s string) error { return fillClipboard(clip{13 /*CF_UNICODETEXT*/, textBytes(s)}) }

// textBytes dựng nội dung CF_UNICODETEXT: UTF-16 kết thúc bằng số 0, xuống dòng kiểu Windows.
func textBytes(s string) (b []byte) {
	s = strings.NewReplacer("\x00", "", "\r\n", "\r\n", "\n", "\r\n").Replace(s)
	for _, u := range windows.StringToUTF16(s) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// setFile đưa một file có sẵn vào clipboard, để dán thẳng vào khung chat hay thư mục khác.
var setFile = func(path string) error { return fillClipboard(clip{15 /*CF_HDROP*/, dropped(path)}) }

// dropped dựng nội dung CF_HDROP: 20 byte đầu là DROPFILES, sau đó là danh sách đường dẫn UTF-16 kết thúc bằng hai số 0.
func dropped(path string) []byte {
	b := make([]byte, 20)
	b[0], b[16] = 20, 1 // danh sách bắt đầu ở byte 20; viết bằng UTF-16
	for _, u := range append(windows.StringToUTF16(path), 0) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

type clip struct {
	format uintptr
	data   []byte
}

func fillClipboard(items ...clip) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	owner := user("CreateWindowExW", 0, uintptr(unsafe.Pointer(utf16("STATIC"))), 0, 0, 0, 0, 0, 0, ^uintptr(2) /*HWND_MESSAGE*/, 0, 0, 0)
	defer user("DestroyWindow", owner)
	for end := time.Now().Add(500 * time.Millisecond); user("OpenClipboard", owner) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			return errClipboard
		}
	}
	defer user("CloseClipboard")
	user("EmptyClipboard")
	for _, c := range items {
		if !putClip(c.format, c.data) {
			return errMemory
		}
	}
	return nil
}

// putClip giao b cho clipboard. Giao được thì Windows giữ vùng nhớ đó; không được thì phải tự trả lại.
func putClip(format uintptr, b []byte) bool {
	h := kernel("GlobalAlloc", 2 /*MOVEABLE*/, uintptr(len(b)))
	p := kernel("GlobalLock", h)
	if p == 0 {
		kernel("GlobalFree", h)
		return false
	}
	copy(unsafe.Slice((*byte)(ptr(p)), len(b)), b)
	kernel("GlobalUnlock", h)
	if user("SetClipboardData", format, h) == 0 {
		kernel("GlobalFree", h)
		return false
	}
	return true
}
