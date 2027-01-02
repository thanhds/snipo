package main

// Phía app chính của việc quay màn hình: viền quanh vùng đang quay, thanh dừng, và việc giao cho tiến trình phụ (film.go).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
	"unsafe"

	"snip/internal/draw"
	"snip/internal/lang"
)

const (
	classRing, classBar = "SnipRing", "SnipBar"

	ringWide = 3 // viền quanh vùng đang quay
)

// crew là một tiến trình phụ đang chờ lệnh hay đang làm.
type crew struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *json.Decoder
}

var crewCommand = func(args ...string) *exec.Cmd {
	exe, _ := os.Executable()
	return exec.Command(exe, append([]string{filmFlag}, args...)...)
}

func hire(args ...string) (*crew, error) {
	c := &crew{cmd: crewCommand(args...)}
	in, err := c.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := c.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	c.in, c.out = in, json.NewDecoder(out)
	c.cmd.Stderr = log.Writer() // nó sập hay phải quay cách chậm thì dấu vết nằm chung một nhật ký
	return c, c.cmd.Start()
}

// dismiss cắt đường gửi lệnh: đang quay thì dừng và lưu lại, chưa có việc thì nghỉ luôn.
func (c *crew) dismiss() { c.in.Close() }

var errCrash = lang.Err("tiến trình quay bị sập", "the recording process crashed")

// listen nghe tin tới khi tiến trình phụ xong việc, trả tin cuối.
func (c *crew) listen(each func(news)) (news, error) {
	defer c.cmd.Wait()
	for {
		var n news
		if c.out.Decode(&n) != nil {
			return n, errCrash
		}
		if n.Done {
			return n, nil
		}
		each(n)
	}
}

// denied là lỗi bị từ chối quyền ghi, do tiến trình phụ kể lại.
type denied string

func (d denied) Error() string { return string(d) }
func (denied) Unwrap() error   { return fs.ErrPermission }

// trouble là vì sao chưa lưu được file; nil là lưu được.
func (n news) trouble() error {
	switch {
	case n.Denied:
		return denied(n.Trouble)
	case n.Trouble != "":
		return errors.New(n.Trouble)
	}
	return nil
}

// reel là một bản quay đã nằm yên trong file.
type reel struct {
	path   string
	length time.Duration
}

// recorder là một lượt quay đang diễn ra.
type recorder struct {
	a         *app
	crew      *crew
	area      image.Rectangle
	mon       monitor
	since     time.Time
	ring, bar uintptr
	back      *canvas
	hot       bool
	done      bool // tiến trình phụ đã xong việc
}

// ready mở sẵn tiến trình phụ trong lúc người dùng còn đang chọn vùng: nạp bộ mã hoá của card hình mất hơn nửa giây.
func (a *app) ready() {
	turn := a.overlay.turn
	go func() { // mở tiến trình cũng mất vài chục mili giây, đừng bắt lớp phủ chờ
		if c, err := hire(); err == nil {
			a.run(func() {
				if o := a.overlay; o.open && o.turn == turn {
					a.spare = c
				} else {
					c.rest()
				}
			})
		}
	}()
}

// rest cho tiến trình phụ mở sẵn nghỉ, vì người dùng không quay nữa. nil thì thôi.
func (c *crew) rest() {
	if c != nil {
		c.dismiss()
		go c.cmd.Wait()
	}
}

// record bắt đầu quay vùng r. Lớp phủ phải biến mất khỏi màn hình rồi mới được gọi.
func (a *app) record(r image.Rectangle, c *crew) {
	mon, err := monitorAt(r.Min.Add(r.Max).Div(2)), error(nil)
	if c == nil {
		c, err = hire()
	}
	now := time.Now()
	rec := &recorder{a: a, crew: c, area: filmArea(r, mon.full), mon: mon, since: now}
	if err == nil {
		name := "Screen Recording " + now.Format("2006-01-02 150405") // cùng kiểu tên với Snipping Tool
		err = json.NewEncoder(c.in).Encode(order{rec.area, filepath.Join(partDir(), name+".mp4")})
	}
	if err != nil {
		a.notify(tr("Chưa quay được", "Couldn't record"), err.Error(), "")
		return
	}
	a.rec = rec
	rec.show()
	go rec.follow()
}

