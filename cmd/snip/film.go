package main

// Phía tiến trình phụ của việc quay màn hình: quay ra file MP4, cất vào thư mục của Windows, xuất GIF, cứu bản quay dở. Media
// Foundation và trình điều khiển card hình nằm trọn ở đây, nên chúng có sập hay ngốn RAM thì phần chụp cũng không hề hấn gì. Ngược
// lại, app chính có chết thì tiến trình này thấy đứt liên lạc và tự lưu nốt bản đang quay.

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/draw"
	"snip/internal/video"
)

const (
	filmFlag = "--film" // file exe này được mở để làm tiến trình phụ
	filmRate = 30       // khung mỗi giây
)

// order là lệnh quay mà app chính gửi sang. Đóng đường gửi nghĩa là dừng quay.
type order struct {
	Area image.Rectangle
	Part string // ghi ra file tạm này
}

// news là một tin gửi về app chính.
type news struct {
	Rolling  bool    // đã quay được khung đầu
	Progress float64 // đã xuất được bao nhiêu phần GIF

	Done    bool // tin cuối
	Path    string
	Length  time.Duration
	Shot    []byte // khung đầu, PNG
	Saved   int    // số bản quay dở đã cứu
	Broken  string // vì sao việc quay dừng giữa chừng
	Trouble string // vì sao chưa lưu được
	Denied  bool   // ... là do bị từ chối quyền ghi
}

func (n *news) fail(err error) {
	if err != nil {
		n.Trouble, n.Denied = err.Error(), errors.Is(err, fs.ErrPermission)
	}
}

// serveFilm làm đúng một việc rồi trả về: quay (không có args), xuất GIF ("gif", đường dẫn), hay cứu bản quay dở ("rescue").
func serveFilm(args []string, in io.Reader, out io.Writer) {
	user("SetProcessDpiAwarenessContext", ^uintptr(3)) // toạ độ là điểm ảnh thật, như app chính

	// Tiến trình này được mở ngay khi bấm phím: nạp sẵn bộ mã hoá trong lúc người dùng còn đang chọn vùng.
	if len(args) == 0 {
		warm := make(chan struct{})
		go video.Session(func() { video.Warm(); close(warm) })
		defer func() { <-warm }() // thoát ngang thì nó để sót file tạm
	}
	send := json.NewEncoder(out)
	last := news{Done: true}
	defer func() { send.Encode(last) }()
	video.Session(func() {
		switch {
		case len(args) == 2 && args[0] == "gif":
			path, err := toGIF(args[1], func(part float64) { send.Encode(news{Progress: part}) })
			last.Path = path
			last.fail(err)
		case len(args) == 1 && args[0] == "rescue":
			last.Saved = rescueFilms()
		default:
			var o order
			if json.NewDecoder(in).Decode(&o) != nil { // người dùng bỏ, không quay nữa
				return
			}
			stop := make(chan struct{})
			go func() { io.Copy(io.Discard, in); close(stop) }()
			shot, length, err := roll(o, stop, func() { send.Encode(news{Rolling: true}) })
			last.Length = length
			if err != nil {
				last.Broken = err.Error()
			}
			if shot != nil {
				size := fit(shot.Bounds().Size(), image.Rect(0, 0, 2*thumbWide, 2*thumbTall)).Size()
				small := draw.New(size.X, size.Y)
				small.Scale(small.Bounds(), shot, shot.Bounds(), small.Bounds())
				last.Shot = encodePNG(small)
				last.Path, err = keepFilm(o.Part)
				last.fail(err)
			}
		}
	})
}

// source đưa hình hiện tại của vùng đang quay vào pix. Không có gì đổi so với lần trước thì trả false và không đụng tới pix.
type source interface {
	Next(pix []uint32) (changed bool, err error)
	Close()
}

var watch = func(r image.Rectangle) (source, error) {
	s, err := video.Watch(r)
	if err == nil {
		return s, nil
	}
	log.Print("Desktop Duplication không chạy, quay bằng GDI: ", err)
	c, err := newCanvas(r.Dx(), r.Dy())
	if err != nil {
		return nil, err
	}
	return &copier{r, c, user("GetDC", 0)}, nil
}

