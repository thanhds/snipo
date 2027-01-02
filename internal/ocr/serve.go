package ocr

// Phía tiến trình phụ: mở Tesseract trong WebView2, nhận ảnh qua stdin, trả chữ qua stdout.

import (
	"bufio"
	"bytes"
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"math"
	"os"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/lang"
)

//go:embed web
var web embed.FS

// Serve làm bộ đọc cho tới khi in đóng, rồi kết thúc luôn tiến trình. Bên kia đóng ống, hay chết đi, đều dẫn tới đó, nên không bao
// giờ còn tiến trình nào nằm lại.
func Serve(in io.Reader, out io.Writer, dataDir string) {
	runtime.LockOSThread()
	windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	user32 := windows.NewLazySystemDLL("user32.dll")
	getMessage, dispatch, post := user32.NewProc("GetMessageW"), user32.NewProc("DispatchMessageW"), user32.NewProc("PostThreadMessageW")
	var m [48]byte
	user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 0) // tạo hàng đợi trước khi có ai gửi tới
	thread, calls := windows.GetCurrentThreadId(), make(chan func(), 4)

	var (
		shot            []byte // ảnh đang đọc
		loaded, waiting bool   // trang đã sẵn sàng nhận lệnh; đang nợ bên kia một câu trả lời
		broken          error
	)
	reply := func(text string, err error) {
		waiting, shot = false, nil
		writeReply(out, text, err)
		if broken != nil {
			os.Exit(1) // lần sau bên kia mở lại từ đầu
		}
	}
	p := page{
		file: func(path string) ([]byte, string) {
			if path == "/shot.png" {
				return shot, "image/png"
			}
			b, err := web.ReadFile("web" + path)
			if err != nil {
				return nil, ""
			}
			mime := "application/octet-stream"
			switch path[strings.LastIndexByte(path, '.')+1:] {
			case "html":
				mime = "text/html"
			case "js":
				mime = "text/javascript"
			}
			return b, mime
		},
		failed: func(err error) {
			if broken = err; waiting {
				reply("", err)
			}
		},
	}
	p.message = func(s string) {
		if s == "loaded" {
			if loaded = true; waiting {
				p.send("đọc")
			}
			return
		}
		var r struct{ Vie, Eng, Err string }
		if json.Unmarshal([]byte(s), &r); !waiting {
			return
		}
		if r.Err != "" {
			broken = errors.New(r.Err)
			reply("", broken)
			return
		}
		reply(readout(r.Vie, r.Eng), nil)
	}
	go func() {
		for r := bufio.NewReader(in); ; {
			g, scale, err := readShot(r)
			if err != nil {
				os.Exit(0)
			}
			var b bytes.Buffer
			_ = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, prepare(g, scale))
			calls <- func() {
				shot, waiting = b.Bytes(), true
				if broken != nil {
					reply("", broken)
				} else if loaded {
					p.send("đọc")
				}
			}
			post.Call(uintptr(thread), 0x8000, 0, 0)
		}
	}()
	if err := p.open(dataDir); err != nil {
		p.failed(err)
	}
	for {
		if n, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(n) <= 0 {
			os.Exit(0)
		}
		for more := true; more; {
			select {
			case f := <-calls:
				f()
			default:
				more = false
			}
		}
		dispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// ---- khuôn dạng trên ống ----

type shotHead struct {
	W, H  uint32
	Scale float32 // tỉ lệ phóng của màn hình nơi chụp
}

var errShot = lang.Err("ảnh gửi sang bộ đọc bị hỏng", "the text reader got a damaged image")

func writeShot(w io.Writer, g *image.Gray, scale float64) error {
	b := bufio.NewWriterSize(w, 1<<16)
	binary.Write(b, binary.LittleEndian, shotHead{uint32(g.Rect.Dx()), uint32(g.Rect.Dy()), float32(scale)})
	for y := range g.Rect.Dy() {
		b.Write(g.Pix[y*g.Stride:][:g.Rect.Dx()])
	}
	return b.Flush()
}

func readShot(r io.Reader) (*image.Gray, float64, error) {
	var h shotHead
	if err := binary.Read(r, binary.LittleEndian, &h); err != nil {
		return nil, 0, err
	}
	if s := float64(h.Scale); h.W == 0 || h.H == 0 || uint64(h.W)*uint64(h.H) > 1<<28 || math.IsNaN(s) || s < 0.5 || s > 10 {
		return nil, 0, errShot
	}
	g := image.NewGray(image.Rect(0, 0, int(h.W), int(h.H)))
	_, err := io.ReadFull(r, g.Pix)
	return g, float64(h.Scale), err
}

func writeReply(w io.Writer, text string, err error) error {
	kind := byte(0)
	if err != nil {
		kind, text = 1, err.Error()
	}
	_, e := w.Write(append(binary.LittleEndian.AppendUint32([]byte{kind}, uint32(len(text))), text...))
	return e
}

func readReply(r io.Reader) (string, error) {
	var h [5]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return "", err
	}
	b := make([]byte, binary.LittleEndian.Uint32(h[1:]))
	if _, err := io.ReadFull(r, b); err != nil {
		return "", err
	}
	if h[0] != 0 {
		return "", replyError(b)
	}
	return string(b), nil
}

// replyError là lỗi do chính bộ đọc báo, khác với lỗi mất liên lạc với nó.
type replyError string

func (e replyError) Error() string { return string(e) }
