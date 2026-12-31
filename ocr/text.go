// Package ocr đọc chữ và mã QR trong ảnh, ngay trên máy, không gửi đi đâu. Vì sao dùng Tesseract và vì sao ghép hai mô hình: xem
// docs/design.md.
package ocr

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// word: một từ trong kết quả TSV của Tesseract, đơn vị là điểm ảnh.
type word struct {
	x, y, w, h float64
	conf       float64
	text       string
}

// readout ghép kết quả của hai mô hình đọc cùng một ảnh. Mô hình tiếng Anh đọc hỏng chữ có dấu, còn mô hình tiếng Việt đọc
// hỏng số 0 gạch chéo của font code (1000 thành 1999) nên: mỗi hàng lấy bản có độ tin cao hơn, riêng chữ số lấy bản tiếng Anh.
func readout(vie, eng string) string {
	a, b := rowsOf(vie), rowsOf(eng)
	var rows [][]word
	for len(a) > 0 || len(b) > 0 {
		switch {
		case len(b) == 0 || len(a) > 0 && above(a[0], b[0]):
			rows, a = append(rows, a[0]), a[1:]
		case len(a) == 0 || above(b[0], a[0]):
			rows, b = append(rows, b[0]), b[1:]
		default:
			rows, a, b = append(rows, merge(a[0], b[0])), a[1:], b[1:]
		}
	}
	cell := cellWidth(rows)
	for _, l := range rows {
		for i := range l {
			l[i].text = zeros(l[i].text, cell > 0)
		}
	}
	return tidy(layout(rows, cell))
}

// rowsOf đọc các từ rồi gom theo hàng ngang, từ trên xuống. Không theo thứ tự của Tesseract: gặp code hay bảng có nhiều khoảng
// trống, nó chia thành từng khối rồi đọc hết khối này mới sang khối kia, làm đảo lộn các hàng.
func rowsOf(tsv string) (rows [][]word) {
	var last [3]string // khối, đoạn, dòng
	for l := range strings.Lines(tsv) {
		c := strings.Split(strings.TrimRight(l, "\r\n"), "\t")
		if len(c) < 12 || c[0] != "5" || strings.TrimSpace(c[11]) == "" { // mức 5 là từ
			continue
		}
		n := func(i int) float64 { v, _ := strconv.ParseFloat(c[i], 64); return v }
		w := word{n(6), n(7), n(8), n(9), n(10), strings.TrimSpace(c[11])}
		if at := [3]string(c[2:5]); at != last || len(rows) == 0 {
			rows, last = append(rows, nil), at
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], w)
	}
	rows = dropBars(rows)
	slices.SortStableFunc(rows, func(a, b []word) int { return cmp.Compare(top(a)+bottom(a), top(b)+bottom(b)) })
	var out [][]word
	for _, l := range rows {
		if k := len(out) - 1; k >= 0 && !above(out[k], l) && !crosses(out[k], l) {
			out[k] = append(out[k], l...)
		} else {
			out = append(out, l)
		}
	}
	for _, l := range out {
		slices.SortFunc(l, func(a, b word) int { return cmp.Compare(a.x, b.x) })
	}
	return out
}

// dropBars bỏ các vạch dọc đọc dư ở mép vùng chọn hay đường kẻ bảng: không có chữ hay số nào mà cao gấp đôi chữ thường.
// Để lại thì một vạch cao suốt ảnh sẽ kéo mọi hàng vào làm một.
func dropBars(rows [][]word) (out [][]word) {
	var hs []float64
	for _, l := range rows {
		for _, w := range l {
			hs = append(hs, w.h)
		}
	}
	slices.Sort(hs)
	for _, l := range rows {
		l = slices.DeleteFunc(l, func(w word) bool {
			return w.h > 2*hs[len(hs)/2] && !strings.ContainsFunc(w.text, func(r rune) bool { return unicode.IsLetter(r) || isNum(r) })
		})
		if len(l) > 0 {
			out = append(out, l)
		}
	}
	return
}

