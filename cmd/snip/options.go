package main

// Lựa chọn của người dùng, nằm trong HKCU\Software\Snip. Đọc thẳng registry lúc cần chứ không giữ bản sao, nên trang cài đặt ở tiến
// trình khác đổi cái gì là có hiệu lực ngay.

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	wide "unicode/utf16"
)

const defaultPattern = "Screenshot {năm}-{tháng}-{ngày} {giờ}{phút}{giây}" // ra cùng kiểu tên với Snipping Tool

// marks là các ký hiệu dùng được trong mẫu tên file, theo đúng thứ tự hiện trong trang cài đặt.
var marks = [...]struct{ name, layout string }{{"năm", "2006"}, {"tháng", "01"}, {"ngày", "02"}, {"giờ", "15"}, {"phút", "04"}, {"giây", "05"}}

var braces = regexp.MustCompile(`\{[^{}]*\}`)

// fileName dựng tên file (chưa có đuôi) từ mẫu của người dùng. Trang cài đặt xem trước cũng gọi đúng hàm này. Mẫu có hiệu lực ngay cả
// khi còn đang gõ dở, nên mẫu nào cũng phải ra được một cái tên Windows chịu.
func fileName(pattern string, at time.Time) string {
	s := braces.ReplaceAllStringFunc(pattern, func(m string) string {
		for _, k := range marks {
			if plain(m[1:len(m)-1]) == plain(k.name) {
				return at.Format(k.layout)
			}
		}
		return m // ký hiệu lạ thì để nguyên, xem trước là thấy
	})
	s = strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '-'
		}
		return r
	}, s)
	n := 0
	for i, r := range s { // cắt theo ký tự UTF-16 vì Windows đếm như vậy; chừa chỗ cho đuôi " (12).png"
		if n += wide.RuneLen(r); n > 200 {
			s = s[:i]
			break
		}
	}
	if s = strings.Trim(s, ". \t"); s == "" {
		return fileName(defaultPattern, at)
	}
	if !filepath.IsLocal(s + ".png") { // NUL, COM1...: Windows cũ coi là thiết bị, ghi vào là mất ảnh
		s = "_" + s
	}
	return s
}

// plain bỏ dấu và viết thường, để gõ {nam} hay {NĂM} cũng nhận, chữ dựng sẵn hay tổ hợp đều được.
func plain(s string) string {
	s = strings.NewReplacer("ă", "a", "á", "a", "à", "a", "â", "a", "ơ", "o", "ờ", "o", "ú", "u").Replace(strings.ToLower(s))
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, s)
}

func pattern() string {
	if p := value("Snip", "Name"); strings.TrimSpace(p) != "" {
		return p
	}
	return defaultPattern
}

// shelf là thư mục lưu ảnh: chỗ người dùng chọn, không thì thư mục Screenshots của Windows.
func shelf() (string, error) {
	if d := value("Snip", "Folder"); d != "" {
		return d, nil
	}
	return saveDir()
}

// tasks là những việc có phím tắt riêng, xếp theo số của mode.
var tasks = [...]struct {
	name, does string // tên giá trị trong registry; lời cho người dùng
	std        chord
}{
	shoot: {"KeyShoot", "chụp", chord{modWin | modShift, 'S'}},
	read:  {"KeyRead", "đọc chữ", chord{modWin | modShift, 'X'}}, // X nằm ngay dưới S nên tay trái với tới
	film:  {"KeyFilm", "quay", chord{modWin | modShift, 'R'}},
}

// key là phím tắt đang dùng cho việc m; rỗng là người dùng đã tắt.
func (m mode) key() chord {
	v := value("Snip", tasks[m].name)
	if v == "off" {
		return chord{}
	}
	if c, ok := parseChord(v); ok && c.refuse() == "" {
		return c
	}
	return tasks[m].std
}

// shortcuts là mọi tổ hợp phải bắt; trùng nhau thì cái đứng trước thắng. Win+Shift+T là phím đọc chữ sẵn có của Windows: người dùng chưa
// đổi phím đọc chữ thì nhận luôn, để Snipping Tool khỏi nhảy ra.
func shortcuts() (list []shortcut) {
	for m := range tasks {
		if c := mode(m).key(); c.vk != 0 {
			list = append(list, shortcut{c, mode(m)})
		}
	}
	if read.key() == tasks[read].std {
		list = append(list, shortcut{chord{modWin | modShift, 'T'}, read})
	}
	return
}

// tips nhắc phím nào làm gì, để đưa vào thông báo.
func tips() string {
	var list []string
	for m, k := range tasks {
		if c := mode(m).key(); c.vk != 0 {
			list = append(list, c.String()+" "+k.does)
		}
	}
	return strings.Join(list, ", ")
}

// autosave: chụp xong thì lưu luôn thành file, không chỉ chép vào clipboard.
func autosave() bool { return value("Snip", "Save") != "off" }

// linger là thời gian ảnh thu nhỏ ở lại; 0 là không hiện ảnh thu nhỏ.
func linger() time.Duration {
	switch value("Snip", "Thumbnail") {
	case "off":
		return 0
	case "10":
		return 10 * time.Second
	}
	return previewFor
}