// cut dừng quay; không quay thì thôi.
func (a *app) cut() {
	if rec := a.rec; rec != nil {
		a.rec = nil
		rec.crew.dismiss()
		rec.hide()
		time.AfterFunc(400*time.Millisecond, func() { // bản quay dài thì cất vào file mất vài giây
			a.run(func() {
				if !rec.done {
					a.turn++
					a.preview.tell(notice{icon: draw.IconPlay, said: tr("Đang lưu video…", "Saving video…"), dim: true}, rec.mon, 0)
				}
			})
		})
	}
}

// filmArea chỉnh vùng chọn cho quay được: nằm trọn trong một màn hình, không quá bé, hai cạnh chẵn.
func filmArea(r, full image.Rectangle) image.Rectangle {
	const least = 64
	r = r.Intersect(full)
	for _, side := range [...]struct{ lo, hi, from, to *int }{{&r.Min.X, &r.Max.X, &full.Min.X, &full.Max.X}, {&r.Min.Y, &r.Max.Y, &full.Min.Y, &full.Max.Y}} {
		if *side.hi-*side.lo < least {
			*side.hi = min(*side.lo+least, *side.to)
			*side.lo = max(*side.hi-least, *side.from)
		}
		*side.hi -= (*side.hi - *side.lo) & 1
	}
	return r
}

// follow theo dõi lượt quay cho tới khi video nằm yên trong file.
func (rec *recorder) follow() {
	a := rec.a
	n, err := rec.crew.listen(func(n news) {
		if n.Rolling {
			a.run(func() { rec.since = time.Now(); rec.paint() })
		}
	})
	log.Printf("quay: %dx%d, %.1f giây", rec.area.Dx(), rec.area.Dy(), n.Length.Seconds())
	a.run(func() {
		rec.done = true
		if a.preview.dim { // lời báo đang lưu
			a.preview.hide()
		}
		if a.rec == rec { // tự dừng chứ không phải do người dùng
			a.cut()
		}
		switch {
		case err != nil:
			a.notify(tr("Quay bị dừng giữa chừng", "Recording stopped early"), err.Error(), "")
			go a.rescue() // phần đã quay vẫn nằm ở chỗ tạm
			return
		case n.Shot == nil:
			a.notify(tr("Chưa quay được", "Couldn't record"), n.Broken, "")
			return
		case n.Broken != "":
			a.notify(tr("Quay bị dừng giữa chừng", "Recording stopped early"), n.Broken, "")
		}
		if err := n.trouble(); err != nil {
			title, text, link := saveTrouble(tr("video", "the video"), err)
			a.notify(title, text+tr(" Bản quay vẫn còn, lần mở Snip sau sẽ thử lưu lại.", " The recording is kept; Snip will try again the next time it starts."), link)
			return
		}
		a.turn++
		a.film = reel{n.Path, n.Length}
		a.out <- picture{file: n.Path, copy: true}
		if shot, err := png.Decode(bytes.NewReader(n.Shot)); err == nil {
			a.preview.showFilm(a.film, fromPNG(shot), rec.mon)
		}
	})
}

func fromPNG(src image.Image) *draw.Image {
	m := draw.New(src.Bounds().Dx(), src.Bounds().Dy())
	for i := range m.Pix {
		r, g, b, _ := src.At(i%m.W, i/m.W).RGBA()
		m.Pix[i] = 0xFF000000 | r>>8<<16 | g>>8<<8 | b>>8
	}
	return m
}

