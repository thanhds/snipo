package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"snip/internal/draw"
	"snip/internal/ocr"
)

// typeset viết text bằng GDI như Windows vẽ chữ lên màn hình.
func typeset(t *testing.T, face string, px int, ink, paper uint32, text string) *draw.Image {
	t.Helper()
	c, err := newCanvas(900, 24+strings.Count(text, "\n")*px*3/2+px*3/2)
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	c.Fill(c.Bounds(), 0, paper, 1, c.Bounds())
	font := gdi("CreateFontW", uintptr(-px), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5 /*CLEARTYPE*/, 0, uintptr(unsafe.Pointer(utf16(face))))
	old := gdi("SelectObject", c.dc, font)
	gdi("SetBkMode", c.dc, 1)
	gdi("SetTextColor", c.dc, uintptr(ink&0xFF<<16|ink&0xFF00|ink>>16))
	for i, l := range strings.Split(text, "\n") {
		w := windows.StringToUTF16(l)
		gdi("TextOutW", c.dc, 12, uintptr(12+i*px*3/2), uintptr(unsafe.Pointer(&w[0])), uintptr(len(w)-1))
	}
	gdi("SelectObject", c.dc, old)
	gdi("DeleteObject", font)
	gdi("GdiFlush")
	return c.Crop(c.Bounds())
}

// wrong đếm số từ sai: số lần thêm, bớt, thay ít nhất để biến got thành want.
func wrong(got, want string) (n, total int) {
	a, b := strings.Fields(got), strings.Fields(want)
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i, w := range a {
		last := row[0]
		row[0] = i + 1
		for j, v := range b {
			cost := last
			if w != v {
				cost++
			}
			last = row[j+1]
			row[j+1] = min(cost, last+1, row[j]+1)
		}
	}
	return row[len(b)], len(b)
}

const (
	viet = "Khách hàng phản ánh ứng dụng bị treo khi mở lịch sử đơn hàng.\nVui lòng kiểm tra lại đường truyền và khởi động lại máy tính tiền.\nTổng cộng 1.250.000đ, giảm giá 15%, thanh toán lúc 14:32 ngày 30/12/2026."
	engl = "Request failed with status 502 after 3 retries, please try again later.\nThe quick brown fox jumps over the lazy dog near the old river bank."
	code = "func total(items []Item) int {\n    sum := 0\n    for _, it := range items {\n        sum += it.Price * 1000\n    }\n    return sum\n}"
)

func testReader(t *testing.T) *ocr.Reader {
	r := &ocr.Reader{Command: func() *exec.Cmd {
		c := role(t, "read")
		return c
	}}
	t.Cleanup(r.Close)
	return r
}

// serveRole: tiến trình này được mở để làm bộ đọc, không phải để chạy test.
func serveRole() bool {
	if os.Getenv("SNIP_TEST_ROLE") != "read" {
		return false
	}
	ocr.Serve(os.Stdin, os.Stdout, os.Getenv("SNIP_TEST_WEBVIEW"))
	return true
}

func TestReader(t *testing.T) {
	if serveRole() {
		return
	}
	t.Setenv("SNIP_TEST_WEBVIEW", webviewDir(t))
	r := testReader(t)
	start := time.Now()
	r.Warm()
	bad, all := map[string]int{}, map[string]int{}
	first := true
	for _, c := range []struct {
		kind, face string
		px         int
		ink, paper uint32
		text       string
	}{
		{"việt", "Segoe UI", 12, 0x111111, 0xFFFFFF, viet}, {"việt", "Segoe UI", 15, 0xE6E6E6, 0x1E1F22, viet},
		{"việt", "Arial", 13, 0x222222, 0xF5F6F8, viet}, {"việt", "Tahoma", 16, 0, 0xFFFFFF, viet}, {"việt", "Calibri", 16, 0, 0xFFFFFF, viet},
		{"anh", "Segoe UI", 12, 0x111111, 0xFFFFFF, engl}, {"anh", "Consolas", 13, 0xD4D4D4, 0x1E1E1E, engl}, {"anh", "Arial", 13, 0x222222, 0xFFFFFF, engl},
		{"code", "Consolas", 14, 0xD4D4D4, 0x1E1E1E, code}, {"code", "Consolas", 13, 0x222222, 0xFFFFFF, code},
	} {
		from := time.Now()
		got, err := r.Read(ocr.Gray(typeset(t, c.face, c.px, c.ink, c.paper, c.text)), 1)
		if err != nil {
			t.Fatal(err)
		}
		n, total := wrong(got, c.text)
		bad[c.kind], all[c.kind] = bad[c.kind]+n, all[c.kind]+total
		took := time.Since(from)
		if first {
			took, first = time.Since(start), false
		}
		t.Logf("%-5s %-10s %2dpx: sai %d/%d từ, %d ms", c.kind, c.face, c.px, n, total, took.Milliseconds())
		if c.kind == "code" && !strings.Contains(got, "\n        sum") {
			t.Errorf("mất thụt lề của code:\n%s", got)
		}
	}
	for kind, limit := range map[string]int{"việt": 10, "anh": 6, "code": 12} {
		if p := 100 * bad[kind] / all[kind]; p > limit {
			t.Errorf("%s: sai %d%% số từ (%d/%d), giới hạn %d%%", kind, p, bad[kind], all[kind], limit)
		}
	}
	blank := draw.New(200, 80)
	blank.Fill(blank.Bounds(), 0, 0xFFFFFF, 1, blank.Bounds())
	if got, err := r.Read(ocr.Gray(blank), 1); err != nil || got != "" {
		t.Errorf("ảnh trống: %q %v", got, err)
	}
}

