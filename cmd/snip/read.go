package main

import (
	"image"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"snip/internal/draw"
	"snip/internal/ocr"
)

// readFlag: file exe này được mở để làm bộ đọc chữ cho một Snip khác, xem ocr.Reader.
const readFlag = "--read"

func newReader() *ocr.Reader {
	return &ocr.Reader{Command: func() *exec.Cmd {
		exe, _ := os.Executable()
		return exec.Command(exe, readFlag)
	}}
}

func serveReader() {
	base, _ := os.UserCacheDir()
	ocr.Serve(os.Stdin, os.Stdout, filepath.Join(base, "snip", "webview"))
}

// read đọc mã QR hoặc chữ trong vùng pick của ảnh, chép vào clipboard rồi hiện nội dung ở góc màn hình. Mã QR đọc trước: chỉ mất
// vài chục mili giây, và vùng nào có mã thì chữ quanh nó chỉ là phụ. img nên rộng hơn pick một chút, xem ocr.QR.
func (a *app) read(img *draw.Image, pick image.Rectangle, mon monitor) {
	a.turn++
	turn := a.turn
	a.preview.tell(notice{icon: draw.IconText, said: tr("Đang đọc…", "Reading…"), dim: true}, mon, 0)
	go func() {
		start := time.Now()
		n := notice{icon: draw.IconQR, said: ocr.QR(ocr.Gray(img), pick)}
		var err error
		if n.said != "" {
			n.link = webLink(n.said)
		} else {
			n.icon = draw.IconText
			n.said, err = a.text(ocr.Gray(img.Crop(pick)), mon.scale)
		}
		log.Printf("đọc: %d ký tự, %d ms", len([]rune(n.said)), time.Since(start).Milliseconds()) // không bao giờ ghi nội dung
		a.run(func() {
			show := func(n notice) {
				if turn == a.turn {
					a.preview.tell(n, mon, max(linger(), previewFor)) // tắt ảnh thu nhỏ thì chữ đọc được vẫn phải hiện
				}
			}
			switch {
			case turn != a.turn: // người dùng đã chụp cái khác, đừng giành clipboard của nó
			case err != nil:
				show(notice{icon: n.icon, said: tr("Không đọc được chữ: ", "Couldn't read the text: ") + err.Error(), dim: true})
			case n.said == "":
				show(notice{icon: n.icon, said: tr("Không thấy chữ hay mã QR", "No text or QR code found"), dim: true})
			default:
				a.out <- picture{text: n.said, copy: true, done: func(copied, _ bool) {
					if copied {
						show(n)
					} else {
						a.preview.hide() // đã có thông báo riêng
					}
				}}
			}
		})
	}()
}

// webLink trả s nếu nó là một địa chỉ web, ngược lại trả rỗng. Mã QR còn chứa đủ thứ khác, và chỉ link web mới được mở.
func webLink(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" || strings.ContainsAny(s, " \n\t") {
		return ""
	}
	return s
}