// rescue đưa những bản quay còn kẹt ở chỗ tạm về thư mục video: app hay máy từng bị tắt ngang, hoặc lần trước không ghi được.
func (a *app) rescue() {
	if list, _ := os.ReadDir(partDir()); len(list) == 0 {
		return
	}
	c, err := hire("rescue")
	if err != nil {
		return
	}
	if n, err := c.listen(func(news) {}); err == nil && n.Saved > 0 {
		dir, _ := filmDir()
		a.run(func() {
			a.notify(tr("Đã cứu bản quay dở", "Recordings recovered"), fmt.Sprintf(tr("%d video đã về thư mục Screen Recordings.", "Saved to the Screen Recordings folder: %d."), n.Saved), dir)
		})
	}
}

// exportGIF xuất bản quay f, vừa làm vừa báo ở khung nhỏ. Xong thì file nằm sẵn trong clipboard để dán vào khung chat.
func (a *app) exportGIF(f reel, mon monitor) {
	a.turn++
	turn := a.turn
	doing := tr("Đang xuất GIF… ", "Exporting GIF… ")
	a.preview.tell(notice{icon: draw.IconGIF, said: doing + "100%", dim: true}, mon, 0) // đo khung theo con số dài nhất, để lúc nhảy số khung không đổi cỡ
	a.preview.retell(doing + "0%")
	go func() {
		c, err := hire("gif", f.path)
		var n news
		if err == nil {
			n, err = c.listen(func(n news) {
				a.run(func() {
					if turn == a.turn {
						a.preview.retell(doing + strconv.Itoa(int(n.Progress*100)) + "%")
					}
				})
			})
		}
		if err == nil {
			err = n.trouble()
		}
		var size int64
		if st, e := os.Stat(n.Path); e == nil {
			size = st.Size()
		}
		a.run(func() {
			if err != nil {
				if turn == a.turn {
					a.preview.hide()
				}
				a.notify(saveTrouble(tr("GIF", "the GIF"), err))
				return
			}
			said := "GIF " + megabytes(size) + tr(" đã vào clipboard", " is on the clipboard")
			if f.length > gifLongest {
				said += fmt.Sprintf(tr(", lấy %d giây đầu", ", first %d seconds only"), int(gifLongest.Seconds()))
			}
			a.out <- picture{file: n.Path, copy: true}
			if turn == a.turn {
				a.preview.tell(notice{icon: draw.IconGIF, said: said, link: n.Path}, mon, filmFor)
			} else { // người dùng đã sang việc khác: báo bằng thông báo của Windows
				a.notify(tr("Đã xuất GIF", "GIF exported"), said, n.Path)
			}
		})
	}()
}

// ---- viền và thanh quay ----

func (rec *recorder) show() {
	outer := rec.area.Inset(-ringWide).Intersect(rec.mon.full)
	rec.ring = newWindow(classRing, "", exLayered|exTransparent|exTopmost|exTool|exNoActivate, wsPopup, outer, rec.handleRing)
	user("SetLayeredWindowAttributes", rec.ring, 0, 255, 2 /*ALPHA*/)
	hole := outer.Inset(ringWide).Sub(outer.Min)
	shape, inside := gdi("CreateRectRgn", 0, 0, uintptr(outer.Dx()), uintptr(outer.Dy())), gdi("CreateRectRgn", uintptr(hole.Min.X), uintptr(hole.Min.Y), uintptr(hole.Max.X), uintptr(hole.Max.Y))
	gdi("CombineRgn", shape, shape, inside, 4 /*DIFF*/)
	gdi("DeleteObject", inside)
	user("SetWindowRgn", rec.ring, shape, 0) // từ đây shape là của Windows

	size := image.Pt(rec.px(116), rec.px(36))
	rec.bar = newWindow(classBar, "", exTopmost|exTool|exNoActivate, wsPopup, image.Rectangle{}, rec.handleBar)
	dwmSet(rec.bar, dwmCorner, dwmRound)
	rec.back, _ = newCanvas(size.X, size.Y)
	rec.paint()
	for _, h := range [...]uintptr{rec.ring, rec.bar} { // hai thứ này không được có mặt trong video
		user("SetWindowDisplayAffinity", h, 0x11 /*EXCLUDEFROMCAPTURE*/)
	}
	user("SetTimer", rec.bar, 1, 250, 0)
	place(rec.ring, outer, swpShow|swpNoActivate)
	place(rec.bar, barPlace(rec.area, rec.mon.work, size, rec.px(12)), swpShow|swpNoActivate)
}