// crosses: hai đoạn có từ chồng nhau theo chiều ngang, nên không thể cùng một hàng (hai dòng nhỏ cạnh một chữ to).
func crosses(a, b []word) bool {
	for _, v := range a {
		for _, w := range b {
			if min(v.x+v.w, w.x+w.w)-max(v.x, w.x) > 0.3*min(v.w, w.w) {
				return true
			}
		}
	}
	return false
}

// above: hàng a nằm trên hàng b, tức là phần chung theo chiều dọc chưa tới nửa hàng thấp hơn.
func above(a, b []word) bool {
	common := min(bottom(a), bottom(b)) - max(top(a), top(b))
	return top(a) < top(b) && common < 0.5*min(bottom(a)-top(a), bottom(b)-top(b))
}

// trust: độ tin trung bình của hàng, từ dài tính nhiều hơn.
func trust(l []word) float64 {
	sum, n := 0.0, 0.0
	for _, w := range l {
		k := float64(len(w.text))
		sum, n = sum+w.conf*k, n+k
	}
	return sum / n
}

func isNum(r rune) bool { return r >= '0' && r <= '9' }

// merge ghép hai bản đọc của cùng một hàng: chữ lấy bản đáng tin hơn, chữ số lấy bản tiếng Anh. Chỗ một bên ra số một bên ra
// chữ thì bên ra số đúng: đo 73 chỗ thì đúng 71, hai chỗ còn lại là số 0 mà bên kia đọc thành © hay @. Chỉ so khi hai bản thấy
// cùng một từ, dài bằng nhau.
func merge(vie, eng []word) []word {
	out, other, english := vie, eng, false
	if trust(vie) < trust(eng) {
		out, other, english = eng, vie, true
	}
	for i, w := range out {
		for _, o := range other {
			v, e := []rune(w.text), []rune(o.text)
			if len(v) != len(e) || min(w.x+w.w, o.x+o.w)-max(w.x, o.x) < 0.6*max(w.w, o.w) {
				continue
			}
			text := slices.Clone(v)
			if english {
				v, e = e, v
			}
			num := func(k int) bool { return k >= 0 && k < len(v) && (isNum(v[k]) || isNum(e[k])) }
			for k := range text {
				switch {
				case isNum(e[k]) && isNum(v[k]):
					text[k] = e[k]
				case !num(k) || !(num(k-1) && num(k+1) || num(k-1) && num(k-2) || num(k+1) && num(k+2)): // i5, B2: không phải giữa một con số
				case slices.Contains(zeroLike, e[k]) || slices.Contains(zeroLike, v[k]):
					text[k] = '0'
				case isNum(e[k]):
					text[k] = e[k]
				default:
					text[k] = v[k]
				}
			}
			out[i].text = string(text)
		}
	}
	return out
}

var zeroLike = []rune("@©®Øø")

// zeros trả lại số 0 cho những nét mà số 0 gạch chéo hay bị đọc thành, khi nó đi liền sau một chữ số. Đứng đầu từ thì chỉ sửa
// ở font đều nét: "©2026" trong chữ thường đúng là dấu bản quyền. Dấu @ trong từ có chữ cái là địa chỉ mail.
func zeros(s string, mono bool) string {
	rs := []rune(s)
	odd := func(i int) bool { return i < len(rs) && slices.Contains(zeroLike, rs[i]) }
	letters := strings.ContainsFunc(s, func(r rune) bool { return unicode.IsLetter(r) && r != 'Ø' && r != 'ø' })
	for i, r := range rs {
		if !odd(i) || r == '@' && letters {
			continue
		}
		after := i+1 == len(rs) || isNum(rs[i+1]) || odd(i+1) || unicode.IsPunct(rs[i+1])
		lead := mono && (i == 0 || unicode.IsPunct(rs[i-1])) && i+1 < len(rs)
		if after && (i > 0 && isNum(rs[i-1]) || lead) {
			rs[i] = '0'
		}
	}
	return string(rs)
}

