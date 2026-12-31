package main

// Khung nhỏ ở góc dưới phải. Chụp xong thì hiện ảnh thu nhỏ: bấm nửa trái để vẽ, nửa phải để đọc chữ. Đọc xong thì hiện nội dung
// vừa chép. Bấm chuột phải là ẩn, để yên thì tự ẩn, trỏ vào thì ở lại.

import (
	"image"
	"math"
	"time"

	"snip/internal/draw"
)

const classPreview = "SnipPreview"

var previewFor = 4 * time.Second

const filmFor = 10 * time.Second // quay xong còn phải nghĩ xem có xuất GIF không

// Cỡ lớn nhất của ảnh thu nhỏ. Rộng bằng thông báo của Windows, tức là bằng khung xem lại của Snipping Tool.
const thumbWide, thumbTall = 364, 228

type half int

const (
	outside half = iota
	leftHalf
	rightHalf
)

type preview struct {
	a     *app
	hwnd  uintptr
	mon   monitor
	back  *canvas // nil khi đang ẩn
	at    half    // chuột đang ở đâu
	pic   picture // ảnh đang hiện
	film  reel    // có thì ảnh đang hiện là khung đầu của bản quay này
	theme *theme
	notice
}

// notice là lời hiện thay cho ảnh; said rỗng thì đang hiện ảnh.
type notice struct {
	icon draw.Icon
	said string
	dim  bool   // lời báo của app, không phải nội dung đọc được
	link string // bấm vào thì mở
}

func newPreview(a *app) *preview {
	p := &preview{a: a}
	p.hwnd = newWindow(classPreview, "", exTopmost|exTool|exNoActivate, wsPopup, image.Rectangle{}, p.handle)
	dwmSet(p.hwnd, dwmCorner, dwmRound)
	return p
}

func (p *preview) px(dip float64) int { return int(dip*p.mon.scale + 0.5) }

func (p *preview) show(pic picture, mon monitor) {
	p.hide()
	stay := linger()
	if stay == 0 {
		return
	}
	p.pic, p.mon = pic, mon
	size := fit(pic.img.Bounds().Size(), image.Rect(0, 0, p.px(thumbWide), p.px(thumbTall))).Size()
	p.open(image.Pt(max(size.X, p.px(112)), max(size.Y, p.px(64))), stay) // ảnh bé xíu vẫn phải đủ to để bấm trúng
}

// showFilm hiện khung đầu của bản quay f: bấm nửa trái để xem, nửa phải để xuất GIF.
func (p *preview) showFilm(f reel, shot *draw.Image, mon monitor) {
	p.hide()
	p.film, p.pic, p.mon = f, picture{img: shot}, mon
	size := fit(shot.Bounds().Size(), image.Rect(0, 0, p.px(thumbWide), p.px(thumbTall))).Size()
	p.open(image.Pt(max(size.X, p.px(112)), max(size.Y, p.px(64))), filmFor)
}

// retell đổi lời đang hiện mà không chớp: khung giữ nguyên cỡ.
func (p *preview) retell(said string) {
	if p.back != nil && p.said != "" {
		p.said = said
		p.paint()
	}
}

// tell hiện một lời thay cho ảnh; stay bằng 0 thì để đó tới khi có thứ khác thay chỗ.
func (p *preview) tell(n notice, mon monitor, stay time.Duration) {
	p.hide()
	if r := []rune(n.said); len(r) > 600 {
		n.said = string(r[:600]) + "…" // khung chỉ hiện vài dòng đầu
	}
	p.notice, p.mon = n, mon
	probe, err := newCanvas(1, 1)
	if err != nil {
		return
	}
	need := probe.write(image.Rect(0, 0, p.px(300), 0), n.said, p.px(13), 0, true)
	probe.close()
	p.open(image.Pt(p.px(14+18+12+14)+need.X, p.px(28)+max(min(need.Y, p.px(126)), p.px(18))), stay)
}

func (p *preview) open(size image.Point, stay time.Duration) {
	back, err := newCanvas(size.X, size.Y)
	if err != nil {
		return // chỉ mất phần xem lại; ảnh và chữ vẫn được chép
	}
	p.back, p.theme = back, look()
	p.paint()
	at := p.mon.work.Max.Sub(size).Sub(image.Pt(p.px(16), p.px(16)))
	place(p.hwnd, image.Rectangle{Min: at, Max: at.Add(size)}, swpShow|swpNoActivate)
	if stay > 0 {
		p.hideAfter(stay)
	}
}

func (p *preview) hideAfter(d time.Duration) {
	user("SetTimer", p.hwnd, 1, uintptr(d.Milliseconds()), 0)
}

func (p *preview) hide() {
	if p.back == nil {
		return
	}
	user("KillTimer", p.hwnd, 1)
	hide(p.hwnd)
	p.back.close()
	p.back, p.pic, p.film, p.notice, p.at = nil, picture{}, reel{}, notice{}, outside
}

