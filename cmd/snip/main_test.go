package main

import (
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"snip/internal/draw"
)

const hotkeyLink = "ms-screenclip:///?source=HotKey"

// role chạy lại chính test này trong một tiến trình khác trên cùng desktop, với vai trò cho sẵn.
func role(t *testing.T, name string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), "SNIP_TEST_ROLE="+name)
	return cmd
}

// isolate dời mọi thứ main ghi ra ngoài (registry, nhật ký, mutex) sang chỗ riêng của test, và dùng màn hình giả.
func isolate(t *testing.T) (logs string) {
	ownHive(t)
	mutex = `Local\SnipTest-` + t.Name()
	refreshShell = func() {}
	setClipboard = func(_, _ []byte) error { return nil }
	grab = func(r image.Rectangle) (*canvas, error) { return newCanvas(r.Dx(), r.Dy()) }
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "snip", "snip.log")
}

// ownHive dời registry sang chỗ riêng của test này. Tiến trình phụ của cùng test dùng chung chỗ đó và không xoá.
func ownHive(t *testing.T) {
	old := hive
	t.Cleanup(func() { hive = old })
	hive = `Software\SnipTest-` + t.Name()
	wipe := func() {
		windows.NewLazySystemDLL("advapi32.dll").NewProc("RegDeleteTreeW").Call(uintptr(registry.CURRENT_USER), uintptr(unsafe.Pointer(utf16(hive))))
	}
	if os.Getenv("SNIP_TEST_ROLE") == "" {
		wipe()
		t.Cleanup(wipe)
	}
}

// startMain chạy main thật với các tham số cho sẵn, trả hàm để thoát app như khi chọn Thoát.
func startMain(t *testing.T, args ...string) (stop func()) {
	os.Args = append(os.Args[:1:1], args...)
	done := make(chan struct{})
	go func() { main(); close(done) }()
	return func() {
		user("PostMessageW", find(classMain), 0x12 /*WM_QUIT*/, 0, 0)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("app không thoát")
		}
	}
}

// Bấm phím khi app chưa chạy: explorer mở app bằng link, lớp phủ phải lên luôn. Bấm lần nữa: tiến trình mới nhờ app đang chạy
// rồi thoát, không để lại hai app.
func TestLinkStartsOrSignals(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	logs := isolate(t)
	if os.Getenv("SNIP_TEST_ROLE") == "second" {
		os.Args = []string{os.Args[0], hotkeyLink}
		main()
		return
	}
	stop := startMain(t, hotkeyLink)
	waitFor(t, "lớp phủ khi app chưa chạy", func() bool { return shown(classShot) })
	user("PostMessageW", find(classMain), wmHotkey, vkEscape, 0)
	waitFor(t, "lớp phủ đóng", func() bool { return !shown(classShot) && !shown(classDim) })

	start := time.Now()
	if out, err := role(t, "second").CombinedOutput(); err != nil {
		t.Fatalf("tiến trình thứ hai: %v\n%s", err, out)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("tiến trình thứ hai phải thoát ngay, đã mất %v", d)
	}
	waitFor(t, "lớp phủ do tiến trình khác nhờ", func() bool { return shown(classShot) })
	for _, want := range []string{"link, app chưa chạy: lớp phủ", "link: lớp phủ", "Snip đang chạy: Win+Shift+S chụp"} {
		waitFor(t, "nhật ký có "+want, func() bool { b, _ := os.ReadFile(logs); return strings.Contains(string(b), want) })
	}
	if value("RegisteredApplications", "Snip") == "" {
		t.Error("chưa đăng ký với Windows")
	}
	stop()
}