func (rec *recorder) hide() {
	user("DestroyWindow", rec.ring)
	user("DestroyWindow", rec.bar)
	rec.back.close()
	rec.back = nil
}

func (rec *recorder) px(dip float64) int { return int(dip*rec.mon.scale + 0.5) }

// barPlace tìm chỗ cho thanh quay cỡ size: dưới góc phải của vùng quay, không đủ chỗ thì lên trên, vẫn không đủ thì nằm vào trong.
func barPlace(area, work image.Rectangle, size image.Point, gap int) image.Rectangle {
	at := image.Pt(area.Max.X-size.X, area.Max.Y+gap)
	if at.Y+size.Y > work.Max.Y {
		at.Y = area.Min.Y - gap - size.Y
	}
	if at.Y < work.Min.Y {
		inside := area.Intersect(work)
		at = inside.Max.Sub(size).Sub(image.Pt(gap, gap))
	}
	at.X = min(max(at.X, work.Min.X), work.Max.X-size.X)
	return image.Rectangle{Min: at, Max: at.Add(size)}
}

func clock(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func (rec *recorder) paint() {
	if rec.back == nil {
		return
	}
	b, s, k := &rec.back.Image, look(), rec.mon.scale
	all, mid := b.Bounds(), float64(rec.back.H)/2
	b.Fill(all, 0, s.ground, 1, all)
	if rec.hot {
		b.Fill(all, 0, s.veil, 0.06, all)
	}
	b.Stroke([]draw.Pt{{X: 18 * k, Y: mid}}, 9*k, palette[0], 1, all)
	line := rec.back.write(all, "0", rec.px(14), 0, true).Y
	rec.back.write(image.Rect(rec.px(32), (b.H-line)/2, b.W-rec.px(32), b.H), clock(time.Since(rec.since)), rec.px(14), s.text, false)
	side := 11 * k
	right := float64(b.W) - 17*k
	b.Fill(image.Rect(int(right-side), int(mid-side/2+0.5), int(right), int(mid+side/2+0.5)), 2.5*k, s.icon, 1, all)
	frame(b, all, 8*k, 1, s.edge)
	invalidate(rec.bar, all)
}

func (rec *recorder) handleRing(hwnd uintptr, msg uint32, wp, _ uintptr) (uintptr, bool) {
	if msg != wmErase {
		return 0, false
	}
	red := gdi("CreateSolidBrush", uintptr(colorRef(palette[0])))
	user("FillRect", wp, uintptr(unsafe.Pointer(&rect{0, 0, 1 << 15, 1 << 15})), red)
	gdi("DeleteObject", red)
	return 1, true
}

// handleBar: bấm vào đâu trên thanh cũng là dừng.
func (rec *recorder) handleBar(hwnd uintptr, msg uint32, _, _ uintptr) (uintptr, bool) {
	switch msg {
	case wmPaint:
		if rec.back == nil {
			return 0, false
		}
		painting(hwnd, rec.back.blit)
	case wmErase:
		return 1, true
	case wmSetCursor:
		setCursor(handCursor)
		return 1, true
	case wmTimer:
		rec.paint()
	case wmMouseMove:
		if !rec.hot {
			rec.hot = true
			trackLeave(hwnd)
			rec.paint()
		}
	case wmMouseLeave:
		rec.hot = false
		rec.paint()
	case wmLUp:
		if rec.a.rec == rec {
			rec.a.cut()
		}
	default:
		return 0, false
	}
	return 0, true
}
