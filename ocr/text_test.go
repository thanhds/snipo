package ocr

import (
	"fmt"
	"strings"
	"testing"
)

// tsv dựng kết quả của Tesseract. Mỗi dòng là "y độ_tin x:từ x:từ ..."; chữ cao 12, mỗi ký tự rộng cw điểm (font đều nét),
// cw = 0 thì rộng hẹp khác nhau như chữ thường.
func tsv(cw int, lines ...string) string {
	wide := func(s string) int {
		n := 0
		for _, r := range s {
			if n += cw; cw == 0 {
				n += 4 + int(r)*7%6
			}
		}
		return n
	}
	var b strings.Builder
	b.WriteString("1\t1\t0\t0\t0\t0\t0\t0\t900\t400\t-1\t\n") // dòng tổng của trang, không phải từ
	for i, l := range lines {
		f := strings.Fields(l)
		for j, w := range f[2:] {
			x, text, _ := strings.Cut(w, ":")
			fmt.Fprintf(&b, "5\t1\t1\t1\t%d\t%d\t%s\t%s\t%d\t12\t%s\t%s\n", i+1, j+1, x, f[0], wide(text), f[1], text)
		}
	}
	return b.String()
}

func TestReadout(t *testing.T) {
	cases := []struct {
		name, vie, eng, want string
	}{
		{"dòng tiếng Việt lấy bản Việt", tsv(0, "10 96 10:Khách 60:hàng 100:phản"), tsv(0, "10 74 10:Khach 60:hang 100:phan"), "Khách hàng phản"},
		{"dòng tiếng Anh lấy bản Anh", tsv(0, "10 84 10:agaïn 60:In"), tsv(0, "10 95 10:again 60:in"), "again in"},
		{"mỗi dòng chọn riêng", tsv(0, "10 96 10:Lỗi", "30 60 10:Tïmeout"), tsv(0, "10 70 10:Loi", "30 95 10:Timeout"), "Lỗi\nTimeout"},
		{"con số trong dòng tiếng Việt lấy bản Anh", tsv(0, "10 96 10:mất 50:5999 90:giây"), tsv(0, "10 70 10:mat 50:5000 90:giay"), "mất 5000 giây"},
		{"số dính chữ có dấu thì chỉ lấy phần số", tsv(0, "10 96 10:1.259.999đ"), tsv(0, "10 70 10:1.250.000d"), "1.250.000đ"},
		{"hai bản tách từ khác nhau thì giữ bản đã chọn", tsv(0, "10 96 10:giá 50:12 70:000"), tsv(0, "10 70 10:gia 50:12000"), "giá 12 000"},
		{"số 0 gạch chéo", tsv(0, "10 50 10:5"), tsv(0, "10 90 10:5@@© 100:a1@2b.vn 150:v1©2 200:(1Ø24)"), "5000 a1@2b.vn v102 (1024)"},
		{"một bên ra số, một bên ra chữ thì tin bên ra số", tsv(0, "10 60 10:id 60:07418662 160:4979934"), tsv(0, "10 90 10:id 60:07H18662 160:H979934"), "id 07418662 4979934"},
		{"số 0 bị bên này đọc thành 9, bên kia thành ©", tsv(0, "10 60 10:id 60:1994"), tsv(0, "10 90 10:id 60:1©©4"), "id 1004"},
		{"mã có chữ thật thì giữ nguyên", tsv(0, "10 60 10:chip 60:15 100:82"), tsv(0, "10 90 10:chip 60:i5 100:B2"), "chip i5 B2"},
		{"dấu bản quyền không phải số 0", "", tsv(0, "10 90 10:©2026 60:Plane"), "©2026 Plane"},
		{"chỉ một bản đọc ra dòng đó", tsv(0, "10 96 10:Xin", "30 90 10:chào"), tsv(0, "10 70 10:Xin"), "Xin\nchào"},
		{"cách nhau một quãng thì chừa dòng trống", tsv(0, "10 96 10:Một", "30 96 10:hai", "70 96 10:ba"), "", "Một\nhai\n\nba"},
		{"chữ thường thì không thụt lề theo toạ độ", tsv(0, "10 96 60:Đầu 90:đề", "30 96 10:Nội 45:dung"), "", "Đầu đề\nNội dung"},
		{"bỏ rác ở mép", tsv(0, "10 20 10:|", "30 96 10:chữ", "50 20 10:_"), "", "chữ"},
		{"không có gì", tsv(0), tsv(0), ""},
	}
	for _, c := range cases {
		if got := readout(c.vie, c.eng); got != c.want {
			t.Errorf("%s: %q, muốn %q", c.name, got, c.want)
		}
	}
}