// Đang thoát mà còn lưu dở ảnh thì không nhận việc nữa: phím bấm lúc đó phải tới tay tiến trình mới, chứ không rơi vào một cửa sổ
// không còn ai đọc thông điệp.
func TestQuittingTakesNoMoreWork(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	isolate(t)
	copying, release, dir := make(chan string, 1), make(chan struct{}), t.TempDir()
	setClipboard = func(_, _ []byte) error { copying <- "đang chép"; <-release; return nil }
	saveDir = func() (string, error) { return dir, nil }
	stop := startMain(t)
	waitFor(t, "app", func() bool { return find(classMain) != 0 })
	signal(0, shoot, true)
	waitFor(t, "lớp phủ", func() bool { return shown(classShot) })
	(&bench{T: t}).drag(find(classShot), image.Pt(10, 10), image.Pt(60, 60))
	next(t, copying)
	user("PostMessageW", find(classMain), 0x12 /*WM_QUIT*/, 0, 0)
	waitFor(t, "cửa sổ nhận việc biến mất trong lúc còn lưu dở", func() bool { return find(classMain) == 0 })
	close(release)
	stop()
	if l, _ := filepath.Glob(filepath.Join(dir, "*.png")); len(l) != 1 {
		t.Errorf("thoát giữa chừng làm mất ảnh: %d file", len(l))
	}
}

// Snip đang chạy bị treo thì lần bấm phím sau phải dọn nó đi và tự làm, chứ không gửi yêu cầu vào chỗ chết.
func TestReplacesHungApp(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	isolate(t)
	time.AfterFunc(time.Minute, func() { os.Exit(0) }) // test chính có chết ngang thì tiến trình phụ cũng không nằm lại mãi
	switch os.Getenv("SNIP_TEST_ROLE") {
	case "hung":
		a := newApp()
		windows.CreateMutex(nil, true, utf16(mutex))
		a.run(func() { time.Sleep(time.Hour) })
		a.loop()
		return
	case "fresh":
		os.Args = []string{os.Args[0], hotkeyLink}
		main()
		return
	}
	old := role(t, "hung")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	defer old.Process.Kill()
	waitFor(t, "app cũ", func() bool { return find(classMain) != 0 })
	dead := find(classMain)
	for end := time.Now().Add(20 * time.Second); !hung(dead); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Skip("Windows không coi cửa sổ trên desktop ẩn là bị treo")
		}
	}
	fresh, start := role(t, "fresh"), time.Now()
	if err := fresh.Start(); err != nil {
		t.Fatal(err)
	}
	defer fresh.Process.Kill()
	for !shown(classShot) && time.Since(start) < 10*time.Second {
		time.Sleep(5 * time.Millisecond)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("app mới mất %v mới lên được lớp phủ", d)
	}
	if h := find(classMain); h == dead {
		t.Error("app treo vẫn còn đó")
	}
	user("PostMessageW", find(classMain), 0x12 /*WM_QUIT*/, 0, 0)
	fresh.Wait()
}