// layout xếp các hàng thành văn bản: cách nhau một quãng thì chừa dòng trống; font đều nét (cell > 0) thì đặt từng từ đúng cột
// của nó, nên code giữ thụt lề và bảng trong terminal giữ cột.
func layout(lines [][]word, cell float64) string {
	var b strings.Builder
	left := math.MaxFloat64
	var hs []float64
	for _, l := range lines {
		left = min(left, l[0].x)
		hs = append(hs, bottom(l)-top(l))
	}
	slices.Sort(hs)
	for i, l := range lines {
		if i > 0 {
			b.WriteByte('\n')
			if top(l)-bottom(lines[i-1]) > 1.2*hs[len(hs)/2] {
				b.WriteByte('\n')
			}
		}
		for j, w := range l {
			pad := min(j, 1)
			if cell > 0 {
				from := left // đầu dòng: thụt lề
				if j > 0 {
					from = l[j-1].x + l[j-1].w + cell/4 // khung từ hụt một chút ở hai mép
				}
				pad = max(int(math.Round((w.x-from)/cell)), pad)
			}
			b.WriteString(strings.Repeat(" ", pad) + w.text)
		}
	}
	return b.String()
}

func top(l []word) float64 {
	y := math.MaxFloat64
	for _, w := range l {
		y = min(y, w.y)
	}
	return y
}

func bottom(l []word) float64 {
	y := 0.0
	for _, w := range l {
		y = max(y, w.y+w.h)
	}
	return y
}

// cellWidth: bề rộng một ký tự khi chữ là font đều nét, 0 nếu không phải. Nhầm chữ thường thành font đều nét thì ra đầy dấu
// cách thừa, nên phải đạt cả hai: bề rộng trung bình của ký tự trong mọi từ gần như nhau, và đầu các từ rơi đúng vào lưới ký tự.
func cellWidth(lines [][]word) float64 {
	var ws, ds []float64 // bề rộng ký tự của từng từ; khoảng cách giữa đầu hai từ liền nhau
	for _, l := range lines {
		for i, w := range l {
			if n := len([]rune(w.text)); n > 3 {
				ws = append(ws, w.w/float64(n))
			}
			if i > 0 {
				ds = append(ds, w.x-l[i-1].x)
			}
		}
	}
	if len(ws) < 3 || len(ds) < 3 {
		return 0
	}
	slices.Sort(ws)
	cell := ws[len(ws)/2]
	far := 0
	for _, w := range ws {
		if math.Abs(w-cell) > 0.06*cell {
			far++
		}
	}
	// Khung từ hụt ở hai mép nên cell nhỏ hơn thật vài phần trăm. Đo lại bằng khoảng cách giữa đầu các từ: từ ngắn trước, vì
	// với từ dài thì vài phần trăm đó đã đủ đếm dư một ký tự.
	for _, limit := range []float64{8, math.MaxFloat64} {
		sum, cells := 0.0, 0.0
		for _, d := range ds {
			if d < limit*cell {
				sum, cells = sum+d, cells+math.Round(d/cell)
			}
		}
		if cells > 0 {
			cell = sum / cells
		}
	}
	off := 0.0
	for _, d := range ds {
		off += math.Abs(d/cell - math.Round(d/cell))
	}
	if far*5 > len(ws) || off/float64(len(ds)) > 0.15 { // chữ thường thì lệch đều từ 0 tới 0,5, trung bình 0,25
		return 0
	}
	return cell
}

// tidy bỏ rác ở mép vùng chọn (dòng trống, dòng chỉ có vạch kẻ), dấu cách thừa cuối dòng và lề chung.
func tidy(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")
	junk := func(l string) bool { return strings.Trim(l, "|_—- \t") == "" }
	for len(lines) > 0 && junk(lines[0]) {
		lines = lines[1:]
	}
	for len(lines) > 0 && junk(lines[len(lines)-1]) {
		lines = lines[:len(lines)-1]
	}
	margin := 1 << 10
	for i, l := range lines {
		l = strings.TrimRightFunc(l, unicode.IsSpace)
		body := strings.TrimLeft(l, " ")
		if len(l)-len(body) == 1 { // một dấu cách lẻ ở đầu dòng là đọc dư, không phải thụt lề
			l = body
		}
		if lines[i] = l; l != "" {
			margin = min(margin, len(l)-len(body))
		}
	}
	var out []string
	for i, l := range lines {
		if l == "" && lines[i-1] == "" {
			continue
		}
		out = append(out, l[min(margin, len(l)):])
	}
	return strings.Join(out, "\n")
}