// copier chụp lại vùng r từ đầu mỗi lần được hỏi. Nặng hơn hẳn Desktop Duplication, chỉ dùng khi thứ đó không chạy được.
type copier struct {
	r  image.Rectangle
	c  *canvas
	dc uintptr
}

func (s *copier) Next(pix []uint32) (bool, error) {
	if gdi("BitBlt", s.c.dc, 0, 0, uintptr(s.r.Dx()), uintptr(s.r.Dy()), s.dc, uintptr(s.r.Min.X), uintptr(s.r.Min.Y), 0xCC0020 /*SRCCOPY*/) == 0 {
		return false, nil // máy đang khoá
	}
	gdi("GdiFlush")
	copy(pix, s.c.Pix)
	return true, nil
}

func (s *copier) Close() {
	user("ReleaseDC", 0, s.dc)
	s.c.close()
}

// roll quay vùng o.Area vào file o.Part tới khi stop đóng. Khung hình đi thẳng ra file nên quay bao lâu cũng không tốn thêm RAM.
// shot là khung đầu; nil nếu chưa quay được khung nào.
func roll(o order, stop <-chan struct{}, rolling func()) (shot *draw.Image, length time.Duration, err error) {
	w, h := o.Area.Dx(), o.Area.Dy()
	if err = os.MkdirAll(filepath.Dir(o.Part), 0o755); err != nil {
		return
	}
	// Mở bộ mã hoá mất vài trăm mili giây, mở nguồn hình cũng vậy, nên mở song song.
	var out *video.Writer
	var bad error
	opened := make(chan struct{})
	go video.Session(func() {
		defer close(opened)
		out, bad = video.Create(o.Part, w, h, filmRate)
	})
	defer func() {
		if <-opened; shot == nil && out != nil { // chưa quay được gì: bỏ file rỗng
			out.Close(0)
			os.Remove(o.Part)
		}
	}()
	src, err := watch(o.Area)
	if err != nil {
		return
	}
	defer src.Close()
	base := make([]uint32, w*h) // hình màn hình, chưa có con trỏ
	frame, err := newCanvas(w, h)
	if err != nil {
		return
	}
	defer frame.close()
	for range 20 { // hình đầu tiên có khi phải chờ một nhịp
		if changed, _ := src.Next(base); changed {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	const step = time.Second / filmRate
	start := time.Now() // tính giờ từ đây, không đợi bộ mã hoá
	copy(frame.Pix, base)
	arrow := mouseNow()
	drawn := arrow.draw(frame, o.Area.Min) // chỗ con trỏ vừa vẽ
	if <-opened; bad != nil {
		return nil, 0, bad
	}
	if err = out.Add(frame.Pix, 0); err != nil {
		return
	}
	shot = frame.Crop(frame.Bounds())
	rolling()
	for next := start; err == nil; {
		// Trễ chưa tới một nhịp thì lấy hình ngay để bắt kịp. Trễ hơn thì bỏ hẳn những nhịp đã lỡ chứ không dồn lại.
		if next = next.Add(step); time.Since(next) > step {
			next = time.Now()
		}
		select {
		case <-stop:
			length = time.Since(start)
			return shot, length, out.Close(length)
		case <-time.After(time.Until(next)):
		}
		var changed bool
		if changed, err = src.Next(base); err != nil {
			break
		}
		now := time.Since(start)
		if a := mouseNow(); !changed && a == arrow {
			err = out.Add(nil, now)
			continue
		} else if arrow = a; changed {
			copy(frame.Pix, base)
		} else {
			copy(frame.Pix[drawn.Min.Y*w:drawn.Max.Y*w], base[drawn.Min.Y*w:])
		}
		drawn = arrow.draw(frame, o.Area.Min)
		err = out.Add(frame.Pix, now)
	}
	length = time.Since(start)
	return shot, length, errors.Join(err, out.Close(length))
}

// mouse là con trỏ chuột đang hiện trên màn hình; cursor bằng 0 là đang ẩn.
type mouse struct {
	cursor uintptr
	at     image.Point
}

var mouseNow = func() mouse {
	info := struct {
		size, flags uint32
		cursor      uintptr
		x, y        int32
	}{size: 24}
	if user("GetCursorInfo", uintptr(unsafe.Pointer(&info))) == 0 || info.flags != 1 /*đang hiện*/ {
		return mouse{}
	}
	return mouse{info.cursor, image.Pt(int(info.x), int(info.y))}
}

// draw vẽ con trỏ lên c, ảnh của vùng màn hình có góc ở origin. Trả phần ảnh bị đụng tới.
func (p mouse) draw(c *canvas, origin image.Point) image.Rectangle {
	var icon struct {
		icon        int32
		x, y        uint32
		mask, color uintptr
	}
	if p.cursor == 0 || user("GetIconInfo", p.cursor, uintptr(unsafe.Pointer(&icon))) == 0 {
		return image.Rectangle{}
	}
	var bmp struct {
		kind, w, h, stride int32
		planes, bits       uint16
		data               uintptr
	}
	gdi("GetObjectW", icon.mask, unsafe.Sizeof(bmp), uintptr(unsafe.Pointer(&bmp))) // con trỏ đen trắng thì ảnh này cao gấp đôi, không sao
	gdi("DeleteObject", icon.mask)
	gdi("DeleteObject", icon.color)
	at := p.at.Sub(image.Pt(int(icon.x), int(icon.y))).Sub(origin)
	r := image.Rectangle{Min: at, Max: at.Add(image.Pt(int(bmp.w), int(bmp.h)))}.Intersect(c.Bounds())
	if !r.Empty() {
		user("DrawIconEx", c.dc, uintptr(at.X), uintptr(at.Y), p.cursor, 0, 0, 0, 0, 3 /*NORMAL*/)
		gdi("GdiFlush")
	}
	return r
}

// ---- file ----

// partDir là chỗ để bản đang quay dở. Không nằm trong Videos vì chỗ đó có thể bị Defender chặn hay đang đồng bộ lên mạng.
func partDir() string {
	base, _ := os.UserCacheDir()
	return filepath.Join(base, "snip", "quay")
}

// filmDir là thư mục mà Snipping Tool cũng dùng.
var filmDir = func() (string, error) {
	videos, err := windows.KnownFolderPath(windows.FOLDERID_Videos, windows.KF_FLAG_DONT_VERIFY)
	return filepath.Join(videos, "Screen Recordings"), err
}

// keepFilm đóng gói bản quay ở part vào thư mục video rồi xoá part. Không được thì part vẫn nằm nguyên.
func keepFilm(part string) (string, error) {
	dir, err := filmDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path, err := unique(filepath.Join(dir, strings.TrimSuffix(filepath.Base(part), ".mp4")), ".mp4", func(p string) error { return video.Repack(part, p) })
	if err == nil {
		os.Remove(part)
	}
	return path, err
}

// unique gọi make với base+ext, đã có file đó rồi thì base (1), base (2)... cho tới khi được.
func unique(base, ext string, make func(path string) error) (string, error) {
	path := base + ext
	for i := 1; ; i++ {
		err := make(path)
		if !errors.Is(err, fs.ErrExist) {
			return path, err
		}
		path = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
}

// rescueFilms đưa những bản quay còn kẹt ở chỗ tạm về thư mục video, trả số bản cứu được.
func rescueFilms() (saved int) {
	list, _ := os.ReadDir(partDir())
	for _, f := range list {
		part := filepath.Join(partDir(), f.Name())
		if busyFile(part) { // một tiến trình phụ khác còn đang ghi
			continue
		}
		if _, err := keepFilm(part); err == nil {
			saved++
		} else if errors.Is(err, video.ErrEmpty) {
			os.Remove(part) // tắt ngang trước khi kịp quay khung nào
		}
	}
	return
}

// busyFile: file đang được tiến trình nào đó mở.
func busyFile(path string) bool {
	p, _ := windows.UTF16PtrFromString(path)
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0 /*không chia sẻ với ai*/, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return true
	}
	windows.CloseHandle(h)
	return false
}