// Link Snip không làm được phải tới đúng app nhận link trước khi có Snip, còn nguyên tham số, dù Snip đang là app mặc định.
func TestForwardReachesPreviousApp(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	const link = "ms-screenclip://capture/image?rectangle&redirect-uri=app%3A%2F%2Fdone"
	got := filepath.Join(os.Getenv("LOCALAPPDATA"), "nhận.txt")
	if os.Getenv("SNIP_TEST_ROLE") == "target" {
		os.WriteFile(got, []byte(os.Args[len(os.Args)-1]), 0o644)
		return
	}
	const class = "SnipTestTarget"
	hive = "Software"
	t.Cleanup(func() {
		windows.NewLazySystemDLL("advapi32.dll").NewProc("RegDeleteTreeW").Call(uintptr(registry.CURRENT_USER), uintptr(unsafe.Pointer(utf16(`Software\Classes\`+class))))
	})
	setValue(`Classes\`+class, "URL Protocol", "")
	// exe test là app console: mở thẳng thì Windows Terminal bật cửa sổ lên màn hình người đang dùng máy.
	setValue(`Classes\`+class+`\shell\open\command`, "", `conhost.exe --headless "`+os.Args[0]+`" -test.run=^`+t.Name()+`$ "%1"`)
	os.Setenv("SNIP_TEST_ROLE", "target")
	forwardTo(class, link)
	waitFor(t, "app kia nhận link", func() bool { b, _ := os.ReadFile(got); return string(b) == link })
}

// Mở bản build mới khi bản cũ còn chạy: bản cũ phải nhường chỗ, nếu không người dùng tưởng đã lên bản mới mà thật ra vẫn dùng bản
// cũ. Còn nét vẽ chưa lưu thì bản cũ ở lại.
func TestNewBuildReplacesOld(t *testing.T) {
	if !onDesktop(t) {
		return
	}
	logs := isolate(t)
	time.AfterFunc(time.Minute, func() { os.Exit(0) })
	switch os.Getenv("SNIP_TEST_ROLE") {
	case "old":
		stamp = func() string { return "bản cũ" }
		os.Args = os.Args[:1]
		main()
		return
	case "ancient": // bản có trước khi biết nhường chỗ: cửa sổ không hiểu wmLeave
		runtime.LockOSThread()
		windows.CreateMutex(nil, true, utf16(mutex))
		newWindow(classMain, "Snip", exTool, wsPopup, image.Rectangle{}, func(uintptr, uint32, uintptr, uintptr) (uintptr, bool) { return 0, false })
		new(app).loop()
		return
	case "drawing":
		stamp = func() string { return "bản cũ" }
		a := newApp()
		windows.CreateMutex(nil, true, utf16(mutex))
		a.edit(picture{img: draw.New(50, 50), name: "x"}, monitorAt(image.Pt(5, 5)))
		a.editors[find(classEditor)].doc.Add(draw.Op{Tool: draw.Pen, Pts: []draw.Pt{{X: 1, Y: 1}}, Width: 1, Seed: 7})
		a.loop()
		return
	}

	old := role(t, "old")
	if err := old.Start(); err != nil {
		t.Fatal(err)
	}
	gone := make(chan error, 1)
	go func() { gone <- old.Wait() }()
	waitFor(t, "bản cũ", func() bool { return find(classMain) != 0 && value("Snip", "Exe") != "" }) // đã đăng ký xong, nếu không bản mới sẽ tưởng mình là lần chạy đầu
	first := find(classMain)
	start := time.Now()
	stop := startMain(t)
	select {
	case err := <-gone:
		if err != nil {
			t.Error("bản cũ phải thoát êm, không phải bị giết:", err)
		}
	case <-time.After(5 * time.Second):
		old.Process.Kill()
		t.Fatal("bản cũ không chịu nhường")
	}
	waitFor(t, "bản mới", func() bool { h := find(classMain); return h != 0 && h != first })
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("thay bản cũ mất %v", d)
	}
	waitFor(t, "báo đã lên bản mới", func() bool { b, _ := os.ReadFile(logs); return strings.Contains(string(b), "Đã lên bản mới") })
	stop()

	ancient := role(t, "ancient")
	if err := ancient.Start(); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "bản đời đầu", func() bool { return find(classMain) != 0 })
	first = find(classMain)
	stop = startMain(t)
	waitFor(t, "thay được cả bản không biết nhường chỗ", func() bool { h := find(classMain); return h != 0 && h != first })
	ancient.Wait()
	stop()

	busy := role(t, "drawing")
	if err := busy.Start(); err != nil {
		t.Fatal(err)
	}
	defer busy.Process.Kill()
	waitFor(t, "cửa sổ vẽ của bản cũ", func() bool { return shown(classEditor) })
	time.Sleep(100 * time.Millisecond)
	h := find(classMain)
	os.Args = os.Args[:1]
	main() // phải nhường lại cho bản cũ rồi trở về ngay
	if find(classMain) != h || !shown(classEditor) {
		t.Error("bản cũ còn nét vẽ chưa lưu mà vẫn bị thay")
	}
}