// Tiến trình phụ chết giữa chừng, hay đã tự tắt vì lâu không dùng, thì lần đọc sau phải tự mở lại. Đóng rồi thì không được để
// lại tiến trình nào, vì đó chính là lỗi của Snipping Tool.
func TestReaderRecoversAndLeavesNothing(t *testing.T) {
	if serveRole() {
		return
	}
	dir := webviewDir(t)
	t.Setenv("SNIP_TEST_WEBVIEW", dir)
	var opened []*exec.Cmd
	r := &ocr.Reader{Command: func() *exec.Cmd { c := role(t, "read"); opened = append(opened, c); return c }}
	page := ocr.Gray(typeset(t, "Segoe UI", 16, 0, 0xFFFFFF, "hello world"))
	read := func(what string) {
		t.Helper()
		if got, err := r.Read(page, 1); err != nil || got != "hello world" {
			t.Fatalf("%s: %q %v", what, got, err)
		}
	}
	read("lần đầu")
	opened[0].Process.Kill()
	read("sau khi tiến trình phụ bị giết")
	r.Close()
	waitFor(t, "mọi tiến trình phụ và WebView2 của nó tắt hẳn", func() bool { return processesUsing(t, dir) == 0 })
	read("sau khi đã đóng")
	r.Close()
	if len(opened) != 3 {
		t.Errorf("mở %d tiến trình phụ, muốn 3", len(opened))
	}
	waitFor(t, "tắt hẳn", func() bool { return processesUsing(t, dir) == 0 })
}

// webviewDir không dùng t.TempDir, vì WebView2 còn giữ file một lúc sau khi tiến trình phụ thoát.
func webviewDir(t *testing.T) string {
	dir, err := os.MkdirTemp("", "snip-webview")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for range 50 {
			if os.RemoveAll(dir) == nil {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Log("không xoá được ", dir)
	})
	return dir
}

// processesUsing đếm các tiến trình WebView2 đang chạy với thư mục dữ liệu dir.
func processesUsing(t *testing.T, dir string) (n int) {
	out, err := exec.Command("powershell", "-NoProfile", "-Command", fmt.Sprintf(`(Get-CimInstance Win32_Process -Filter "Name='msedgewebview2.exe'" | Where-Object { $_.CommandLine -like '*%s*' } | Measure-Object).Count`, dir[strings.LastIndexByte(dir, '\\')+1:])).Output()
	if err != nil {
		t.Fatal(err)
	}
	fmt.Sscan(string(out), &n)
	return n
}

// Snip bị giết ngang (Task Manager, máy sập app) thì bộ đọc và WebView2 cũng phải chết theo, không được nằm lại.
func TestReaderDiesWithParent(t *testing.T) {
	if serveRole() {
		return
	}
	if os.Getenv("SNIP_TEST_ROLE") == "parent" {
		r := testReader(t)
		if _, err := r.Read(ocr.Gray(typeset(t, "Segoe UI", 16, 0, 0xFFFFFF, "hello")), 1); err != nil {
			t.Fatal(err)
		}
		fmt.Println("đọc xong")
		time.Sleep(time.Minute) // chờ bị giết
		return
	}
	dir := webviewDir(t)
	t.Setenv("SNIP_TEST_WEBVIEW", dir)
	p := role(t, "parent")
	out, err := p.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Process.Kill()
	line, _ := bufio.NewReader(out).ReadString('\n')
	if !strings.Contains(line, "đọc xong") || processesUsing(t, dir) == 0 {
		t.Fatalf("chưa dựng được cảnh bộ đọc đang chạy: %q", line)
	}
	p.Process.Kill()
	p.Wait()
	waitFor(t, "WebView2 chết theo", func() bool { return processesUsing(t, dir) == 0 })
}