// Toạ độ thật Tesseract trả về cho một đoạn code Consolas 13 px: khung từ hụt so với lưới ký tự, từ dài xen từ ngắn.
func TestReadoutRealCode(t *testing.T) {
	var b strings.Builder
	for i, l := range []string{
		"const 21 102|total 147 106|= 277 19|items.reduce((sum, 321 377|x) 726 38|=> 792 40|sum 858 60|+ 941 20|x.price, 984 165|0); 1176 59",
		"if 21 40|(total 87 123|> 237 16|1000) 278 100|{ 407 16",
		"applyDiscount(total, 105 422|0.05); 555 123",
	} {
		for _, w := range strings.Split(l, "|") {
			k := strings.LastIndexByte(w[:strings.LastIndexByte(w, ' ')], ' ')
			var x, n int
			fmt.Sscan(w[k+1:], &x, &n)
			fmt.Fprintf(&b, "5\t1\t1\t1\t%d\t1\t%d\t%d\t%d\t36\t90\t%s\n", i+1, x, 30+57*i, n, w[:k])
		}
	}
	want := "const total = items.reduce((sum, x) => sum + x.price, 0);\nif (total > 1000) {\n    applyDiscount(total, 0.05);"
	if got := readout("", b.String()); got != want {
		t.Errorf("%q\nmuốn %q", got, want)
	}
}

// Vạch cao suốt ảnh ở mép vùng chọn không được kéo hai hàng vào làm một; hai dòng nhỏ cạnh một chữ to thì vẫn là hai hàng.
func TestReadoutKeepsRowsApart(t *testing.T) {
	w := func(line, x, y, wd, h int, text string) string {
		return fmt.Sprintf("5\t1\t1\t1\t%d\t1\t%d\t%d\t%d\t%d\t90\t%s\n", line, x, y, wd, h, text)
	}
	two := w(1, 10, 10, 60, 12, "Khách") + w(1, 80, 10, 40, 12, "hàng") + w(2, 10, 32, 50, 12, "liên") + w(2, 70, 32, 40, 12, "hệ")
	if got := readout(two+w(3, 300, 0, 4, 60, "|"), ""); got != "Khách hàng\nliên hệ" {
		t.Errorf("có vạch ở mép: %q", got)
	}
	if got := readout(two+w(3, 200, 8, 60, 40, "99"), ""); strings.Count(got, "\n") != 1 || !strings.Contains(got, "liên hệ") {
		t.Errorf("cạnh chữ to: %q", got)
	}
}

// Tesseract chia một đoạn có nhiều khoảng trống thành hai khối: vẫn phải đọc theo hàng ngang.
func TestReadoutReadsAcrossBlocks(t *testing.T) {
	w := func(block, line, x, y int, text string) string {
		return fmt.Sprintf("5\t1\t%d\t1\t%d\t1\t%d\t%d\t%d\t12\t90\t%s\n", block, line, x, y, 8*len(text), text)
	}
	eng := w(1, 1, 10, 10, "user") + w(1, 1, 50, 11, "3701") + w(1, 2, 10, 31, "after") + w(1, 2, 58, 30, "941") + // khối trái
		w(2, 1, 130, 10, "retry") + w(2, 1, 178, 10, "57473") + w(2, 2, 130, 30, "©551") + w(2, 2, 178, 30, "size") // khối phải
	if got, want := readout("", eng), "user 3701      retry 57473\nafter 941      0551 size"; got != want {
		t.Errorf("%q, muốn %q", got, want)
	}
}

// Font đều nét (code, terminal): giữ thụt lề và cột.
func TestReadoutKeepsColumns(t *testing.T) {
	at := func(col int) int { return 20 + col*8 }
	eng := tsv(8,
		fmt.Sprintf("10 90 %d:function %d:chay() %d:{", at(0), at(9), at(16)),
		fmt.Sprintf("30 90 %d:return %d:total;", at(4), at(11)),
		fmt.Sprintf("50 90 %d:}", at(0)),
		fmt.Sprintf("70 90 %d:NAME %d:READY %d:STATUS", at(0), at(10), at(18)))
	if got, want := readout("", eng), "function chay() {\n    return total;\n}\nNAME      READY   STATUS"; got != want {
		t.Errorf("%q\nmuốn %q", got, want)
	}
}