func (p *preview) paint() {
	b, s := &p.back.Image, p.theme
	all := b.Bounds()
	b.Fill(all, 0, s.ground, 1, all)
	if p.said != "" {
		tint, side := s.text, float64(p.px(18))
		if p.dim {
			tint = s.dim
		} else if p.link != "" {
			tint = s.accent
		}
		b.Icon(p.icon, float64(p.px(14)), float64(p.px(14)), side, 1.5*p.mon.scale, s.dim, all)
		p.back.write(image.Rect(p.px(14+18+12), p.px(14), b.W-p.px(14), b.H-p.px(14)), p.said, p.px(13), tint, false)
	} else {
		b.Scale(fit(p.pic.img.Bounds().Size(), all), p.pic.img, p.pic.img.Bounds(), all)
		if p.at != outside {
			b.Fill(all, 0, 0, 0.6, all)
			side := 32 * p.mon.scale
			icons := [...]draw.Icon{draw.IconPen, draw.IconText}
			if p.film.path != "" {
				icons = [...]draw.Icon{draw.IconPlay, draw.IconGIF}
			}
			for i, icon := range icons {
				tint := darkTheme.dim // nằm trên ảnh đã phủ tối, nên giao diện nào cũng vậy
				if half(i+1) == p.at {
					tint = 0xFFFFFF
				}
				b.Icon(icon, float64(b.W)*(0.25+0.5*float64(i))-side/2, (float64(b.H)-side)/2, side, 1.8*p.mon.scale, tint, all)
			}
		}
	}
	if p.film.path != "" { // độ dài ở góc trái dưới, để biết đây là video chứ không phải ảnh
		text := clock(p.film.length)
		size := p.back.write(all, text, p.px(12), 0, true)
		tag := image.Rect(p.px(8), b.H-p.px(8+4)-size.Y, p.px(8+12)+size.X, b.H-p.px(8))
		b.Fill(tag, 4*p.mon.scale, darkTheme.ground, 0.8, all)
		p.back.write(image.Rect(tag.Min.X+p.px(6), tag.Min.Y+p.px(2), tag.Max.X, tag.Max.Y), text, p.px(12), darkTheme.text, false)
	}
	frame(b, all, 8*p.mon.scale, 1, s.edge) // khung nằm trên trang cùng màu vẫn phải thấy mép
	invalidate(p.hwnd, all)
}

// frame vẽ viền rộng w nằm sát trong mép của ô r bo góc bán kính radius.
func frame(m *draw.Image, r image.Rectangle, radius, w float64, tint uint32) {
	var path []draw.Pt
	x0, y0, x1, y1 := float64(r.Min.X)+radius, float64(r.Min.Y)+radius, float64(r.Max.X)-radius, float64(r.Max.Y)-radius
	for i, mid := range [...]draw.Pt{{X: x1, Y: y1}, {X: x0, Y: y1}, {X: x0, Y: y0}, {X: x1, Y: y0}} {
		for k := range 9 {
			sin, cos := math.Sincos((float64(i) + float64(k)/8) * math.Pi / 2)
			path = append(path, draw.Pt{X: mid.X + cos*(radius-w/2), Y: mid.Y + sin*(radius-w/2)})
		}
	}
	m.Stroke(append(path, path[0]), w, tint, 1, m.Bounds())
}

func (p *preview) handle(hwnd uintptr, msg uint32, wp, lp uintptr) (uintptr, bool) {
	if p.back == nil {
		return 0, false
	}
	at := leftHalf
	if pointOf(lp).X >= p.back.W/2 {
		at = rightHalf
	}
	switch msg {
	case wmPaint:
		painting(hwnd, p.back.blit)
	case wmErase:
		return 1, true
	case wmSetCursor:
		if p.said != "" && p.link == "" {
			setCursor(arrowCursor)
		} else {
			setCursor(handCursor)
		}
		return 1, true
	case wmTimer:
		p.hide()
	case wmMouseMove:
		if p.at == outside {
			user("KillTimer", hwnd, 1)
			trackLeave(hwnd)
		}
		if at != p.at {
			if p.at = at; p.said == "" {
				p.paint()
			}
		}
	case wmMouseLeave:
		p.at = outside
		p.paint()
		p.hideAfter(previewFor / 2)
	case wmLUp:
		pic, f, mon, n := p.pic, p.film, p.mon, p.notice
		p.hide()
		switch {
		case n.link != "":
			go open(n.link)
		case n.said != "":
		case f.path != "" && at == rightHalf:
			p.a.exportGIF(f, mon)
		case f.path != "":
			go open(f.path)
		case at == rightHalf:
			p.a.read(pic.img, pic.img.Bounds(), mon)
		default:
			p.a.edit(pic, mon)
		}
	case wmRUp:
		p.hide()
	default:
		return 0, false
	}
	return 0, true
}

// fit đặt hình cỡ size vào giữa box, thu nhỏ cho vừa nhưng không bao giờ phóng to.
func fit(size image.Point, box image.Rectangle) image.Rectangle {
	k := min(1, float64(box.Dx())/float64(size.X), float64(box.Dy())/float64(size.Y))
	w, h := max(int(float64(size.X)*k+0.5), 1), max(int(float64(size.Y)*k+0.5), 1)
	at := box.Min.Add(image.Pt((box.Dx()-w)/2, (box.Dy()-h)/2))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}
}
